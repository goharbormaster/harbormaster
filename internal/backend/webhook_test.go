package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestWebhookTokenReviewAndMint(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:            filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:             t.TempDir(),
		AuthToken:           "test-token",
		AuthUsername:        "admin",
		AuthPassword:        "adminpass123",
		DefaultKubeVIPImage: "",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	handler := srv.Handler()

	do := func(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
		var rdr *strings.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		} else {
			rdr = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, rdr)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	authHdr := map[string]string{"Authorization": "Bearer test-token"}

	// Register a cluster with webhook auth enabled + fixed secret.
	regBody, _ := json.Marshal(map[string]any{
		"cluster": map[string]any{
			"clusterName":   "wh-cluster",
			"clusterDomain": "k8s.local",
			"controlPlane":  map[string]any{"count": 1},
			"webhookAuth": map[string]any{
				"enabled": true,
				"url":     "https://km.example.com/api/webhook/tokenreview",
				"secret":  "shared-secret-1",
			},
		},
	})
	rec := do(http.MethodPost, "/api/clusters", string(regBody), authHdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register cluster: %d %s", rec.Code, rec.Body.String())
	}
	var registered model.ClusterRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &registered); err != nil {
		t.Fatal(err)
	}
	if registered.ID == "" {
		t.Fatal("registered cluster has no ID")
	}

	// Mint a webhook kubeconfig (clusters:kubeconfig via admin token).
	rec = do(http.MethodPost, "/api/clusters/"+registered.ID+"/webhook-kubeconfig", `{}`, authHdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("mint webhook kubeconfig: %d %s", rec.Code, rec.Body.String())
	}
	var minted struct {
		Token      string `json:"token"`
		Kubeconfig string `json:"kubeconfig"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &minted); err != nil {
		t.Fatal(err)
	}
	if minted.Token == "" || !strings.Contains(minted.Kubeconfig, minted.Token) {
		t.Fatalf("minted response missing token/kubeconfig: %+v", minted)
	}

	review := func(secret, token string) map[string]any {
		body, _ := json.Marshal(map[string]any{
			"apiVersion": "authentication.k8s.io/v1",
			"kind":       "TokenReview",
			"spec":       map[string]any{"token": token},
		})
		r := do(http.MethodPost, "/api/webhook/tokenreview", string(body), map[string]string{
			"Authorization": "Bearer " + secret,
		})
		if r.Code != http.StatusOK {
			t.Fatalf("tokenreview: %d %s", r.Code, r.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	status := review("shared-secret-1", minted.Token)["status"].(map[string]any)
	if status["authenticated"] != true {
		t.Fatalf("expected authenticated, got %v", status)
	}
	user := status["user"].(map[string]any)
	if user["username"] != "token" {
		t.Errorf("username = %v, want token identity username", user["username"])
	}

	status = review("wrong-secret", minted.Token)["status"].(map[string]any)
	if status["authenticated"] != false {
		t.Errorf("wrong webhook secret must not authenticate: %v", status)
	}

	status = review("shared-secret-1", "not-a-token")["status"].(map[string]any)
	if status["authenticated"] != false {
		t.Errorf("garbage token must not authenticate: %v", status)
	}
}
