// Package auth provides authentication and RBAC for HarborMaster:
//
//   - local username/password login (bcrypt-hashed at startup, never
//     stored) issuing sessions carrying an authorized Identity;
//   - a static bearer token for API/CLI clients (role-configurable);
//   - external OIDC providers (see backend/oidc.go) whose verified claims
//     (including the groups claim) are mapped to roles here.
//
// Sessions are persisted in the selected entity store (or an optional
// Redis when HARBORMASTER_REDIS_URL is set), so restarts and upgrades
// keep users signed in. Authorization is permission-based: routes
// declare a Permission, identities carry roles -> expanded permissions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

const defaultSessionTTL = 12 * time.Hour

// sessionTTLOrDefault uses the configured session lifetime when set.
func sessionTTLOrDefault(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return defaultSessionTTL
}

type session struct {
	identity Identity
	expiry   time.Time
}

type Service struct {
	mu       sync.RWMutex
	username string
	email    string // optional local-login alias (HARBORMASTER_AUTH_EMAIL)
	// Local user profile customization (display fields; see
	// settings.LocalUserSettings). Refreshed onto live local sessions.
	firstName              string
	lastName               string
	displayName            string
	title                  string
	bio                    string
	showConsole            *bool
	passwordHash           []byte
	tokenHash              [32]byte
	hasToken               bool
	oidcEnabled            bool
	ldap                   *LDAPAuthenticator // nil unless LDAP is configured
	tokenStore             storage.TokenStore // personal API tokens (shared storage backend)
	tokenMu                sync.Mutex         // serializes token create/revoke and last-used writes
	tokenLastUsedPersisted map[string]time.Time
	userStore              storage.UserStore  // managed (database) users
	groupStore             storage.GroupStore // managed (database) groups
	// managedHasUsers tracks whether any managed user exists, so Enabled
	// turns on by itself once the first managed user is created (and is
	// recomputed at startup) without locking out a credential-less
	// first run.
	managedHasUsers atomic.Bool
	sessions        map[string]session
	// sessionStore persists sessions across restarts (entity store by
	// default, Redis when HARBORMASTER_REDIS_URL is set).
	sessionStore storage.SessionStore
	ttl          time.Duration

	roleDefs    map[Role][]Permission
	groupRoles  map[string][]Role
	defaultRole Role
	tokenRole   Role

	// clusterSigningKey signs short-lived cluster tokens for
	// apiserver webhook authentication (loaded/created under
	// <dataDir>/credentials/webhook-signing.key at startup).
	clusterSigningKey []byte
}

// Option customizes New.
type Option func(*Service)

// WithTokenStore injects the shared personal-API-token store. The
// backend server creates it once (same DSN as the cluster store) and
// passes the same instance to every rebuilt service (e.g. on settings
// saves), so a rebuild never reopens the backend. Without it, New
// derives a store from cfg.StoreDSN/cfg.DataDir itself.
func WithTokenStore(ts storage.TokenStore) Option {
	return func(s *Service) {
		if ts != nil {
			s.tokenStore = ts
		}
	}
}

// WithUserStore injects the shared managed-user store (see
// WithTokenStore for when to use this).
func WithUserStore(us storage.UserStore) Option {
	return func(s *Service) {
		if us != nil {
			s.userStore = us
		}
	}
}

// WithGroupStore injects the shared managed-group store.
func WithGroupStore(gs storage.GroupStore) Option {
	return func(s *Service) {
		if gs != nil {
			s.groupStore = gs
		}
	}
}

// WithSessionStore injects the shared login-session store (see
// WithTokenStore for when to use this). Without it, New derives one
// from cfg.RedisURL (when set) or cfg.StoreDSN/cfg.DataDir.
func WithSessionStore(ss storage.SessionStore) Option {
	return func(s *Service) {
		if ss != nil {
			s.sessionStore = ss
		}
	}
}

