package ssh

import "log/slog"

type SSHConfig struct {
	SSHUser     string `json:"SSHUser" yaml:"sshUser"`
	SSHPassword string `json:"SSHPassword" yaml:"sshPassword"`
	SSHKey      string `json:"SSHKey" yaml:"sshKey"`
	// Vault credential references (IDs into the credential manager).
	// When set, the referenced secret is resolved server-side at
	// operation time and the inline SSHPassword/SSHKey fields stay
	// empty in the stored record.
	SSHPasswordQuartermasterID string `json:"SSHPasswordQuartermasterID,omitempty" yaml:"sshPasswordQuartermasterId,omitempty"`
	SSHKeyQuartermasterID      string `json:"SSHKeyQuartermasterID,omitempty" yaml:"sshKeyQuartermasterId,omitempty"`
	// InsecureHostKey skips host-key verification for connections
	// using this config (per-cluster override; the process-wide
	// --insecure-ssh-hostkey default still applies when false).
	InsecureHostKey bool `json:"InsecureHostKey,omitempty" yaml:"insecureHostKey,omitempty"`
}

// LogValue redacts sensitive credentials when SSHConfig is passed to slog.
func (c SSHConfig) LogValue() slog.Value {
	pass := ""
	if c.SSHPassword != "" {
		pass = "[REDACTED]"
	}
	key := ""
	if c.SSHKey != "" {
		key = "[REDACTED]"
	}
	return slog.GroupValue(
		slog.String("user", c.SSHUser),
		slog.String("password", pass),
		slog.String("key", key),
		slog.Bool("insecureHostKey", c.InsecureHostKey),
	)
}
