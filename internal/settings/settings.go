// Package settings persists operator-editable HarborMaster settings
// (categorized: server, storage, auth/RBAC, OIDC, LDAP) to settings.json
// in the data directory. At startup the file overrides environment/flag
// config; at runtime the Settings UI (backend/settings.go) can update it,
// applying auth/OIDC/RBAC/LDAP/log-level changes live and flagging
// address/store changes as restart-required.
//
// Deliberately NOT stored here: the local login password and the bearer
// token (env-only credentials — a settings file must never become a
// credential store). The OIDC client secret and the LDAP bind password
// ARE stored (0600 file) because the UI manages those provider
// registrations; both are redacted in API responses and treated as
// write-only there.
package settings

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// FileName is the persisted settings file inside the data directory.
const FileName = "settings.json"

// CurrentVersion is the on-disk schema version.
const CurrentVersion = 1

// RedactedSecret is the sentinel returned instead of a stored secret;
// submitting it back means "keep the existing secret".
const RedactedSecret = "********"

type ServerSettings struct {
	Addr     string `json:"addr"`
	LogLevel string `json:"logLevel"`
	// TLSCertFile/TLSKeyFile enable HTTPS when both are set (PEM
	// paths). Applied at startup - changing them requires a restart.
	TLSCertFile string `json:"tlsCertFile,omitempty"`
	TLSKeyFile  string `json:"tlsKeyFile,omitempty"`
	// TLSCertWarnDays/TLSCertCriticalDays tune the barrelman expiry
	// alerts (warning/critical). 0 = defaults (30/14).
	TLSCertWarnDays     int `json:"tlsCertWarnDays,omitempty"`
	TLSCertCriticalDays int `json:"tlsCertCriticalDays,omitempty"`
}

// NetworksSettings holds the network-management toggles (Settings ->
// Networks): automatic DNS zones per domain, reverse records, the DNS
// listener address and the ExternalDNS webhook token.
type NetworksSettings struct {
	// AutoCreateZones creates a DNS zone with every domain (nil = the
	// stored/default value applies).
	AutoCreateZones *bool `json:"autoCreateZones,omitempty"`
	// PTRRecords enables reverse (PTR) zone generation.
	PTRRecords *bool `json:"ptrRecords,omitempty"`
	// DNSAddr is the embedded DNS listener address ("" = off). nil
	// keeps the --dns-addr/env value; changing it applies live.
	DNSAddr *string `json:"dnsAddr,omitempty"`
	// ExternalDNSToken authorizes the ExternalDNS webhook provider. It
	// is either a literal token or "qm:<id>" referencing a Quartermaster
	// credential (write-only: redacted in API responses; nil keeps the
	// current value, "" disables the webhook).
	ExternalDNSToken *string `json:"externalDnsToken,omitempty"`
}

type StorageSettings struct {
	StoreDSN string `json:"storeDSN"`
	// JobsRetentionDays bounds persisted job-history records (pruned
	// automatically); nil = unset (env/default applies), 0 = unlimited.
	JobsRetentionDays *int `json:"jobsRetentionDays,omitempty"`
}

// SessionsSettings holds the login-session configuration (Settings → User
// Sessions): the session lifetime and the optional Redis backend.
type SessionsSettings struct {
	// TTLMinutes is the login-session lifetime in minutes (applies to
	// new sessions; existing sessions keep their expiry).
	TTLMinutes int `json:"ttlMinutes"`
	// RedisURL is the optional Redis/Valkey URL for sessions
	// (redis:// or rediss://); empty = sessions use the entity store.
	// Treated as a secret (URLs may embed a password): write-only over
	// the API, redacted when served. Requires a restart.
	RedisURL string `json:"redisURL,omitempty"`
	// RedisKeyPrefix namespaces session keys in a shared Redis
	// (restart required).
	RedisKeyPrefix string `json:"redisKeyPrefix,omitempty"`
	// RedisPingTimeoutSeconds bounds the startup Redis connectivity check
	// (restart required).
	RedisPingTimeoutSeconds int `json:"redisPingTimeoutSeconds,omitempty"`
}

type AuthSettings struct {
	TokenGroup    string                `json:"tokenGroup"`
	DefaultGroup  string                `json:"defaultGroup"`
	GroupMappings []config.GroupMapping `json:"groupMappings"`
	RolesJSON     string                `json:"rolesJSON"`
}

type OIDCSettings struct {
	IssuerURL         string   `json:"issuerURL"`
	ClientID          string   `json:"clientID"`
	ClientSecret      string   `json:"clientSecret"`
	RedirectURL       string   `json:"redirectURL"`
	Scopes            []string `json:"scopes"`
	GroupsClaim       string   `json:"groupsClaim"`
	Prompt            string   `json:"prompt"`
	UsernameClaim     string   `json:"usernameClaim"`
	RequireMappedRole bool     `json:"requireMappedRole"`
}

// UpdatesSettings holds the automatic GitHub release-check cadence
// (minutes between checks; 0 = off, otherwise 30 or 60).
type UpdatesSettings struct {
	CheckIntervalMinutes int `json:"checkIntervalMinutes"`
}

// PlutoSettings holds how the Pluto binary (apiVersion deprecation
// scans in the cluster Update tab) is located: an explicit binary
// path (empty = auto-detect via PATH/download cache) and whether a
// missing binary may be downloaded from GitHub releases.
type PlutoSettings struct {
	BinPath       string `json:"binPath"`
	AllowDownload bool   `json:"allowDownload"`
}

// TrivySettings holds how the Trivy binary (vulnerability scans in
// the cluster Vulnerabilities tab) is located: an explicit binary
// path (empty = auto-detect via PATH/download cache) and whether a
// missing binary may be downloaded from GitHub releases.
type TrivySettings struct {
	BinPath       string `json:"binPath"`
	AllowDownload bool   `json:"allowDownload"`
}

// NodeAutoscalerSettings holds the global node-autoscaler defaults:
// they prefill new clusters (create form / /api/defaults) and supply
// fallback thresholds for clusters whose per-cluster values are 0.
// Per-cluster values (Cluster Settings tab) always win once set.
// Min/max workers deliberately have no global default — they are
// defined per cluster only.
type NodeAutoscalerSettings struct {
	Enabled                     bool `json:"enabled"`
	ScaleDownEnabled            bool `json:"scaleDownEnabled"`
	PendingThresholdMinutes     int  `json:"pendingThresholdMinutes"`
	CooldownMinutes             int  `json:"cooldownMinutes"`
	ScaleUpUtilizationPercent   int  `json:"scaleUpUtilizationPercent"`
	ScaleDownUtilizationPercent int  `json:"scaleDownUtilizationPercent"`
}

