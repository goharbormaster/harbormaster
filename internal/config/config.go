// Package config provides the single, resolved runtime configuration for
// HarborMaster. Historically paths (apps/, kubeconfigs/, plugins/, the
// cluster store) were scattered as CWD-relative constants across packages;
// now cmd resolves one Config from flags + environment and every layer
// receives the derived paths from it.
package config

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

const (
	DefaultAddr = ":8080"
	// DefaultTLSAddr is the listen address used when TLS is configured
	// and no address was given explicitly.
	DefaultTLSAddr   = ":8443"
	DefaultAPIURL    = "http://127.0.0.1:8080"
	DefaultStoreDSN  = "harbormaster.db"
	DefaultLogLevel  = "info"
	defaultJSONStore = "clusters.json"

	// DefaultJobsRetentionDays bounds persisted job-history records;
	// 0 means unlimited.
	DefaultJobsRetentionDays = 30

	// DefaultMetricsHistoryRetentionDays bounds the Monitoring metric
	// history (one sample per cluster and minute; 0 disables it).
	DefaultMetricsHistoryRetentionDays = 7
	// MaxMetricsHistoryRetentionDays caps the Monitoring metric history
	// retention (Settings / HARBORMASTER_METRICS_HISTORY_DAYS).
	MaxMetricsHistoryRetentionDays = 90

	// DefaultUpdateCheckIntervalMinutes is the default GitHub release
	// check cadence for the update badge; 0 disables checking.
	DefaultUpdateCheckIntervalMinutes = 30

	// DefaultSessionTTL is the login-session lifetime before a session
	// must be renewed by signing in again.
	DefaultSessionTTL = 12 * time.Hour
	// DefaultRedisKeyPrefix namespaces session keys in a shared Redis.
	DefaultRedisKeyPrefix = "hm:session:"
	// DefaultRedisPingTimeout bounds the startup Redis connectivity check.
	DefaultRedisPingTimeout = 5 * time.Second
)

// GroupMapping maps an external directory group (an OIDC groups-claim value
// or LDAP group name) onto a HarborMaster managed group.
type GroupMapping struct {
	External string `json:"external"`
	Local    string `json:"local"`
}

