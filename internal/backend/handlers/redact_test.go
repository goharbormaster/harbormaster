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

func TestSettingsPatchPreservesEveryRedactedPluginKey(t *testing.T) {
	rec := secretBearingRecord()
	rec.PluginConn.Conn["apiKey"] = "api-key-value"
	rec.PluginConn.Conn["api_key"] = "api-key-value-2"
	rec.PluginConn.Conn["credential"] = "cred-value"
	red := redactClusterRecord(rec)
	for _, k := range []string{"apiKey", "api_key", "credential"} {
		if _, ok := red.PluginConn.Conn[k]; ok {
			t.Errorf("plugin key %q must be redacted in responses", k)
		}
	}
	// The settings form only ever sees the redacted record: saving it back
	// must keep every redacted secret (they are omitted, not empty).
	applyClusterSettingsPatch(&rec, UpdateClusterSettingsRequest{
		PluginConn: &model.PluginConfig{Conn: red.PluginConn.Conn, Additional: red.PluginConn.Additional},
	})
	for _, k := range []string{"password", "api_token", "apiKey", "api_key", "credential"} {
		if rec.PluginConn.Conn[k] == "" {
			t.Errorf("stored plugin secret %q was wiped by a settings save", k)
		}
	}
	if rec.PluginConn.Conn["baseURL"] != "http://127.0.0.1:8697" {
		t.Errorf("non-secret plugin value lost: %+v", rec.PluginConn.Conn)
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