// MetricsSettings holds the Prometheus exporter toggle (Settings →
// Metrics). When enabled, GET /metrics serves Prometheus text
// exposition (authenticated like the rest of the API).
type MetricsSettings struct {
	Enabled bool `json:"enabled"`
	// HistoryRetentionDays bounds the server-side Monitoring history
	// (one sample per cluster and minute); nil = default, 0 = off.
	HistoryRetentionDays *int `json:"historyRetentionDays,omitempty"`
}

// BarrelmenSettings holds the alerting configuration: the exporter
// toggle, per-barrelman connection values (secret-looking keys are
// write-only, like plugin settings), and routing rules.
type BarrelmenSettings struct {
	Enabled bool                         `json:"enabled"`
	Configs map[string]map[string]string `json:"configs,omitempty"`
	Rules   []model.BarrelmanRule        `json:"rules,omitempty"`
	// ReminderIntervalMinutes re-delivers warning/critical alerts
	// on this interval until a clearing info alert arrives
	// (0 = off). Global scope; cluster/domain scopes carry their own.
	ReminderIntervalMinutes int `json:"reminderIntervalMinutes,omitempty"`
}

// ToModel converts the settings section to the cluster model shape
// (used for validation and for serving /api/defaults).
func (n NodeAutoscalerSettings) ToModel() model.NodeAutoscalerConfig {
	return model.NodeAutoscalerConfig{
		Enabled:                     n.Enabled,
		ScaleDownEnabled:            n.ScaleDownEnabled,
		PendingThresholdMinutes:     n.PendingThresholdMinutes,
		CooldownMinutes:             n.CooldownMinutes,
		ScaleUpUtilizationPercent:   n.ScaleUpUtilizationPercent,
		ScaleDownUtilizationPercent: n.ScaleDownUtilizationPercent,
	}
}

// AppRepositorySetting is one configured app repository
// (Settings → Apps): a git URL or local directory plus the subpath
// inside it that contains apps. Synced apps join the catalog as
// read-only repository apps.
type AppRepositorySetting struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// ToModel converts the settings entry to the shared model shape.
func (r AppRepositorySetting) ToModel() model.AppRepositoryConfig {
	return model.AppRepositoryConfig{
		Name:   strings.TrimSpace(r.Name),
		Source: strings.TrimSpace(r.Source),
		Path:   strings.TrimSpace(r.Path),
		Branch: strings.TrimSpace(r.Branch),
	}
}

// LDAPSettings is the persisted LDAP/LDAPS directory configuration.
// BindPassword follows the OIDC client-secret rules (write-only).
type LDAPSettings struct {
	URL                string `json:"url"`
	BindDN             string `json:"bindDN"`
	BindPassword       string `json:"bindPassword"`
	BaseDN             string `json:"baseDN"`
	UserFilter         string `json:"userFilter"`
	UsernameAttr       string `json:"usernameAttr"`
	EmailAttr          string `json:"emailAttr"`
	GroupAttr          string `json:"groupAttr"`
	GroupBaseDN        string `json:"groupBaseDN"`
	GroupFilter        string `json:"groupFilter"`
	GroupNameAttr      string `json:"groupNameAttr"`
	UseStartTLS        bool   `json:"useStartTLS"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify"`
	RequireMappedRole  bool   `json:"requireMappedRole"`
}

// HelmRepoSetting is one Helm repository URL override (by repo name).
type HelmRepoSetting struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// RepositoriesSettings centralizes where app artifacts come from:
// Helm repository overrides (mirrors/proxies), a container image
// registry mirror, and the default kube-vip image for new deploys.
type RepositoriesSettings struct {
	HelmRepositories    []HelmRepoSetting `json:"helmRepositories"`
	ImageRegistryMirror string            `json:"imageRegistryMirror"`
	DefaultKubeVIPImage string            `json:"defaultKubeVIPImage"`
}

// Settings is the categorized persisted configuration.
type Settings struct {
	Version        int                    `json:"version"`
	Server         ServerSettings         `json:"server"`
	Storage        StorageSettings        `json:"storage"`
	Sessions       SessionsSettings       `json:"sessions"`
	Networks       NetworksSettings       `json:"networks,omitempty"`
	Auth           AuthSettings           `json:"auth"`
	OIDC           OIDCSettings           `json:"oidc"`
	LDAP           LDAPSettings           `json:"ldap"`
	Repositories   RepositoriesSettings   `json:"repositories"`
	Updates        UpdatesSettings        `json:"updates"`
	Pluto          PlutoSettings          `json:"pluto"`
	Trivy          TrivySettings          `json:"trivy"`
	NodeAutoscaler NodeAutoscalerSettings `json:"nodeAutoscaler"`
	Metrics        MetricsSettings        `json:"metrics"`
	Barrelmen      BarrelmenSettings      `json:"barrelmen"`
	// AppRepositories are additional app catalog sources synced by
	// the apps manager (git clones / local dirs under <data-dir>).
	AppRepositories []AppRepositorySetting `json:"appRepositories"`
	// Plugins holds operator-editable per-plugin settings:
	// plugin name -> setting key -> value (delivered via
	// PluginConfig.Settings at plugin Init).
	Plugins map[string]map[string]string `json:"plugins"`
	// LocalUser holds display customization for the env-configured
	// local login user (edited in the header profile's user settings).
	// Non-credential fields only: username/password stay env-only.
	LocalUser LocalUserSettings `json:"localUser"`
}

// LocalUserSettings is the persisted local-login profile. Email doubles
// as the login identifier alias; the remaining fields are display-only.
type LocalUserSettings struct {
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Title       string `json:"title"`
	Bio         string `json:"bio"`
	// ShowConsole is the local user's web-console visibility
	// preference (nil/omitted = shown, the default).
	ShowConsole *bool `json:"showConsole,omitempty"`
}

