package backend

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"golang.org/x/oauth2"
)

// OIDC authorization-code flow with PKCE (Keycloak, Authentik, Dex,
// Zitadel, Google, … — any discovery-document provider). Short-lived
// HttpOnly cookies carry state/nonce/verifier/next between
// GET /auth/login and GET /auth/callback; the resulting hm_session cookie
// then holds an authorized auth.Identity (roles from the groups claim).

const (
	oidcStateCookie    = "km_oidc_state"
	oidcNonceCookie    = "km_oidc_nonce"
	oidcVerifierCookie = "km_oidc_verifier"
	oidcNextCookie     = "km_oidc_next"
	oidcCookieMaxAge   = 600 // 10 minutes to finish the round-trip
)

func randomHex(bytesLen int) (string, error) {
	raw := make([]byte, bytesLen)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func cookieSecure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func setOIDCCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearOIDCCookies(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{oidcStateCookie, oidcNonceCookie, oidcVerifierCookie, oidcNextCookie} {
		setOIDCCookie(w, r, name, "", -1)
	}
}

func oidcFail(w http.ResponseWriter, r *http.Request, reason string, err error) {
	slog.Warn("OIDC flow failed", "reason", reason, "error", err)
	clearOIDCCookies(w, r)
	http.Redirect(w, r, "/login?error=oidc_failed", http.StatusFound)
}

// oidcRedirectURL is the configured redirect URI, or derived from the
// request (<scheme>://<host>/auth/callback) when unset.
func (s *Server) oidcRedirectURL(r *http.Request, redirectURL string) string {
	if redirectURL != "" {
		return redirectURL
	}
	scheme := "http"
	if cookieSecure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/auth/callback"
}

func (s *Server) oidcOAuthConfig(r *http.Request) *oauth2.Config {
	cfg := s.configSnapshot()
	return &oauth2.Config{
		ClientID:     cfg.OIDCClientID,
		ClientSecret: cfg.OIDCClientSecret,
		Endpoint:     s.oidcProv().Endpoint(),
		RedirectURL:  s.oidcRedirectURL(r, cfg.OIDCRedirectURL),
		Scopes:       cfg.OIDCScopes,
	}
}

func safeNextPath(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/"
	}
	return next
}

