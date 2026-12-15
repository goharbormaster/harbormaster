package provisioner

import (
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

func TestSSHForNodeOverrides(t *testing.T) {
	cfg := model.ClusterProvisionConfig{SSHConfig: ssh.SSHConfig{
		SSHUser: "global", SSHPassword: "global-pw", SSHKey: "GLOBALKEY", InsecureHostKey: true,
	}}

	// No per-node fields: inherit the cluster-global config wholesale.
	got := sshForNode(cfg, model.Node{Name: "n1", IP: "10.0.0.1"})
	if got != cfg.SSHConfig {
		t.Errorf("empty node overrides = %+v, want cluster global %+v", got, cfg.SSHConfig)
	}

	// Field-by-field override: set fields win, empty fields inherit.
	got = sshForNode(cfg, model.Node{Name: "n2", IP: "10.0.0.2", SSHUser: "nodeuser", SSHKey: "NODEKEY"})
	want := ssh.SSHConfig{SSHUser: "nodeuser", SSHPassword: "global-pw", SSHKey: "NODEKEY", InsecureHostKey: true}
	if got != want {
		t.Errorf("partial overrides = %+v, want %+v", got, want)
	}

	// All-identical credentials: every node resolves to the same
	// per-node set regardless of the global config.
	shared := model.Node{Name: "n3", IP: "10.0.0.3", SSHUser: "same", SSHPassword: "same-pw", SSHKey: "SAMEKEY"}
	got = sshForNode(model.ClusterProvisionConfig{}, shared)
	want = ssh.SSHConfig{SSHUser: "same", SSHPassword: "same-pw", SSHKey: "SAMEKEY"}
	if got != want {
		t.Errorf("full overrides = %+v, want %+v", got, want)
	}
}
