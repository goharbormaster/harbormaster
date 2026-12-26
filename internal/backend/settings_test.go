package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/settings"
)

func newSettingsServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	dataDir := t.TempDir()
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      dataDir,
		LogLevel:     "info",
		AuthUsername: "admin",
		AuthPassword: "s3cret",
		AuthToken:    "viewer-token",
		TokenGroup:   "user",
	})
	if err != nil {
		t.Fatal(err)
	}
	// The static token is used by these tests as a viewer; it needs
	// api:access on its group, and the live-settings test switches the
	// token to the operator group.
	for _, g := range []struct {
		name string
		role string
	}{{"user", "viewer"}, {"operator", "operator"}} {
		if _, err := srv.auth.UpdateGroup(context.Background(), g.name, auth.GroupInput{
			Roles: []string{g.role}, Permissions: []string{string(auth.PermAPIAccess)},
		}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, srv.Handler(), dataDir
}

func adminCookies(t *testing.T, handler http.Handler) []*http.Cookie {
	t.Helper()
	rec := doReq(handler, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"s3cret"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin login = %d", rec.Code)
	}
	return rec.Result().Cookies()
}

func TestSettingsPutLocalUserProfile(t *testing.T) {
	_, handler, _ := newSettingsServer(t)
	cookies := adminCookies(t, handler)

	payload := settings.Settings{
		Version: 1,
		Server:  settings.ServerSettings{Addr: "127.0.0.1:19090", LogLevel: "info"},
		Auth:    settings.AuthSettings{TokenGroup: "admin"},
		LocalUser: settings.LocalUserSettings{
			FirstName: "Ada", LastName: "Lovelace", DisplayName: "Ada L.",
			Email: "ada@example.com", Title: "Platform Engineer", Bio: "First programmer.",
		},
	}
	body, _ := json.Marshal(payload)
	rec := doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT localUser = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"displayName":"Ada L."`) {
		t.Errorf("PUT response should echo localUser: %s", rec.Body.String())
	}

	// The saver's existing session immediately reflects the profile
	// (local identities are refreshed on read).
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"displayName":"Ada L."`) ||
		!strings.Contains(rec.Body.String(), `"firstName":"Ada"`) || !strings.Contains(rec.Body.String(), `"title":"Platform Engineer"`) {
		t.Errorf("/me after profile save = %d %s", rec.Code, rec.Body.String())
	}

	// The profile email is now a working login alias for the local user.
	rec = doReq(handler, http.MethodPost, "/api/auth/login", `{"identifier":"ada@example.com","password":"s3cret"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusOK {
		t.Errorf("login via profile email = %d %s, want 200", rec.Code, rec.Body.String())
	}

	// Invalid email is rejected and not persisted.
	payload.LocalUser.Email = "not-an-email"
	body, _ = json.Marshal(payload)
	rec = doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("PUT invalid profile email = %d %s, want 400", rec.Code, rec.Body.String())
	}
}

func TestSettingsPutRejectsUnreachableLDAP(t *testing.T) {
	_, handler, dataDir := newSettingsServer(t)
	cookies := adminCookies(t, handler)

	payload := settings.Settings{
		Version: 1,
		Server:  settings.ServerSettings{Addr: "127.0.0.1:19090", LogLevel: "info"},
		Auth:    settings.AuthSettings{TokenGroup: "admin"},
		LDAP: settings.LDAPSettings{
			URL:          "ldap://127.0.0.1:1", // closed port
			BaseDN:       "dc=example,dc=com",
			UserFilter:   "(|(uid=%s)(mail=%s))",
			UsernameAttr: "uid", EmailAttr: "mail", GroupAttr: "memberOf", GroupNameAttr: "cn",
		},
	}
	body, _ := json.Marshal(payload)
	rec := doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT unreachable LDAP = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "LDAP connection check failed") {
		t.Errorf("error should explain the LDAP check: %s", rec.Body.String())
	}
	// Nothing persisted.
	if _, err := os.Stat(settings.Path(dataDir)); !os.IsNotExist(err) {
		t.Errorf("failed LDAP settings must not be persisted (stat err = %v)", err)
	}
}

func TestSettingsRequireAdminPermission(t *testing.T) {
	_, handler, _ := newSettingsServer(t)
	rec := doReq(handler, http.MethodGet, "/api/settings", "", map[string]string{"Authorization": "Bearer viewer-token"}, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "settings:read") {
		t.Errorf("viewer GET settings = %d %s, want 403 settings:read", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/settings", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated GET settings = %d, want 401", rec.Code)
	}
}

func TestSettingsPutAppliesLiveAndPersistsRedacted(t *testing.T) {
	idp := fakeOIDCSigningIssuer(t)
	_, handler, dataDir := newSettingsServer(t)
	cookies := adminCookies(t, handler)

	payload := settings.Settings{
		Version: 1,
		Server:  settings.ServerSettings{Addr: "127.0.0.1:19090", LogLevel: "debug"},
		Auth: settings.AuthSettings{
			TokenGroup:    "operator",
			GroupMappings: []config.GroupMapping{{External: "kc-root", Local: "admin"}},
		},
		OIDC: settings.OIDCSettings{
			IssuerURL: idp.URL, ClientID: "km-web", ClientSecret: "sekret",
			Scopes: []string{"openid"}, GroupsClaim: "groups",
		},
		Repositories: settings.RepositoriesSettings{
			HelmRepositories:    []settings.HelmRepoSetting{{Name: "argo", URL: "https://harbor.local/argo-helm"}},
			ImageRegistryMirror: "harbor.local/proxy",
			DefaultKubeVIPImage: "ghcr.io/kube-vip/kube-vip:v0.9.0",
		},
	}
	body, _ := json.Marshal(payload)
	rec := doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "sekret") {
		t.Errorf("secret leaked in PUT response: %s", rec.Body.String())
	}
	var resp settingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Settings.OIDC.ClientSecret != settings.RedactedSecret {
		t.Errorf("response secret = %q, want sentinel", resp.Settings.OIDC.ClientSecret)
	}
	if !containsStr(resp.RequiresRestart, "server.addr") {
		t.Errorf("requiresRestart should list server.addr, got %v", resp.RequiresRestart)
	}

	// Persisted to settings.json (with the real secret on disk).
	raw, err := os.ReadFile(settings.Path(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "sekret") || !strings.Contains(string(raw), "kc-root") {
		t.Errorf("persisted settings.json unexpected: %s", raw)
	}
	if !strings.Contains(string(raw), "harbor.local/proxy") || !strings.Contains(string(raw), "v0.9.0") {
		t.Errorf("persisted repositories settings missing: %s", raw)
	}
	if resp.Settings.Repositories.ImageRegistryMirror != "harbor.local/proxy" {
		t.Errorf("response repositories = %+v", resp.Settings.Repositories)
	}

	// Live effects: token role is now operator (can pass clusters:create
	// gate -> handler validation 400 instead of 403) and OIDC is enabled.
	rec = doReq(handler, http.MethodPost, "/api/clusters", `{}`, map[string]string{"Authorization": "Bearer viewer-token"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("after token-role change, operator register empty = %d %s, want 400 (permission granted)", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/auth/providers", "", nil, nil)
	if !strings.Contains(rec.Body.String(), `"oidcEnabled":true`) {
		t.Errorf("OIDC should be enabled after settings save: %s", rec.Body.String())
	}

	// Sentinel secret keeps the stored secret on re-save.
	payload.OIDC.ClientSecret = settings.RedactedSecret
	body, _ = json.Marshal(payload)
	rec = doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT with sentinel secret = %d %s", rec.Code, rec.Body.String())
	}
	raw, _ = os.ReadFile(settings.Path(dataDir))
	if !strings.Contains(string(raw), "sekret") {
		t.Errorf("sentinel save wiped the stored secret: %s", raw)
	}
}

func TestSettingsPutRejectsBadOIDCWithoutPersisting(t *testing.T) {
	_, handler, dataDir := newSettingsServer(t)
	cookies := adminCookies(t, handler)

	payload := settings.Settings{
		Version: 1,
		Server:  settings.ServerSettings{LogLevel: "info"},
		OIDC:    settings.OIDCSettings{IssuerURL: "http://127.0.0.1:1", ClientID: "km-web", ClientSecret: "x"},
	}
	body, _ := json.Marshal(payload)
	rec := doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT bad OIDC = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(settings.Path(dataDir)); !os.IsNotExist(err) {
		t.Errorf("failed PUT must not persist settings.json (stat err=%v)", err)
	}
	// And runtime OIDC stays disabled.
	rec = doReq(handler, http.MethodGet, "/api/auth/providers", "", nil, nil)
	if strings.Contains(rec.Body.String(), `"oidcEnabled":true`) {
		t.Error("OIDC must remain disabled after rejected save")
	}
}

func TestSettingsPutValidatesMetricHistoryRetention(t *testing.T) {
	_, handler, _ := newSettingsServer(t)
	cookies := adminCookies(t, handler)

	put := func(days int) int {
		t.Helper()
		payload := settings.Settings{
			Version: 1,
			Server:  settings.ServerSettings{LogLevel: "info"},
			Metrics: settings.MetricsSettings{HistoryRetentionDays: &days},
		}
		body, _ := json.Marshal(payload)
		rec := doReq(handler, http.MethodPut, "/api/settings", string(body),
			map[string]string{"Content-Type": "application/json"}, cookies)
		return rec.Code
	}

	// 0 (disabled) and the 90-day cap are accepted and applied live.
	if code := put(0); code != http.StatusOK {
		t.Fatalf("historyRetentionDays=0 status = %d, want 200", code)
	}
	if code := put(30); code != http.StatusOK {
		t.Fatalf("historyRetentionDays=30 status = %d, want 200", code)
	}
	if code := put(90); code != http.StatusOK {
		t.Fatalf("historyRetentionDays=90 status = %d, want 200", code)
	}
	rec := doReq(handler, http.MethodGet, "/api/settings", "", nil, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"historyRetentionDays":90`) {
		t.Errorf("GET /api/settings after save = %d %s, want historyRetentionDays 90", rec.Code, rec.Body.String())
	}
	// Out of range values are rejected.
	if code := put(91); code != http.StatusBadRequest {
		t.Errorf("historyRetentionDays=91 status = %d, want 400", code)
	}
	if code := put(-1); code != http.StatusBadRequest {
		t.Errorf("historyRetentionDays=-1 status = %d, want 400", code)
	}
}
