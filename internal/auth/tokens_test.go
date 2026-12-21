package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

func newTokenTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := New(config.Config{
		DataDir:       t.TempDir(),
		AuthUsername:  "admin",
		AuthPassword:  "correct-horse",
		GroupMappings: []config.GroupMapping{{External: "hm-viewers", Local: "hm-viewers"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateGroup(context.Background(), GroupInput{Name: "hm-viewers", Roles: []string{"viewer"}}); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestPersonalTokenLifecycle(t *testing.T) {
	svc := newTokenTestService(t)
	ctx := context.Background()
	identity := svc.NewOIDCIdentity(context.Background(), "sub-1", "jdoe", "jdoe@example.com", []string{"hm-viewers"})

	plaintext, meta, err := svc.CreatePersonalToken(ctx, *identity, "laptop cli")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plaintext, "km_pat_") || len(plaintext) < 40 {
		t.Errorf("token format unexpected: %q", plaintext)
	}
	if meta.Label != "laptop cli" || meta.Subject != "sub-1" || meta.Revoked {
		t.Errorf("meta = %+v", meta)
	}

	// Token authenticates as the minting identity with fresh roles.
	got, ok := svc.IdentityForToken(ctx, plaintext)
	if !ok {
		t.Fatal("fresh token should authenticate")
	}
	if got.Subject != "sub-1" || got.Username != "jdoe" || got.Provider != "oidc" {
		t.Errorf("identity from token = %+v", got)
	}
	if !got.HasPermission(PermClustersRead) || got.HasPermission(PermSettingsWrite) {
		t.Errorf("viewer token permissions wrong: %v", got.Permissions)
	}

	// Listed for owner only, without secrets.
	list, err := svc.ListPersonalTokens(ctx, "sub-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != meta.ID {
		t.Fatalf("list = %+v", list)
	}
	other, err := svc.ListPersonalTokens(ctx, "someone-else")
	if err != nil || len(other) != 0 {
		t.Errorf("tokens must not leak across subjects: %v %v", other, err)
	}

	// Revoke: token stops working, other subjects unaffected.
	revoked, err := svc.RevokePersonalToken(ctx, "sub-1", meta.ID)
	if err != nil || !revoked {
		t.Fatalf("revoke = %v, %v", revoked, err)
	}
	if _, ok := svc.IdentityForToken(ctx, plaintext); ok {
		t.Error("revoked token must not authenticate")
	}
	revoked, err = svc.RevokePersonalToken(ctx, "sub-1", meta.ID)
	if err != nil || revoked {
		t.Errorf("double revoke = %v, %v; want false, nil", revoked, err)
	}
}

func TestPersonalTokenPersistenceAndWrongToken(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, AuthUsername: "admin", AuthPassword: "pw"}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	plaintext, _, err := svc.CreatePersonalToken(ctx, *svc.LocalIdentity(), "persisted")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.IdentityForToken(ctx, plaintext+"x"); ok {
		t.Error("tampered token must not authenticate")
	}
	if _, ok := svc.IdentityForToken(ctx, "km_pat_deadbeef"); ok {
		t.Error("unknown token must not authenticate")
	}

	// Fresh service over the same data dir still recognizes the token
	// (and it grants the local admin identity).
	svc2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := svc2.IdentityForToken(ctx, plaintext)
	if !ok || got.Provider != "local" || !got.HasPermission(PermSettingsWrite) {
		t.Errorf("persisted token identity = %+v ok=%v", got, ok)
	}
}

// TestPersonalTokenSurvivesServiceRebuild mirrors the settings-save
// flow: a rebuilt auth service gets the SAME token store instance via
// WithTokenStore, so tokens keep working across rebuilds.
func TestPersonalTokenSurvivesServiceRebuild(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ts, err := storage.NewTokenStore("", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()

	cfg := config.Config{DataDir: dir, AuthUsername: "admin", AuthPassword: "pw"}
	svc, err := New(cfg, WithTokenStore(ts))
	if err != nil {
		t.Fatal(err)
	}
	plaintext, _, err := svc.CreatePersonalToken(ctx, *svc.LocalIdentity(), "before-save")
	if err != nil {
		t.Fatal(err)
	}

	svc2, err := New(cfg, WithTokenStore(ts))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := svc2.IdentityForToken(ctx, plaintext)
	if !ok || got.Provider != "local" {
		t.Errorf("token after rebuild = %+v ok=%v, want local identity", got, ok)
	}
}

func TestPersonalTokenCap(t *testing.T) {
	svc := newTokenTestService(t)
	ctx := context.Background()
	identity := svc.LocalIdentity()
	for i := 0; i < maxTokensPerSubject; i++ {
		if _, _, err := svc.CreatePersonalToken(ctx, *identity, ""); err != nil {
			t.Fatalf("token %d: %v", i, err)
		}
	}
	if _, _, err := svc.CreatePersonalToken(ctx, *identity, ""); err == nil {
		t.Error("token creation beyond cap should fail")
	}
}
