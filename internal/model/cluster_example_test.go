package model

import "testing"

// The shipped example must stay a valid bare ClusterConfig for
// `harbormaster cluster create -f` (strict YAML + Validate inside
// LoadClusterConfig). It replaced a ClusterRecord JSON dump that
// was never a valid -f input.
func TestLoadClusterExampleYAML(t *testing.T) {
	cfg, err := LoadClusterConfig("../../examples/cluster.example.yaml")
	if err != nil {
		t.Fatalf("cluster.example.yaml must load: %v", err)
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
