package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestQuartermasterAPI(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	// Create: metadata only back, never the secret.
	rec := postJSON(t, handler, "/api/quartermasters", `{"name":"prod-root","kind":"ssh-password","secret":"s3cr3t-value"}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cr3t-value") || strings.Contains(rec.Body.String(), "tenant") {
		t.Fatalf("create response leaks secret material: %s", rec.Body.String())
	}
	var created quartermasterDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "prod-root" || created.Kind != "ssh-password" || created.System {
		t.Fatalf("created = %+v", created)
	}

	// List shows the user credential plus the imported system
	// signing-key record (metadata only).
	rec = doReq(handler, http.MethodGet, "/api/quartermasters", "", nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cr3t-value") {
		t.Fatalf("list leaks secret: %s", rec.Body.String())
	}
	var list struct {
		Quartermasters []quartermasterDTO `json:"quartermasters"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var sysID string
	for _, c := range list.Quartermasters {
		if c.System {
			sysID = c.ID
		}
	}
	if sysID == "" {
		t.Fatal("expected a system signing-key record in list")
	}

	// Rotate + server-side resolve returns the new value.
	rec = postJSON(t, handler, "/api/quartermasters/"+created.ID+"/rotate", `{"secret":"rotated-value"}`, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d %s", rec.Code, rec.Body.String())
	}
	got, err := srv.quartermaster.Resolve(context.Background(), created.ID)
	if err != nil || got != "rotated-value" {
		t.Fatalf("resolve after rotate = %q, %v", got, err)
	}

	// System records cannot be deleted via the API.
	rec = doReq(handler, http.MethodDelete, "/api/quartermasters/"+sysID, "", nil, root)
	if rec.Code != http.StatusForbidden {
		t.Errorf("delete system = %d, want 403 (%s)", rec.Code, rec.Body.String())
	}

	// Referenced credentials cannot be deleted (409).
	cfg := model.ClusterConfig{}
	cfg.Provision.SSHConfig.SSHPasswordQuartermasterID = created.ID
	refRec := model.ClusterRecord{ID: "cred-ref-cluster", Name: "cred-ref-cluster", Config: cfg}
	if err := srv.storeBackend.Clusters.Upsert(context.Background(), refRec); err != nil {
		t.Fatal(err)
	}
	rec = doReq(handler, http.MethodDelete, "/api/quartermasters/"+created.ID, "", nil, root)
	if rec.Code != http.StatusConflict {
		t.Errorf("delete referenced = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if err := srv.storeBackend.Clusters.Delete(context.Background(), refRec.ID); err != nil {
		t.Fatal(err)
	}
	rec = doReq(handler, http.MethodDelete, "/api/quartermasters/"+created.ID, "", nil, root)
	if rec.Code != http.StatusOK {
		t.Errorf("delete after deref = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	// System kinds cannot be created via the API.
	rec = postJSON(t, handler, "/api/quartermasters", `{"name":"x","kind":"webhook-secret","secret":"v"}`, root)
	if rec.Code != http.StatusForbidden {
		t.Errorf("create system kind = %d, want 403 (%s)", rec.Code, rec.Body.String())
	}
}