// New builds the service from resolved config. The plaintext password (if
// any) is hashed here and not retained. Role/group configuration is
// validated eagerly so typos fail at startup, not at login time.
func New(cfg config.Config, opts ...Option) (*Service, error) {
	s := &Service{
		username:    strings.TrimSpace(cfg.AuthUsername),
		email:       strings.TrimSpace(cfg.AuthEmail),
		firstName:   strings.TrimSpace(cfg.UserFirstName),
		lastName:    strings.TrimSpace(cfg.UserLastName),
		displayName: strings.TrimSpace(cfg.UserDisplayName),
		title:       strings.TrimSpace(cfg.UserTitle),
		bio:         strings.TrimSpace(cfg.UserBio),
		showConsole: cfg.UserShowConsole,
		sessions:    make(map[string]session),
		ttl:         sessionTTLOrDefault(cfg.SessionTTL),
		oidcEnabled: cfg.OIDCEnabled(),
		ldap:        NewLDAPAuthenticator(cfg),
		roleDefs:    builtinRolePermissions(),
		groupRoles:  make(map[string][]Role),
		tokenRole:   RoleAdmin,
	}

	signingKey, err := LoadOrCreateClusterSigningKey(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	s.clusterSigningKey = signingKey

	customRoles, err := parseCustomRoles(cfg.RolesJSON)
	if err != nil {
		return nil, err
	}
	for role, perms := range customRoles {
		s.roleDefs[role] = perms
	}

	jsonGroupRoles, err := parseGroupRoles(cfg.GroupRolesJSON)
	if err != nil {
		return nil, err
	}
	if len(jsonGroupRoles) > 0 {
		s.groupRoles = jsonGroupRoles
	}
	for _, g := range cfg.AdminGroups {
		s.groupRoles[g] = append(s.groupRoles[g], RoleAdmin)
	}
	for _, g := range cfg.OperatorGroups {
		s.groupRoles[g] = append(s.groupRoles[g], RoleOperator)
	}
	for _, g := range cfg.ViewerGroups {
		s.groupRoles[g] = append(s.groupRoles[g], RoleViewer)
	}

	if role := Role(strings.TrimSpace(cfg.TokenRole)); role != "" {
		s.tokenRole = role
	}
	if role := Role(strings.TrimSpace(cfg.DefaultRole)); role != "" {
		s.defaultRole = role
	}
	if err := s.validateRoleRefs(); err != nil {
		return nil, err
	}

	if cfg.AuthPassword != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(cfg.AuthPassword), bcryptCost)
		if err != nil {
			return nil, fmt.Errorf("hash auth password: %w", err)
		}
		s.passwordHash = hash
	}
	if tok := strings.TrimSpace(cfg.AuthToken); tok != "" {
		s.tokenHash = sha256.Sum256([]byte(tok))
		s.hasToken = true
	}
	s.tokenLastUsedPersisted = make(map[string]time.Time)
	for _, opt := range opts {
		opt(s)
	}
	if s.tokenStore == nil {
		ts, err := storage.NewTokenStore(cfg.StoreDSN, cfg.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize api token store: %w", err)
		}
		s.tokenStore = ts
	}
	if s.userStore == nil {
		us, err := storage.NewUserStore(cfg.StoreDSN, cfg.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize user store: %w", err)
		}
		s.userStore = us
	}
	if s.groupStore == nil {
		gs, err := storage.NewGroupStore(cfg.StoreDSN, cfg.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize group store: %w", err)
		}
		s.groupStore = gs
	}
	if s.sessionStore == nil {
		var ss storage.SessionStore
		var err error
		if strings.TrimSpace(cfg.RedisURL) != "" {
			ss, err = storage.NewRedisSessionStore(cfg.RedisURL, cfg.RedisKeyPrefix, cfg.RedisPingTimeout)
		} else {
			ss, err = storage.NewSessionStore(cfg.StoreDSN, cfg.DataDir)
		}
		if err != nil {
			return nil, fmt.Errorf("initialize session store: %w", err)
		}
		s.sessionStore = ss
	}
	s.recountManagedUsers(context.Background())
	if err := s.restoreSessions(context.Background()); err != nil {
		return nil, fmt.Errorf("restore sessions: %w", err)
	}
	return s, nil
}

