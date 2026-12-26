package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func TestLoadMissingReturnsDefaults(t *testing.T) {
	st, exists, err := Load(filepath.Join(t.TempDir(), "nope", "settings.json"))
	if err != nil || exists {
		t.Fatalf("exists=%v err=%v", exists, err)
	}
	if st.Version != CurrentVersion || st.Server.LogLevel != "info" || st.Auth.TokenGroup != "admin" || st.Auth.DefaultGroup != "user" {
		t.Errorf("unexpected defaults: %+v", st)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "settings.json")
	want := Default()
	want.Server.Addr = "127.0.0.1:8080"
	want.Auth.GroupMappings = []config.GroupMapping{{External: "kc-admins", Local: "admin"}}
	want.OIDC.IssuerURL = "https://idp.example.com"
	want.OIDC.ClientID = "km-web"
	want.OIDC.ClientSecret = "sekret"

	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists {
		t.Fatalf("load: exists=%v err=%v", exists, err)
	}
	if got.Server.Addr != want.Server.Addr || got.OIDC.ClientSecret != "sekret" {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if len(got.Auth.GroupMappings) != 1 || got.Auth.GroupMappings[0].Local != "admin" {
		t.Errorf("group mappings mismatch: %v", got.Auth.GroupMappings)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"oidc"`) {
		t.Errorf("saved file missing oidc section: %s", raw)
	}
}

func TestApplyToConfigOverridesNonEmptyOnly(t *testing.T) {
	cfg := config.Config{
		Addr: "127.0.0.1:8080", LogLevel: "warn", TokenGroup: "admin",
		OIDCIssuerURL: "https://old.example.com", OIDCClientSecret: "old-secret",
		GroupMappings: []config.GroupMapping{{External: "x", Local: "y"}},
		TLSCertFile:   "flag.crt", TLSKeyFile: "flag.key",
	}
	st := Default()
	st.Server.LogLevel = "debug"
	st.Auth.TokenGroup = "operators"
	st.OIDC.IssuerURL = "https://new.example.com"
	st.OIDC.ClientSecret = RedactedSecret // sentinel: keep existing
	st.ApplyToConfig(&cfg)

	if cfg.LogLevel != "debug" || cfg.TokenGroup != "operators" {
		t.Errorf("overrides not applied: %+v", cfg)
	}
	if cfg.Addr != "127.0.0.1:8080" {
		t.Errorf("empty addr must keep existing, got %q", cfg.Addr)
	}
	// Empty TLS settings must not clear a --tls-cert/--tls-key (or env)
	// configuration; non-empty ones override it.
	if cfg.TLSCertFile != "flag.crt" || cfg.TLSKeyFile != "flag.key" {
		t.Errorf("empty TLS settings must keep existing, got %q/%q", cfg.TLSCertFile, cfg.TLSKeyFile)
	}
	st.Server.TLSCertFile = "imported.crt"
	st.Server.TLSKeyFile = "imported.key"
	st.ApplyToConfig(&cfg)
	if cfg.TLSCertFile != "imported.crt" || cfg.TLSKeyFile != "imported.key" {
		t.Errorf("TLS settings not overridden: %q/%q", cfg.TLSCertFile, cfg.TLSKeyFile)
	}
	if cfg.OIDCClientSecret != "old-secret" {
		t.Errorf("sentinel secret must not overwrite, got %q", cfg.OIDCClientSecret)
	}
	if cfg.OIDCIssuerURL != "https://new.example.com" {
		t.Errorf("OIDC issuer not overridden: %q", cfg.OIDCIssuerURL)
	}
	if len(cfg.GroupMappings) != 1 {
		t.Errorf("nil mappings must keep existing: %v", cfg.GroupMappings)
	}
}

func TestRedactedAndMergeSecret(t *testing.T) {
	st := Default()
	st.OIDC.ClientSecret = "real-secret"
	if got := st.Redacted().OIDC.ClientSecret; got != RedactedSecret {
		t.Errorf("redacted = %q, want sentinel", got)
	}
	if st.OIDC.ClientSecret != "real-secret" {
		t.Error("Redacted mutated the original")
	}

	incoming := Default() // empty secret
	incoming.MergeSecretFrom(st)
	if incoming.OIDC.ClientSecret != "real-secret" {
		t.Errorf("empty secret should inherit existing, got %q", incoming.OIDC.ClientSecret)
	}
	incoming.OIDC.ClientSecret = RedactedSecret
	incoming.MergeSecretFrom(st)
	if incoming.OIDC.ClientSecret != "real-secret" {
		t.Errorf("sentinel secret should inherit existing, got %q", incoming.OIDC.ClientSecret)
	}
	incoming.OIDC.ClientSecret = "new-secret"
	incoming.MergeSecretFrom(st)
	if incoming.OIDC.ClientSecret != "new-secret" {
		t.Errorf("explicit new secret must win, got %q", incoming.OIDC.ClientSecret)
	}
}

func TestFromConfigSnapshot(t *testing.T) {
	cfg := config.Config{
		Addr: ":8080", LogLevel: "debug", StoreDSN: "x.db",
		TokenGroup: "operators", OIDCIssuerURL: "https://idp", OIDCClientID: "cid", OIDCClientSecret: "s",
		InsecureSSHHostKey: true,
	}
	cfg.Normalize()
	st := FromConfig(cfg)
	if st.Server.Addr != ":8080" || st.Auth.TokenGroup != "operators" || st.OIDC.ClientSecret != "s" {
		t.Errorf("snapshot mismatch: %+v", st)
	}
}

func TestLocalUserApplyValidateAndSnapshot(t *testing.T) {
	cfg := config.Config{AuthEmail: "env@example.com", UserFirstName: "Old"}
	st := Default()
	st.LocalUser = LocalUserSettings{
		FirstName: "Ada", LastName: "Lovelace", DisplayName: "Ada L.",
		Email: "ada@example.com", Title: "Platform Engineer", Bio: "First programmer.",
	}
	st.ApplyLocalUser(&cfg)
	if cfg.UserFirstName != "Ada" || cfg.UserLastName != "Lovelace" || cfg.UserDisplayName != "Ada L." ||
		cfg.UserTitle != "Platform Engineer" || cfg.UserBio != "First programmer." {
		t.Errorf("profile fields not applied: %+v", cfg)
	}
	if cfg.AuthEmail != "ada@example.com" {
		t.Errorf("profile email should override env alias, got %q", cfg.AuthEmail)
	}
	// Empty email keeps the existing (env) alias; empty display fields clear.
	st.LocalUser.Email = ""
	st.LocalUser.FirstName = ""
	st.ApplyLocalUser(&cfg)
	if cfg.AuthEmail != "ada@example.com" {
		t.Errorf("empty profile email must keep alias, got %q", cfg.AuthEmail)
	}
	if cfg.UserFirstName != "" {
		t.Errorf("empty first name should clear (wholesale apply), got %q", cfg.UserFirstName)
	}

	if err := st.ValidateLocalUser(); err != nil {
		t.Errorf("valid profile rejected: %v", err)
	}
	bad := Default()
	bad.LocalUser.Email = "not-an-email"
	if err := bad.ValidateLocalUser(); err == nil {
		t.Error("invalid email must fail validation")
	}
	bad = Default()
	bad.LocalUser.Bio = string(make([]rune, 281))
	if err := bad.ValidateLocalUser(); err == nil {
		t.Error("over-long bio must fail validation")
	}

	snapCfg := config.Config{AuthEmail: "ada@example.com", UserFirstName: "Ada", UserDisplayName: "Ada L."}
	snap := FromConfig(snapCfg)
	if snap.LocalUser.Email != "ada@example.com" || snap.LocalUser.FirstName != "Ada" || snap.LocalUser.DisplayName != "Ada L." {
		t.Errorf("localUser snapshot mismatch: %+v", snap.LocalUser)
	}
}

func TestPluginSettingsApplyRedactAndMerge(t *testing.T) {
	st := Default()
	st.Plugins = map[string]map[string]string{
		"vmware-workstation": {
			"operationTimeoutSeconds": "42",
			"apiToken":                "tok-secret",
			"apiKey":                  "api-key-secret",
			"password":                "pw",
		},
	}
	redacted := st.Redacted()
	if got := redacted.Plugins["vmware-workstation"]["apiToken"]; got != RedactedSecret {
		t.Errorf("secret-like plugin setting not redacted: %q", got)
	}
	if got := redacted.Plugins["vmware-workstation"]["apiKey"]; got != RedactedSecret {
		t.Errorf("apiKey-like plugin setting not redacted: %q", got)
	}
	if got := redacted.Plugins["vmware-workstation"]["operationTimeoutSeconds"]; got != "42" {
		t.Errorf("non-secret plugin setting altered: %q", got)
	}
	if st.Plugins["vmware-workstation"]["apiToken"] != "tok-secret" {
		t.Error("Redacted mutated the original plugin settings")
	}

	// Merge: sentinel and empty secret values keep existing; explicit
	// new values win; non-secret empties mean "cleared" (dropped later
	// by ApplyPlugins via omission — here simply not refilled).
	incoming := Default()
	incoming.Plugins = map[string]map[string]string{
		"vmware-workstation": {
			"operationTimeoutSeconds": "99",
			"apiToken":                RedactedSecret,
			"apiKey":                  RedactedSecret,
			"password":                "",
		},
	}
	incoming.MergeSecretFrom(st)
	merged := incoming.Plugins["vmware-workstation"]
	if merged["apiToken"] != "tok-secret" || merged["apiKey"] != "api-key-secret" || merged["password"] != "pw" {
		t.Errorf("secret plugin settings should inherit existing: %v", merged)
	}
	if merged["operationTimeoutSeconds"] != "99" {
		t.Errorf("explicit value must win: %v", merged)
	}

	cfg := config.Config{}
	incoming.ApplyPlugins(&cfg)
	if cfg.PluginSettings["vmware-workstation"]["operationTimeoutSeconds"] != "99" {
		t.Errorf("ApplyPlugins mismatch: %+v", cfg.PluginSettings)
	}
	// Snapshot carries plugin settings from config.
	if got := FromConfig(cfg).Plugins["vmware-workstation"]["apiToken"]; got != "tok-secret" {
		t.Errorf("FromConfig plugin settings mismatch: %q", got)
	}
	// Empty incoming map leaves runtime config untouched.
	empty := config.Config{PluginSettings: map[string]map[string]string{"x": {"k": "v"}}}
	Default().ApplyPlugins(&empty)
	if empty.PluginSettings["x"]["k"] != "v" {
		t.Error("empty plugins section must not clear runtime plugin settings")
	}
}

func TestLDAPApplyRedactAndMerge(t *testing.T) {
	st := Default()
	st.LDAP.URL = "ldaps://ldap.example.com:636"
	st.LDAP.BindDN = "cn=readonly,dc=example,dc=com"
	st.LDAP.BindPassword = "bind-secret"
	st.LDAP.BaseDN = "dc=example,dc=com"
	st.LDAP.UseStartTLS = true
	st.LDAP.RequireMappedRole = true

	if got := st.Redacted().LDAP.BindPassword; got != RedactedSecret {
		t.Errorf("redacted bind password = %q, want sentinel", got)
	}

	cfg := config.Config{LDAPBindPassword: "env-secret"}
	st.ApplyLDAP(&cfg)
	if cfg.LDAPURL != "ldaps://ldap.example.com:636" || cfg.LDAPBaseDN != "dc=example,dc=com" {
		t.Errorf("LDAP fields not applied: %+v", cfg)
	}
	if cfg.LDAPBindPassword != "bind-secret" || !cfg.LDAPUseStartTLS || !cfg.LDAPRequireMappedRole {
		t.Errorf("LDAP secret/toggles not applied: %+v", cfg)
	}
	if cfg.LDAPUserFilter != st.LDAP.UserFilter || cfg.LDAPUserFilter == "" {
		t.Errorf("default user filter not applied: %q", cfg.LDAPUserFilter)
	}

	// Sentinel and empty submissions keep the existing bind password.
	incoming := Default()
	incoming.LDAP.BindPassword = RedactedSecret
	incoming.MergeSecretFrom(st)
	if incoming.LDAP.BindPassword != "bind-secret" {
		t.Errorf("sentinel bind password should inherit existing, got %q", incoming.LDAP.BindPassword)
	}

	// Snapshot round-trips env-provided LDAP config.
	snapCfg := config.Config{
		LDAPURL: "ldap://ldap.example.com", LDAPBaseDN: "dc=example,dc=com",
		LDAPBindDN: "cn=svc,dc=example,dc=com", LDAPBindPassword: "pw",
		LDAPInsecureSkipVerify: true,
	}
	snapCfg.Normalize()
	snap := FromConfig(snapCfg)
	if snap.LDAP.URL != "ldap://ldap.example.com" || snap.LDAP.BindPassword != "pw" || !snap.LDAP.InsecureSkipVerify {
		t.Errorf("LDAP snapshot mismatch: %+v", snap.LDAP)
	}
	if snap.LDAP.UserFilter == "" || snap.LDAP.UsernameAttr != "uid" {
		t.Errorf("LDAP snapshot defaults missing: %+v", snap.LDAP)
	}
}

func TestRepositoriesApplyAndSnapshot(t *testing.T) {
	cfg := config.Config{HelmRepoOverrides: map[string]string{"argo": "https://mirror.example.com/argo", "grafana": "https://mirror.example.com/grafana"}}
	st := FromConfig(cfg)
	if len(st.Repositories.HelmRepositories) != 2 || st.Repositories.HelmRepositories[0].Name != "argo" {
		t.Fatalf("snapshot repos not sorted/complete: %+v", st.Repositories)
	}

	target := config.Config{}
	incoming := Default()
	incoming.Repositories.HelmRepositories = []HelmRepoSetting{
		{Name: "argo", URL: "https://harbor.local/argo"},
		{Name: "", URL: "https://ignored.example.com"},
		{Name: "no-url", URL: ""},
	}
	incoming.Repositories.ImageRegistryMirror = "harbor.local/proxy"
	incoming.Repositories.DefaultKubeVIPImage = "ghcr.io/kube-vip/kube-vip:v0.9.0"
	incoming.ApplyRepositories(&target)
	if target.HelmRepoOverrides["argo"] != "https://harbor.local/argo" || len(target.HelmRepoOverrides) != 1 {
		t.Errorf("overrides = %v, want only argo", target.HelmRepoOverrides)
	}
	if target.ImageRegistryMirror != "harbor.local/proxy" || target.DefaultKubeVIPImage != "ghcr.io/kube-vip/kube-vip:v0.9.0" {
		t.Errorf("mirror/kubevip not applied: %+v", target)
	}
}

func TestUpdatesApplyValidateAndSnapshot(t *testing.T) {
	if got := Default().Updates.CheckIntervalMinutes; got != config.DefaultUpdateCheckIntervalMinutes {
		t.Errorf("default interval = %d, want %d", got, config.DefaultUpdateCheckIntervalMinutes)
	}
	for _, ok := range []int{0, 30, 60} {
		st := Default()
		st.Updates.CheckIntervalMinutes = ok
		if err := st.ValidateUpdates(); err != nil {
			t.Errorf("interval %d must validate: %v", ok, err)
		}
		target := config.Config{}
		st.ApplyUpdates(&target)
		if target.UpdateCheckIntervalMinutes != ok {
			t.Errorf("applied interval = %d, want %d", target.UpdateCheckIntervalMinutes, ok)
		}
	}
	for _, bad := range []int{-1, 1, 15, 45, 120} {
		st := Default()
		st.Updates.CheckIntervalMinutes = bad
		if err := st.ValidateUpdates(); err == nil {
			t.Errorf("interval %d must not validate", bad)
		}
	}
	st := FromConfig(config.Config{UpdateCheckIntervalMinutes: 60})
	if st.Updates.CheckIntervalMinutes != 60 {
		t.Errorf("snapshot interval = %d, want 60", st.Updates.CheckIntervalMinutes)
	}
}

func TestValidateNetworksDNSAddr(t *testing.T) {
	for _, ok := range []string{"", "127.0.0.1:53", ":53", "[::1]:5353"} {
		st := Default()
		st.Networks.DNSAddr = &ok
		if err := st.ValidateNetworks(); err != nil {
			t.Errorf("dnsAddr %q must validate: %v", ok, err)
		}
	}
	for _, bad := range []string{"127.0.0.1", "not an address", "127.0.0.1:99999", "127.0.0.1:abc"} {
		st := Default()
		st.Networks.DNSAddr = &bad
		if err := st.ValidateNetworks(); err == nil {
			t.Errorf("dnsAddr %q must not validate", bad)
		}
	}
}
