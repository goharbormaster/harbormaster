package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Personal API tokens: per-user bearer credentials minted from the
// user-settings dialog ("generate token"), usable as
// Authorization: Bearer <token> with the same effect as a login session
// for the minting identity. Only SHA-256 hashes are stored, in the
// shared storage backend (storage.TokenStore: the api_tokens table on
// Postgres/MySQL, or api-tokens.json next to the JSON cluster store —
// the same DSN as clusters, deliberately separate from settings.json so
// Settings saves never touch them). The plaintext is shown exactly
// once, at creation.
//
// Roles are resolved fresh at authentication time from the stored
// group snapshot, mirroring session behavior after RBAC changes.

const (
	tokenPrefix          = "km_pat_"
	maxTokensPerSubject  = 20
	tokenLastUsedPersist = time.Minute
)

// ErrTooManyTokens is returned by CreatePersonalToken when the subject
// already has the maximum number of active tokens.
var ErrTooManyTokens = errors.New("too many active tokens")

// StoredToken is the persisted token record (defined in model so the
// storage layer can use it without an import cycle).
type StoredToken = model.APIToken

// TokenMeta is the safe-to-serve view of a stored token (no hash).
type TokenMeta struct {
	ID        string     `json:"id"`
	Label     string     `json:"label,omitempty"`
	Subject   string     `json:"subject"`
	UserID    string     `json:"userId,omitempty"` // managed user ID, when linked
	Provider  string     `json:"provider"`
	CreatedAt time.Time  `json:"createdAt"`
	LastUsed  *time.Time `json:"lastUsedAt,omitempty"`
	Revoked   bool       `json:"revoked,omitempty"`
}

func tokenMeta(t model.APIToken) TokenMeta {
	m := TokenMeta{
		ID: t.ID, Label: t.Label, Subject: t.Subject, UserID: t.UserID, Provider: t.Provider,
		CreatedAt: t.CreatedAt, Revoked: t.Revoked,
	}
	if !t.LastUsed.IsZero() {
		lu := t.LastUsed
		m.LastUsed = &lu
	}
	return m
}

func hashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plaintext)))
	return hex.EncodeToString(sum[:])
}

func newTokenID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate token id: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

func generateTokenPlaintext() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return tokenPrefix + hex.EncodeToString(raw), nil
}

// --- Service API ---

// CreatePersonalToken mints a token for the given identity. The
// plaintext is returned once; only its hash is stored.
func (s *Service) CreatePersonalToken(ctx context.Context, identity Identity, label string) (string, TokenMeta, error) {
	if s == nil || s.tokenStore == nil {
		return "", TokenMeta{}, fmt.Errorf("personal tokens are not available")
	}
	plaintext, err := generateTokenPlaintext()
	if err != nil {
		return "", TokenMeta{}, err
	}
	id, err := newTokenID()
	if err != nil {
		return "", TokenMeta{}, err
	}
	stored := model.APIToken{
		ID:        id,
		Label:     strings.TrimSpace(label),
		Subject:   identity.Subject,
		Provider:  identity.Provider,
		Username:  identity.Username,
		Email:     identity.Email,
		Groups:    append([]string(nil), identity.Groups...),
		Hash:      hashToken(plaintext),
		CreatedAt: time.Now(),
	}
	// Managed users' tokens link back to the user record ("tokens near
	// the user"): authentication then re-resolves identity fresh from
	// the directory, so membership/role changes and account disabling
	// apply to live tokens immediately.
	if identity.Provider == "managed" {
		if uid, ok := managedUserIDFromSubject(identity.Subject); ok {
			stored.UserID = uid
		}
	}

	// Serialize cap-check + insert so concurrent creates cannot both
	// slip past the per-user limit.
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	all, err := s.tokenStore.List(ctx)
	if err != nil {
		return "", TokenMeta{}, fmt.Errorf("list api tokens: %w", err)
	}
	active := 0
	for _, t := range all {
		if t.Subject == identity.Subject && !t.Revoked {
			active++
		}
	}
	if active >= maxTokensPerSubject {
		return "", TokenMeta{}, fmt.Errorf("%w (max %d per user); revoke one first", ErrTooManyTokens, maxTokensPerSubject)
	}
	if err := s.tokenStore.Upsert(ctx, stored); err != nil {
		return "", TokenMeta{}, fmt.Errorf("store api token: %w", err)
	}
	return plaintext, tokenMeta(stored), nil
}