// Default returns settings with built-in defaults filled.
func Default() Settings {
	return Settings{
		Version: CurrentVersion,
		Server:  ServerSettings{LogLevel: "info"},
		Sessions: SessionsSettings{
			TTLMinutes:              int(config.DefaultSessionTTL.Minutes()),
			RedisKeyPrefix:          config.DefaultRedisKeyPrefix,
			RedisPingTimeoutSeconds: int(config.DefaultRedisPingTimeout.Seconds()),
		},
		Updates: UpdatesSettings{CheckIntervalMinutes: config.DefaultUpdateCheckIntervalMinutes},
		Pluto:   PlutoSettings{AllowDownload: true},
		Trivy:   TrivySettings{AllowDownload: true},
		NodeAutoscaler: NodeAutoscalerSettings{
			PendingThresholdMinutes:     model.DefaultAutoscalerPendingThresholdMinutes,
			CooldownMinutes:             model.DefaultAutoscalerCooldownMinutes,
			ScaleUpUtilizationPercent:   model.DefaultAutoscalerScaleUpUtilPercent,
			ScaleDownUtilizationPercent: model.DefaultAutoscalerScaleDownUtilPercent,
		},
		Auth: AuthSettings{TokenGroup: "admin", DefaultGroup: "user"},
		OIDC: OIDCSettings{
			Scopes:        []string{"openid", "profile", "email"},
			GroupsClaim:   "groups",
			UsernameClaim: "preferred_username",
		},
		LDAP: LDAPSettings{
			UserFilter:    "(|(uid=%s)(mail=%s)(sAMAccountName=%s))",
			UsernameAttr:  "uid",
			EmailAttr:     "mail",
			GroupAttr:     "memberOf",
			GroupNameAttr: "cn",
		},
	}
}

// FromConfig snapshots the currently effective config into Settings
// (including the OIDC client secret; callers must redact before serving).
func FromConfig(cfg config.Config) Settings {
	st := Default()
	st.Server.Addr = cfg.Addr
	st.Server.LogLevel = cfg.LogLevel
	st.Server.TLSCertFile = cfg.TLSCertFile
	st.Server.TLSKeyFile = cfg.TLSKeyFile
	autoZones := !cfg.DNSAutoZoneDisabled
	st.Networks.AutoCreateZones = &autoZones
	ptr := cfg.DNSPTRRecords
	st.Networks.PTRRecords = &ptr
	dnsAddr := cfg.DNSAddr
	st.Networks.DNSAddr = &dnsAddr
	externalDNSToken := cfg.ExternalDNSToken
	st.Networks.ExternalDNSToken = &externalDNSToken
	st.Storage.StoreDSN = cfg.StoreDSN
	st.Sessions.TTLMinutes = int(cfg.SessionTTL.Minutes())
	st.Sessions.RedisURL = cfg.RedisURL
	st.Sessions.RedisKeyPrefix = cfg.RedisKeyPrefix
	st.Sessions.RedisPingTimeoutSeconds = int(cfg.RedisPingTimeout.Seconds())
	retention := cfg.JobsRetentionDays
	st.Storage.JobsRetentionDays = &retention
	st.Auth.TokenGroup = cfg.TokenGroup
	st.Auth.DefaultGroup = cfg.DefaultGroup
	st.Auth.GroupMappings = append([]config.GroupMapping(nil), cfg.GroupMappings...)
	st.Auth.RolesJSON = cfg.RolesJSON
	st.OIDC.IssuerURL = cfg.OIDCIssuerURL
	st.OIDC.ClientID = cfg.OIDCClientID
	st.OIDC.ClientSecret = cfg.OIDCClientSecret
	st.OIDC.RedirectURL = cfg.OIDCRedirectURL
	if len(cfg.OIDCScopes) > 0 {
		st.OIDC.Scopes = append([]string(nil), cfg.OIDCScopes...)
	}
	st.OIDC.GroupsClaim = cfg.OIDCGroupsClaim
	st.OIDC.Prompt = cfg.OIDCPrompt
	st.OIDC.UsernameClaim = cfg.OIDCUsernameClaim
	st.OIDC.RequireMappedRole = cfg.OIDCRequireMappedRole
	st.LDAP.URL = cfg.LDAPURL
	st.LDAP.BindDN = cfg.LDAPBindDN
	st.LDAP.BindPassword = cfg.LDAPBindPassword
	st.LDAP.BaseDN = cfg.LDAPBaseDN
	if strings.TrimSpace(cfg.LDAPUserFilter) != "" {
		st.LDAP.UserFilter = cfg.LDAPUserFilter
	}
	if strings.TrimSpace(cfg.LDAPUsernameAttr) != "" {
		st.LDAP.UsernameAttr = cfg.LDAPUsernameAttr
	}
	if strings.TrimSpace(cfg.LDAPEmailAttr) != "" {
		st.LDAP.EmailAttr = cfg.LDAPEmailAttr
	}
	if strings.TrimSpace(cfg.LDAPGroupAttr) != "" {
		st.LDAP.GroupAttr = cfg.LDAPGroupAttr
	}
	st.LDAP.GroupBaseDN = cfg.LDAPGroupBaseDN
	st.LDAP.GroupFilter = cfg.LDAPGroupFilter
	if strings.TrimSpace(cfg.LDAPGroupNameAttr) != "" {
		st.LDAP.GroupNameAttr = cfg.LDAPGroupNameAttr
	}
	st.LDAP.UseStartTLS = cfg.LDAPUseStartTLS
	st.LDAP.InsecureSkipVerify = cfg.LDAPInsecureSkipVerify
	st.LDAP.RequireMappedRole = cfg.LDAPRequireMappedRole
	if len(cfg.HelmRepoOverrides) > 0 {
		names := make([]string, 0, len(cfg.HelmRepoOverrides))
		for name := range cfg.HelmRepoOverrides {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			st.Repositories.HelmRepositories = append(st.Repositories.HelmRepositories, HelmRepoSetting{Name: name, URL: cfg.HelmRepoOverrides[name]})
		}
	}
	st.Repositories.ImageRegistryMirror = cfg.ImageRegistryMirror
	st.Repositories.DefaultKubeVIPImage = cfg.DefaultKubeVIPImage
	st.Updates.CheckIntervalMinutes = cfg.UpdateCheckIntervalMinutes
	st.Pluto.BinPath = cfg.PlutoBinPath
	st.Pluto.AllowDownload = cfg.PlutoAllowDownload
	st.Trivy.BinPath = cfg.TrivyBinPath
	st.Trivy.AllowDownload = cfg.TrivyAllowDownload
	st.NodeAutoscaler.Enabled = cfg.NodeAutoscalerEnabled
	st.NodeAutoscaler.ScaleDownEnabled = cfg.NodeAutoscalerScaleDownEnabled
	if cfg.NodeAutoscalerPendingThresholdMinutes > 0 {
		st.NodeAutoscaler.PendingThresholdMinutes = cfg.NodeAutoscalerPendingThresholdMinutes
	}
	if cfg.NodeAutoscalerCooldownMinutes > 0 {
		st.NodeAutoscaler.CooldownMinutes = cfg.NodeAutoscalerCooldownMinutes
	}
	if cfg.NodeAutoscalerScaleUpUtilizationPercent > 0 {
		st.NodeAutoscaler.ScaleUpUtilizationPercent = cfg.NodeAutoscalerScaleUpUtilizationPercent
	}
	if cfg.NodeAutoscalerScaleDownUtilizationPercent > 0 {
		st.NodeAutoscaler.ScaleDownUtilizationPercent = cfg.NodeAutoscalerScaleDownUtilizationPercent
	}
	st.Metrics.Enabled = cfg.PrometheusEnabled
	metricsRetention := cfg.MetricsHistoryRetentionDays
	st.Metrics.HistoryRetentionDays = &metricsRetention
	st.Barrelmen.Enabled = cfg.BarrelmenEnabled
	st.Barrelmen.Configs = clonePluginSettings(cfg.BarrelmenInstances)
	st.Barrelmen.Rules = append([]model.BarrelmanRule(nil), cfg.BarrelmanRules...)
	st.Barrelmen.ReminderIntervalMinutes = cfg.BarrelmenReminderIntervalMinutes
	for _, repo := range cfg.AppRepositories {
		st.AppRepositories = append(st.AppRepositories, AppRepositorySetting{
			Name: repo.Name, Source: repo.Source, Path: repo.Path, Branch: repo.Branch,
		})
	}
	if len(cfg.PluginSettings) > 0 {
		st.Plugins = clonePluginSettings(cfg.PluginSettings)
	}
	st.LocalUser = LocalUserSettings{
		FirstName:   cfg.UserFirstName,
		LastName:    cfg.UserLastName,
		DisplayName: cfg.UserDisplayName,
		Email:       cfg.AuthEmail,
		Title:       cfg.UserTitle,
		Bio:         cfg.UserBio,
		ShowConsole: cfg.UserShowConsole,
	}
	return st
}

