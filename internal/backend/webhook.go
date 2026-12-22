package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	clientcmd "k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// Apiserver webhook token authentication: managed
// clusters configured with --authentication-token-webhook point
// here. The apiserver presents the per-cluster shared secret as a
// bearer token and forwards user tokens for validation; we answer
// TokenReview with HarborMaster-native identities (cluster JWTs
// minted below, or personal API tokens). See
// docs/oidc-clusters.md.

type tokenReviewRequest struct {
	Spec struct {
		Token     string   `json:"token"`
		Audiences []string `json:"audiences,omitempty"`
	} `json:"spec"`
}

type tokenReviewUser struct {
	Username string   `json:"username"`
	UID      string   `json:"uid,omitempty"`
	Groups   []string `json:"groups,omitempty"`
}

func writeTokenReview(w http.ResponseWriter, authenticated bool, user *tokenReviewUser) {
	status := map[string]any{"authenticated": authenticated}
	if user != nil {
		status["user"] = user
	}
	resp := map[string]any{
		"apiVersion": "authentication.k8s.io/v1",
		"kind":       "TokenReview",
		"status":     status,
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleWebhookTokenReview is the TokenReview webhook endpoint
// (public route; the per-cluster shared secret in the bearer
// header authenticates the apiserver, any validation failure is
// reported as authenticated:false with HTTP 200 per protocol).
func (s *Server) handleWebhookTokenReview(w http.ResponseWriter, r *http.Request) {
	var req tokenReviewRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid TokenReview payload")
		return
	}
	secret := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	cluster, found := s.h.FindClusterByWebhookSecret(r.Context(), secret)
	if !found {
		writeTokenReview(w, false, nil)
		return
	}
	svc := s.authService()
	if svc == nil {
		writeTokenReview(w, false, nil)
		return
	}
	token := strings.TrimSpace(req.Spec.Token)
	if token == "" {
		writeTokenReview(w, false, nil)
		return
	}
	// Minted cluster JWT (scoped to this cluster).
	if claims, err := svc.ParseClusterToken(token); err == nil && claims.ClusterID == cluster.ID {
		writeTokenReview(w, true, &tokenReviewUser{
			Username: claims.Username,
			UID:      claims.Subject,
			Groups:   claims.Groups,
		})
		return
	}
	// Personal API token (re-resolved identity, incl. group changes).
	if identity, ok := svc.IdentityForToken(r.Context(), token); ok {
		writeTokenReview(w, true, &tokenReviewUser{
			Username: identity.Username,
			UID:      identity.Subject,
			Groups:   identity.Groups,
		})
		return
	}
	writeTokenReview(w, false, nil)
}

// handleMintWebhookKubeconfig issues a short-lived cluster token
// for the caller and returns it plus a ready-to-use kubeconfig
// (bearer token user). Requires clusters:kubeconfig (same bar as
// downloading the admin kubeconfig).
func (s *Server) handleMintWebhookKubeconfig(w http.ResponseWriter, r *http.Request) {
	identity, ok := s.authenticate(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ref := r.PathValue("id")
	rec, found := s.h.ClusterRecordByRef(r.Context(), ref)
	if !found {
		writeAuthError(w, http.StatusNotFound, "cluster not found")
		return
	}
	if !rec.Config.WebhookAuth.Enabled {
		writeAuthError(w, http.StatusBadRequest, "webhook authentication is not enabled for this cluster")
		return
	}
	var body struct {
		Server string `json:"server"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	var err error
	rec, err = s.h.EnsureClusterWebhookSecret(r.Context(), rec)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Failed to persist webhook secret: "+err.Error())
		return
	}
	token, exp, err := s.authService().SignClusterToken(rec.ID, *identity)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Failed to mint cluster token: "+err.Error())
		return
	}
	server := strings.TrimSpace(body.Server)
	if server == "" {
		server = clusterAPIServerURL(rec)
	}
	kubeconfig, err := buildBearerKubeconfig(rec.Name, server, token)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Failed to build kubeconfig: "+err.Error())
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expiresAt":  exp.UTC().Format("2006-01-02T15:04:05Z"),
		"kubeconfig": string(kubeconfig),
	})
}

func clusterAPIServerURL(rec model.ClusterRecord) string {
	host := rec.Config.Provision.ControlVIP
	if host == "" {
		for _, n := range rec.Nodes {
			if n.Role == model.NodeRoleControlPlane {
				host = n.IP
				break
			}
		}
	}
	if host == "" && len(rec.Nodes) > 0 {
		host = rec.Nodes[0].IP
	}
	return fmt.Sprintf("https://%s:6443", host)
}

func buildBearerKubeconfig(name, server, token string) ([]byte, error) {
	cfg := &clientcmdapi.Config{
		Clusters: map[string]*clientcmdapi.Cluster{
			name: {Server: strings.TrimRight(server, "/")},
		},
		AuthInfos: map[string]*clientcmdapi.AuthInfo{
			name: {Token: token},
		},
		Contexts: map[string]*clientcmdapi.Context{
			name: {Cluster: name, AuthInfo: name},
		},
		CurrentContext: name,
	}
	return clientcmd.Write(*cfg)
}
