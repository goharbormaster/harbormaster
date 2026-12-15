package stores

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func sampleToken(id, hash string) model.APIToken {
	return model.APIToken{
		ID: id, Label: "cli", Subject: "sub-1", Provider: "oidc",
		Username: "jdoe", Email: "jdoe@example.com", Groups: []string{"hm-viewers"},
		Hash: hash, CreatedAt: time.Now().UTC(),
	}
}

func TestJSONTokenStoreCRUDAndNotFound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "api-tokens.json")
	store, err := NewJSONTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := store.GetByID(ctx, "missing"); !errors.Is(err, ErrTokenNotFound) {
		t.Errorf("GetByID missing: want ErrTokenNotFound, got %v", err)
	}
	if _, err := store.GetByHash(ctx, "deadbeef"); !errors.Is(err, ErrTokenNotFound) {
		t.Errorf("GetByHash missing: want ErrTokenNotFound, got %v", err)
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 0 {
		t.Errorf("List empty = %v, %v", list, err)
	}

	tok := sampleToken("tok-1", "hash-1")
	if err := store.Upsert(ctx, tok); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetByID(ctx, "tok-1")
	if err != nil || got.Hash != "hash-1" || got.Label != "cli" {
		t.Errorf("GetByID after upsert = %+v, %v", got, err)
	}
	got, err = store.GetByHash(ctx, "hash-1")
	if err != nil || got.ID != "tok-1" {
		t.Errorf("GetByHash after upsert = %+v, %v", got, err)
	}

	// Upsert updates in place (revoke flow).
	tok.Revoked = true
	if err := store.Upsert(ctx, tok); err != nil {
		t.Fatal(err)
	}
	got, _ = store.GetByID(ctx, "tok-1")
	if !got.Revoked {
		t.Error("revoked flag not persisted")
	}

	// Durability: a fresh store over the same file sees the record.
	reopened, err := NewJSONTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.GetByID(ctx, "tok-1"); err != nil {
		t.Errorf("token not persisted to disk: %v", err)
	}
	list, err = reopened.List(ctx)
	if err != nil || len(list) != 1 {
		t.Errorf("reopened List = %v, %v", list, err)
	}
}

func TestJSONTokenStoreCancelledContext(t *testing.T) {
	store, err := NewJSONTokenStore(filepath.Join(t.TempDir(), "t.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := store.List(ctx); err == nil {
		t.Error("List with cancelled ctx must fail")
	}
	if _, err := store.GetByID(ctx, "x"); err == nil {
		t.Error("GetByID with cancelled ctx must fail")
	}
	if _, err := store.GetByHash(ctx, "x"); err == nil {
		t.Error("GetByHash with cancelled ctx must fail")
	}
	if err := store.Upsert(ctx, sampleToken("x", "y")); err == nil {
		t.Error("Upsert with cancelled ctx must fail")
	}
}
