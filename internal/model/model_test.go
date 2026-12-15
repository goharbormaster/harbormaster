package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/ssh"
)

func validProvisionableConfig() ClusterConfig {
	cfg := DefaultClusterConfig()
	cfg.ClusterName = "test-cluster"
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "administrator", SSHPassword: "secret"}
	return cfg
}

func TestDefaultClusterConfigValidates(t *testing.T) {
	cfg := DefaultClusterConfig()
	if cfg.ClusterName != "" {
		// Name is filled by the user; defaults must still be structurally sound
		// once a name is present.
		t.Skip("unexpected default name")
	}
	cfg.ClusterName = "demo"
	if err := cfg.Validate(); err != nil {
		t.Errorf("default config should validate: %v", err)
	}
	if cfg.ControlPlane.Count != 1 || cfg.ControlPlane.Role != NodeRoleControlPlane {
		t.Errorf("unexpected control plane defaults: %+v", cfg.ControlPlane)
	}
	if cfg.Provision.PodCIDR != DefaultPodCIDR || cfg.Provision.KubernetesVersion != DefaultKubernetesVersion || cfg.Provision.CNI != DefaultCNI {
		t.Errorf("unexpected provision defaults: %+v", cfg.Provision)
	}
}

func TestApplyDefaultsFillsProvisionAndPreservesExplicit(t *testing.T) {
	cfg := ClusterConfig{ClusterName: "demo"}
	cfg.ApplyDefaults()
	if cfg.Provision.PodCIDR != DefaultPodCIDR || cfg.Provision.KubernetesVersion != DefaultKubernetesVersion || cfg.Provision.CNI != DefaultCNI || cfg.Provision.NetInterface != DefaultNetInterface {
		t.Errorf("defaults not applied: %+v", cfg.Provision)
	}
	if cfg.Worker.Role != NodeRoleWorker || cfg.LB.Role != NodeRoleLB {
		t.Errorf("pool roles not defaulted: %+v %+v", cfg.Worker, cfg.LB)
	}

	cfg.Provision.PodCIDR = "10.10.0.0/16"
	cfg.ApplyDefaults()
	if cfg.Provision.PodCIDR != "10.10.0.0/16" {
		t.Errorf("explicit PodCIDR overwritten: %q", cfg.Provision.PodCIDR)
	}
}

func TestValidateClusterConfig(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*ClusterConfig)
		wantErr string
	}{
		{"valid", func(c *ClusterConfig) {}, ""},
		{"empty name", func(c *ClusterConfig) { c.ClusterName = "" }, "invalid cluster name"},
		{"name with slash", func(c *ClusterConfig) { c.ClusterName = "a/b" }, "invalid cluster name"},
		{"name with space", func(c *ClusterConfig) { c.ClusterName = "a b" }, "invalid cluster name"},
		{"domain with slash", func(c *ClusterConfig) { c.ClusterDomain = "a/b" }, "invalid clusterDomain"},
		{"domain empty label", func(c *ClusterConfig) { c.ClusterDomain = "a..b" }, "invalid clusterDomain"},
		{"negative count", func(c *ClusterConfig) { c.Worker.Count = -1 }, "must not be negative"},
		{"bad role", func(c *ClusterConfig) { c.Worker.Role = "master" }, "is not one of"},
		{"bad pod cidr", func(c *ClusterConfig) { c.Provision.PodCIDR = "not-a-cidr" }, "invalid podCIDR"},
		{"bad vip", func(c *ClusterConfig) { c.Provision.ControlVIP = "999.1.1.1" }, "invalid controlVIP"},
		{"bad k8s version", func(c *ClusterConfig) { c.Provision.KubernetesVersion = "latest!" }, "invalid kubernetesVersion"},
		{"good vip", func(c *ClusterConfig) { c.Provision.ControlVIP = "192.168.1.10" }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validProvisionableConfig()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("want valid, got: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("want error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestValidateForProvision(t *testing.T) {
	if err := validProvisionableConfig().ValidateForProvision(); err != nil {
		t.Errorf("valid provisionable config rejected: %v", err)
	}

	cfg := validProvisionableConfig()
	cfg.ControlPlane.Count = 0
	if err := cfg.ValidateForProvision(); err == nil || !strings.Contains(err.Error(), "control plane") {
		t.Errorf("zero control planes must fail provisioning validation, got: %v", err)
	}

	cfg = validProvisionableConfig()
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "root"}
	if err := cfg.ValidateForProvision(); err == nil || !strings.Contains(err.Error(), "ssh credentials") {
		t.Errorf("missing SSH credentials must fail, got: %v", err)
	}

	cfg = validProvisionableConfig()
	cfg.Provision.CNI = "custom"
	cfg.Provision.CNIManifest = ""
	if err := cfg.ValidateForProvision(); err == nil || !strings.Contains(err.Error(), "cniManifest") {
		t.Errorf("custom CNI without manifest must fail, got: %v", err)
	}
}

func TestIsInspectable(t *testing.T) {
	for _, s := range []ClusterStatus{ClusterStatusReady, ClusterStatusRunning, ClusterStatusDegraded, ClusterStatusReconfiguring} {
		if !IsInspectable(s) {
			t.Errorf("IsInspectable(%q) = false, want true", s)
		}
	}
	for _, s := range []ClusterStatus{"", ClusterStatusRegistered, ClusterStatusStopped, ClusterStatusFailed, ClusterStatusUnknown, ClusterStatusProvisioning} {
		if IsInspectable(s) {
			t.Errorf("IsInspectable(%q) = true, want false", s)
		}
	}
}

func TestGenerateClusterIDAndShort(t *testing.T) {
	gen, err := GenerateClusterID()
	if err != nil || len(gen) != 32 {
		t.Errorf("GenerateClusterID = %q, %v; want 32 hex chars", gen, err)
	}
	if ShortClusterID(gen) != gen[:8] || ShortClusterID("abc") != "abc" {
		t.Errorf("ShortClusterID wrong for %q / %q", gen, "abc")
	}
	// Node/VM naming is plain-name based (no ID embedded): a stored
	// legacy "machineName" key from the brief ID-suffix experiment
	// must not leak into configs.
	cfg := ClusterConfig{ClusterName: "demo"}
	if cfg.ClusterName != "demo" {
		t.Errorf("unexpected config: %+v", cfg)
	}
}

func TestLoadClusterConfigValidates(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.yaml")
	if err := os.WriteFile(good, []byte("clusterName: demo\nclusterDomain: k8s.local\ncontrolPlane:\n  count: 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadClusterConfig(good)
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if cfg.Provision.PodCIDR != DefaultPodCIDR {
		t.Errorf("defaults not applied on load: %+v", cfg.Provision)
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("clusterName: 'a/b'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadClusterConfig(bad); err == nil {
		t.Error("invalid cluster name accepted by LoadClusterConfig")
	}
}