// Config is the resolved runtime configuration.
type Config struct {
	Addr     string
	StoreDSN string
	DataDir  string
	LogLevel string

	// DNSAddr enables the embedded authoritative DNS server when set
	// (HARBORMASTER_DNS_ADDR, e.g. 127.0.0.1:53). Zones and records are
	// managed either way.
	DNSAddr string
	// DNSUpstream are the resolvers non-authoritative queries are
	// forwarded to (HARBORMASTER_DNS_UPSTREAM, comma-separated; default:
	// the host resolvers).
	DNSUpstream []string
	// DNSAllow lists clients allowed to recurse (HARBORMASTER_DNS_ALLOW,
	// comma-separated CIDRs/IPs; empty = none).
	DNSAllow []string
	// DNSTSIG lists AXFR keys as name:secret[:algorithm]
	// (HARBORMASTER_DNS_TSIG, comma-separated).
	DNSTSIG []string
	// IngressAddr enables the app ingress relay when set
	// (HARBORMASTER_INGRESS_ADDR, e.g. 127.0.0.1:8081): HTTP requests for
	// zone hostnames are proxied to the owning cluster's ingress.
	IngressAddr string
	// IngressTLSCertFile/IngressTLSKeyFile serve the ingress relay over
	// HTTPS (a self-signed certificate is used when the relay port is 443
	// and no pair is configured).
	IngressTLSCertFile string
	IngressTLSKeyFile  string
	// ExternalDNSToken enables the ExternalDNS webhook provider at
	// /api/webhook/externaldns/<token> (HARBORMASTER_EXTERNAL_DNS_TOKEN;
	// empty = disabled).
	ExternalDNSToken string
	// DNSAutoZoneDisabled turns off creating a zone with every domain
	// (settings.Networks.AutoCreateZones=false).
	DNSAutoZoneDisabled bool
	// DNSPTRRecords enables reverse (PTR) zone generation.
	DNSPTRRecords bool
	// TLSCertFile/TLSKeyFile enable HTTPS when both are set
	// (HARBORMASTER_TLS_CERT_FILE / HARBORMASTER_TLS_KEY_FILE, or
	// --tls-cert/--tls-key). Empty means plain HTTP - the default.
	TLSCertFile string
	TLSKeyFile  string

	// RedisURL is an optional operator-provided Redis/Valkey URL
	// (redis:// or rediss:// for TLS; HARBORMASTER_REDIS_URL). When
	// set, login sessions persist there instead of the entity store.
	// Empty = no Redis (the default): sessions use the selected
	// entity store (JSON file or Postgres/MySQL).
	RedisURL string
	// RedisKeyPrefix namespaces session keys in a shared Redis
	// (HARBORMASTER_REDIS_KEY_PREFIX; default hm:session:).
	RedisKeyPrefix string
	// RedisPingTimeout bounds the startup Redis connectivity check
	// (HARBORMASTER_REDIS_PING_TIMEOUT; default 5s).
	RedisPingTimeout time.Duration
	// SessionTTL is the login-session lifetime
	// (HARBORMASTER_SESSION_TTL; default 12h; Settings → User Sessions).
	SessionTTL time.Duration

	// JobsRetentionDays bounds persisted job-history records (older
	// records are pruned); 0 = unlimited.
	JobsRetentionDays int

	// UpdateCheckIntervalMinutes is the automatic GitHub release
	// check cadence for the update badge: 0 = off, otherwise 30 or 60.
	UpdateCheckIntervalMinutes int

	// PlutoBinPath is an explicit path to the Pluto binary used for
	// apiVersion deprecation scans (Settings → Pluto;
	// HARBORMASTER_PLUTO_BIN). Empty = auto-detect (PATH, then the
	// downloaded cache under <data-dir>/tools/pluto).
	PlutoBinPath string
	// PlutoAllowDownload permits downloading the Pluto binary from
	// GitHub releases when none is found (Settings → Pluto;
	// HARBORMASTER_PLUTO_NO_DOWNLOAD disables it as a kill-switch).
	PlutoAllowDownload bool

	// TrivyBinPath is an explicit path to the Trivy binary used for
	// vulnerability scans (Settings → Trivy;
	// HARBORMASTER_TRIVY_BIN). Empty = auto-detect (PATH, then the
	// downloaded cache under <data-dir>/tools/trivy).
	TrivyBinPath string
	// TrivyAllowDownload permits downloading the Trivy binary from
	// GitHub releases when none is found (Settings → Trivy;
	// HARBORMASTER_TRIVY_NO_DOWNLOAD disables it as a kill-switch).
	TrivyAllowDownload bool

	// PrometheusEnabled gates the /metrics exporter (Settings → Metrics;
	// HARBORMASTER_PROMETHEUS_ENABLED). Default off.
	PrometheusEnabled bool

	// MetricsHistoryRetentionDays bounds the server-side Monitoring
	// metric history (one sample per cluster and minute). 0 disables the
	// history. HARBORMASTER_METRICS_HISTORY_DAYS.
	MetricsHistoryRetentionDays int

	// Version is the running HarborMaster version (stamped by the cmd
	// layer from its ldflags-overridable Version var; "dev" for local
	// builds). Not env-configurable.
	Version string

	// Auth. AuthPassword is held in memory only and hashed by the
	// auth service at startup; it is never persisted or logged. The local
	// user may sign in with AuthEmail as an alias for AuthUsername.
	AuthToken    string
	AuthUsername string
	AuthPassword string
	AuthEmail    string
	// QuartermasterKey/QuartermasterKeyFile supply the credential-vault
	// master key (serve flags --quartermaster-key /
	// --quartermaster-key-file, env HARBORMASTER_QUARTERMASTER_KEY[_FILE]
	// as fallback). Never persisted or logged.
	QuartermasterKey     string
	QuartermasterKeyFile string
	InsecureSSHHostKey   bool

	// Local user profile customization (display fields for the env
	// local login; persisted via the settings store's localUser
	// section and applied over env at startup — AuthEmail above is
	// the env default for the profile email).
	UserFirstName   string
	UserLastName    string
	UserDisplayName string
	UserTitle       string
	UserBio         string
	// UserShowConsole is the local user's web-console visibility
	// preference (nil = shown). Persisted via settings.localUser.
	UserShowConsole *bool

	// External OIDC provider (Keycloak, Authentik, Dex, Zitadel, …).
	// ClientSecret should come from the environment only.
	OIDCIssuerURL         string
	OIDCClientID          string
	OIDCClientSecret      string
	OIDCRedirectURL       string // empty = derive <scheme>://<host>/auth/callback per request
	OIDCScopes            []string
	OIDCGroupsClaim       string // ID-token/userinfo claim carrying group names
	OIDCPrompt            string // OIDC prompt parameter (e.g. select_account, login, none)
	OIDCUsernameClaim     string // claim used as username (default preferred_username)
	OIDCRequireMappedRole bool   // deny OIDC logins with no mapped/default role
	// GroupMappings maps external directory groups (OIDC groups claim or
	// LDAP group names) onto HarborMaster managed groups, whose roles and
	// permissions then apply to the logged-in user.
	GroupMappings []GroupMapping

	// External LDAP/LDAPS directory (Active Directory, OpenLDAP, …).
	// Users are located by a search filter (username OR email), verified
	// with a user bind, and their groups map to roles like OIDC groups.
	// BindPassword acts like the OIDC client secret (stored in the
	// settings store — 0600 JSON file or SQL table — write-only
	// over the API).
	LDAPURL                string // ldap:// or ldaps:// URL (comma-separated list = failover)
	LDAPBindDN             string // optional service account for searches (empty = anonymous)
	LDAPBindPassword       string
	LDAPBaseDN             string // user search base
	LDAPUserFilter         string // template; %s = escaped login identifier (username or email)
	LDAPUsernameAttr       string // entry attribute used as the display username (default uid)
	LDAPEmailAttr          string // entry attribute used as email (default mail)
	LDAPGroupAttr          string // user-entry attribute carrying group DNs/names (default memberOf)
	LDAPGroupBaseDN        string // optional group-object search base ("" = disabled)
	LDAPGroupFilter        string // template; %s = escaped user DN (default (member=%s))
	LDAPGroupNameAttr      string // group entry attribute used as group name (default cn)
	LDAPUseStartTLS        bool   // upgrade ldap:// connections via StartTLS
	LDAPInsecureSkipVerify bool   // skip TLS certificate verification (lab only)
	LDAPRequireMappedRole  bool   // deny LDAP logins with no mapped/default role

	// RBAC: groups carry roles/permissions. Directory groups map onto
	// managed groups via GroupMappings; the token and unmapped external
	// users fall back to the groups below.
	RolesJSON    string // {"role": ["permission", ...]} custom roles
	DefaultGroup string // group for OIDC/LDAP users whose groups grant nothing (default "user")
	TokenGroup   string // group whose grants the bearer token receives (default "admin")

	// Repository settings: Helm repo URL overrides by repo name, a
	// container image registry mirror (injected as global.imageRegistry),
	// and the default kube-vip image for new deploys.
	HelmRepoOverrides   map[string]string
	ImageRegistryMirror string
	DefaultKubeVIPImage string

	// Node autoscaler defaults (Settings → Node Autoscaler;
	// HARBORMASTER_NODE_AUTOSCALER_* env). These prefill new clusters
	// (via /api/defaults and the create form) and supply fallback
	// thresholds for clusters whose per-cluster values are 0.
	// Enabled/ScaleDownEnabled are defaults for new clusters only —
	// existing clusters keep their own per-cluster values.
	// Min/max workers are per-cluster only (no global default).
	// Zero thresholds = built-in defaults.
	NodeAutoscalerEnabled                     bool
	NodeAutoscalerScaleDownEnabled            bool
	NodeAutoscalerPendingThresholdMinutes     int
	NodeAutoscalerCooldownMinutes             int
	NodeAutoscalerScaleUpUtilizationPercent   int
	NodeAutoscalerScaleDownUtilizationPercent int

	// AppRepositories are additional app catalog sources synced into
	// the catalog (Settings → Apps;
	// HARBORMASTER_APP_REPOSITORIES_JSON). Each entry is a git URL or
	// local directory plus a subpath containing apps.
	AppRepositories []model.AppRepositoryConfig

	// PluginSettings holds operator-editable per-plugin settings
	// (plugin name -> key -> value), persisted in the settings
	// store and delivered to plugins via PluginConfig.Settings.
	PluginSettings map[string]map[string]string

	// Barrelmen (alerting plugins) configuration: enabled toggle,
	// per-barrelman connection values, and routing rules
	// (Settings → Barrelmen; HARBORMASTER_BARRELMEN_ENABLED).
	BarrelmenEnabled   bool
	BarrelmenInstances map[string]map[string]string
	BarrelmanRules     []model.BarrelmanRule
	// BarrelmenReminderIntervalMinutes is the global scope's reminder
	// interval in minutes (0 = off); cluster/domain scopes carry
	// their own on their BarrelmanScopeConfig.
	BarrelmenReminderIntervalMinutes int

	// Resolved paths (populated by Normalize).
	AppsDir        string
	KubeconfigsDir string
	DrydocksDir    string // base dir containing <GOOS>/<GOARCH>/<name>.hdp
	BarrelmenDir   string // base dir containing <GOOS>/<GOARCH>/<name>.hbp (barrelman plugins)
}