// Path returns the settings file path for a data directory.
func Path(dataDir string) string {
	return filepath.Join(dataDir, FileName)
}

// Load reads settings from path. A missing file yields defaults and
// exists=false. Partial files are layered over defaults.
func Load(path string) (Settings, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), false, nil
		}
		return Default(), false, fmt.Errorf("read settings %q: %w", path, err)
	}
	st := Default()
	if err := json.Unmarshal(data, &st); err != nil {
		return Default(), true, fmt.Errorf("parse settings %q: %w", path, err)
	}
	if st.Version == 0 {
		st.Version = CurrentVersion
	}
	return st, true, nil
}

// Save atomically persists settings to path with 0600 permissions
// (the file may hold the OIDC client secret and LDAP bind password).
func Save(path string, st Settings) error {
	if st.Version == 0 {
		st.Version = CurrentVersion
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create settings directory %q: %w", dir, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp settings file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write temp settings file: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("chmod temp settings file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close temp settings file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanup()
		return fmt.Errorf("commit settings file %q: %w", path, err)
	}
	return nil
}

// isSecretPluginKey reports whether a plugin-setting key looks like a
// credential (mirrors the cluster-record redaction heuristic).
func isSecretPluginKey(key string) bool {
	k := strings.ToLower(key)
	for _, marker := range []string{"password", "secret", "token", "credential", "api_key", "apikey", "api-key"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}

func clonePluginSettings(in map[string]map[string]string) map[string]map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(in))
	for plugin, values := range in {
		inner := make(map[string]string, len(values))
		for k, v := range values {
			inner[k] = v
		}
		out[plugin] = inner
	}
	return out
}

// Redacted returns a copy safe to serve over the API.
func (s Settings) Redacted() Settings {
	out := s
	if out.OIDC.ClientSecret != "" {
		out.OIDC.ClientSecret = RedactedSecret
	}
	if out.LDAP.BindPassword != "" {
		out.LDAP.BindPassword = RedactedSecret
	}
	if out.Sessions.RedisURL != "" {
		out.Sessions.RedisURL = RedactedSecret
	}
	if out.Networks.ExternalDNSToken != nil && *out.Networks.ExternalDNSToken != "" {
		redacted := RedactedSecret
		out.Networks.ExternalDNSToken = &redacted
	}
	if len(out.Plugins) > 0 {
		out.Plugins = clonePluginSettings(out.Plugins)
		for plugin, values := range out.Plugins {
			for key, value := range values {
				if value != "" && isSecretPluginKey(key) {
					values[key] = RedactedSecret
				}
			}
			out.Plugins[plugin] = values
		}
	}
	if len(out.Barrelmen.Configs) > 0 {
		out.Barrelmen.Configs = clonePluginSettings(out.Barrelmen.Configs)
		for name, values := range out.Barrelmen.Configs {
			for key, value := range values {
				if value != "" && isSecretPluginKey(key) {
					values[key] = RedactedSecret
				}
			}
			out.Barrelmen.Configs[name] = values
		}
	}

	return out
}

