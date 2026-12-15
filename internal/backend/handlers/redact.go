package handlers

import (
	"maps"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// Secrets are write-only over the API: stored cluster records contain SSH
// passwords/keys and plugin connection passwords, but responses must never
// serialize them. Updates treat an empty password field as "keep existing"
// (see applyClusterSettingsPatch), so redaction does not break the
// settings round-trip. At-rest encryption is a documented limitation
// (docs/security.md).

// redactClusterConfig returns a copy with SSH credentials blanked
// and per-cluster barrelman secrets redacted (sentinel form, so the
// settings round-trip preserves them).
func redactClusterConfig(cfg model.ClusterConfig) model.ClusterConfig {
	cfg.Provision.SSHConfig.SSHPassword = ""
	cfg.Provision.SSHConfig.SSHKey = ""
	// Webhook shared secret: sentinel form (settings round-trip
	// preserves it) — must never be served to clusters:read holders.
	if cfg.WebhookAuth.Secret != "" {
		cfg.WebhookAuth.Secret = bareMetalSecretSentinel
	}
	// OIDC provider fields may hold IdP credentials (e.g. Dex
	// ldapBindPassword): sentinel-redact secret-looking values.
	cfg.OIDC.ProviderFields = redactProviderFields(cfg.OIDC.ProviderFields)
	cfg.Barrelmen = barrelmen.RedactBarrelmanScopeConfig(cfg.Barrelmen)
	return cfg
}

// redactProviderFields replaces secret-looking values with the
// redaction sentinel (settings patch restores them on submit).
func redactProviderFields(in map[string]string) map[string]string {
	if len(in) == 0 {
		return in
	}
	out := maps.Clone(in)
	for k, v := range out {
		if v != "" && isSecretPluginKey(k) {
			out[k] = bareMetalSecretSentinel
		}
	}
	return out
}

// redactClusterRecord returns a response-safe copy of a stored record.
func redactClusterRecord(rec model.ClusterRecord) model.ClusterRecord {
	cp := rec
	cp.Config = redactClusterConfig(rec.Config)
	if cp.Nodes != nil {
		nodes := append([]model.Node(nil), cp.Nodes...)
		for i := range nodes {
			nodes[i].SSHPassword = ""
			nodes[i].SSHKey = ""
		}
		cp.Nodes = nodes
	}
	cp.PluginConn.Conn = redactSecretMap(rec.PluginConn.Conn)
	cp.PluginConn.Additional = redactSecretMap(rec.PluginConn.Additional)
	return cp
}

func redactClusterRecords(list []model.ClusterRecord) []model.ClusterRecord {
	out := make([]model.ClusterRecord, len(list))
	for i, rec := range list {
		out[i] = redactClusterRecord(rec)
	}
	return out
}

// redactSecretMap drops entries whose key looks credential-bearing
// (heuristic: password/secret/token/credential/api-key substrings).
// Plugin schemas mark true password fields, but dropping by name covers
// the known drydock keys ("password") without launching plugins.
func redactSecretMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := maps.Clone(m)
	for k := range out {
		lk := strings.ToLower(k)
		for _, marker := range []string{"password", "secret", "token", "credential", "api_key", "apikey", "api-key"} {
			if strings.Contains(lk, marker) {
				delete(out, k)
				break
			}
		}
	}
	return out
}