// restoreSessions loads persisted sessions into memory at startup,
// dropping (and deleting) expired ones and sessions of disabled or
// deleted managed users. Managed identities are rebuilt from the user
// store so direct group grants survive the restart.
func (s *Service) restoreSessions(ctx context.Context) error {
	records, err := s.sessionStore.List(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, rec := range records {
		if rec.ID == "" || !now.Before(rec.Expiry) {
			_ = s.sessionStore.Delete(ctx, rec.ID)
			continue
		}
		var identity Identity
		if err := json.Unmarshal(rec.Identity, &identity); err != nil {
			_ = s.sessionStore.Delete(ctx, rec.ID)
			continue
		}
		if identity.Provider == "managed" && s.userStore != nil {
			userID, ok := strings.CutPrefix(identity.Subject, "user:")
			if !ok || userID == "" {
				_ = s.sessionStore.Delete(ctx, rec.ID)
				continue
			}
			u, uerr := s.userStore.GetByID(ctx, userID)
			if uerr != nil || u.Disabled {
				_ = s.sessionStore.Delete(ctx, rec.ID)
				continue
			}
			fresh, ferr := s.identityForManagedUser(ctx, u)
			if ferr != nil {
				_ = s.sessionStore.Delete(ctx, rec.ID)
				continue
			}
			identity = *fresh
		}
		s.sessions[rec.ID] = session{identity: identity, expiry: rec.Expiry}
	}
	return nil
}

// SetClusterSigningKey replaces the cluster-token signing key
// (used at startup to load the key from credential-vault custody
// instead of the legacy file; see internal/quartermaster).
func (s *Service) SetClusterSigningKey(key []byte) {
	if s == nil || len(key) == 0 {
		return
	}
	s.clusterSigningKey = append([]byte(nil), key...)
}

func (s *Service) validateRoleRefs() error {
	check := func(role Role, where string) error {
		if role == "" {
			return nil
		}
		if _, ok := s.roleDefs[role]; !ok {
			return fmt.Errorf("%s references unknown role %q (define it via HARBORMASTER_ROLES_JSON or use admin/operator/viewer)", where, role)
		}
		return nil
	}
	if err := check(s.tokenRole, "HARBORMASTER_TOKEN_ROLE"); err != nil {
		return err
	}
	if err := check(s.defaultRole, "HARBORMASTER_DEFAULT_ROLE"); err != nil {
		return err
	}
	for group, roles := range s.groupRoles {
		for _, role := range roles {
			if err := check(role, fmt.Sprintf("group %q", group)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Enabled reports whether any authentication method is configured.
func (s *Service) Enabled() bool {
	return s != nil && (s.passwordHash != nil || s.hasToken || s.oidcEnabled || s.ldap != nil || s.managedHasUsers.Load())
}

// LDAPEnabled reports whether LDAP login is configured.
func (s *Service) LDAPEnabled() bool {
	return s != nil && s.ldap != nil
}

// AuthenticateLDAP verifies identifier (username or email) + password
// against the configured directory and returns the authorized identity.
func (s *Service) AuthenticateLDAP(ctx context.Context, identifier, password string) (*Identity, error) {
	if s == nil || s.ldap == nil {
		return nil, ErrLDAPInvalidCredentials
	}
	user, err := s.ldap.Authenticate(ctx, identifier, password)
	if err != nil {
		return nil, err
	}
	return s.NewLDAPIdentity(user.DN, user.Username, user.Email, user.Groups,
		user.DisplayName, user.FirstName, user.LastName, user.Title), nil
}

// TTL returns the session lifetime.
func (s *Service) TTL() time.Duration {
	if s == nil {
		return defaultSessionTTL
	}
	return s.ttl
}

// Username returns the configured local login username ("" when password
// login is not configured).
func (s *Service) Username() string {
	if s == nil {
		return ""
	}
	return s.username
}

// VerifyPassword checks a login identifier + password pair in constant
// time. The identifier may be the configured username or, when set, the
// configured email address (compared case-insensitively); the password
// is checked via bcrypt.
func (s *Service) VerifyPassword(identifier, password string) bool {
	if s == nil || s.passwordHash == nil {
		return false
	}
	id := strings.TrimSpace(identifier)
	gotUser := sha256.Sum256([]byte(id))
	wantUser := sha256.Sum256([]byte(s.username))
	userMatch := subtle.ConstantTimeCompare(gotUser[:], wantUser[:]) == 1

	emailMatch := false
	if s.email != "" {
		gotEmail := sha256.Sum256([]byte(strings.ToLower(id)))
		wantEmail := sha256.Sum256([]byte(strings.ToLower(s.email)))
		emailMatch = subtle.ConstantTimeCompare(gotEmail[:], wantEmail[:]) == 1
	}
	if !userMatch && !emailMatch {
		return false
	}
	return bcrypt.CompareHashAndPassword(s.passwordHash, []byte(password)) == nil
}

// VerifyToken checks a bearer token against the configured token hash.
func (s *Service) VerifyToken(token string) bool {
	if s == nil || !s.hasToken {
		return false
	}
	got := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return subtle.ConstantTimeCompare(got[:], s.tokenHash[:]) == 1
}

// CreateSession mints a session for the local password identity.
func (s *Service) CreateSession() (string, error) {
	return s.CreateSessionForIdentity(*s.LocalIdentity())
}

// CreateSessionForIdentity mints a session carrying the given identity.
func (s *Service) CreateSessionForIdentity(identity Identity) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate session id: %w", err)
	}
	id := hex.EncodeToString(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purgeExpiredLocked(now)
	// Bound retained sessions: expired entries are purged above, but
	// a login flood within TTL could still grow the map — evict the
	// soonest-expiring entries past the cap.
	const maxSessions = 4096
	for len(s.sessions) >= maxSessions {
		var oldestID string
		var oldestExpiry time.Time
		for sid, sess := range s.sessions {
			if oldestID == "" || sess.expiry.Before(oldestExpiry) {
				oldestID, oldestExpiry = sid, sess.expiry
			}
		}
		if oldestID == "" {
			break
		}
		delete(s.sessions, oldestID)
		if s.sessionStore != nil {
			_ = s.sessionStore.Delete(context.Background(), oldestID)
		}
	}
	expiry := now.Add(s.ttl)
	if s.sessionStore != nil {
		raw, merr := json.Marshal(identity)
		if merr != nil {
			return "", fmt.Errorf("encode session identity: %w", merr)
		}
		if perr := s.sessionStore.Put(context.Background(), model.Session{
			ID: id, Identity: raw, Expiry: expiry, CreatedAt: now.UTC(),
		}); perr != nil {
			return "", fmt.Errorf("persist session: %w", perr)
		}
	}
	s.sessions[id] = session{identity: identity, expiry: expiry}
	return id, nil
}

// ValidSession reports whether id is a live session.
func (s *Service) ValidSession(id string) bool {
	_, ok := s.SessionIdentity(id)
	return ok
}

// SessionIdentity returns the identity bound to a live session. Role
// permissions are refreshed from the current role definitions so RBAC
// changes (e.g. via the Settings UI) apply to live sessions immediately;
// managed membership is re-resolved live too (disable/delete/group
// removal revokes the session — see S5 fix), while direct group grants
// are refreshed at login.
func (s *Service) SessionIdentity(id string) (Identity, bool) {
	if strings.TrimSpace(id) == "" {
		return Identity{}, false
	}
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok || !time.Now().Before(sess.expiry) {
		return Identity{}, false
	}
	identity := sess.identity
	identity.Permissions = s.permissionsWithDirect(identity.Roles, identity.groupPerms)
	// Local profile customization is display-only: refresh it from the
	// current settings so header/profile edits apply to live sessions
	// without re-login.
	if identity.Provider == "local" {
		identity.Email = s.email
		identity.DisplayName = s.displayName
		identity.FirstName = s.firstName
		identity.LastName = s.lastName
		identity.Title = s.title
		identity.Bio = s.bio
		identity.ShowConsole = s.showConsole
	}
	if identity.Provider == "managed" && s.userStore != nil {
		if userID, ok := strings.CutPrefix(identity.Subject, "user:"); ok && userID != "" {
			// Fail closed: a disabled or deleted managed user's
			// session dies immediately (previously it stayed valid
			// until expiry). Group membership changes also take
			// effect live via a full identity rebuild.
			u, uerr := s.userStore.GetByID(context.Background(), userID)
			if uerr != nil || u.Disabled {
				return Identity{}, false
			}
			if !slices.Equal(u.Groups, identity.Groups) {
				fresh, ferr := s.identityForManagedUser(context.Background(), u)
				if ferr != nil {
					return Identity{}, false
				}
				identity = *fresh
			} else {
				identity.ShowConsole = u.ShowConsole
				identity.Email = u.Email
				identity.DisplayName = u.DisplayName
				identity.FirstName = u.FirstName
				identity.LastName = u.LastName
				identity.Title = u.Title
				identity.Bio = u.Bio
			}
		}
	}
	return identity, true
}

// AdoptSessionsFrom carries live sessions over from another service
// instance (used when settings rebuild the auth service) so a settings
// save does not log out the operator saving it.
func (s *Service) AdoptSessionsFrom(other *Service) {
	if other == nil || other == s {
		return
	}
	other.mu.RLock()
	copied := make(map[string]session, len(other.sessions))
	for id, sess := range other.sessions {
		copied[id] = sess
	}
	other.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purgeExpiredLocked(now)
	for id, sess := range copied {
		if now.Before(sess.expiry) {
			s.sessions[id] = sess
		}
	}
}

// deleteSessionsForSubject revokes every live session of one subject
// (account disable/delete). Sessions are also re-validated per request
// in SessionIdentity, so this is cleanup/defense in depth; persistence
// errors are returned so callers can log them.
func (s *Service) deleteSessionsForSubject(subject string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var firstErr error
	for id, sess := range s.sessions {
		if sess.identity.Subject == subject {
			delete(s.sessions, id)
			if s.sessionStore != nil {
				if err := s.sessionStore.Delete(context.Background(), id); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

// DeleteSession revokes a session (logout). The persisted copy is
// deleted first so a restart cannot resurrect the session; on error the
// in-memory session is kept and the error returned.
func (s *Service) DeleteSession(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionStore != nil {
		if err := s.sessionStore.Delete(context.Background(), id); err != nil {
			return fmt.Errorf("delete persisted session: %w", err)
		}
	}
	delete(s.sessions, id)
	return nil
}

func (s *Service) purgeExpiredLocked(now time.Time) {
	for id, sess := range s.sessions {
		if now.After(sess.expiry) {
			delete(s.sessions, id)
			if s.sessionStore != nil {
				_ = s.sessionStore.Delete(context.Background(), id)
			}
		}
	}
}