// MergeSecretFrom keeps the existing client secret / LDAP bind password
// when the submitted one is empty or the redaction sentinel (write-only
// field semantics).
func (s *Settings) MergeSecretFrom(existing Settings) {
	if strings.TrimSpace(s.OIDC.ClientSecret) == "" || s.OIDC.ClientSecret == RedactedSecret {
		s.OIDC.ClientSecret = existing.OIDC.ClientSecret
	}
	if strings.TrimSpace(s.LDAP.BindPassword) == "" || s.LDAP.BindPassword == RedactedSecret {
		s.LDAP.BindPassword = existing.LDAP.BindPassword
	}
	if strings.TrimSpace(s.Sessions.RedisURL) == "" || s.Sessions.RedisURL == RedactedSecret {
		s.Sessions.RedisURL = existing.Sessions.RedisURL
	}
	if s.Networks.ExternalDNSToken == nil || *s.Networks.ExternalDNSToken == RedactedSecret {
		s.Networks.ExternalDNSToken = existing.Networks.ExternalDNSToken
	}
	// Plugin settings: secret-looking keys submitted as the sentinel (or
	// empty) keep the existing stored value, like cluster-record
	// password updates.
	if len(existing.Plugins) > 0 {
		if s.Plugins == nil {
			s.Plugins = make(map[string]map[string]string, len(existing.Plugins))
		}
		for plugin, existingValues := range existing.Plugins {
			values, ok := s.Plugins[plugin]
			if !ok {
				// Plugin not submitted (uninstalled or schema-less):
				// drop its stored settings rather than resurrecting.
				continue
			}
			for key, existingValue := range existingValues {
				if !isSecretPluginKey(key) {
					continue
				}
				if v, present := values[key]; !present || v == "" || v == RedactedSecret {
					values[key] = existingValue
				}
			}
		}
	}
	// Barrelman configs: secret-looking keys submitted as the sentinel
	// (or empty) keep the existing stored value, like plugin settings.
	if len(existing.Barrelmen.Configs) > 0 {
		if s.Barrelmen.Configs == nil {
			s.Barrelmen.Configs = make(map[string]map[string]string, len(existing.Barrelmen.Configs))
		}
		for name, existingValues := range existing.Barrelmen.Configs {
			values, ok := s.Barrelmen.Configs[name]
			if !ok {
				continue
			}
			for key, existingValue := range existingValues {
				if !isSecretPluginKey(key) {
					continue
				}
				if v, present := values[key]; !present || v == "" || v == RedactedSecret {
					values[key] = existingValue
				}
			}
		}
	}
}

// ApplyServerStorage overrides server/storage fields (restart-required at
// runtime; applied at startup). Empty values keep the config's current ones.
func (s Settings) ApplyServerStorage(cfg *config.Config) {
	if strings.TrimSpace(s.Server.Addr) != "" {
		cfg.Addr = s.Server.Addr
	}
	// TLS paths: settings can enable/override, but an empty stored value
	// must not clear a --tls-cert/--tls-key (or env) configuration.
	if s.Server.TLSCertFile != "" {
		cfg.TLSCertFile = s.Server.TLSCertFile
	}
	if s.Server.TLSKeyFile != "" {
		cfg.TLSKeyFile = s.Server.TLSKeyFile
	}
	s.ApplyNetworks(cfg)
	if strings.TrimSpace(s.Storage.StoreDSN) != "" {
		cfg.StoreDSN = s.Storage.StoreDSN
	}
	s.ApplySessions(cfg)
	s.ApplyJobsRetention(cfg)
}

// ApplyNetworks applies the network-management toggles (DNS zone
// auto-creation with domains, reverse PTR generation, listener address
// and ExternalDNS token).
func (s Settings) ApplyNetworks(cfg *config.Config) {
	if s.Networks.AutoCreateZones != nil {
		cfg.DNSAutoZoneDisabled = !*s.Networks.AutoCreateZones
	}
	if s.Networks.PTRRecords != nil {
		cfg.DNSPTRRecords = *s.Networks.PTRRecords
	}
	if s.Networks.DNSAddr != nil {
		cfg.DNSAddr = strings.TrimSpace(*s.Networks.DNSAddr)
	}
	if s.Networks.ExternalDNSToken != nil {
		cfg.ExternalDNSToken = strings.TrimSpace(*s.Networks.ExternalDNSToken)
	}
}

// ValidateNetworks checks the Networks settings: the embedded DNS listen
// address, when set, must be a host:port address.
func (s Settings) ValidateNetworks() error {
	if s.Networks.DNSAddr == nil {
		return nil
	}
	addr := strings.TrimSpace(*s.Networks.DNSAddr)
	if addr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("dnsAddr %q must be a host:port address (e.g. 127.0.0.1:53)", addr)
	}
	if p, err := strconv.Atoi(port); err != nil || p < 0 || p > 65535 {
		return fmt.Errorf("dnsAddr %q has an invalid port", addr)
	}
	return nil
}

// AutoCreateZones reports whether creating a domain also creates its DNS
// zone (default on).
func (s Settings) AutoCreateZones() bool {
	if s.Networks.AutoCreateZones != nil {
		return *s.Networks.AutoCreateZones
	}
	return true
}

// PTRRecordsEnabled reports whether reverse (PTR) zones are generated
// (default off).
func (s Settings) PTRRecordsEnabled() bool {
	if s.Networks.PTRRecords != nil {
		return *s.Networks.PTRRecords
	}
	return false
}

// ApplySessions applies the session lifetime and Redis backend settings.
// The TTL applies to new sessions; Redis changes take effect on restart.
func (s Settings) ApplySessions(cfg *config.Config) {
	if s.Sessions.TTLMinutes > 0 {
		cfg.SessionTTL = time.Duration(s.Sessions.TTLMinutes) * time.Minute
	}
	if v := strings.TrimSpace(s.Sessions.RedisURL); v != "" && v != RedactedSecret {
		cfg.RedisURL = v
	}
	if v := strings.TrimSpace(s.Sessions.RedisKeyPrefix); v != "" {
		cfg.RedisKeyPrefix = v
	}
	if s.Sessions.RedisPingTimeoutSeconds > 0 {
		cfg.RedisPingTimeout = time.Duration(s.Sessions.RedisPingTimeoutSeconds) * time.Second
	}
}

