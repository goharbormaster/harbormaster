package handlers

import (
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestApplyClusterSettingsPatchDrydockAndTemplate(t *testing.T) {
	rec := model.ClusterRecord{
		Config: model.ClusterConfig{
			ControlPlane: model.NodePoolConfig{VMConfig: model.CreateVMArgs{Template: "old-tmpl"}},
			Worker:       model.NodePoolConfig{VMConfig: model.CreateVMArgs{Template: "old-tmpl"}},
			LB:           model.NodePoolConfig{VMConfig: model.CreateVMArgs{Template: "old-tmpl"}},
		},
		PluginConn: model.PluginConfig{
			Conn:       map[string]string{"baseURL": "https://pve.local:8006", "password": "stored-pw", "tokenSecret": "stored-token"},
			Additional: map[string]string{"node": "pve", "apiToken": "stored-api-token"},
			Settings:   map[string]string{"operationTimeoutSeconds": "300"},
		},
	}

	tmpl := "new-tmpl"
	applyClusterSettingsPatch(&rec, UpdateClusterSettingsRequest{
		Template: &tmpl,
		PluginConn: &model.PluginConfig{
			Conn:       map[string]string{"baseURL": "https://pve2.local:8006", "password": "", "tokenSecret": bareMetalSecretSentinel},
			Additional: map[string]string{"node": "pve2"},
			Settings:   map[string]string{"operationTimeoutSeconds": "999"},
		},
	})

	if rec.Config.ControlPlane.VMConfig.Template != "new-tmpl" ||
		rec.Config.Worker.VMConfig.Template != "new-tmpl" ||
		rec.Config.LB.VMConfig.Template != "new-tmpl" {
		t.Fatalf("pool templates = %q/%q/%q, want new-tmpl everywhere",
			rec.Config.ControlPlane.VMConfig.Template, rec.Config.Worker.VMConfig.Template, rec.Config.LB.VMConfig.Template)
	}
	if rec.PluginConn.Conn["baseURL"] != "https://pve2.local:8006" {
		t.Fatalf("conn baseURL = %q, want updated", rec.PluginConn.Conn["baseURL"])
	}
	if rec.PluginConn.Conn["password"] != "stored-pw" {
		t.Fatalf("empty secret must preserve stored password, got %q", rec.PluginConn.Conn["password"])
	}
	if rec.PluginConn.Conn["tokenSecret"] != "stored-token" {
		t.Fatalf("sentinel secret must preserve stored token, got %q", rec.PluginConn.Conn["tokenSecret"])
	}
	if rec.PluginConn.Additional["node"] != "pve2" {
		t.Fatalf("additional node = %q, want pve2", rec.PluginConn.Additional["node"])
	}
	if rec.PluginConn.Additional["apiToken"] != "stored-api-token" {
		t.Fatalf("absent secret key must preserve stored additional secret, got %q", rec.PluginConn.Additional["apiToken"])
	}
	if rec.PluginConn.Settings["operationTimeoutSeconds"] != "300" {
		t.Fatalf("operator plugin settings must be preserved, got %v", rec.PluginConn.Settings)
	}
}
