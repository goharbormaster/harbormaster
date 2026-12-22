package backend

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
)

const sessionCookieName = "hm_session"

// requireAuth gates a route on authentication and (when set) permission.
// Public routes and a disabled auth service pass through untouched.
func (s *Server) requireAuth(rt route, next http.HandlerFunc) http.HandlerFunc {
	if svc := s.authService(); rt.public || svc == nil || !svc.Enabled() {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		identity, ok := s.authenticate(r)
		if !ok {
			writeAuthError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		// The static bearer token only works for groups that hold
		// api:access; the default admin group has it via "*".
		if identity.Provider == "token" && !identity.HasPermission(auth.PermAPIAccess) {
			writeAuthError(w, http.StatusForbidden, fmt.Sprintf("forbidden: requires permission %q", auth.PermAPIAccess))
			return
		}
		if rt.permission != "" && !identity.HasPermission(rt.permission) {
			writeAuthError(w, http.StatusForbidden, fmt.Sprintf("forbidden: requires permission %q", rt.permission))
			return
		}
		ctx := contextWithIdentity(r.Context(), identity)
		ctx = jobs.WithUser(ctx, jobs.UserMeta{
			Username:    identity.Username,
			Subject:     identity.Subject,
			Provider:    identity.Provider,
			Groups:      identity.Groups,
			Permissions: permissionStrings(identity.Permissions),
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

// authenticate resolves the request to an authorized identity via bearer
// token or login session (OIDC sessions are indistinguishable here).
func (s *Server) authenticate(r *http.Request) (*auth.Identity, bool) {
	svc := s.authService()
	if svc == nil {
		return nil, false
	}
	if token, ok := bearerToken(r); ok {
		if svc.VerifyToken(token) {
			return svc.TokenIdentity(r.Context()), true
		}
		if identity, ok := svc.IdentityForToken(r.Context(), token); ok {
			return identity, true
		}
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if identity, ok := svc.SessionIdentity(cookie.Value); ok {
			return &identity, true
		}
	}
	return nil, false
}

func bearerToken(r *http.Request) (string, bool) {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) < len("Bearer ") || !strings.EqualFold(h[:len("Bearer ")], "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(h[len("Bearer "):])
	return token, token != ""
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// loginRequest accepts the sign-in identifier under several names:
// "identifier" (current UI: username OR email), plus legacy "username"
// and "email" for API compatibility.
type loginRequest struct {
	Identifier string `json:"identifier"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	Token      string `json:"token"`
}

func (r loginRequest) loginIdentifier() string {
	for _, v := range []string{r.Identifier, r.Username, r.Email} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// dispatchLoginFailed raises an auth.login-failed barrelman alert
// for a rejected sign-in attempt (the submitted identifier is
// truncated for the label; no credential material is included).
func (s *Server) dispatchLoginFailed(username, reason string) {
	if s.h == nil {
		return
	}
	if len(username) > 128 {
		username = username[:128]
	}
	go s.h.DispatchAlert(model.Alert{
		Event: "auth.login-failed", Severity: "warning",
		Title: "Failed login attempt", Body: reason, Action: "login",
		Timestamp: time.Now().UTC(),
		Labels:    map[string]string{"username": username, "reason": reason, "action": "login"},
	})
}

// --- Login throttling (S10) ---
//
// Failed sign-ins are counted per (client IP, identifier). After
// loginMaxFailures within the window the key is blocked for
// loginBlockDuration. Success clears the counter. This bounds
// online password guessing (bcrypt alone only slows it ~100ms/try)
// and blunts bcrypt CPU-exhaustion floods. Behind a TLS-terminating
// ingress the IP is the ingress address, so the per-identifier key
// still protects accounts even when per-IP granularity is coarse.
const (
	loginMaxFailures   = 8
	loginFailWindow    = 5 * time.Minute
	loginBlockDuration = 5 * time.Minute
)

type loginAttempt struct {
	failures     int
	windowStart  time.Time
	blockedUntil time.Time
}

type loginThrottle struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
}

func newLoginThrottle() *loginThrottle {
	return &loginThrottle{attempts: make(map[string]*loginAttempt)}
}

func loginThrottleKey(r *http.Request, identifier string) string {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		ip = host
	}
	id := strings.ToLower(strings.TrimSpace(identifier))
	if id == "" {
		id = "token"
	}
	return ip + "|" + id
}

func (t *loginThrottle) allow(key string, now time.Time) bool {
	if t == nil {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	att, ok := t.attempts[key]
	if !ok {
		return true
	}
	if now.Before(att.blockedUntil) {
		return false
	}
	if now.Sub(att.windowStart) > loginFailWindow && att.blockedUntil.IsZero() {
		delete(t.attempts, key)
	}
	return true
}

// recordFailure counts one failed sign-in; it reports true when this
// attempt trips the lockout (so callers can alert once, not per attempt).
func (t *loginThrottle) recordFailure(key string, now time.Time) (blocked bool) {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	att, ok := t.attempts[key]
	if !ok {
		if len(t.attempts) > 10000 { // opportunistic sweep bounds growth
			for k, a := range t.attempts {
				if now.Sub(a.windowStart) > loginFailWindow && !now.Before(a.blockedUntil) {
					delete(t.attempts, k)
				}
			}
		}
		att = &loginAttempt{windowStart: now}
		t.attempts[key] = att
	}
	if now.Sub(att.windowStart) > loginFailWindow {
		att.failures = 0
		att.windowStart = now
		att.blockedUntil = time.Time{}
	}
	att.failures++
	if att.failures >= loginMaxFailures {
		att.blockedUntil = now.Add(loginBlockDuration)
		att.failures = 0
		att.windowStart = now
		return true
	}
	return false
}

func (t *loginThrottle) recordSuccess(key string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.attempts, key)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil || !svc.Enabled() {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "authenticated": false})
		return
	}
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	identifier := req.loginIdentifier()
	throttleKey := loginThrottleKey(r, identifier)
	if !s.loginThrottle.allow(throttleKey, time.Now()) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginBlockDuration.Seconds())))
		writeAuthError(w, http.StatusTooManyRequests, "too many failed sign-in attempts; try again later")
		return
	}
	recordFail := func(id, reason string) {
		if s.loginThrottle.recordFailure(throttleKey, time.Now()) {
			ip, account, _ := strings.Cut(throttleKey, "|")
			s.notify("auth.locked-out", "warning", "Sign-in locked out",
				fmt.Sprintf("Too many failed sign-in attempts for %q from %s - blocked for %s", account, ip, loginBlockDuration),
				map[string]string{"account": account, "ip": ip})
		}
		s.dispatchLoginFailed(id, reason)
	}
	var identity *auth.Identity
	switch {
	case strings.TrimSpace(req.Token) != "":
		// Static env token first, then per-user personal tokens.
		if svc.VerifyToken(req.Token) {
			identity = svc.TokenIdentity(r.Context())
			if !identity.HasPermission(auth.PermAPIAccess) {
				recordFail("token", "token group lacks api:access")
				writeAuthError(w, http.StatusForbidden, fmt.Sprintf("the bearer token group lacks the %q permission", auth.PermAPIAccess))
				return
			}
		} else if personal, ok := svc.IdentityForToken(r.Context(), req.Token); ok {
			identity = personal
		} else {
			recordFail("token", "invalid bearer token")
			writeAuthError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
	case svc.VerifyPassword(identifier, req.Password):
		identity = svc.LocalIdentity()
	default:
		// Managed (database) users next: a matched identifier with a bad
		// password or a disabled account is terminal (no LDAP fallthrough).
		managedIdentity, managedErr := svc.AuthenticateManagedUser(r.Context(), identifier, req.Password)
		if managedErr != nil {
			if errors.Is(managedErr, auth.ErrManagedUserDisabled) {
				recordFail(identifier, "account disabled")
				writeAuthError(w, http.StatusForbidden, "this account is disabled")
				return
			}
			recordFail(identifier, "invalid credentials")
			writeAuthError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		if managedIdentity != nil {
			identity = managedIdentity
			break
		}
		if !svc.LDAPEnabled() {
			recordFail(identifier, "invalid credentials")
			writeAuthError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		ldapIdentity, err := svc.AuthenticateLDAP(r.Context(), identifier, req.Password)
		if err != nil {
			if errors.Is(err, auth.ErrLDAPUnavailable) {
				slog.Warn("LDAP login unavailable", "error", err)
				writeAuthError(w, http.StatusServiceUnavailable, "LDAP authentication unavailable")
				return
			}
			recordFail(identifier, "invalid credentials")
			writeAuthError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		if s.configSnapshot().LDAPRequireMappedRole && len(ldapIdentity.Roles) == 0 {
			slog.Warn("LDAP login denied: no mapped role", "subject", ldapIdentity.Subject, "groups", ldapIdentity.Groups)
			recordFail(identifier, "no mapped role")
			writeAuthError(w, http.StatusForbidden, "access denied: no role is mapped for your groups")
			return
		}
		identity = ldapIdentity
	}

	s.loginThrottle.recordSuccess(throttleKey)
	sessionID, err := svc.CreateSessionForIdentity(*identity)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		MaxAge:   int(svc.TTL().Seconds()),
		HttpOnly: true,
		Secure:   cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":   "ok",
		"username": identity.Username,
		"email":    identity.Email,
		"provider": identity.Provider,
		"roles":    identity.Roles,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if svc := s.authService(); svc != nil {
			svc.DeleteSession(cookie.Value)
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "logged out"})
}

// handleExecToken mints an exec credential for the caller from the
// credential vault - the exec plugin's online path. It works on any
// replica of an HA deployment because the vault is in the shared store.
func (s *Server) handleExecToken(w http.ResponseWriter, r *http.Request) {
	identity, ok := s.authenticate(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"clientId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	issuer := strings.TrimSpace(req.Issuer)
	if issuer == "" {
		writeAuthError(w, http.StatusBadRequest, "issuer is required")
		return
	}
	if s.credStore == nil {
		writeAuthError(w, http.StatusServiceUnavailable, "credential store unavailable")
		return
	}
	cfg := s.configSnapshot()
	token, expiresAt, err := s.credStore.GetValidToken(r.Context(), identity.Subject, issuer, req.ClientID, cfg.OIDCClientSecret)
	if err != nil {
		writeAuthError(w, http.StatusNotFound, err.Error())
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{
		"apiVersion": "client.authentication.k8s.io/v1beta1",
		"kind":       "ExecCredential",
		"status": map[string]any{
			"token":               token,
			"expirationTimestamp": expiresAt.UTC().Format(time.RFC3339),
		},
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if svc := s.authService(); svc == nil || !svc.Enabled() {
		resp := map[string]any{"authenticated": false}
		if url, ok := s.avatarURL("local:anonymous"); ok {
			resp["avatarUrl"] = url
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	identity, ok := s.authenticate(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	meResp := map[string]any{
		"authenticated": true,
		"subject":       identity.Subject,
		"username":      identity.Username,
		"email":         identity.Email,
		"displayName":   identity.DisplayName,
		"firstName":     identity.FirstName,
		"lastName":      identity.LastName,
		"title":         identity.Title,
		"bio":           identity.Bio,
		// Effective console visibility (nil preference = shown).
		"showConsole": identity.ShowConsole == nil || *identity.ShowConsole,
		"provider":    identity.Provider,
		"via":         identity.Provider, // compat with earlier shape
		"groups":      identity.Groups,
		"roles":       identity.Roles,
		"permissions": identity.Permissions,
	}
	if url, ok := s.avatarURL(identity.Subject); ok {
		meResp["avatarUrl"] = url
	}
	_ = json.NewEncoder(w).Encode(meResp)
}

// --- User avatars -----------------------------------------------------
//
// One avatar image per identity subject, stored under
// <dataDir>/avatars/<sha256(subject)>.<ext>. Authentication-disabled
// (loopback dev) mode uses the shared "local:anonymous" subject so
// the feature stays usable; there is no per-user separation there.

const maxAvatarBytes = 512 << 10

func (s *Server) avatarSubject(r *http.Request) (string, bool) {
	if svc := s.authService(); svc == nil || !svc.Enabled() {
		return "local:anonymous", true
	}
	identity, ok := s.authenticate(r)
	if !ok || identity.Subject == "" {
		return "", false
	}
	return identity.Subject, true
}

func (s *Server) avatarDir() string {
	return filepath.Join(s.configSnapshot().DataDir, "avatars")
}

func avatarHash(subject string) string {
	sum := sha256.Sum256([]byte(subject))
	return hex.EncodeToString(sum[:])
}

func (s *Server) avatarPath(subject string) (string, bool) {
	matches, _ := filepath.Glob(filepath.Join(s.avatarDir(), avatarHash(subject)+".*"))
	if len(matches) == 0 {
		return "", false
	}
	return matches[0], true
}

func (s *Server) avatarURL(subject string) (string, bool) {
	path, ok := s.avatarPath(subject)
	if !ok {
		return "", false
	}
	info, err := os.Stat(path)
	version := ""
	if err == nil {
		version = "?v=" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
	}
	return "/api/auth/me/avatar" + version, true
}

func detectAvatarExt(data []byte) (ext, contentType string, ok bool) {
	switch {
	case len(data) >= 4 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G':
		return ".png", "image/png", true
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return ".jpg", "image/jpeg", true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp", "image/webp", true
	}
	return "", "", false
}

func (s *Server) handleUploadAvatar(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.avatarSubject(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeAuthError(w, http.StatusBadRequest, "read avatar upload: "+err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeAuthError(w, http.StatusBadRequest, "missing avatar file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxAvatarBytes+1))
	if err != nil {
		writeAuthError(w, http.StatusBadRequest, "read avatar: "+err.Error())
		return
	}
	if len(data) > maxAvatarBytes {
		writeAuthError(w, http.StatusBadRequest, "avatar image too large (max 512 KB)")
		return
	}
	ext, _, isImage := detectAvatarExt(data)
	if !isImage {
		writeAuthError(w, http.StatusBadRequest, "avatar must be a PNG, JPEG or WebP image")
		return
	}
	dir := s.avatarDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "create avatar dir: "+err.Error())
		return
	}
	// Replace any previous avatar (any extension) for this subject.
	if old, found := s.avatarPath(subject); found {
		_ = os.Remove(old)
	}
	path := filepath.Join(dir, avatarHash(subject)+ext)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "store avatar: "+err.Error())
		return
	}
	url, _ := s.avatarURL(subject)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "avatarUrl": url})
}

func (s *Server) handleDeleteAvatar(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.avatarSubject(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if path, found := s.avatarPath(subject); found {
		_ = os.Remove(path)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleServeAvatar(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.avatarSubject(r)
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	path, found := s.avatarPath(subject)
	if !found {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, contentType, _ := detectAvatarExt(data)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// handleProviders reports which login methods are available (public;
// used by the login page to offer SSO when configured).
func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	resp := map[string]any{
		"passwordEnabled": false,
		"tokenEnabled":    false,
		"oidcEnabled":     false,
		"ldapEnabled":     false,
		"oidcLoginUrl":    "/auth/login",
	}
	if svc := s.authService(); svc != nil {
		// The password form serves both the local password user and LDAP.
		resp["passwordEnabled"] = svc.PasswordEnabled() || svc.LDAPEnabled()
		resp["tokenEnabled"] = svc.HasToken()
		resp["oidcEnabled"] = s.oidcProv() != nil
		resp["ldapEnabled"] = svc.LDAPEnabled()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// (The /login URL serves the React SPA, whose auth gate renders the
// login form — see handlers.HandleIndex.)