// ListPersonalTokens returns metadata for the subject's tokens,
// newest first.
func (s *Service) ListPersonalTokens(ctx context.Context, subject string) ([]TokenMeta, error) {
	if s == nil || s.tokenStore == nil {
		return []TokenMeta{}, nil
	}
	all, err := s.tokenStore.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	out := []TokenMeta{}
	for _, t := range all {
		if t.Subject == subject {
			out = append(out, tokenMeta(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// RevokePersonalToken marks one of the subject's tokens revoked. It
// reports false (without error) when the token does not exist, belongs
// to another subject, or is already revoked.
func (s *Service) RevokePersonalToken(ctx context.Context, subject, id string) (bool, error) {
	if s == nil || s.tokenStore == nil {
		return false, nil
	}
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()

	tok, err := s.tokenStore.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrTokenNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("get api token: %w", err)
	}
	if tok.Subject != subject || tok.Revoked {
		return false, nil
	}
	tok.Revoked = true
	if err := s.tokenStore.Upsert(ctx, tok); err != nil {
		return false, fmt.Errorf("revoke api token: %w", err)
	}
	delete(s.tokenLastUsedPersisted, id)
	return true, nil
}

// IdentityForToken resolves a personal API token to a fresh identity
// (roles re-resolved from the stored group snapshot). It reports false
// for unknown/revoked tokens and on store failures (fail closed).
func (s *Service) IdentityForToken(ctx context.Context, token string) (*Identity, bool) {
	if s == nil || s.tokenStore == nil {
		return nil, false
	}
	stored, err := s.tokenStore.GetByHash(ctx, hashToken(token))
	if err != nil {
		if !errors.Is(err, storage.ErrTokenNotFound) {
			slog.Warn("api token lookup failed", "error", err)
		}
		return nil, false
	}
	if stored.Revoked {
		return nil, false
	}
	s.persistTokenLastUsed(ctx, stored)

	// Tokens linked to a managed user resolve fresh from the user
	// record (also enforces disabled accounts), instead of from the
	// snapshot taken at mint time.
	if stored.UserID != "" {
		return s.identityForManagedToken(ctx, stored.UserID)
	}

	identity := Identity{
		Subject:  stored.Subject,
		Username: stored.Username,
		Email:    stored.Email,
		Provider: stored.Provider,
		Groups:   append([]string(nil), stored.Groups...),
	}
	switch stored.Provider {
	case "local":
		identity.Roles = []Role{RoleAdmin}
	case "token":
		identity.Roles, identity.groupPerms = s.groupGrants(ctx, []string{s.tokenGroup})
	default: // oidc, ldap, others: fresh local group resolution
		identity.Roles, identity.groupPerms = s.groupGrants(ctx, stored.Groups)
	}
	identity.Permissions = s.permissionsWithDirect(identity.Roles, identity.groupPerms)
	return &identity, true
}

// persistTokenLastUsed records token usage, throttled per token so a
// token-authenticated request does not write to the store on every call.
// Best effort: failures are logged at debug level and never fail auth.
func (s *Service) persistTokenLastUsed(ctx context.Context, stored model.APIToken) {
	now := time.Now()
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if s.tokenLastUsedPersisted == nil {
		s.tokenLastUsedPersisted = make(map[string]time.Time)
	}
	if last, ok := s.tokenLastUsedPersisted[stored.ID]; ok && now.Sub(last) < tokenLastUsedPersist {
		return
	}
	s.tokenLastUsedPersisted[stored.ID] = now
	stored.LastUsed = now
	if err := s.tokenStore.Upsert(ctx, stored); err != nil {
		slog.Debug("failed to persist api token last-used", "error", err)
	}
}
