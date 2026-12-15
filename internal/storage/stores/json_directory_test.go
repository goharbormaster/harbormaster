package stores

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestJSONUserStoreCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "users.json")
	store, err := NewJSONUserStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := store.GetByID(ctx, "missing"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("GetByID missing: want ErrUserNotFound, got %v", err)
	}
	u := model.UserAccount{
		ID: "u1", Username: "jdoe", Email: "jdoe@example.com", PasswordHash: "$2a$hash",
		Groups: []string{"ops"}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := store.Upsert(ctx, u); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetByID(ctx, "u1")
	if err != nil || got.Username != "jdoe" || got.PasswordHash != "$2a$hash" {
		t.Errorf("GetByID = %+v, %v", got, err)
	}

	reopened, err := NewJSONUserStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.GetByID(ctx, "u1"); err != nil {
		t.Errorf("user not persisted: %v", err)
	}
	list, err := reopened.List(ctx)
	if err != nil || len(list) != 1 {
		t.Errorf("List = %v, %v", list, err)
	}

	if err := store.Delete(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetByID(ctx, "u1"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("after delete: want ErrUserNotFound, got %v", err)
	}
	// Deleting a missing user is a no-op.
	if err := store.Delete(ctx, "u1"); err != nil {
		t.Errorf("second delete: %v", err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.List(cctx); err == nil {
		t.Error("List with cancelled ctx must fail")
	}
	if err := store.Upsert(cctx, u); err == nil {
		t.Error("Upsert with cancelled ctx must fail")
	}
}

func TestJSONGroupStoreCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "groups.json")
	store, err := NewJSONGroupStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := store.GetByID(ctx, "missing"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("GetByID missing: want ErrGroupNotFound, got %v", err)
	}
	g := model.UserGroup{
		ID: "ops", Name: "ops", Description: "Operators", Roles: []string{"operator"},
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := store.Upsert(ctx, g); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetByID(ctx, "ops")
	if err != nil || got.Description != "Operators" || len(got.Roles) != 1 {
		t.Errorf("GetByID = %+v, %v", got, err)
	}

	reopened, err := NewJSONGroupStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.GetByID(ctx, "ops"); err != nil {
		t.Errorf("group not persisted: %v", err)
	}

	if err := store.Delete(ctx, "ops"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetByID(ctx, "ops"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("after delete: want ErrGroupNotFound, got %v", err)
	}
}
