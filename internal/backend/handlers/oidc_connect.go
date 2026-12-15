package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
	clientcmd "k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// OIDC cluster connect: registers an external cluster whose
// kubeconfig authenticates via HarborMaster's credential helper
// (`harbormaster credential get-token`, an exec credential plugin)
// using a brokered refresh token for the caller's issuer. When no
// credential exists yet the record is stored as registered and the
// response carries the broker login URL; completing that login
// re-verifies pending OIDC clusters (VerifyOIDCClusters).

const brokerLoginPath = "/api/auth/oidc/broker/start"

type connectOIDCRequest struct {
	Name                     string `json:"name"`
	Server                   string `json:"server"`
	Issuer                   string `json:"issuer"`
	ClientID                 string `json:"clientId"`
	Domain                   string `json:"domain"`
	CertificateAuthorityData string `json:"certificateAuthorityData"`
	InsecureSkipTLSVerify    bool   `json:"insecureSkipTlsVerify"`
}

func (s *Server) HandleConnectOIDCCluster(w http.ResponseWriter, r *http.Request) {
	var req connectOIDCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := model.ValidateClusterName(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	server := strings.TrimSpace(req.Server)
	serverURL, err := url.Parse(server)
	if err != nil || serverURL.Host == "" || (serverURL.Scheme != "https" && serverURL.Scheme != "http") {
		writeError(w, http.StatusBadRequest, "server must be an http(s) API server URL")
		return
	}
	issuer := strings.TrimRight(strings.TrimSpace(req.Issuer), "/")
	if issuer == "" {
		issuer = strings.TrimRight(strings.TrimSpace(s.cfg.OIDCIssuerURL), "/")
	}
	if issuer == "" {
		writeError(w, http.StatusBadRequest, "issuer is required (no OIDC provider configured in Settings → OIDC)")
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = s.cfg.OIDCClientID
	}
	domain := strings.TrimSpace(req.Domain)
	if domain == "" {
		if host := func() string {
			if u, err := url.Parse(issuer); err == nil && u.Host != "" {
				return u.Hostname()
			}
			return ""
		}(); host != "" {
			domain = host
		} else {
			domain = "external"
		}
	}

	subject := ""
	if meta, ok := jobs.UserFromContext(r.Context()); ok {
		subject = meta.Subject
	}

	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to register cluster: "+err.Error())
		return
	}
	kubeconfigBase := name + "-" + model.ShortClusterID(id)

	kubeconfigBytes, err := s.buildOIDCKubeconfig(name, server, issuer, clientID, subject, req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to build kubeconfig: "+err.Error())
		return
	}
	kubeconfigPath, err := s.saveKubeconfigFile(kubeconfigBase, kubeconfigBytes)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rec := model.ClusterRecord{
		ID:         id,
		Name:       name,
		Domain:     domain,
		Platform:   "external",
		Status:     model.ClusterStatusRegistered,
		CreatedAt:  time.Now(),
		Kubeconfig: kubeconfigPath,
		Config: model.ClusterConfig{
			ClusterName:   name,
			ClusterDomain: domain,
			Provision: model.ClusterProvisionConfig{
				ControlVIP:    serverURL.Hostname(),
				KubeconfigOut: kubeconfigPath,
			},
		},
	}

	brokerLoginURL := ""
	hasCredential := s.hasOIDCCredential(subject, issuer, clientID)
	if hasCredential {
		if overview, ierr := inspectImportedCluster(r.Context(), kubeconfigPath, rec); ierr == nil {
			rec.Status = model.ClusterStatusReady
			rec.Nodes = mapOverviewNodes(overview.Nodes)
			rec.Config.Provision.KubernetesVersion = overview.ServerVersion
		} else {
			slog.Warn("oidc connect: initial inspect failed (cluster registered as pending)",
				"cluster", name, "error", ierr)
		}
	} else {
		brokerLoginURL = brokerLoginPath
	}

	if err := s.store.Upsert(r.Context(), rec); err != nil {
		_ = os.Remove(kubeconfigPath)
		writeError(w, http.StatusInternalServerError, "Failed to save cluster: "+err.Error())
		return
	}
	s.dispatchEvent("cluster.imported", "info", fmt.Sprintf("Cluster %q connected via OIDC", rec.Name), "", "import", &rec, nil)
	writeJSON(w, http.StatusCreated, map[string]any{
		"cluster":        redactClusterRecord(rec),
		"brokerLoginUrl": brokerLoginURL,
	})
}

