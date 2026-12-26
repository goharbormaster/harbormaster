package config

import (
	"path/filepath"
	"testing"
)

func TestNormalizeResolvesPathsAgainstDataDir(t *testing.T) {
	cfg := Config{DataDir: "/var/lib/km", StoreDSN: "harbormaster.db"}
	cfg.Normalize()

	if want := filepath.Join("/var/lib/km", "apps"); cfg.AppsDir != want {
		t.Errorf("AppsDir = %q, want %q", cfg.AppsDir, want)
	}
	if want := filepath.Join("/var/lib/km", "kubeconfigs"); cfg.KubeconfigsDir != want {
		t.Errorf("KubeconfigsDir = %q, want %q", cfg.KubeconfigsDir, want)
	}
	if want := filepath.Join("/var/lib/km", "plugins", "drydocks"); cfg.DrydocksDir != want {
		t.Errorf("DrydocksDir = %q, want %q", cfg.DrydocksDir, want)
	}
	if want := filepath.Join("/var/lib/km", "harbormaster.db"); cfg.StoreDSN != want {
		t.Errorf("StoreDSN = %q, want %q", cfg.StoreDSN, want)
	}
}

func TestNormalizeDefaultStoreDSN(t *testing.T) {
	cfg := Config{DataDir: "/data"}
	cfg.Normalize()
	if want := filepath.Join("/data", "clusters.json"); cfg.StoreDSN != want {
		t.Errorf("empty DSN should default to %q, got %q", want, cfg.StoreDSN)
	}
}

func TestResolveStoreDSNPassesURLsThrough(t *testing.T) {
	absPath := filepath.Join(t.TempDir(), "store.json")
	for _, dsn := range []string{
		"postgres://user:pass@db:5432/km",
		"mysql://user:pass@db:3306/km",
		absPath,
	} {
		if got := ResolveStoreDSN("/data", dsn); got != dsn {
			t.Errorf("ResolveStoreDSN(%q) = %q, want unchanged", dsn, got)
		}
	}
	if got, want := ResolveStoreDSN("/data", "file://rel.json"), filepath.Join("/data", "rel.json"); got != want {
		t.Errorf("file:// relative = %q, want %q", got, want)
	}
}

func TestNormalizeDotDataDirMatchesHistoricalPaths(t *testing.T) {
	cfg := Default()
	cfg.Normalize()
	// filepath.Join(".", "apps") == "apps": unchanged behaviour in repo root.
	if cfg.AppsDir != "apps" || cfg.KubeconfigsDir != "kubeconfigs" || cfg.StoreDSN != "harbormaster.db" {
		t.Errorf("dot data dir paths changed: %+v", cfg)
	}
}

func TestAuthEnabledAndLoopback(t *testing.T) {
	if (Config{}).AuthEnabled() {
		t.Error("no credentials must mean auth disabled")
	}
	if !(Config{AuthToken: "t"}).AuthEnabled() {
		t.Error("token must enable auth")
	}
	if !(Config{AuthUsername: "u", AuthPassword: "p"}).AuthEnabled() {
		t.Error("username+password must enable auth")
	}
	if (Config{AuthUsername: "u"}).AuthEnabled() {
		t.Error("username without password must not enable auth")
	}

	loopback := []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"}
	for _, addr := range loopback {
		if !(Config{Addr: addr}).IsLoopbackAddr() {
			t.Errorf("%s should be loopback", addr)
		}
	}
	for _, addr := range []string{":8080", "0.0.0.0:8080", "192.168.1.5:8080"} {
		if (Config{Addr: addr}).IsLoopbackAddr() {
			t.Errorf("%s should not be loopback", addr)
		}
	}
}

