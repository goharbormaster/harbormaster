package backend

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/config"
)

func newRBACServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	srv, err := NewServer(config.Config{
		StoreDSN:      filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:       t.TempDir(),
		AuthUsername:  "admin",
		AuthPassword:  "s3cret",
		AuthToken:     "viewer-token",
		TokenGroup:    "user",
		GroupMappings: []config.GroupMapping{{External: "ops", Local: "ops"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.auth.CreateGroup(context.Background(), auth.GroupInput{Name: "ops", Roles: []string{"operator"}}); err != nil {
		t.Fatal(err)
	}
	// The token group needs api:access in addition to its other grants.
	if _, err := srv.auth.UpdateGroup(context.Background(), "user", auth.GroupInput{
		Roles: []string{"viewer"}, Permissions: []string{string(auth.PermAPIAccess)},
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, srv.Handler()
}

func TestRouteAuthorizationViewerToken(t *testing.T) {
	_, handler := newRBACServer(t)
	bearer := map[string]string{"Authorization": "Bearer viewer-token"}

	// Read allowed.
	if rec := doReq(handler, http.MethodGet, "/api/clusters", "", bearer, nil); rec.Code != http.StatusOK {
		t.Fatalf("viewer list clusters = %d, want 200", rec.Code)
	}
	// Writes forbidden (403 before handler logic, with permission named).
	rec := doReq(handler, http.MethodPost, "/api/clusters", `{}`, bearer, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "clusters:create") {
		t.Errorf("viewer register = %d %s, want 403 clusters:create", rec.Code, rec.Body.String())
	}
	// Sensitive downloads forbidden for viewer.
	rec = doReq(handler, http.MethodGet, "/api/kubeconfig/demo", "", bearer, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "clusters:kubeconfig") {
		t.Errorf("viewer kubeconfig = %d %s, want 403 clusters:kubeconfig", rec.Code, rec.Body.String())
	}
	// Shutdown forbidden.
	rec = doReq(handler, http.MethodPost, "/api/shutdown", "", bearer, nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("viewer shutdown = %d, want 403", rec.Code)
	}
}

func TestBearerTokenRequiresAPIAccess(t *testing.T) {
	// A token group carrying ordinary permissions but not api:access may
	// not use the static bearer token.
	srv, err := NewServer(config.Config{
		StoreDSN:   filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:    t.TempDir(),
		AuthToken:  "scoped-token",
		TokenGroup: "scoped",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	if _, err := srv.auth.CreateGroup(context.Background(), auth.GroupInput{
		Name: "scoped", Permissions: []string{string(auth.PermClustersRead)},
	}); err != nil {
		t.Fatal(err)
	}
	handler := srv.Handler()
	bearer := map[string]string{"Authorization": "Bearer scoped-token"}

	rec := doReq(handler, http.MethodGet, "/api/clusters", "", bearer, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "api:access") {
		t.Fatalf("token without api:access = %d %s, want 403 api:access", rec.Code, rec.Body.String())
	}
	// The login exchange refuses it as well.
	rec = doReq(handler, http.MethodPost, "/api/auth/login", `{"token":"scoped-token"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("token login without api:access = %d %s, want 403", rec.Code, rec.Body.String())
	}

	// Granting api:access enables CLI/API use; the group's other
	// permissions still apply.
	if _, err := srv.auth.UpdateGroup(context.Background(), "scoped", auth.GroupInput{
		Permissions: []string{string(auth.PermClustersRead), string(auth.PermAPIAccess)},
	}); err != nil {
		t.Fatal(err)
	}
	if rec := doReq(handler, http.MethodGet, "/api/clusters", "", bearer, nil); rec.Code != http.StatusOK {
		t.Fatalf("token with api:access = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

func TestRouteAuthorizationAdminAndOperator(t *testing.T) {
	srv, handler := newRBACServer(t)

	// Admin (password session) may attempt privileged actions: drydock
	// delete reaches the handler (404: no such plugin) instead of 403.
	login := doReq(handler, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"s3cret"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("admin login = %d", login.Code)
	}
	cookies := login.Result().Cookies()
	rec := doReq(handler, http.MethodDelete, "/api/drydocks/nope", "", nil, cookies)
	if rec.Code != http.StatusNotFound {
		t.Errorf("admin delete drydock = %d %s, want 404 from handler (permission granted)", rec.Code, rec.Body.String())
	}

	// Operator (OIDC-style session minted for group "ops"): deploy passes
	// the permission gate and fails validation (400), proving authorization.
	identity := srv.auth.NewOIDCIdentity(context.Background(), "oidc-sub-1", "operator1", "op@example.com", []string{"ops"})
	if !identity.HasPermission(auth.PermClustersDeploy) || identity.HasPermission(auth.PermClustersKubeconfig) {
		t.Fatalf("operator identity permissions wrong: %v", identity.Permissions)
	}
	sessionID, err := srv.auth.CreateSessionForIdentity(*identity)
	if err != nil {
		t.Fatal(err)
	}
	sessionCookies := []*http.Cookie{{Name: sessionCookieName, Value: sessionID}}
	rec = doReq(handler, http.MethodPost, "/api/deploy", `{}`, map[string]string{"Content-Type": "application/json"}, sessionCookies)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("operator deploy with empty body = %d %s, want 400 from handler (permission granted)", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/kubeconfig/demo", "", nil, sessionCookies)
	if rec.Code != http.StatusForbidden {
		t.Errorf("operator kubeconfig download = %d, want 403", rec.Code)
	}
}

func TestMeReturnsRolesAndPermissions(t *testing.T) {
	_, handler := newRBACServer(t)
	rec := doReq(handler, http.MethodGet, "/api/auth/me", "", map[string]string{"Authorization": "Bearer viewer-token"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("me = %d", rec.Code)
	}
	var me struct {
		Username    string   `json:"username"`
		Provider    string   `json:"provider"`
		Roles       []string `json:"roles"`
		Permissions []string `json:"permissions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.Provider != "token" || !containsStr(me.Roles, "viewer") {
		t.Errorf("unexpected me: %+v", me)
	}
	if !containsStr(me.Permissions, "clusters:read") || containsStr(me.Permissions, "clusters:deploy") {
		t.Errorf("unexpected permissions: %v", me.Permissions)
	}
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// fakeOIDCProvider serves a minimal discovery document for login-redirect
// and failure-path tests (full code exchange would need a signing key and
// JWKS endpoint; the callback's verified-claims mapping is unit-tested below).
func fakeOIDCProvider(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{
			"issuer": %q,
			"authorization_endpoint": %q,
			"token_endpoint": %q,
			"userinfo_endpoint": %q,
			"jwks_uri": %q,
			"response_types_supported": ["code"],
			"subject_types_supported": ["public"],
			"id_token_signing_alg_values_supported": ["RS256"]
		}`, srv.URL, srv.URL+"/authorize", srv.URL+"/token", srv.URL+"/userinfo", srv.URL+"/jwks")
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestOIDCLoginRedirectAndCallbackFailure(t *testing.T) {
	idp := fakeOIDCProvider(t)
	srv, err := NewServer(config.Config{
		StoreDSN:         filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:          t.TempDir(),
		OIDCIssuerURL:    idp.URL,
		OIDCClientID:     "km-web",
		OIDCClientSecret: "test-secret",
	})
	if err != nil {
		t.Fatalf("NewServer with OIDC: %v", err)
	}
	defer srv.Close()
	handler := srv.Handler()

	// Providers endpoint advertises OIDC.
	rec := doReq(handler, http.MethodGet, "/api/auth/providers", "", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"oidcEnabled":true`) {
		t.Errorf("providers = %d %s", rec.Code, rec.Body.String())
	}

	// Login start redirects to the IdP with PKCE + state + nonce.
	rec = doReq(handler, http.MethodGet, "/auth/login?next=/cluster", "", nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("OIDC login = %d, want 302; body %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	for _, want := range []string{idp.URL + "/authorize?", "client_id=km-web", "code_challenge=", "state=", "nonce="} {
		if !strings.Contains(loc, want) {
			t.Errorf("redirect %q missing %q", loc, want)
		}
	}
	cookieNames := map[string]bool{}
	for _, c := range rec.Result().Cookies() {
		cookieNames[c.Name] = true
		if !c.HttpOnly {
			t.Errorf("OIDC cookie %s must be HttpOnly", c.Name)
		}
	}
	for _, name := range []string{oidcStateCookie, oidcNonceCookie, oidcVerifierCookie} {
		if !cookieNames[name] {
			t.Errorf("missing OIDC cookie %s (cookies: %v)", name, cookieNames)
		}
	}

	// Callback without matching state fails soft back to /login.
	rec = doReq(handler, http.MethodGet, "/auth/callback?code=x&state=forged", "", nil, nil)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/login?error=oidc_failed") {
		t.Errorf("forged callback = %d loc=%q, want redirect to login error", rec.Code, rec.Header().Get("Location"))
	}
}

func TestOIDCPartialConfigFailsStartup(t *testing.T) {
	_, err := NewServer(config.Config{
		StoreDSN:      filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:       t.TempDir(),
		OIDCIssuerURL: "https://idp.example.com", // no client ID
	})
	if err == nil {
		t.Fatal("partial OIDC config must fail NewServer")
	}
}

func TestIdentityFromClaims(t *testing.T) {
	svc, err := auth.New(config.Config{DataDir: t.TempDir(), GroupMappings: []config.GroupMapping{{External: "ops", Local: "ops"}}, AuthToken: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateGroup(context.Background(), auth.GroupInput{Name: "ops", Roles: []string{"operator"}}); err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{
		"sub":                "user-42",
		"preferred_username": "alice",
		"email":              "alice@example.com",
		"groups":             []any{"ops", "other"},
	}
	id := identityFromClaims(context.Background(), svc, claims, "groups", "")
	if id == nil {
		t.Fatal("identityFromClaims returned nil")
	}
	if id.Subject != "user-42" || id.Username != "alice" || id.Email != "alice@example.com" {
		t.Errorf("claims not mapped: %+v", id)
	}
	if !id.HasPermission(auth.PermClustersDeploy) {
		t.Errorf("ops group should grant operator permissions, roles=%v perms=%v", id.Roles, id.Permissions)
	}

	// Groups as a single string (some providers) and missing sub.
	id2 := identityFromClaims(context.Background(), svc, map[string]any{"sub": "x", "groups": "ops"}, "groups", "")
	if id2 == nil || len(id2.Groups) != 1 {
		t.Errorf("string groups claim not handled: %+v", id2)
	}
	if identityFromClaims(context.Background(), svc, map[string]any{"groups": []any{"ops"}}, "groups", "") != nil {
		t.Error("missing sub must yield nil identity")
	}
	// Custom groups claim name.
	custom := map[string]any{"sub": "y", "realm_groups": []any{"ops"}}
	if id3 := identityFromClaims(context.Background(), svc, custom, "realm_groups", ""); id3 == nil || !id3.HasPermission(auth.PermClustersDeploy) {
		t.Errorf("custom groups claim not honored: %+v", id3)
	}
	// Custom username claim takes priority over preferred_username.
	withLogin := map[string]any{"sub": "z", "preferred_username": "alice", "login_id": "alice2"}
	if id4 := identityFromClaims(context.Background(), svc, withLogin, "groups", "login_id"); id4 == nil || id4.Username != "alice2" {
		t.Errorf("custom username claim not honored: %+v", id4)
	}
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func signTestIDToken(t *testing.T, key *rsa.PrivateKey, issuer string) string {
	t.Helper()
	header := b64url([]byte(`{"alg":"RS256","typ":"JWT","kid":"test-key"}`))
	now := time.Now()
	payloadMap := map[string]any{
		"iss": issuer, "aud": "km-web", "sub": "user-42",
		"preferred_username": "alice", "email": "alice@example.com",
		"groups": []string{"ops"},
		"iat":    now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"nonce": "test-nonce",
	}
	payloadJSON, _ := json.Marshal(payloadMap)
	payload := b64url(payloadJSON)
	signingInput := header + "." + payload
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + b64url(sig)
}

// fakeOIDCSigningIssuer serves discovery + JWKS + token + userinfo with a
// real RSA signing key, so the full callback verification path runs.
func fakeOIDCSigningIssuer(t *testing.T) *httptest.Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"userinfo_endpoint":%q,"jwks_uri":%q,"response_types_supported":["code"],"subject_types_supported":["public"],"id_token_signing_alg_values_supported":["RS256"]}`,
			srv.URL, srv.URL+"/authorize", srv.URL+"/token", srv.URL+"/userinfo", srv.URL+"/jwks")
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		pub := key.Public().(*rsa.PublicKey)
		fmt.Fprintf(w, `{"keys":[{"kid":"test-key","kty":"RSA","alg":"RS256","use":"sig","n":%q,"e":%q}]}`,
			b64url(pub.N.Bytes()), b64url(big.NewInt(int64(pub.E)).Bytes()))
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-123", "token_type": "Bearer", "expires_in": 3600,
			"id_token": signTestIDToken(t, key, srv.URL),
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"sub": "user-42", "preferred_username": "alice"})
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestOIDCCallbackSuccessCreatesAuthorizedSession(t *testing.T) {
	idp := fakeOIDCSigningIssuer(t)
	srv, err := NewServer(config.Config{
		StoreDSN:         filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:          t.TempDir(),
		OIDCIssuerURL:    idp.URL,
		OIDCClientID:     "km-web",
		OIDCClientSecret: "test-secret",
		GroupMappings:    []config.GroupMapping{{External: "ops", Local: "ops"}},
	})
	if err != nil {
		t.Fatalf("NewServer with signing IdP: %v", err)
	}
	defer srv.Close()
	if _, err := srv.auth.CreateGroup(context.Background(), auth.GroupInput{Name: "ops", Roles: []string{"operator"}}); err != nil {
		t.Fatal(err)
	}
	handler := srv.Handler()

	cookies := []*http.Cookie{
		{Name: oidcStateCookie, Value: "good-state"},
		{Name: oidcNonceCookie, Value: "test-nonce"},
		{Name: oidcVerifierCookie, Value: "verifier-123"},
		{Name: oidcNextCookie, Value: "/cluster"},
	}
	rec := doReq(handler, http.MethodGet, "/auth/callback?code=abc&state=good-state", "", nil, cookies)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/cluster" {
		t.Fatalf("callback = %d loc=%q body=%s, want 302 to /cluster", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	var sessionCookies []*http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			sessionCookies = append(sessionCookies, c)
		}
	}
	if len(sessionCookies) != 1 {
		t.Fatalf("expected session cookie after callback, got %v", rec.Result().Cookies())
	}

	// The session carries the operator identity from the groups claim.
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, sessionCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("me with OIDC session = %d %s", rec.Code, rec.Body.String())
	}
	var me struct {
		Username string   `json:"username"`
		Provider string   `json:"provider"`
		Roles    []string `json:"roles"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &me)
	if me.Provider != "oidc" || me.Username != "alice" || !containsStr(me.Roles, "operator") {
		t.Errorf("unexpected OIDC identity: %+v body=%s", me, rec.Body.String())
	}

	// Operator can read/list but not download kubeconfig.
	if rec := doReq(handler, http.MethodGet, "/api/clusters", "", nil, sessionCookies); rec.Code != http.StatusOK {
		t.Errorf("OIDC operator list clusters = %d, want 200", rec.Code)
	}
	if rec := doReq(handler, http.MethodGet, "/api/kubeconfig/demo", "", nil, sessionCookies); rec.Code != http.StatusForbidden {
		t.Errorf("OIDC operator kubeconfig = %d, want 403", rec.Code)
	}
}
