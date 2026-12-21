package model

import (
	"path/filepath"
	"testing"
)

// The shipped examples must stay valid bare ClusterConfigs for
// `harbormaster cluster create -f` (strict YAML + Validate inside
// LoadClusterConfig). They replaced a ClusterRecord JSON dump that was
// never a valid -f input.
func TestLoadClusterExampleYAML(t *testing.T) {
	files, err := filepath.Glob("../../examples/cluster*.example.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no cluster examples found: %v", err)
	}
	for _, file := range files {
		if _, err := LoadClusterConfig(file); err != nil {
			t.Errorf("%s must load: %v", filepath.Base(file), err)
		}
	}

	// Detailed assertions on the canonical example.
	cfg, err := LoadClusterConfig("../../examples/cluster.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ClusterName != "example-cluster" {
		t.Errorf("ClusterName = %q, want example-cluster", cfg.ClusterName)
	}
	if cfg.ControlPlane.Count != 1 || cfg.Worker.Count != 2 {
		t.Errorf("pool counts = cp %d worker %d, want 1/2",
			cfg.ControlPlane.Count, cfg.Worker.Count)
	}
	if len(cfg.Worker.VMConfig.Disks) != 1 || cfg.Worker.VMConfig.Disks[0].SizeGB != 20 {
		t.Errorf("worker disks = %+v, want one 20GiB disk", cfg.Worker.VMConfig.Disks)
	}
	if cfg.Provision.ControlVIP != "192.168.37.250" {
		t.Errorf("ControlVIP = %q", cfg.Provision.ControlVIP)
	}
}