// ValidateSessions checks the session lifetime bounds and the optional
// Redis URL (connectivity is verified at startup, not on save). The
// redaction sentinel and empty values are accepted (keep/unset).
func (s Settings) ValidateSessions() error {
	const (
		minTTLMinutes = 1
		maxTTLMinutes = 60 * 24 * 30 // 30 days
	)
	if s.Sessions.TTLMinutes != 0 && (s.Sessions.TTLMinutes < minTTLMinutes || s.Sessions.TTLMinutes > maxTTLMinutes) {
		return fmt.Errorf("sessions.ttlMinutes must be between %d and %d, got %d", minTTLMinutes, maxTTLMinutes, s.Sessions.TTLMinutes)
	}
	if s.Sessions.RedisPingTimeoutSeconds < 0 || s.Sessions.RedisPingTimeoutSeconds > 300 {
		return fmt.Errorf("sessions.redisPingTimeoutSeconds must be between 0 and 300, got %d", s.Sessions.RedisPingTimeoutSeconds)
	}
	if prefix := strings.TrimSpace(s.Sessions.RedisKeyPrefix); prefix != "" {
		if len(prefix) > 128 || strings.ContainsAny(prefix, " \t\r\n*?[]") {
			return fmt.Errorf("sessions.redisKeyPrefix must be at most 128 characters without whitespace or glob characters")
		}
	}
	raw := strings.TrimSpace(s.Sessions.RedisURL)
	if raw == "" || raw == RedactedSecret {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Host == "" {
		return fmt.Errorf("sessions.redisURL must be a redis:// or rediss:// URL")
	}
	return nil
}

// ApplyJobsRetention overrides the job-history retention when set
// (nil = unset; 0 = unlimited). Applied live on settings saves.
func (s Settings) ApplyJobsRetention(cfg *config.Config) {
	if s.Storage.JobsRetentionDays != nil && *s.Storage.JobsRetentionDays >= 0 {
		cfg.JobsRetentionDays = *s.Storage.JobsRetentionDays
	}
}

// ApplyLogLevel overrides the log level when set.
func (s Settings) ApplyLogLevel(cfg *config.Config) {
	if strings.TrimSpace(s.Server.LogLevel) != "" {
		cfg.LogLevel = s.Server.LogLevel
	}
}

// ApplyAuth overrides RBAC mapping fields when set.
func (s Settings) ApplyAuth(cfg *config.Config) {
	if strings.TrimSpace(s.Auth.TokenGroup) != "" {
		cfg.TokenGroup = s.Auth.TokenGroup
	}
	if strings.TrimSpace(s.Auth.DefaultGroup) != "" {
		cfg.DefaultGroup = s.Auth.DefaultGroup
	}
	// nil = field absent (keep env config); [] clears the mappings.
	if s.Auth.GroupMappings != nil {
		cfg.GroupMappings = s.Auth.GroupMappings
	}
	if strings.TrimSpace(s.Auth.RolesJSON) != "" {
		cfg.RolesJSON = s.Auth.RolesJSON
	}
}

// ApplyOIDC overrides OIDC provider fields when set (secret via sentinel rules).
func (s Settings) ApplyOIDC(cfg *config.Config) {
	if strings.TrimSpace(s.OIDC.IssuerURL) != "" {
		cfg.OIDCIssuerURL = s.OIDC.IssuerURL
	}
	if strings.TrimSpace(s.OIDC.ClientID) != "" {
		cfg.OIDCClientID = s.OIDC.ClientID
	}
	if strings.TrimSpace(s.OIDC.ClientSecret) != "" && s.OIDC.ClientSecret != RedactedSecret {
		cfg.OIDCClientSecret = s.OIDC.ClientSecret
	}
	if strings.TrimSpace(s.OIDC.RedirectURL) != "" {
		cfg.OIDCRedirectURL = s.OIDC.RedirectURL
	}
	if len(s.OIDC.Scopes) > 0 {
		cfg.OIDCScopes = s.OIDC.Scopes
	}
	if strings.TrimSpace(s.OIDC.GroupsClaim) != "" {
		cfg.OIDCGroupsClaim = s.OIDC.GroupsClaim
	}
	if strings.TrimSpace(s.OIDC.Prompt) != "" {
		cfg.OIDCPrompt = s.OIDC.Prompt
	}
	if strings.TrimSpace(s.OIDC.UsernameClaim) != "" {
		cfg.OIDCUsernameClaim = s.OIDC.UsernameClaim
	}
	// Authoritative when a Settings object is applied wholesale.
	cfg.OIDCRequireMappedRole = s.OIDC.RequireMappedRole
}

// ApplyLDAP overrides LDAP fields when set (bind password via sentinel
// rules); the boolean toggles are authoritative when a Settings object
// is applied wholesale, mirroring ApplyOIDC.
func (s Settings) ApplyLDAP(cfg *config.Config) {
	if strings.TrimSpace(s.LDAP.URL) != "" {
		cfg.LDAPURL = s.LDAP.URL
	}
	if strings.TrimSpace(s.LDAP.BindDN) != "" {
		cfg.LDAPBindDN = s.LDAP.BindDN
	}
	if strings.TrimSpace(s.LDAP.BindPassword) != "" && s.LDAP.BindPassword != RedactedSecret {
		cfg.LDAPBindPassword = s.LDAP.BindPassword
	}
	if strings.TrimSpace(s.LDAP.BaseDN) != "" {
		cfg.LDAPBaseDN = s.LDAP.BaseDN
	}
	if strings.TrimSpace(s.LDAP.UserFilter) != "" {
		cfg.LDAPUserFilter = s.LDAP.UserFilter
	}
	if strings.TrimSpace(s.LDAP.UsernameAttr) != "" {
		cfg.LDAPUsernameAttr = s.LDAP.UsernameAttr
	}
	if strings.TrimSpace(s.LDAP.EmailAttr) != "" {
		cfg.LDAPEmailAttr = s.LDAP.EmailAttr
	}
	if strings.TrimSpace(s.LDAP.GroupAttr) != "" {
		cfg.LDAPGroupAttr = s.LDAP.GroupAttr
	}
	if strings.TrimSpace(s.LDAP.GroupBaseDN) != "" {
		cfg.LDAPGroupBaseDN = s.LDAP.GroupBaseDN
	}
	if strings.TrimSpace(s.LDAP.GroupFilter) != "" {
		cfg.LDAPGroupFilter = s.LDAP.GroupFilter
	}
	if strings.TrimSpace(s.LDAP.GroupNameAttr) != "" {
		cfg.LDAPGroupNameAttr = s.LDAP.GroupNameAttr
	}
	cfg.LDAPUseStartTLS = s.LDAP.UseStartTLS
	cfg.LDAPInsecureSkipVerify = s.LDAP.InsecureSkipVerify
	cfg.LDAPRequireMappedRole = s.LDAP.RequireMappedRole
}

// ApplyUpdates applies the update-check cadence (authoritative when a
// settings object is applied wholesale).
func (s Settings) ApplyUpdates(cfg *config.Config) {
	cfg.UpdateCheckIntervalMinutes = s.Updates.CheckIntervalMinutes
}

// ValidateUpdates checks the update-check cadence is an allowed value.
func (s Settings) ValidateUpdates() error {
	if !config.ValidUpdateCheckInterval(s.Updates.CheckIntervalMinutes) {
		return fmt.Errorf("updates.checkIntervalMinutes must be 0 (off), 30, or 60, got %d", s.Updates.CheckIntervalMinutes)
	}
	return nil
}

// ApplyPluto applies Pluto binary settings (authoritative when a
// Settings object is applied wholesale, like ApplyUpdates).
func (s Settings) ApplyPluto(cfg *config.Config) {
	cfg.PlutoBinPath = strings.TrimSpace(s.Pluto.BinPath)
	cfg.PlutoAllowDownload = s.Pluto.AllowDownload
}

// ValidatePluto checks the Pluto binary path is a plausible local
// path (existence is not required at save time — scans report a
// missing configured binary distinctly).
func (s Settings) ValidatePluto() error {
	p := strings.TrimSpace(s.Pluto.BinPath)
	if len(p) > 4096 || strings.ContainsAny(p, "\r\n") {
		return fmt.Errorf("pluto.binPath is not a valid path")
	}
	return nil
}

// ApplyTrivy applies Trivy binary settings (authoritative when a
// Settings object is applied wholesale, like ApplyPluto).
func (s Settings) ApplyTrivy(cfg *config.Config) {
	cfg.TrivyBinPath = strings.TrimSpace(s.Trivy.BinPath)
	cfg.TrivyAllowDownload = s.Trivy.AllowDownload
}

// ValidateTrivy checks the Trivy binary path is a plausible local
// path (existence is not required at save time — scans report a
// missing configured binary distinctly).
func (s Settings) ValidateTrivy() error {
	p := strings.TrimSpace(s.Trivy.BinPath)
	if len(p) > 4096 || strings.ContainsAny(p, "\r\n") {
		return fmt.Errorf("trivy.binPath is not a valid path")
	}
	return nil
}

// ApplyNodeAutoscaler applies the global node-autoscaler defaults
// (authoritative when a Settings object is applied wholesale, like
// ApplyPluto).
func (s Settings) ApplyNodeAutoscaler(cfg *config.Config) {
	n := s.NodeAutoscaler
	cfg.NodeAutoscalerEnabled = n.Enabled
	cfg.NodeAutoscalerScaleDownEnabled = n.ScaleDownEnabled
	cfg.NodeAutoscalerPendingThresholdMinutes = n.PendingThresholdMinutes
	cfg.NodeAutoscalerCooldownMinutes = n.CooldownMinutes
	cfg.NodeAutoscalerScaleUpUtilizationPercent = n.ScaleUpUtilizationPercent
	cfg.NodeAutoscalerScaleDownUtilizationPercent = n.ScaleDownUtilizationPercent
}

// ValidateNodeAutoscaler checks the global defaults with the same
// rules as a per-cluster autoscaler config.
func (s Settings) ValidateNodeAutoscaler() error {
	if err := s.NodeAutoscaler.ToModel().Validate(); err != nil {
		return fmt.Errorf("nodeAutoscaler: %w", err)
	}
	return nil
}

var appRepoBranchRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// ApplyMetrics applies the Prometheus exporter toggle (authoritative
// when a Settings object is applied wholesale, like ApplyPluto).
func (s Settings) ApplyMetrics(cfg *config.Config) {
	cfg.PrometheusEnabled = s.Metrics.Enabled
	if s.Metrics.HistoryRetentionDays != nil {
		days := *s.Metrics.HistoryRetentionDays
		if days < 0 {
			days = 0
		}
		if days > config.MaxMetricsHistoryRetentionDays {
			days = config.MaxMetricsHistoryRetentionDays
		}
		cfg.MetricsHistoryRetentionDays = days
	}
}

// ValidateBarrelmen checks per-barrelman message templates parse.
func (s Settings) ValidateBarrelmen() error {
	if err := barrelmen.ValidateReminderInterval(s.Barrelmen.ReminderIntervalMinutes); err != nil {
		return fmt.Errorf("barrelmen.reminderIntervalMinutes: %w", err)
	}
	for name, values := range s.Barrelmen.Configs {
		if tmpl := strings.TrimSpace(values["template"]); tmpl != "" {
			if err := barrelmen.ParseBarrelmanTemplate(tmpl); err != nil {
				return fmt.Errorf("barrelmen.configs[%q].template: %w", name, err)
			}
		}
	}
	return nil
}

// ApplyBarrelmen applies the barrelman (alerting) configuration
// (authoritative when a Settings object is applied wholesale).
func (s Settings) ApplyBarrelmen(cfg *config.Config) {
	cfg.BarrelmenEnabled = s.Barrelmen.Enabled
	cfg.BarrelmenInstances = clonePluginSettings(s.Barrelmen.Configs)
	cfg.BarrelmanRules = append([]model.BarrelmanRule(nil), s.Barrelmen.Rules...)
	cfg.BarrelmenReminderIntervalMinutes = s.Barrelmen.ReminderIntervalMinutes
}

// ApplyAppRepositories applies the configured app repositories
// (authoritative when a Settings object is applied wholesale).
func (s Settings) ApplyAppRepositories(cfg *config.Config) {
	cfg.AppRepositories = nil
	for _, r := range s.AppRepositories {
		cfg.AppRepositories = append(cfg.AppRepositories, r.ToModel())
	}
}

// ValidateAppRepositories checks repository entries: a source is
// required, the in-repo path must stay inside the source, branch
// names must be plain refs, and effective names must be unique.
func (s Settings) ValidateAppRepositories() error {
	seen := make(map[string]bool)
	for i, r := range s.AppRepositories {
		m := r.ToModel()
		if m.Source == "" {
			return fmt.Errorf("appRepositories[%d].source is required (git URL or local path)", i)
		}
		// Reject git transport/option injection: ext:: runs arbitrary
		// commands, leading-dash parses as git options. Allowed:
		// https/ssh/git URLs, scp-like git@host:path, file:// and
		// local paths (validated again at fetch time in internal/apps).
		src := strings.TrimSpace(m.Source)
		lowerSrc := strings.ToLower(src)
		isLocal := strings.HasPrefix(lowerSrc, "file://") || strings.HasPrefix(src, "/") || strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../") || strings.HasPrefix(src, ".\\") || strings.HasPrefix(src, "..\\")
		if !isLocal {
			okScheme := strings.HasPrefix(lowerSrc, "https://") || strings.HasPrefix(lowerSrc, "http://") ||
				strings.HasPrefix(lowerSrc, "ssh://") || strings.HasPrefix(lowerSrc, "git://") ||
				strings.HasPrefix(lowerSrc, "git@")
			if !okScheme || strings.HasPrefix(src, "-") || strings.Contains(src, "::") || strings.ContainsAny(src, " \t\r\n") {
				return fmt.Errorf("appRepositories[%d].source %q is not an allowed git URL or local path", i, m.Source)
			}
		}
		if m.Path != "" {
			p := strings.ReplaceAll(m.Path, "\\", "/")
			if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "../") || p == ".." || strings.Contains(p, "/../") {
				return fmt.Errorf("appRepositories[%d].path %q must be a relative subdirectory", i, m.Path)
			}
		}
		if m.Branch != "" && !appRepoBranchRe.MatchString(m.Branch) {
			return fmt.Errorf("appRepositories[%d].branch %q is not a valid branch name", i, m.Branch)
		}
		key := strings.ToLower(m.EffectiveName())
		if seen[key] {
			return fmt.Errorf("appRepositories: duplicate repository name %q", m.EffectiveName())
		}
		seen[key] = true
	}
	return nil
}

