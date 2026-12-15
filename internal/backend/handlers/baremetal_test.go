package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

func newBareMetalTestServer(t *testing.T) (*Server, interface {
	GetByID(context.Context, string) (model.BareMetalHost, error)
}) {
	t.Helper()
	s := newTestServer(newFakeClusterStore())
	bm, err := storage.NewBareMetalHostStore("", t.TempDir())
	if err != nil {
		t.Fatalf("baremetal store: %v", err)
	}
	s.baremetalHosts = bm
	return s, bm
}

func TestBareMetalHostCredentialsRedactedAndPreserved(t *testing.T) {
	s, bm := newBareMetalTestServer(t)

	// Create with per-host SSH credentials: stored verbatim,
	// returned sentinel-redacted.
	createBody := `{"hostname":"bm-01.k8s.local","address":"192.0.2.10","sshUser":"root","sshPassword":"host-secret-pw","sshKey":"HOST-KEY-PEM"}`
	req := httptest.NewRequest(http.MethodPost, "/api/baremetal-hosts", strings.NewReader(createBody))
	rec := httptest.NewRecorder()
	s.HandleCreateBareMetalHost(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created model.BareMetalHost
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.SSHPassword != bareMetalSecretSentinel || created.SSHKey != bareMetalSecretSentinel {
		t.Errorf("create response not redacted: password=%q key=%q", created.SSHPassword, created.SSHKey)
	}
	if strings.Contains(rec.Body.String(), "host-secret-pw") || strings.Contains(rec.Body.String(), "HOST-KEY-PEM") {
		t.Error("create response leaks credentials")
	}

	stored, err := bm.GetByID(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.SSHPassword != "host-secret-pw" || stored.SSHKey != "HOST-KEY-PEM" {
		t.Errorf("stored credentials = %q/%q, want verbatim", stored.SSHPassword, stored.SSHKey)
	}

	// List is redacted too.
	req = httptest.NewRequest(http.MethodGet, "/api/baremetal-hosts", nil)
	rec = httptest.NewRecorder()
	s.HandleListBareMetalHosts(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "host-secret-pw") || strings.Contains(rec.Body.String(), "HOST-KEY-PEM") {
		t.Error("list response leaks credentials")
	}

	// Update with the sentinel (or empty) keeps the stored secrets.
	for _, body := range []string{
		`{"sshPassword":"********","sshKey":"********"}`,
		`{"sshPassword":"","sshKey":""}`,
	} {
		req = httptest.NewRequest(http.MethodPut, "/api/baremetal-hosts/"+created.ID, strings.NewReader(body))
		req.SetPathValue("id", created.ID)
		rec = httptest.NewRecorder()
		s.HandleUpdateBareMetalHost(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("update %s: %d %s", body, rec.Code, rec.Body.String())
		}
		stored, _ = bm.GetByID(context.Background(), created.ID)
		if stored.SSHPassword != "host-secret-pw" || stored.SSHKey != "HOST-KEY-PEM" {
			t.Errorf("update %s clobbered secrets: %q/%q", body, stored.SSHPassword, stored.SSHKey)
		}
	}

	// Update with real values replaces them (response still redacted).
	req = httptest.NewRequest(http.MethodPut, "/api/baremetal-hosts/"+created.ID, strings.NewReader(`{"sshPassword":"new-secret-pw"}`))
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleUpdateBareMetalHost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update pw: %d %s", rec.Code, rec.Body.String())
	}
	stored, _ = bm.GetByID(context.Background(), created.ID)
	if stored.SSHPassword != "new-secret-pw" || stored.SSHKey != "HOST-KEY-PEM" {
		t.Errorf("after update: %q/%q, want new-secret-pw/HOST-KEY-PEM", stored.SSHPassword, stored.SSHKey)
	}

	// Explicit clear drops all per-host overrides (back to the
	// cluster SSH config), including the user.
	req = httptest.NewRequest(http.MethodPut, "/api/baremetal-hosts/"+created.ID, strings.NewReader(`{"clearSSHCredentials":true,"sshUser":""}`))
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleUpdateBareMetalHost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear update: %d %s", rec.Code, rec.Body.String())
	}
	stored, _ = bm.GetByID(context.Background(), created.ID)
	if stored.SSHUser != "" || stored.SSHPassword != "" || stored.SSHKey != "" {
		t.Errorf("after clear: user=%q pw=%q key=%q, want all empty", stored.SSHUser, stored.SSHPassword, stored.SSHKey)
	}
}

func TestProvisionConfigForHostAppliesSSHOverrides(t *testing.T) {
	rec := model.ClusterRecord{}
	rec.Config.Provision.SSHConfig.SSHUser = "cluster-user"
	rec.Config.Provision.SSHConfig.SSHPassword = "cluster-pw"
	rec.Config.Provision.SSHConfig.SSHKey = "CLUSTER-KEY"

	host := model.BareMetalHost{SSHUser: "host-user", SSHPassword: "host-pw", SSHKey: "HOST-KEY"}
	got := provisionConfigForHost(rec, host)
	if got.Provision.SSHConfig.SSHUser != "host-user" ||
		got.Provision.SSHConfig.SSHPassword != "host-pw" ||
		got.Provision.SSHConfig.SSHKey != "HOST-KEY" {
		t.Errorf("overrides not applied: %+v", got.Provision.SSHConfig)
	}

	// Empty host fields fall back to the cluster SSH config.
	got = provisionConfigForHost(rec, model.BareMetalHost{})
	if got.Provision.SSHConfig.SSHUser != "cluster-user" ||
		got.Provision.SSHConfig.SSHPassword != "cluster-pw" ||
		got.Provision.SSHConfig.SSHKey != "CLUSTER-KEY" {
		t.Errorf("cluster fallback broken: %+v", got.Provision.SSHConfig)
	}
}