// Default returns the built-in defaults (relative to the working directory,
// matching historical behaviour when DataDir is ".").
func Default() Config {
	return Config{
		Addr:                        DefaultAddr,
		StoreDSN:                    DefaultStoreDSN,
		DataDir:                     ".",
		LogLevel:                    DefaultLogLevel,
		JobsRetentionDays:           DefaultJobsRetentionDays,
		UpdateCheckIntervalMinutes:  DefaultUpdateCheckIntervalMinutes,
		PlutoAllowDownload:          true,
		TrivyAllowDownload:          true,
		SessionTTL:                  DefaultSessionTTL,
		RedisKeyPrefix:              DefaultRedisKeyPrefix,
		RedisPingTimeout:            DefaultRedisPingTimeout,
		MetricsHistoryRetentionDays: DefaultMetricsHistoryRetentionDays,
	}
}

// FromEnv returns Default() with environment overrides applied, normalized.
func FromEnv() Config {
	cfg := Default()
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_ADDR")); v != "" {
		cfg.Addr = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_DNS_ADDR")); v != "" {
		cfg.DNSAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_DNS_UPSTREAM")); v != "" {
		cfg.DNSUpstream = nil
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				cfg.DNSUpstream = append(cfg.DNSUpstream, p)
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_DNS_ALLOW")); v != "" {
		cfg.DNSAllow = nil
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				cfg.DNSAllow = append(cfg.DNSAllow, p)
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_DNS_TSIG")); v != "" {
		cfg.DNSTSIG = nil
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				cfg.DNSTSIG = append(cfg.DNSTSIG, p)
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_EXTERNAL_DNS_TOKEN")); v != "" {
		cfg.ExternalDNSToken = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_INGRESS_ADDR")); v != "" {
		cfg.IngressAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_INGRESS_TLS_CERT_FILE")); v != "" {
		cfg.IngressTLSCertFile = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_INGRESS_TLS_KEY_FILE")); v != "" {
		cfg.IngressTLSKeyFile = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_TLS_CERT_FILE")); v != "" {
		cfg.TLSCertFile = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_TLS_KEY_FILE")); v != "" {
		cfg.TLSKeyFile = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_STORE")); v != "" {
		cfg.StoreDSN = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_REDIS_URL")); v != "" {
		cfg.RedisURL = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_REDIS_KEY_PREFIX")); v != "" {
		cfg.RedisKeyPrefix = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_REDIS_PING_TIMEOUT")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.RedisPingTimeout = d
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_SESSION_TTL")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.SessionTTL = d
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_DATA_DIR")); v != "" {
		cfg.DataDir = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_LOG_LEVEL")); v != "" {
		cfg.LogLevel = v
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_JOBS_RETENTION_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.JobsRetentionDays = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_UPDATE_CHECK_INTERVAL_MINUTES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && ValidUpdateCheckInterval(n) {
			cfg.UpdateCheckIntervalMinutes = n
		}
	}
	cfg.PlutoBinPath = strings.TrimSpace(os.Getenv("HARBORMASTER_PLUTO_BIN"))
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_PLUTO_NO_DOWNLOAD")); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no":
			// explicit enable; keep default
		default:
			cfg.PlutoAllowDownload = false
		}
	}
	cfg.TrivyBinPath = strings.TrimSpace(os.Getenv("HARBORMASTER_TRIVY_BIN"))
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_TRIVY_NO_DOWNLOAD")); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no":
			// explicit enable; keep default
		default:
			cfg.TrivyAllowDownload = false
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_TOKEN")); v != "" {
		cfg.AuthToken = v
	}
	cfg.AuthUsername = strings.TrimSpace(os.Getenv("HARBORMASTER_AUTH_USERNAME"))
	cfg.AuthPassword = os.Getenv("HARBORMASTER_AUTH_PASSWORD")
	cfg.AuthEmail = strings.TrimSpace(os.Getenv("HARBORMASTER_AUTH_EMAIL"))
	cfg.QuartermasterKey = strings.TrimSpace(os.Getenv("HARBORMASTER_QUARTERMASTER_KEY"))
	cfg.QuartermasterKeyFile = strings.TrimSpace(os.Getenv("HARBORMASTER_QUARTERMASTER_KEY_FILE"))
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_SSH_INSECURE_HOSTKEY")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.InsecureSSHHostKey = parsed
		}
	}
	cfg.OIDCIssuerURL = strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_ISSUER_URL"))
	cfg.OIDCClientID = strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_CLIENT_ID"))
	cfg.OIDCClientSecret = os.Getenv("HARBORMASTER_OIDC_CLIENT_SECRET")
	cfg.OIDCRedirectURL = strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_REDIRECT_URL"))
	if v := parseListEnv(os.Getenv("HARBORMASTER_OIDC_SCOPES")); len(v) > 0 {
		cfg.OIDCScopes = v
	}
	cfg.OIDCGroupsClaim = strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_GROUPS_CLAIM"))
	cfg.OIDCPrompt = strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_PROMPT"))
	cfg.OIDCUsernameClaim = strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_USERNAME_CLAIM"))
	if raw := strings.TrimSpace(os.Getenv("HARBORMASTER_GROUP_MAPPINGS_JSON")); raw != "" {
		var mappings []GroupMapping
		if err := json.Unmarshal([]byte(raw), &mappings); err == nil {
			cfg.GroupMappings = mappings
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_OIDC_REQUIRE_MAPPED_ROLE")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.OIDCRequireMappedRole = parsed
		}
	}
	cfg.LDAPURL = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_URL"))
	cfg.LDAPBindDN = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_BIND_DN"))
	cfg.LDAPBindPassword = os.Getenv("HARBORMASTER_LDAP_BIND_PASSWORD")
	cfg.LDAPBaseDN = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_BASE_DN"))
	cfg.LDAPUserFilter = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_USER_FILTER"))
	cfg.LDAPUsernameAttr = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_USERNAME_ATTR"))
	cfg.LDAPEmailAttr = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_EMAIL_ATTR"))
	cfg.LDAPGroupAttr = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_GROUP_ATTR"))
	cfg.LDAPGroupBaseDN = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_GROUP_BASE_DN"))
	cfg.LDAPGroupFilter = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_GROUP_FILTER"))
	cfg.LDAPGroupNameAttr = strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_GROUP_NAME_ATTR"))
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_USE_STARTTLS")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.LDAPUseStartTLS = parsed
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_INSECURE_SKIP_VERIFY")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.LDAPInsecureSkipVerify = parsed
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_LDAP_REQUIRE_MAPPED_ROLE")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.LDAPRequireMappedRole = parsed
		}
	}
	cfg.RolesJSON = strings.TrimSpace(os.Getenv("HARBORMASTER_ROLES_JSON"))
	cfg.DefaultGroup = strings.TrimSpace(os.Getenv("HARBORMASTER_DEFAULT_GROUP"))
	cfg.TokenGroup = strings.TrimSpace(os.Getenv("HARBORMASTER_TOKEN_GROUP"))
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_NODE_AUTOSCALER_ENABLED")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.NodeAutoscalerEnabled = parsed
		}
	}
	parseAutoscalerInt := func(env string, dst *int) {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				*dst = n
			}
		}
	}
	parseAutoscalerInt("HARBORMASTER_NODE_AUTOSCALER_PENDING_THRESHOLD_MINUTES", &cfg.NodeAutoscalerPendingThresholdMinutes)
	parseAutoscalerInt("HARBORMASTER_NODE_AUTOSCALER_COOLDOWN_MINUTES", &cfg.NodeAutoscalerCooldownMinutes)
	parseAutoscalerInt("HARBORMASTER_NODE_AUTOSCALER_SCALE_UP_UTIL_PERCENT", &cfg.NodeAutoscalerScaleUpUtilizationPercent)
	parseAutoscalerInt("HARBORMASTER_NODE_AUTOSCALER_SCALE_DOWN_UTIL_PERCENT", &cfg.NodeAutoscalerScaleDownUtilizationPercent)
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_NODE_AUTOSCALER_SCALE_DOWN_ENABLED")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.NodeAutoscalerScaleDownEnabled = parsed
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_PROMETHEUS_ENABLED")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.PrometheusEnabled = parsed
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_METRICS_HISTORY_DAYS")); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed >= 0 {
			if parsed > MaxMetricsHistoryRetentionDays {
				parsed = MaxMetricsHistoryRetentionDays
			}
			cfg.MetricsHistoryRetentionDays = parsed
		}
	}
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_BARRELMEN_ENABLED")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.BarrelmenEnabled = parsed
		}
	}
	if raw := strings.TrimSpace(os.Getenv("HARBORMASTER_APP_REPOSITORIES_JSON")); raw != "" {
		var repos []model.AppRepositoryConfig
		if err := json.Unmarshal([]byte(raw), &repos); err == nil {
			cfg.AppRepositories = repos
		}
	}
	cfg.ImageRegistryMirror = strings.TrimSpace(os.Getenv("HARBORMASTER_IMAGE_REGISTRY_MIRROR"))
	cfg.DefaultKubeVIPImage = strings.TrimSpace(os.Getenv("HARBORMASTER_DEFAULT_KUBEVIP_IMAGE"))
	if raw := strings.TrimSpace(os.Getenv("HARBORMASTER_HELM_REPOS_JSON")); raw != "" {
		var overrides map[string]string
		if err := json.Unmarshal([]byte(raw), &overrides); err == nil {
			cfg.HelmRepoOverrides = overrides
		}
	}
	cfg.Normalize()
	return cfg
}

