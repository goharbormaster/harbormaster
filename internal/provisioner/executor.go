package provisioner

import (
	"context"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

// sshForNode resolves the effective SSH config for one node:
// per-node SSH fields (existing/bare-metal nodes) override the
// cluster-global SSHConfig field by field; empty fields inherit.
func sshForNode(cfg model.ClusterProvisionConfig, n model.Node) ssh.SSHConfig {
	out := cfg.SSHConfig
	if strings.TrimSpace(n.SSHUser) != "" {
		out.SSHUser = n.SSHUser
	}
	if n.SSHPassword != "" {
		out.SSHPassword = n.SSHPassword
	}
	if strings.TrimSpace(n.SSHKey) != "" {
		out.SSHKey = n.SSHKey
	}
	return out
}

// sshExecutor abstracts SSH execution so the provisioning orchestration
// can be unit-tested with a fake (command sequence, failure propagation,
// cancellation) without real nodes. Production uses defaultExecutor.
type sshExecutor interface {
	Run(ctx context.Context, ip string, cfg ssh.SSHConfig, command string) (string, error)
	Wait(ctx context.Context, ip string, timeout time.Duration) error
}

type defaultExecutor struct{}

func (defaultExecutor) Run(ctx context.Context, ip string, cfg ssh.SSHConfig, command string) (string, error) {
	return ssh.RunSSHContext(ctx, ip, cfg, command)
}

func (defaultExecutor) Wait(ctx context.Context, ip string, timeout time.Duration) error {
	return ssh.WaitForSSH(ctx, ip, timeout)
}

// execSSH is the active executor; tests may swap it (single-threaded).
var execSSH sshExecutor = defaultExecutor{}