// handleOIDCLogin starts the flow: GET /auth/login?next=/cluster…
func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	cfg := s.configSnapshot()
	// The state/PKCE cookies are host-scoped. When the configured redirect
	// URL names another host than the one the browser is on (localhost vs
	// 127.0.0.1, or a proxy host), the callback lands where those cookies
	// don't exist: the first attempt fails back to the login page and a
	// retry (now on the callback host) succeeds. Start the flow on the
	// callback host instead.
	if cfg.OIDCRedirectURL != "" {
		if u, err := url.Parse(cfg.OIDCRedirectURL); err == nil && u.Host != "" && !strings.EqualFold(u.Host, r.Host) {
			scheme := u.Scheme
			if scheme == "" {
				scheme = "http"
				if cookieSecure(r) {
					scheme = "https"
				}
			}
			target := scheme + "://" + u.Host + "/auth/login"
			if next := safeNextPath(r.URL.Query().Get("next")); next != "/" {
				target += "?next=" + url.QueryEscape(next)
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
	}
	if s.oidcProv() == nil {
		http.Redirect(w, r, "/login?error=oidc_not_configured", http.StatusFound)
		return
	}
	state, err := randomHex(16)
	if err != nil {
		oidcFail(w, r, "state generation", err)
		return
	}
	nonce, err := randomHex(16)
	if err != nil {
		oidcFail(w, r, "nonce generation", err)
		return
	}
	verifier := oauth2.GenerateVerifier()

	setOIDCCookie(w, r, oidcStateCookie, state, oidcCookieMaxAge)
	setOIDCCookie(w, r, oidcNonceCookie, nonce, oidcCookieMaxAge)
	setOIDCCookie(w, r, oidcVerifierCookie, verifier, oidcCookieMaxAge)
	setOIDCCookie(w, r, oidcNextCookie, safeNextPath(r.URL.Query().Get("next")), oidcCookieMaxAge)

	opts := []oauth2.AuthCodeOption{
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(verifier),
	}
	if prompt := strings.TrimSpace(s.configSnapshot().OIDCPrompt); prompt != "" {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", prompt))
	}
	authURL := s.oidcOAuthConfig(r).AuthCodeURL(state, opts...)
	http.Redirect(w, r, authURL, http.StatusFound)
}

// handleOIDCCallback completes the flow, verifies the ID token, maps the
// groups claim to roles, creates a session, and redirects to next.
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	provider := s.oidcProv()
	svc := s.authService()
	cfg := s.configSnapshot()
	if provider == nil || svc == nil {
		oidcFail(w, r, "not configured", fmt.Errorf("OIDC provider not configured"))
		return
	}
	ctx := r.Context()

	stateCookie, err := r.Cookie(oidcStateCookie)
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		oidcFail(w, r, "state mismatch", fmt.Errorf("state cookie missing or mismatched"))
		return
	}
	verifierCookie, err := r.Cookie(oidcVerifierCookie)
	if err != nil || verifierCookie.Value == "" {
		oidcFail(w, r, "missing PKCE verifier", fmt.Errorf("verifier cookie missing"))
		return
	}
	next := "/"
	if c, err := r.Cookie(oidcNextCookie); err == nil {
		next = safeNextPath(c.Value)
	}

	oauthCfg := s.oidcOAuthConfig(r)
	token, err := oauthCfg.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(verifierCookie.Value))
	if err != nil {
		oidcFail(w, r, "code exchange", err)
		return
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		oidcFail(w, r, "missing id_token", fmt.Errorf("provider returned no id_token"))
		return
	}

	verifier := provider.Verifier(&oidc.Config{ClientID: cfg.OIDCClientID})
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		oidcFail(w, r, "id_token verification", err)
		return
	}
	if nonceCookie, err := r.Cookie(oidcNonceCookie); err == nil && nonceCookie.Value != "" && idToken.Nonce != nonceCookie.Value {
		oidcFail(w, r, "nonce mismatch", fmt.Errorf("nonce mismatch"))
		return
	}

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		oidcFail(w, r, "id_token claims", err)
		return
	}
	// Some providers put groups only in userinfo; merge missing keys.
	if userInfo, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token)); err == nil {
		var uiClaims map[string]any
		if err := userInfo.Claims(&uiClaims); err == nil {
			for k, v := range uiClaims {
				if _, exists := claims[k]; !exists {
					claims[k] = v
				}
			}
		}
	} else {
		slog.Debug("OIDC userinfo fetch failed; continuing with ID-token claims", "error", err)
	}

	identity := identityFromClaims(r.Context(), svc, claims, cfg.OIDCGroupsClaim, cfg.OIDCUsernameClaim)
	if identity == nil {
		oidcFail(w, r, "missing subject claim", fmt.Errorf("id_token has no sub claim"))
		return
	}
	if cfg.OIDCRequireMappedRole && len(identity.Roles) == 0 {
		slog.Warn("OIDC login denied: no mapped role", "subject", identity.Subject, "groups", identity.Groups)
		clearOIDCCookies(w, r)
		http.Redirect(w, r, "/login?error=access_denied", http.StatusFound)
		return
	}

	// Opportunistic broker capture: when the provider issued a
	// refresh token (offline_access scope), keep it for cluster
	// exec-plugin authentication under this identity's subject.
	if token.RefreshToken != "" && s.credStore != nil {
		if err := s.storeBrokerCredential(identity, cfg.OIDCIssuerURL, cfg.OIDCClientID, provider.Endpoint().TokenURL, token, rawIDToken, idToken.Subject); err != nil {
			slog.Warn("failed to store OIDC broker credential at login", "error", err)
		}
	}

	sessionID, err := svc.CreateSessionForIdentity(*identity)
	if err != nil {
		oidcFail(w, r, "session creation", err)
		return
	}
	clearOIDCCookies(w, r)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		MaxAge:   int(svc.TTL().Seconds()),
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
	slog.Info("OIDC login succeeded", "subject", identity.Subject, "username", identity.Username, "roles", identity.Roles)
	http.Redirect(w, r, next, http.StatusFound)
}

// identityFromClaims builds an authorized identity from verified claims.
// Returns nil when there is no subject. The username claim takes priority
// (provider-customizable, e.g. Keycloak's preferred_username), then email,
// then name, then the subject itself.
func identityFromClaims(ctx context.Context, svc *auth.Service, claims map[string]any, groupsClaim, usernameClaim string) *auth.Identity {
	subject := stringClaim(claims, "sub")
	if subject == "" {
		return nil
	}
	email := stringClaim(claims, "email")
	username := firstNonEmptyClaim(claims, usernameClaim, "preferred_username", "email", "name", "sub")
	groups := groupsFromClaims(claims, groupsClaim)
	identity := svc.NewOIDCIdentity(ctx, subject, username, email, groups)
	identity.DisplayName = firstNonEmptyClaim(claims, "name")
	identity.FirstName = stringClaim(claims, "given_name")
	identity.LastName = stringClaim(claims, "family_name")
	return identity
}

func stringClaim(claims map[string]any, name string) string {
	if v, ok := claims[name].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func firstNonEmptyClaim(claims map[string]any, names ...string) string {
	for _, n := range names {
		if v := stringClaim(claims, n); v != "" {
			return v
		}
	}
	return ""
}

// groupsFromClaims extracts group names from a claim that may be a JSON
// array of strings or a single string (providers differ).
func groupsFromClaims(claims map[string]any, claim string) []string {
	raw, ok := claims[claim]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	default:
		return nil
	}
}

// contextWithIdentity stores the authenticated identity on the request context.
func contextWithIdentity(ctx context.Context, identity *auth.Identity) context.Context {
	return auth.WithIdentity(ctx, identity)
}

func permissionStrings(perms []auth.Permission) []string {
	out := make([]string, len(perms))
	for i, p := range perms {
		out[i] = string(p)
	}
	return out
}

// IdentityFromContext returns the authenticated identity, if any.
func IdentityFromContext(ctx context.Context) (*auth.Identity, bool) {
	return auth.IdentityFromContext(ctx)
}