// parseListEnv splits a comma- and/or whitespace-separated env value.
func parseListEnv(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ValidUpdateCheckInterval reports whether minutes is an allowed
// automatic update-check cadence (0 = off, 30, or 60).
func ValidUpdateCheckInterval(minutes int) bool {
	switch minutes {
	case 0, 30, 60:
		return true
	}
	return false
}

// Normalize fills derived paths and resolves a relative file store DSN
// against DataDir. URL DSNs (postgres://, mysql://) pass through unchanged.
func (c *Config) Normalize() {
	if strings.TrimSpace(c.DataDir) == "" {
		c.DataDir = "."
	}
	if c.JobsRetentionDays < 0 {
		c.JobsRetentionDays = 0
	}
	if !ValidUpdateCheckInterval(c.UpdateCheckIntervalMinutes) {
		c.UpdateCheckIntervalMinutes = DefaultUpdateCheckIntervalMinutes
	}
	// Derived dirs are always recomputed from DataDir: no flag/env
	// sets them directly, and fill-if-empty would freeze the values
	// FromEnv normalized against the pre-flag DataDir ("." default),
	// so a later --data-dir would silently keep relative paths.
	c.AppsDir = filepath.Join(c.DataDir, "apps")
	c.KubeconfigsDir = filepath.Join(c.DataDir, "kubeconfigs")
	c.DrydocksDir = filepath.Join(c.DataDir, "plugins", "drydocks")
	c.BarrelmenDir = filepath.Join(c.DataDir, "plugins", "barrelmen")
	c.StoreDSN = ResolveStoreDSN(c.DataDir, c.StoreDSN)
	if len(c.OIDCScopes) == 0 {
		c.OIDCScopes = []string{"openid", "profile", "email"}
	}
	if strings.TrimSpace(c.OIDCGroupsClaim) == "" {
		c.OIDCGroupsClaim = "groups"
	}
	if strings.TrimSpace(c.OIDCUsernameClaim) == "" {
		c.OIDCUsernameClaim = "preferred_username"
	}
	if strings.TrimSpace(c.TokenGroup) == "" {
		c.TokenGroup = "admin"
	}
	if strings.TrimSpace(c.DefaultGroup) == "" {
		c.DefaultGroup = "user"
	}
	if strings.TrimSpace(c.LDAPUserFilter) == "" {
		c.LDAPUserFilter = "(|(uid=%s)(mail=%s)(sAMAccountName=%s))"
	}
	if strings.TrimSpace(c.LDAPUsernameAttr) == "" {
		c.LDAPUsernameAttr = "uid"
	}
	if strings.TrimSpace(c.LDAPEmailAttr) == "" {
		c.LDAPEmailAttr = "mail"
	}
	if strings.TrimSpace(c.LDAPGroupAttr) == "" {
		c.LDAPGroupAttr = "memberOf"
	}
	if strings.TrimSpace(c.LDAPGroupNameAttr) == "" {
		c.LDAPGroupNameAttr = "cn"
	}
	if strings.TrimSpace(c.LDAPGroupBaseDN) != "" && strings.TrimSpace(c.LDAPGroupFilter) == "" {
		c.LDAPGroupFilter = "(member=%s)"
	}
}

// OIDCEnabled reports whether an external OIDC provider is configured.
func (c Config) OIDCEnabled() bool {
	return strings.TrimSpace(c.OIDCIssuerURL) != "" && strings.TrimSpace(c.OIDCClientID) != ""
}

// LDAPURLs returns the configured LDAP server URLs (comma/space split).
func (c Config) LDAPURLs() []string {
	return parseListEnv(c.LDAPURL)
}

// LDAPEnabled reports whether an LDAP directory is configured.
func (c Config) LDAPEnabled() bool {
	return len(c.LDAPURLs()) > 0 && strings.TrimSpace(c.LDAPBaseDN) != ""
}

// ValidateLDAP rejects partial or malformed LDAP configuration.
func (c Config) ValidateLDAP() error {
	urls := c.LDAPURLs()
	baseDN := strings.TrimSpace(c.LDAPBaseDN)
	if len(urls) == 0 && baseDN == "" {
		return nil
	}
	if len(urls) == 0 || baseDN == "" {
		return fmt.Errorf("LDAP is partially configured: set both HARBORMASTER_LDAP_URL and HARBORMASTER_LDAP_BASE_DN")
	}
	for _, raw := range urls {
		parsed, err := parseLDAPURL(raw)
		if err != nil {
			return err
		}
		_ = parsed
	}
	filter := c.LDAPUserFilter
	if strings.TrimSpace(filter) == "" {
		filter = "(|(uid=%s)(mail=%s)(sAMAccountName=%s))"
	}
	if !strings.Contains(filter, "%s") {
		return fmt.Errorf("HARBORMASTER_LDAP_USER_FILTER must contain a %%s placeholder for the login identifier")
	}
	if strings.TrimSpace(c.LDAPGroupBaseDN) != "" {
		groupFilter := strings.TrimSpace(c.LDAPGroupFilter)
		if groupFilter == "" {
			groupFilter = "(member=%s)"
		}
		if !strings.Contains(groupFilter, "%s") {
			return fmt.Errorf("HARBORMASTER_LDAP_GROUP_FILTER must contain a %%s placeholder for the user DN")
		}
	}
	return nil
}

func parseLDAPURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "ldap://") && !strings.HasPrefix(lower, "ldaps://") {
		return "", fmt.Errorf("LDAP URL %q must start with ldap:// or ldaps://", raw)
	}
	rest := u[strings.Index(u, "://")+3:]
	host := rest
	if idx := strings.IndexAny(host, "/?#"); idx >= 0 {
		host = host[:idx]
	}
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:]
	}
	if strings.TrimSpace(host) == "" {
		return "", fmt.Errorf("LDAP URL %q has no host", raw)
	}
	return u, nil
}

