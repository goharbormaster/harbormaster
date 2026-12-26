package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Cluster tokens for apiserver webhook authentication
// (docs/oidc-clusters.md): short-lived HS256 JWTs minted by
// HarborMaster for one cluster, validated by the TokenReview
// webhook endpoint. The signing key lives in
// <dataDir>/credentials/webhook-signing.key (0600), generated on
// first use; rotating it invalidates outstanding cluster tokens
// (personal API tokens keep working via IdentityForToken).

const clusterTokenTTL = 24 * time.Hour

// ClusterTokenClaims is the signed payload of a cluster token.
type ClusterTokenClaims struct {
	Subject   string   `json:"sub"`
	Username  string   `json:"username"`
	Groups    []string `json:"groups,omitempty"`
	ClusterID string   `json:"cid"`
	IssuedAt  int64    `json:"iat"`
	ExpiresAt int64    `json:"exp"`
	Type      string   `json:"typ"`
}

const clusterTokenType = "km-cluster"

func clusterSigningKeyPath(dataDir string) string {
	return filepath.Join(dataDir, "credentials", "webhook-signing.key")
}

// RetireClusterSigningKeyFile renames the legacy file-backed cluster signing
// key to "<path>.migrated" once it has been custodied in the Quartermaster, so
// a plaintext key copy does not linger under the data directory. Idempotent:
// a missing file is a no-op and an existing ".migrated" copy wins.
func RetireClusterSigningKeyFile(dataDir string) error {
	path := clusterSigningKeyPath(dataDir)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	if _, err := os.Stat(path + ".migrated"); err == nil {
		return os.Remove(path)
	}
	return os.Rename(path, path+".migrated")
}

// LoadOrCreateClusterSigningKey reads (or generates and persists)
// the cluster-token signing key for a data directory.
func LoadOrCreateClusterSigningKey(dataDir string) ([]byte, error) {
	path := clusterSigningKeyPath(dataDir)
	if data, err := os.ReadFile(path); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(key) < 16 {
			return nil, fmt.Errorf("decoding cluster signing key %q: %w", path, err)
		}
		return key, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("reading cluster signing key %q: %w", path, err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("generating cluster signing key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating credentials directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(raw)), 0o600); err != nil {
		return nil, fmt.Errorf("writing cluster signing key: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("committing cluster signing key: %w", err)
	}
	return raw, nil
}

func b64url(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func signClusterTokenWithKey(key []byte, claims ClusterTokenClaims) (string, error) {
	header := b64url([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	body := header + "." + b64url(payloadBytes)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(body))
	return body + "." + b64url(mac.Sum(nil)), nil
}

func parseClusterTokenWithKey(key []byte, token string) (ClusterTokenClaims, error) {
	var claims ClusterTokenClaims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return claims, errors.New("malformed cluster token")
	}
	body := parts[0] + "." + parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return claims, fmt.Errorf("decoding cluster token signature: %w", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(body))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return claims, errors.New("cluster token signature mismatch")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims, fmt.Errorf("decoding cluster token payload: %w", err)
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return claims, fmt.Errorf("decoding cluster token claims: %w", err)
	}
	if claims.Type != clusterTokenType {
		return claims, errors.New("not a cluster token")
	}
	if claims.ExpiresAt <= time.Now().Unix() {
		return claims, errors.New("cluster token expired")
	}
	return claims, nil
}

// SignClusterToken mints a 24h cluster token for identity on the
// given cluster, using the service's signing key.
func (s *Service) SignClusterToken(clusterID string, identity Identity) (string, time.Time, error) {
	if s == nil || len(s.clusterSigningKey) == 0 {
		return "", time.Time{}, fmt.Errorf("cluster signing key unavailable")
	}
	now := time.Now()
	exp := now.Add(clusterTokenTTL)
	claims := ClusterTokenClaims{
		Subject:   identity.Subject,
		Username:  identity.Username,
		Groups:    append([]string(nil), identity.Groups...),
		ClusterID: clusterID,
		IssuedAt:  now.Unix(),
		ExpiresAt: exp.Unix(),
		Type:      clusterTokenType,
	}
	tok, err := signClusterTokenWithKey(s.clusterSigningKey, claims)
	return tok, exp, err
}

// ParseClusterToken validates a cluster token against the
// service's signing key.
func (s *Service) ParseClusterToken(token string) (ClusterTokenClaims, error) {
	if s == nil || len(s.clusterSigningKey) == 0 {
		return ClusterTokenClaims{}, fmt.Errorf("cluster signing key unavailable")
	}
	return parseClusterTokenWithKey(s.clusterSigningKey, token)
}
