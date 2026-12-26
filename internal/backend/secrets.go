package backend

import (
	"context"
	"fmt"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
)

// resolveConfigSecrets replaces Quartermaster references ("qm:<id>") in
// secret-bearing settings with their secrets. The stored settings keep the
// references; only the in-memory runtime config gets the plaintext.
// Plaintext values (legacy) pass through unchanged.
func resolveConfigSecrets(ctx context.Context, cfg *config.Config, qm *quartermaster.Service) error {
	if qm == nil || cfg == nil {
		return nil
	}
	var err error
	if cfg.OIDCClientSecret, err = qm.ResolveRef(ctx, cfg.OIDCClientSecret); err != nil {
		return fmt.Errorf("oidc client secret: %w", err)
	}
	if cfg.LDAPBindPassword, err = qm.ResolveRef(ctx, cfg.LDAPBindPassword); err != nil {
		return fmt.Errorf("ldap bind password: %w", err)
	}
	if cfg.RedisURL, err = qm.ResolveRef(ctx, cfg.RedisURL); err != nil {
		return fmt.Errorf("redis url: %w", err)
	}
	return nil
}