// ValidateOIDC rejects partial OIDC configuration.
func (c Config) ValidateOIDC() error {
	issuer := strings.TrimSpace(c.OIDCIssuerURL) != ""
	client := strings.TrimSpace(c.OIDCClientID) != ""
	if issuer != client {
		return fmt.Errorf("OIDC is partially configured: set both HARBORMASTER_OIDC_ISSUER_URL and HARBORMASTER_OIDC_CLIENT_ID")
	}
	return nil
}

// MinExternalDNSTokenLen is the minimum length accepted for a literal
// ExternalDNS webhook token. The token is a path segment (it can leak via
// access logs and proxies), so a short one is brute-forceable.
const MinExternalDNSTokenLen = 32

// ValidateExternalDNSToken checks a literal webhook token's strength. A
// Quartermaster reference ("qm:<id>") is skipped here - its secret lives in
// the vault - and an empty token means the webhook is disabled.
func ValidateExternalDNSToken(token string) error {
	t := strings.TrimSpace(token)
	if t == "" || strings.HasPrefix(t, "qm:") {
		return nil
	}
	if len(t) < MinExternalDNSTokenLen {
		return fmt.Errorf("ExternalDNS token must be at least %d characters (it is a URL path segment; use a long random value or a Quartermaster reference)", MinExternalDNSTokenLen)
	}
	return nil
}

