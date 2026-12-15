package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

func secretBearingRecord() model.ClusterRecord {
	return model.ClusterRecord{
		Name:   "demo",
		Status: model.ClusterStatusReady,
		Config: model.ClusterConfig{
			ClusterName: "demo",
			Provision: model.ClusterProvisionConfig{
				SSHConfig: ssh.SSHConfig{SSHUser: "admin", SSHPassword: "ssh-pass", SSHKey: "KEY"},
			},
		},
		PluginConn: model.PluginConfig{
			Conn:       map[string]string{"baseURL": "http://127.0.0.1:8697", "username": "u", "password": "vm-pass", "api_token": "tok"},
			Additional: map[string]string{"disksControllerType": "pvscsi", "client_secret": "shh"},
		},
	}
}

func TestRedactClusterRecord(t *testing.T) {
	rec := secretBearingRecord()
	got := redactClusterRecord(rec)

	if got.Config.Provision.SSHConfig.SSHPassword != "" || got.Config.Provision.SSHConfig.SSHKey != "" {
		t.Errorf("SSH credentials not redacted: %+v", got.Config.Provision.SSHConfig)
	}
	if got.Config.Provision.SSHConfig.SSHUser != "admin" {
		t.Errorf("non-secret SSH user must be kept, got %q", got.Config.Provision.SSHConfig.SSHUser)
	}
	if _, ok := got.PluginConn.Conn["password"]; ok {
		t.Error("plugin password key leaked")
	}
	if _, ok := got.PluginConn.Conn["api_token"]; ok {
		t.Error("plugin token key leaked")
	}
	if _, ok := got.PluginConn.Additional["client_secret"]; ok {
		t.Error("plugin secret key leaked")
	}
	if got.PluginConn.Conn["baseURL"] != "http://127.0.0.1:8697" || got.PluginConn.Additional["disksControllerType"] != "pvscsi" {
		t.Errorf("non-secret plugin config must be kept: %+v", got.PluginConn)
	}
	// Original (stored) record must be untouched.
	if rec.Config.Provision.SSHConfig.SSHPassword != "ssh-pass" || rec.PluginConn.Conn["password"] != "vm-pass" {
		t.Error("redaction mutated the stored record")
	}
}

func TestHandleListClustersRedactsSecrets(t *testing.T) {
	store := newFakeClusterStore(secretBearingRecord())
	s := newTestServer(store)

	req := httptest.NewRequest(http.MethodGet, "/api/clusters", nil)
	resp := httptest.NewRecorder()
	s.HandleListClusters(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("status %d", resp.Code)
	}
	body := resp.Body.String()
	for _, secret := range []string{"ssh-pass", "vm-pass", "tok", "shh"} {
		if strings.Contains(body, secret) {
			t.Errorf("secret %q leaked in list response: %s", secret, body)
		}
	}
	var list []model.ClusterRecord
	if err := json.Unmarshal(resp.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Config.Provision.SSHConfig.SSHPassword != "" {
		t.Errorf("unexpected list: %+v", list)
	}
}

func TestSettingsPatchKeepsSecretsWhenEmpty(t *testing.T) {
	rec := secretBearingRecord()
	applyClusterSettingsPatch(&rec, UpdateClusterSettingsRequest{
		// SSHPassword/SSHKey omitted (empty) because the settings form only
		// ever sees redacted values: existing secrets must survive a save.
		SSHUser: "other",
	})
	if rec.Config.Provision.SSHConfig.SSHPassword != "ssh-pass" {
		t.Errorf("empty sshPassword must keep existing, got %q", rec.Config.Provision.SSHConfig.SSHPassword)
	}
	if rec.Config.Provision.SSHConfig.SSHKey != "KEY" {
		t.Errorf("empty sshKey must keep existing, got %q", rec.Config.Provision.SSHConfig.SSHKey)
	}
	if rec.Config.Provision.SSHConfig.SSHUser != "other" {
		t.Errorf("sshUser not updated: %q", rec.Config.Provision.SSHConfig.SSHUser)
	}

	applyClusterSettingsPatch(&rec, UpdateClusterSettingsRequest{SSHPassword: "new-pass"})
	if rec.Config.Provision.SSHConfig.SSHPassword != "new-pass" {
		t.Errorf("explicit new password not applied: %q", rec.Config.Provision.SSHConfig.SSHPassword)
	}
}