func TestFromEnvOverrides(t *testing.T) {
	t.Setenv("HARBORMASTER_ADDR", "127.0.0.1:19090")
	t.Setenv("HARBORMASTER_DATA_DIR", "/env/data")
	t.Setenv("HARBORMASTER_TOKEN", "secret-token")
	t.Setenv("HARBORMASTER_SSH_INSECURE_HOSTKEY", "true")

	cfg := FromEnv()
	if cfg.Addr != "127.0.0.1:19090" {
		t.Errorf("addr from env = %q", cfg.Addr)
	}
	if cfg.DataDir != "/env/data" || cfg.AppsDir != filepath.Join("/env/data", "apps") {
		t.Errorf("data dir from env not applied: %+v", cfg)
	}
	if !cfg.AuthEnabled() || cfg.AuthToken != "secret-token" {
		t.Errorf("token from env not applied")
	}
	if !cfg.InsecureSSHHostKey {
		t.Error("insecure hostkey env not parsed")
	}
}

func TestFromEnvOIDCAndRBAC(t *testing.T) {
	t.Setenv("HARBORMASTER_OIDC_ISSUER_URL", "https://idp.example.com/realms/harbormaster")
	t.Setenv("HARBORMASTER_OIDC_CLIENT_ID", "km-web")
	t.Setenv("HARBORMASTER_OIDC_CLIENT_SECRET", "shh")
	t.Setenv("HARBORMASTER_OIDC_SCOPES", "openid, profile email")
	t.Setenv("HARBORMASTER_OIDC_GROUPS_CLAIM", "realm_groups")
	t.Setenv("HARBORMASTER_GROUP_MAPPINGS_JSON", `[{"external":"kc-admins","local":"admin"}]`)
	t.Setenv("HARBORMASTER_ROLES_JSON", `{"auditor":["clusters:read"]}`)
	t.Setenv("HARBORMASTER_DEFAULT_GROUP", "viewers")
	t.Setenv("HARBORMASTER_TOKEN_GROUP", "operators")

	cfg := FromEnv()
	if !cfg.OIDCEnabled() || !cfg.AuthEnabled() {
		t.Error("OIDC should enable auth")
	}
	if cfg.OIDCClientID != "km-web" || cfg.OIDCClientSecret != "shh" {
		t.Errorf("OIDC client config not parsed: %+v", cfg)
	}
	if len(cfg.OIDCScopes) != 3 || cfg.OIDCScopes[2] != "email" {
		t.Errorf("scopes = %v", cfg.OIDCScopes)
	}
	if cfg.OIDCGroupsClaim != "realm_groups" {
		t.Errorf("groups claim = %q", cfg.OIDCGroupsClaim)
	}
	if len(cfg.GroupMappings) != 1 || cfg.GroupMappings[0].External != "kc-admins" || cfg.GroupMappings[0].Local != "admin" {
		t.Errorf("group mappings = %v", cfg.GroupMappings)
	}
	if cfg.RolesJSON == "" {
		t.Error("roles JSON env not captured")
	}
	if cfg.DefaultGroup != "viewers" || cfg.TokenGroup != "operators" {
		t.Errorf("groups = default:%q token:%q", cfg.DefaultGroup, cfg.TokenGroup)
	}
	if err := cfg.ValidateOIDC(); err != nil {
		t.Errorf("complete OIDC config should validate: %v", err)
	}
}

func TestOIDCDefaultsAndPartialValidation(t *testing.T) {
	cfg := Config{}
	cfg.Normalize()
	if cfg.OIDCGroupsClaim != "groups" {
		t.Errorf("default groups claim = %q", cfg.OIDCGroupsClaim)
	}
	if len(cfg.OIDCScopes) == 0 || cfg.OIDCScopes[0] != "openid" {
		t.Errorf("default scopes = %v", cfg.OIDCScopes)
	}
	if cfg.TokenGroup != "admin" || cfg.DefaultGroup != "user" {
		t.Errorf("default groups = token:%q default:%q", cfg.TokenGroup, cfg.DefaultGroup)
	}
	if cfg.OIDCEnabled() {
		t.Error("empty OIDC config must not be enabled")
	}
	partial := Config{OIDCIssuerURL: "https://idp.example.com"}
	if err := partial.ValidateOIDC(); err == nil {
		t.Error("issuer without client ID must fail validation")
	}
	partial2 := Config{OIDCClientID: "km"}
	if err := partial2.ValidateOIDC(); err == nil {
		t.Error("client ID without issuer must fail validation")
	}
}