// ApplyRepositories overrides repository settings when present.
func (s Settings) ApplyRepositories(cfg *config.Config) {
	if len(s.Repositories.HelmRepositories) > 0 {
		overrides := make(map[string]string, len(s.Repositories.HelmRepositories))
		for _, repo := range s.Repositories.HelmRepositories {
			name := strings.TrimSpace(repo.Name)
			url := strings.TrimSpace(repo.URL)
			if name != "" && url != "" {
				overrides[name] = url
			}
		}
		if len(overrides) > 0 {
			cfg.HelmRepoOverrides = overrides
		}
	}
	if strings.TrimSpace(s.Repositories.ImageRegistryMirror) != "" {
		cfg.ImageRegistryMirror = s.Repositories.ImageRegistryMirror
	}
	if strings.TrimSpace(s.Repositories.DefaultKubeVIPImage) != "" {
		cfg.DefaultKubeVIPImage = s.Repositories.DefaultKubeVIPImage
	}
}

// ApplyPlugins overrides per-plugin settings when present (keys/values
// are trimmed; empty keys dropped). The submitted map replaces the
// runtime one wholesale so removed plugins/keys disappear on save.
func (s Settings) ApplyPlugins(cfg *config.Config) {
	if len(s.Plugins) == 0 {
		return
	}
	out := make(map[string]map[string]string, len(s.Plugins))
	for plugin, values := range s.Plugins {
		plugin = strings.TrimSpace(plugin)
		if plugin == "" {
			continue
		}
		inner := make(map[string]string, len(values))
		for key, value := range values {
			if key = strings.TrimSpace(key); key != "" {
				inner[key] = value
			}
		}
		if len(inner) > 0 {
			out[plugin] = inner
		}
	}
	if len(out) > 0 {
		cfg.PluginSettings = out
	}
}

