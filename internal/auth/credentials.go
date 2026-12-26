package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrOIDCCredentialNotFound is returned when no stored OIDC
// credential exists for a (subject, issuer, client) triple.
var ErrOIDCCredentialNotFound = errors.New("oidc credential not found")

// OIDCCredential is one brokered OIDC credential record: the
// refresh token minted by a browser login round-trip (either the
// normal UI OIDC login or the dedicated broker flow), keyed by the
// HarborMaster identity subject that owns it. The cluster exec
// helper (`harbormaster credential get-token`) reads this store,
// refreshes via TokenEndpoint, and emits ExecCredential JSON so
// client-go can authenticate to clusters trusting the same issuer.
type OIDCCredential struct {
	Subject       string    `json:"subject"`             // HarborMaster identity subject (store key part)
	IDSubject     string    `json:"idSubject,omitempty"` // IdP "sub" claim, informational
	Username      string    `json:"username,omitempty"`  // IdP username/email at broker time
	Issuer        string    `json:"issuer"`
	ClientID      string    `json:"clientId"`
	TokenEndpoint string    `json:"tokenEndpoint"`
	RefreshToken  string    `json:"refreshToken"`
	IDToken       string    `json:"idToken,omitempty"`
	AccessToken   string    `json:"accessToken,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// PreferredToken returns the token presented to the cluster API:
// the ID token (signed for the cluster's OIDC client audience)
// when present, else the access token.
func (c OIDCCredential) PreferredToken() string {
	if c.IDToken != "" {
		return c.IDToken
	}
	return c.AccessToken
}

func normalizeIssuer(issuer string) string {
	return strings.TrimRight(strings.TrimSpace(issuer), "/")
}

func credentialKey(subject, issuer, clientID string) string {
	return subject + "|" + normalizeIssuer(issuer) + "|" + clientID
}

// CredentialBackend persists brokered OIDC credentials. The default is
// the local JSON file; the server wires a Quartermaster-backed one so
// every replica of an HA deployment sees the same tokens.
type CredentialBackend interface {
	Load(ctx context.Context) ([]OIDCCredential, error)
	Save(ctx context.Context, creds []OIDCCredential) error
}

// CredentialStore persists brokered OIDC credentials to
// <dataDir>/credentials/oidc.json (0600, atomic writes) or, when a
// backend is wired, to that backend (the Quartermaster in the server).
type CredentialStore struct {
	mu      sync.RWMutex
	path    string
	backend CredentialBackend
	creds   map[string]OIDCCredential
}

func oidcCredentialsPath(dataDir string) string {
	return filepath.Join(dataDir, "credentials", "oidc.json")
}

// NewCredentialStore opens (or lazily creates) the credential store
// under dataDir. A missing file is an empty store.
func NewCredentialStore(dataDir string) (*CredentialStore, error) {
	return NewCredentialStoreWithBackend(dataDir, nil)
}

// NewCredentialStoreWithBackend opens the credential store through a
// persistence backend (nil = the local JSON file).
func NewCredentialStoreWithBackend(dataDir string, backend CredentialBackend) (*CredentialStore, error) {
	s := &CredentialStore{
		path:    oidcCredentialsPath(dataDir),
		backend: backend,
		creds:   make(map[string]OIDCCredential),
	}
	var list []OIDCCredential
	if backend != nil {
		loaded, err := backend.Load(context.Background())
		if err != nil {
			return nil, fmt.Errorf("load oidc credentials: %w", err)
		}
		list = loaded
	} else {
		data, err := os.ReadFile(s.path)
		if err != nil {
			if os.IsNotExist(err) {
				return s, nil
			}
			return nil, fmt.Errorf("read oidc credentials %q: %w", s.path, err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return s, nil
		}
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("parse oidc credentials %q: %w", s.path, err)
		}
	}
	for _, c := range list {
		s.creds[credentialKey(c.Subject, c.Issuer, c.ClientID)] = c
	}
	return s, nil
}

func (s *CredentialStore) saveLocked() error {
	list := make([]OIDCCredential, 0, len(s.creds))
	for _, c := range s.creds {
		list = append(list, c)
	}
	if s.backend != nil {
		if err := s.backend.Save(context.Background(), list); err != nil {
			return fmt.Errorf("persist oidc credentials: %w", err)
		}
		return nil
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal oidc credentials: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credentials directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".oidc-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp credentials file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write credentials file: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod credentials file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close credentials file: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit credentials file %q: %w", s.path, err)
	}
	return nil
}

// Get returns the stored credential for the exact triple.
func (s *CredentialStore) Get(subject, issuer, clientID string) (OIDCCredential, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.creds[credentialKey(subject, issuer, clientID)]
	return c, ok
}

// LatestForIssuer returns the most recently updated credential for
// an issuer (and client, when given) — the exec helper's fallback
// when no subject was pinned in the kubeconfig.
func (s *CredentialStore) LatestForIssuer(issuer, clientID string) (OIDCCredential, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best OIDCCredential
	found := false
	for _, c := range s.creds {
		if normalizeIssuer(c.Issuer) != normalizeIssuer(issuer) {
			continue
		}
		if clientID != "" && c.ClientID != clientID {
			continue
		}
		if !found || c.UpdatedAt.After(best.UpdatedAt) {
			best = c
			found = true
		}
	}
	return best, found
}

// Put stores (or replaces) a credential and persists the store.
func (s *CredentialStore) Put(cred OIDCCredential) error {
	cred.Issuer = normalizeIssuer(cred.Issuer)
	cred.UpdatedAt = time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	key := credentialKey(cred.Subject, cred.Issuer, cred.ClientID)
	prev, existed := s.creds[key]
	s.creds[key] = cred
	if err := s.saveLocked(); err != nil {
		if existed {
			s.creds[key] = prev
		} else {
			delete(s.creds, key)
		}
		return err
	}
	return nil
}

const credentialRefreshSkew = time.Minute

// GetValidToken returns a currently valid token for the
// credential, refreshing it (and rotating the stored refresh
// token) when expired or near expiry. clientSecret comes from the
// environment at runtime (HARBORMASTER_OIDC_CLIENT_SECRET) and is
// never persisted here. Resolution order: exact (subject, issuer,
// client) match; only an empty subject (interactive CLI helper)
// falls back to the latest credential for the issuer. A pinned
// subject NEVER falls back to another user's credential.
func (s *CredentialStore) GetValidToken(ctx context.Context, subject, issuer, clientID, clientSecret string) (string, time.Time, error) {
	cred, ok := s.Get(subject, issuer, clientID)
	if !ok && subject == "" {
		// Latest-for-issuer fallback only for unpinned (CLI helper)
		// calls. With a subject pinned (server-side inspect/connect),
		// falling back would spend another user's credential — e.g.
		// presenting an admin's brokered token to a caller-supplied
		// apiserver — so require the exact match.
		cred, ok = s.LatestForIssuer(issuer, clientID)
	}
	if !ok {
		return "", time.Time{}, fmt.Errorf("%w for issuer %q", ErrOIDCCredentialNotFound, issuer)
	}
	if tok := cred.PreferredToken(); tok != "" && time.Until(cred.ExpiresAt) > credentialRefreshSkew {
		return tok, cred.ExpiresAt, nil
	}
	if cred.RefreshToken == "" {
		if tok := cred.PreferredToken(); tok != "" {
			return tok, cred.ExpiresAt, nil
		}
		return "", time.Time{}, fmt.Errorf("oidc credential for issuer %q has no usable token (re-run the broker login)", issuer)
	}
	if err := s.refresh(ctx, &cred, clientSecret); err != nil {
		return "", time.Time{}, err
	}
	if err := s.Put(cred); err != nil {
		return "", time.Time{}, fmt.Errorf("persist refreshed oidc credential: %w", err)
	}
	tok := cred.PreferredToken()
	if tok == "" {
		return "", time.Time{}, fmt.Errorf("refresh for issuer %q returned no token", issuer)
	}
	return tok, cred.ExpiresAt, nil
}

type refreshTokenResponse struct {
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

func (s *CredentialStore) refresh(ctx context.Context, cred *OIDCCredential, clientSecret string) error {
	if cred.TokenEndpoint == "" {
		return fmt.Errorf("oidc credential for issuer %q has no token endpoint (re-run the broker login)", cred.Issuer)
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {cred.RefreshToken},
	}
	if clientSecret == "" && cred.ClientID != "" {
		form.Set("client_id", cred.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cred.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("building refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if clientSecret != "" {
		req.SetBasicAuth(cred.ClientID, clientSecret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("refreshing oidc token for issuer %q: %w", cred.Issuer, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr refreshTokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return fmt.Errorf("decoding refresh response (status %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || tr.Error != "" {
		detail := tr.Error
		if tr.ErrorDesc != "" {
			detail += ": " + tr.ErrorDesc
		}
		if detail == "" {
			detail = strings.TrimSpace(string(body))
		}
		return fmt.Errorf("refreshing oidc token for issuer %q failed (status %d): %s", cred.Issuer, resp.StatusCode, detail)
	}
	if tr.AccessToken != "" {
		cred.AccessToken = tr.AccessToken
	}
	if tr.IDToken != "" {
		cred.IDToken = tr.IDToken
	}
	if tr.RefreshToken != "" {
		cred.RefreshToken = tr.RefreshToken
	}
	expiresIn := tr.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 300
	}
	cred.ExpiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second)
	cred.UpdatedAt = time.Now()
	return nil
}