// ResolveStoreDSN resolves dsn against dataDir when it is a plain relative
// file path; URL DSNs are returned unchanged (a relative file:// path is
// converted to a plain path under dataDir).
func ResolveStoreDSN(dataDir, dsn string) string {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return filepath.Join(dataDir, defaultJSONStore)
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "file://") {
		p := strings.TrimSpace(trimmed[len("file://"):])
		if p == "" {
			return filepath.Join(dataDir, defaultJSONStore)
		}
		if !filepath.IsAbs(p) {
			return filepath.Join(dataDir, p)
		}
		return p
	}
	if strings.Contains(trimmed, "://") {
		return trimmed
	}
	if filepath.IsAbs(trimmed) {
		return trimmed
	}
	// Idempotent: a path already resolved against dataDir (e.g. persisted
	// settings re-applied at startup, then Normalize runs again) must not
	// be joined a second time.
	joined := filepath.Join(dataDir, trimmed)
	if trimmed == joined || strings.HasPrefix(trimmed, dataDir+string(filepath.Separator)) {
		return trimmed
	}
	return joined
}

// AuthEnabled reports whether any credential is configured.
func (c Config) AuthEnabled() bool {
	return strings.TrimSpace(c.AuthToken) != "" ||
		(strings.TrimSpace(c.AuthUsername) != "" && c.AuthPassword != "") ||
		c.OIDCEnabled() ||
		c.LDAPEnabled()
}

// IsLoopbackAddr reports whether Addr binds only to a loopback interface.
func (c Config) IsLoopbackAddr() bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(c.Addr))
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
