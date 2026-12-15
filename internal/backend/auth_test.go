package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func newAuthTestServer(t *testing.T) http.Handler {
	t.Helper()
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "admin",
		AuthPassword: "s3cret",
		AuthToken:    "test-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv.Handler()
}

func doReq(handler http.Handler, method, path, body string, headers map[string]string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAuthRequiredForAPIByDefault(t *testing.T) {
	handler := newAuthTestServer(t)

	// Unauthenticated API access is rejected.
	rec := doReq(handler, http.MethodGet, "/api/clusters", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/clusters = %d, want 401; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "authentication required") {
		t.Errorf("401 body should explain: %s", rec.Body.String())
	}

	// Public endpoints stay reachable.
	for _, path := range []string{"/healthz", "/", "/login", "/favicon.png"} {
		rec := doReq(handler, http.MethodGet, path, "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("public %s = %d, want 200", path, rec.Code)
		}
	}

	// Swagger spec is protected too.
	rec = doReq(handler, http.MethodGet, "/swagger/doc.json", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated /swagger/doc.json = %d, want 401", rec.Code)
	}
}

func TestLoginIdentifierEmailAliasAndLDAPUnavailable(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "admin",
		AuthPassword: "s3cret",
		AuthEmail:    "boss@example.com",
		LDAPURL:      "ldap://127.0.0.1:1", // closed port: unreachable
		LDAPBaseDN:   "dc=example,dc=com",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()

	// Providers advertise LDAP.
	rec := doReq(handler, http.MethodGet, "/api/auth/providers", "", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ldapEnabled":true`) {
		t.Fatalf("providers = %d %s, want ldapEnabled true", rec.Code, rec.Body.String())
	}

	// Local login via the new identifier field + email alias.
	rec = doReq(handler, http.MethodPost, "/api/auth/login", `{"identifier":"Boss@Example.com","password":"s3cret"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("email-alias login = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Errorf("email-alias login should resolve to canonical local user: %s", rec.Body.String())
	}

	// Unknown directory user with the directory down -> 503 (not 401).
	rec = doReq(handler, http.MethodPost, "/api/auth/login", `{"identifier":"jdoe@example.com","password":"pw"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("LDAP-down login = %d %s, want 503", rec.Code, rec.Body.String())
	}
}

func TestPersonalTokenFlow(t *testing.T) {
	handler := newAuthTestServer(t)

	// Anonymous cannot mint or list tokens.
	rec := doReq(handler, http.MethodPost, "/api/auth/tokens", `{"label":"cli"}`, map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous mint = %d, want 401: %s", rec.Code, rec.Body.String())
	}

	cookies := adminCookies(t, handler)

	// Mint via session cookie.
	rec = doReq(handler, http.MethodPost, "/api/auth/tokens", `{"label":"laptop cli"}`,
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint token = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Token string `json:"token"`
		ID    string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || !strings.HasPrefix(created.Token, "km_pat_") {
		t.Fatalf("mint response malformed: %s err=%v", rec.Body.String(), err)
	}

	// The token authenticates API calls as the minting identity.
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", map[string]string{"Authorization": "Bearer " + created.Token}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("token-authenticated /api/clusters = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", map[string]string{"Authorization": "Bearer " + created.Token}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"admin"`) || !strings.Contains(rec.Body.String(), `"provider":"local"`) {
		t.Fatalf("token /me = %d %s", rec.Code, rec.Body.String())
	}

	// List shows metadata only — never the plaintext or hash.
	rec = doReq(handler, http.MethodGet, "/api/auth/tokens", "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("list tokens = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, created.Token) || strings.Contains(body, `"hash"`) {
		t.Errorf("token list leaked secret material: %s", body)
	}
	if !strings.Contains(body, `"label":"laptop cli"`) {
		t.Errorf("token list missing label: %s", body)
	}

	// Survives a settings save (separate store file).
	rec = doReq(handler, http.MethodGet, "/api/settings", "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings = %d", rec.Code)
	}
	var settingsResp struct {
		Settings json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settingsResp); err != nil {
		t.Fatal(err)
	}
	rec = doReq(handler, http.MethodPut, "/api/settings", string(settingsResp.Settings),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", map[string]string{"Authorization": "Bearer " + created.Token}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("token after settings save = %d %s", rec.Code, rec.Body.String())
	}

	// Revoke kills the token; a second revoke is a 404.
	rec = doReq(handler, http.MethodDelete, "/api/auth/tokens/"+created.ID, "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", map[string]string{"Authorization": "Bearer " + created.Token}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token /api/clusters = %d, want 401", rec.Code)
	}
	rec = doReq(handler, http.MethodDelete, "/api/auth/tokens/"+created.ID, "", nil, cookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("double revoke = %d, want 404", rec.Code)
	}
}

func TestLoginFlowPasswordAndToken(t *testing.T) {
	handler := newAuthTestServer(t)

	// Wrong password.
	rec := doReq(handler, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"nope"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password login = %d, want 401", rec.Code)
	}

	// Correct password -> session cookie.
	rec = doReq(handler, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"s3cret"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("correct login = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookieName {
		t.Fatalf("login must set %s cookie, got %v", sessionCookieName, cookies)
	}
	if !cookies[0].HttpOnly {
		t.Error("session cookie must be HttpOnly")
	}

	// Cookie authenticates API + /me.
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Errorf("cookie-authenticated /api/clusters = %d, want 200", rec.Code)
	}
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Errorf("/api/auth/me = %d %s", rec.Code, rec.Body.String())
	}

	// Bearer token authenticates without a cookie.
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", map[string]string{"Authorization": "Bearer test-token"}, nil)
	if rec.Code != http.StatusOK {
		t.Errorf("token-authenticated /api/clusters = %d, want 200", rec.Code)
	}
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", map[string]string{"Authorization": "Bearer wrong"}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong token = %d, want 401", rec.Code)
	}

	// Logout revokes the session.
	rec = doReq(handler, http.MethodPost, "/api/auth/logout", "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout = %d", rec.Code)
	}
	rec = doReq(handler, http.MethodGet, "/api/clusters", "", nil, cookies)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("session after logout = %d, want 401", rec.Code)
	}
}

func TestLoginWithTokenBody(t *testing.T) {
	handler := newAuthTestServer(t)
	rec := doReq(handler, http.MethodPost, "/api/auth/login", `{"token":"test-token"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("token login = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Errorf("session from token login should authenticate, got %d", rec.Code)
	}
}

func TestSecurityHeadersPresent(t *testing.T) {
	handler := newAuthTestServer(t)
	rec := doReq(handler, http.MethodGet, "/healthz", "", nil, nil)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff header")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("missing/weak CSP: %q", csp)
	}
}