func TestLDAPValidationAndDefaults(t *testing.T) {
	// Unconfigured is valid and disabled.
	cfg := Config{}
	if cfg.LDAPEnabled() || cfg.AuthEnabled() {
		t.Error("empty LDAP config must be disabled")
	}
	if err := cfg.ValidateLDAP(); err != nil {
		t.Errorf("empty LDAP config must validate: %v", err)
	}

	// Partial config (URL without base DN and vice versa) is rejected.
	partial := Config{LDAPURL: "ldap://ldap.example.com"}
	if err := partial.ValidateLDAP(); err == nil {
		t.Error("LDAP URL without base DN must fail validation")
	}
	if partial.LDAPEnabled() {
		t.Error("partial LDAP must not be enabled")
	}
	partial2 := Config{LDAPBaseDN: "dc=example,dc=com"}
	if err := partial2.ValidateLDAP(); err == nil {
		t.Error("LDAP base DN without URL must fail validation")
	}

	// Bad scheme rejected; good ldaps config enables auth.
	bad := Config{LDAPURL: "http://ldap.example.com", LDAPBaseDN: "dc=example,dc=com"}
	if err := bad.ValidateLDAP(); err == nil {
		t.Error("non-ldap scheme must fail validation")
	}
	good := Config{LDAPURL: "ldaps://ldap.example.com:636, ldap://backup.example.com", LDAPBaseDN: "dc=example,dc=com"}
	if err := good.ValidateLDAP(); err != nil {
		t.Errorf("valid LDAP config rejected: %v", err)
	}
	if !good.LDAPEnabled() || !good.AuthEnabled() {
		t.Error("configured LDAP must enable auth")
	}
	if urls := good.LDAPURLs(); len(urls) != 2 {
		t.Errorf("LDAPURLs = %v, want 2 failover URLs", urls)
	}

	// Filter without %s placeholder rejected.
	noPlaceholder := Config{
		LDAPURL: "ldap://ldap.example.com", LDAPBaseDN: "dc=example,dc=com",
		LDAPUserFilter: "(uid=static)",
	}
	if err := noPlaceholder.ValidateLDAP(); err == nil {
		t.Errorf("user filter without %%s placeholder must fail validation")
	}

	// Normalize fills directory defaults.
	normalized := Config{LDAPURL: "ldap://ldap.example.com", LDAPBaseDN: "dc=example,dc=com", LDAPGroupBaseDN: "ou=groups,dc=example,dc=com"}
	normalized.Normalize()
	if normalized.LDAPUserFilter != "(|(uid=%s)(mail=%s)(sAMAccountName=%s))" {
		t.Errorf("default user filter = %q", normalized.LDAPUserFilter)
	}
	if normalized.LDAPUsernameAttr != "uid" || normalized.LDAPEmailAttr != "mail" || normalized.LDAPGroupAttr != "memberOf" || normalized.LDAPGroupNameAttr != "cn" {
		t.Errorf("attribute defaults not filled: %+v", normalized)
	}
	if normalized.LDAPGroupFilter != "(member=%s)" {
		t.Errorf("default group filter = %q", normalized.LDAPGroupFilter)
	}
}

func TestMetricsHistoryRetentionEnvIsClamped(t *testing.T) {
	t.Setenv("HARBORMASTER_METRICS_HISTORY_DAYS", "1000")
	if got := FromEnv().MetricsHistoryRetentionDays; got != MaxMetricsHistoryRetentionDays {
		t.Errorf("MetricsHistoryRetentionDays = %d, want clamp to %d", got, MaxMetricsHistoryRetentionDays)
	}
	t.Setenv("HARBORMASTER_METRICS_HISTORY_DAYS", "0")
	if got := FromEnv().MetricsHistoryRetentionDays; got != 0 {
		t.Errorf("MetricsHistoryRetentionDays = %d, want 0 (disabled)", got)
	}
	t.Setenv("HARBORMASTER_METRICS_HISTORY_DAYS", "-5")
	if got := FromEnv().MetricsHistoryRetentionDays; got != DefaultMetricsHistoryRetentionDays {
		t.Errorf("MetricsHistoryRetentionDays = %d, want default %d for negative env", got, DefaultMetricsHistoryRetentionDays)
	}
}