func (s *Server) hasOIDCCredential(subject, issuer, clientID string) bool {
	if s.oidcCreds == nil {
		return false
	}
	if _, ok := s.oidcCreds.Get(subject, issuer, clientID); ok {
		return true
	}
	if subject != "" {
		// Exact-subject only: another user's brokered credential for
		// this issuer must not unlock inspecting a caller-supplied
		// apiserver (which would receive that user's token).
		return false
	}
	_, ok := s.oidcCreds.LatestForIssuer(issuer, clientID)
	return ok
}

func (s *Server) buildOIDCKubeconfig(name, server, issuer, clientID, subject string, req connectOIDCRequest) ([]byte, error) {
	execPath, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if abs, err := filepath.Abs(execPath); err == nil {
		execPath = abs
	}
	dataDir := s.cfg.DataDir
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	args := []string{"credential", "get-token", "--data-dir", dataDir, "--issuer", issuer}
	if subject != "" {
		args = append(args, "--subject", subject)
	}
	if clientID != "" {
		args = append(args, "--client-id", clientID)
	}

	cfg := &clientcmdapi.Config{
		Clusters: map[string]*clientcmdapi.Cluster{
			name: {
				Server:                   strings.TrimRight(server, "/"),
				CertificateAuthorityData: []byte(req.CertificateAuthorityData),
				InsecureSkipTLSVerify:    req.InsecureSkipTLSVerify,
			},
		},
		AuthInfos: map[string]*clientcmdapi.AuthInfo{
			name: {
				Exec: &clientcmdapi.ExecConfig{
					Command:            execPath,
					Args:               args,
					APIVersion:         "client.authentication.k8s.io/v1beta1",
					InteractiveMode:    clientcmdapi.NeverExecInteractiveMode,
					ProvideClusterInfo: false,
				},
			},
		},
		Contexts: map[string]*clientcmdapi.Context{
			name: {Cluster: name, AuthInfo: name},
		},
		CurrentContext: name,
	}
	return clientcmd.Write(*cfg)
}

// VerifyOIDCClusters re-inspects external clusters whose kubeconfig
// exec helper targets the given issuer (after a broker login) and
// promotes those that now authenticate to Ready. Returns the
// number of clusters updated.
func (s *Server) VerifyOIDCClusters(ctx context.Context, issuer, subject string) int {
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	if issuer == "" || s.store == nil {
		return 0
	}
	clusters, err := s.store.List(ctx)
	if err != nil {
		slog.Warn("oidc verify: list clusters failed", "error", err)
		return 0
	}
	updated := 0
	for _, rec := range clusters {
		if rec.Platform != "external" || rec.Kubeconfig == "" || rec.Status == model.ClusterStatusReady {
			continue
		}
		data, err := os.ReadFile(rec.Kubeconfig)
		if err != nil || !strings.Contains(string(data), issuer) {
			continue
		}
		ictx, cancel := context.WithTimeout(ctx, importClusterTimeout)
		overview, ierr := inspectImportedCluster(ictx, rec.Kubeconfig, rec)
		cancel()
		if ierr != nil {
			slog.Debug("oidc verify: cluster still not inspectable", "cluster", rec.Name, "error", ierr)
			continue
		}
		rec.Status = model.ClusterStatusReady
		rec.Nodes = mapOverviewNodes(overview.Nodes)
		rec.Config.Provision.KubernetesVersion = overview.ServerVersion
		if err := s.store.Upsert(ctx, rec); err != nil {
			slog.Warn("oidc verify: saving cluster failed", "cluster", rec.Name, "error", err)
			continue
		}
		updated++
		slog.Info("oidc cluster connected", "cluster", rec.Name, "subject", subject)
	}
	return updated
}
