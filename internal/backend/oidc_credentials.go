package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// oidcCredentialPrefix names the system records holding brokered OIDC
// credentials (kind oidc-refresh-token).
const oidcCredentialPrefix = "system/oidc-credential/"

// vaultCredentialBackend persists brokered OIDC credentials as
// Quartermaster system records, so every replica of an HA deployment
// sees the same tokens. The legacy JSON file is migrated once.
type vaultCredentialBackend struct {
	vault    *quartermaster.Service
	dataDir  string
	mu       sync.Mutex
	migrated bool
}

// oidcCredentialName is the stable record name for a credential
// (subject + issuer + client ID hashed: names must be short and unique).
func oidcCredentialName(c auth.OIDCCredential) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		c.Subject, strings.TrimRight(c.Issuer, "/"), c.ClientID,
	}, "|")))
	return oidcCredentialPrefix + hex.EncodeToString(sum[:8])
}

// Load returns every custodied credential (after the one-time file import).
func (b *vaultCredentialBackend) Load(ctx context.Context) ([]auth.OIDCCredential, error) {
	if err := b.migrateLegacyFile(ctx); err != nil {
		return nil, err
	}
	entries, err := b.vault.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []auth.OIDCCredential{}
	for _, e := range entries {
		if !e.System || e.Kind != model.QuartermasterKindOIDCRefreshToken || !strings.HasPrefix(e.Name, oidcCredentialPrefix) {
			continue
		}
		raw, err := b.vault.Resolve(ctx, e.ID)
		if err != nil {
			return nil, fmt.Errorf("resolve oidc credential %q: %w", e.Name, err)
		}
		var cred auth.OIDCCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("decode oidc credential %q: %w", e.Name, err)
		}
		out = append(out, cred)
	}
	return out, nil
}

// Save upserts every credential as a system record.
func (b *vaultCredentialBackend) Save(ctx context.Context, creds []auth.OIDCCredential) error {
	for _, cred := range creds {
		payload, err := json.Marshal(cred)
		if err != nil {
			return err
		}
		name := oidcCredentialName(cred)
		if _, err := b.vault.UpsertSystemByName(ctx, name, model.QuartermasterKindOIDCRefreshToken, string(payload)); err != nil {
			return err
		}
	}
	return nil
}

// migrateLegacyFile imports credentials/oidc.json once, then renames it
// (kept as a migration source, never rewritten).
func (b *vaultCredentialBackend) migrateLegacyFile(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.migrated {
		return nil
	}
	path := filepath.Join(b.dataDir, "credentials", "oidc.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			b.migrated = true
			return nil
		}
		return err
	}
	var list []auth.OIDCCredential
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &list); err != nil {
			return fmt.Errorf("parse legacy oidc credentials: %w", err)
		}
	}
	for _, cred := range list {
		name := oidcCredentialName(cred)
		if _, err := b.vault.GetSystemByName(ctx, name, model.QuartermasterKindOIDCRefreshToken); err == nil {
			continue
		} else if !errors.Is(err, storage.ErrQuartermasterEntryNotFound) {
			return err
		}
		payload, err := json.Marshal(cred)
		if err != nil {
			return err
		}
		if _, err := b.vault.CreateSystem(ctx, name, model.QuartermasterKindOIDCRefreshToken, string(payload)); err != nil {
			return err
		}
	}
	if err := os.Rename(path, path+".migrated"); err != nil {
		return err
	}
	b.migrated = true
	return nil
}
