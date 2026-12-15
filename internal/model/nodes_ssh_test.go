package model

import "testing"

func TestNormalizeExistingNodesPreservesSSHOverrides(t *testing.T) {
	out, err := NormalizeExistingNodes([]Node{
		{Name: "cp1", IP: "10.0.0.10", Role: NodeRoleControlPlane, SSHUser: " alice ", SSHPassword: "p w", SSHKey: " KEY "},
		{Name: "w1", IP: "10.0.0.11", Role: NodeRoleWorker},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("nodes = %d, want 2", len(out))
	}
	// User/key are trimmed; the password is preserved verbatim
	// (spaces may be significant). Empty fields stay empty so the
	// provisioner inherits the cluster-global SSH config per node.
	if out[0].SSHUser != "alice" || out[0].SSHPassword != "p w" || out[0].SSHKey != "KEY" {
		t.Errorf("node0 ssh = %q/%q/%q, want alice/p w/KEY", out[0].SSHUser, out[0].SSHPassword, out[0].SSHKey)
	}
	if out[1].SSHUser != "" || out[1].SSHPassword != "" || out[1].SSHKey != "" {
		t.Errorf("node1 ssh = %q/%q/%q, want all empty (inherit)", out[1].SSHUser, out[1].SSHPassword, out[1].SSHKey)
	}
}