// ApplyLocalUser applies local profile fields. Display fields are
// authoritative when a Settings object is applied wholesale (so the
// user-settings dialog can clear them); the email only overrides when
// non-empty, keeping the env-provided login alias as the default.
func (s Settings) ApplyLocalUser(cfg *config.Config) {
	cfg.UserFirstName = strings.TrimSpace(s.LocalUser.FirstName)
	cfg.UserLastName = strings.TrimSpace(s.LocalUser.LastName)
	cfg.UserDisplayName = strings.TrimSpace(s.LocalUser.DisplayName)
	cfg.UserTitle = strings.TrimSpace(s.LocalUser.Title)
	cfg.UserBio = strings.TrimSpace(s.LocalUser.Bio)
	cfg.UserShowConsole = s.LocalUser.ShowConsole
	if v := strings.TrimSpace(s.LocalUser.Email); v != "" {
		cfg.AuthEmail = v
	}
}

// ValidateLocalUser checks profile field lengths and email shape.
func (s Settings) ValidateLocalUser() error {
	for field, value := range map[string]string{
		"firstName": s.LocalUser.FirstName, "lastName": s.LocalUser.LastName,
		"displayName": s.LocalUser.DisplayName, "title": s.LocalUser.Title,
	} {
		if len([]rune(value)) > 80 {
			return fmt.Errorf("localUser.%s exceeds 80 characters", field)
		}
	}
	if len([]rune(s.LocalUser.Bio)) > 280 {
		return fmt.Errorf("localUser.bio exceeds 280 characters")
	}
	if email := strings.TrimSpace(s.LocalUser.Email); email != "" && !validEmailShape(email) {
		return fmt.Errorf("localUser.email %q is not a valid email address", email)
	}
	return nil
}

func validEmailShape(email string) bool {
	if len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	at := strings.Index(email, "@")
	return at > 0 && at == strings.LastIndex(email, "@") && at < len(email)-1
}

// ApplyToConfig applies every section (startup path).
func (s Settings) ApplyToConfig(cfg *config.Config) {
	s.ApplyServerStorage(cfg)
	s.ApplyLogLevel(cfg)
	s.ApplyAuth(cfg)
	s.ApplyOIDC(cfg)
	s.ApplyLDAP(cfg)
	s.ApplyUpdates(cfg)
	s.ApplyPluto(cfg)
	s.ApplyTrivy(cfg)
	s.ApplyNodeAutoscaler(cfg)
	s.ApplyMetrics(cfg)
	s.ApplyBarrelmen(cfg)
	s.ApplyAppRepositories(cfg)
	s.ApplyRepositories(cfg)
	s.ApplyPlugins(cfg)
	s.ApplyLocalUser(cfg)
	s.ApplyNetworks(cfg)
}
