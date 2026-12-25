package quartermaster

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

func testVault(t *testing.T) (*Service, storage.QuartermasterStore) {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvKey, hex.EncodeToString(key))
	t.Setenv(EnvKeyFile, "")
	dir := t.TempDir()
	store, err := stores.NewJSONQuartermasterStore(filepath.Join(dir, "quartermaster.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := Open(store, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return v, store
}

func TestVaultRoundtripAndNoPlaintextAtRest(t *testing.T) {
	v, store := testVault(t)
	ctx := context.Background()

	cred, err := v.Create(ctx, "prod-root", model.QuartermasterKindSSHPassword, "s3cr3t-password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cred.ID, "cred_") {
		t.Errorf("id = %q, want cred_ prefix", cred.ID)
	}
	stored, err := store.GetByID(ctx, cred.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored.Ciphertext, []byte("s3cr3t-password")) || bytes.Contains(stored.WrappedDEK, []byte("s3cr3t-password")) {
		t.Fatal("plaintext secret found in stored record")
	}

	got, err := v.Resolve(ctx, cred.ID)
	if err != nil || got != "s3cr3t-password" {
		t.Fatalf("resolve = %q, %v", got, err)
	}

	// Rotate replaces the value.
	if _, err := v.Rotate(ctx, cred.ID, "new-password"); err != nil {
		t.Fatal(err)
	}
	got, _ = v.Resolve(ctx, cred.ID)
	if got != "new-password" {
		t.Errorf("after rotate = %q", got)
	}

	// Kind validation: password ref rejects a key-kind credential.
	keyCred, err := v.Create(ctx, "prod-key", model.QuartermasterKindSSHPrivateKey, "-----BEGIN OPENSSH PRIVATE KEY-----\nx\n-----END OPENSSH PRIVATE KEY-----")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.ValidateRef(ctx, keyCred.ID, model.QuartermasterKindSSHPassword); !errors.Is(err, ErrKindMismatch) {
		t.Errorf("validateRef wrong kind = %v, want ErrKindMismatch", err)
	}
	if err := v.ValidateRef(ctx, keyCred.ID, model.QuartermasterKindSSHPrivateKey); err != nil {
		t.Errorf("validateRef right kind = %v", err)
	}

	// System records refuse API mutation paths.
	sys, _, err := v.EnsureSystemByName(ctx, "system/webhook-signing-key", model.QuartermasterKindWebhookSigning, "deadbeef")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.EnsureSystemByName(ctx, "system/webhook-signing-key", model.QuartermasterKindWebhookSigning, "different"); err != nil {
		t.Fatal(err)
	}
	again, plain, err := v.EnsureSystemByName(ctx, "system/webhook-signing-key", model.QuartermasterKindWebhookSigning, "different")
	if err != nil || again.ID != sys.ID || plain != "deadbeef" {
		t.Fatalf("ensure idempotent = %+v %q %v", again, plain, err)
	}
	if _, err := v.Rotate(ctx, sys.ID, "x"); !errors.Is(err, ErrSystemEntry) {
		t.Errorf("rotate system = %v, want ErrSystemEntry", err)
	}
	if err := v.Delete(ctx, sys.ID); !errors.Is(err, ErrSystemEntry) {
		t.Errorf("delete system = %v, want ErrSystemEntry", err)
	}
	if _, err := v.Create(ctx, "sneaky", model.QuartermasterKindWebhookSecret, "x"); !errors.Is(err, ErrSystemEntry) {
		t.Errorf("create system kind via API path = %v, want ErrSystemEntry", err)
	}

	// Wrong KEK cannot decrypt.
	other := make([]byte, 32)
	if _, err := rand.Read(other); err != nil {
		t.Fatal(err)
	}
	v2, err := New(store, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v2.Resolve(ctx, cred.ID); err == nil {
		t.Error("resolve with wrong KEK succeeded")
	}
}

func TestSystemRecordsAreNotShadowedByUserEntries(t *testing.T) {
	v, store := testVault(t)
	ctx := context.Background()

	// The system/ name prefix is reserved: the user API path rejects it.
	if _, err := v.Create(ctx, "system/webhook-signing-key", model.QuartermasterKindGenericSecret, "hijack"); !errors.Is(err, ErrReservedName) {
		t.Fatalf("Create reserved name = %v, want ErrReservedName", err)
	}

	// Even a legacy user record with a system-looking name is ignored by the
	// system lookups: ensure and upsert both create/use the real system record.
	ct, wrapped, err := v.encrypt([]byte("hijack"))
	if err != nil {
		t.Fatal(err)
	}
	legacy := model.QuartermasterEntry{
		ID: "cred_legacy_user", Name: "system/webhook-signing-key",
		Kind: model.QuartermasterKindGenericSecret, Ciphertext: ct, WrappedDEK: wrapped, KeyVersion: 1,
	}
	if err := store.Upsert(ctx, legacy); err != nil {
		t.Fatal(err)
	}

	sys, plain, err := v.EnsureSystemByName(ctx, "system/webhook-signing-key", model.QuartermasterKindWebhookSigning, "real-signing-key")
	if err != nil {
		t.Fatal(err)
	}
	if sys.ID == legacy.ID || !sys.System || sys.Kind != model.QuartermasterKindWebhookSigning {
		t.Fatalf("EnsureSystemByName used the user entry: %+v", sys)
	}
	if plain != "real-signing-key" {
		t.Fatalf("EnsureSystemByName plain = %q, want real-signing-key", plain)
	}

	upserted, err := v.UpsertSystemByName(ctx, "system/webhook-signing-key", model.QuartermasterKindWebhookSigning, "rotated-key")
	if err != nil {
		t.Fatal(err)
	}
	if upserted.ID != sys.ID {
		t.Fatalf("UpsertSystemByName id = %q, want %q", upserted.ID, sys.ID)
	}
	if got, err := v.Resolve(ctx, sys.ID); err != nil || got != "rotated-key" {
		t.Fatalf("Resolve system = %q, %v", got, err)
	}
	legacyAfter, err := store.GetByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if legacyAfter.System || !bytes.Equal(legacyAfter.Ciphertext, ct) {
		t.Fatalf("legacy user record was modified: %+v", legacyAfter)
	}
}

func TestResolveStampsLastUsedAtThrottled(t *testing.T) {
	v, store := testVault(t)
	ctx := context.Background()
	cred, err := v.Create(ctx, "throttle", model.QuartermasterKindGenericSecret, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Resolve(ctx, cred.ID); err != nil {
		t.Fatal(err)
	}
	first, err := store.GetByID(ctx, cred.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.LastUsedAt == nil {
		t.Fatal("LastUsedAt not stamped on first resolve")
	}
	// Simulate an older persisted stamp: a second resolve inside the
	// throttle window must not rewrite the vault record.
	old := time.Now().UTC().Add(-24 * time.Hour)
	first.LastUsedAt = &old
	if err := store.Upsert(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got, err := v.Resolve(ctx, cred.ID); err != nil || got != "s3cret" {
		t.Fatalf("resolve = %q, %v", got, err)
	}
	after, err := store.GetByID(ctx, cred.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.LastUsedAt == nil || !after.LastUsedAt.Equal(old) {
		t.Errorf("LastUsedAt rewritten inside the throttle window: %v", after.LastUsedAt)
	}
}

func TestExplicitKeyBeatsEnv(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := stores.NewJSONQuartermasterStore(filepath.Join(dir, "quartermaster.json"))
	if err != nil {
		t.Fatal(err)
	}
	keyA := make([]byte, 32)
	keyB := make([]byte, 32)
	if _, err := rand.Read(keyA); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(keyB); err != nil {
		t.Fatal(err)
	}
	// Env carries key A; the explicit (flag) key B must win.
	t.Setenv(EnvKey, hex.EncodeToString(keyA))
	t.Setenv(EnvKeyFile, "")
	viaEnv, err := Open(store, "", "")
	if err != nil {
		t.Fatal(err)
	}
	cred, err := viaEnv.Create(ctx, "k1", model.QuartermasterKindSSHPassword, "pw-a")
	if err != nil {
		t.Fatal(err)
	}
	viaFlag, err := Open(store, hex.EncodeToString(keyB), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := viaFlag.Resolve(ctx, cred.ID); err == nil {
		t.Fatal("explicit key B resolved a credential sealed with env key A (precedence broken)")
	}
	viaFlagA, err := Open(store, hex.EncodeToString(keyA), "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := viaFlagA.Resolve(ctx, cred.ID)
	if err != nil || got != "pw-a" {
		t.Fatalf("explicit key A resolve = %q, %v", got, err)
	}
	// No key anywhere -> ErrNoKey.
	t.Setenv(EnvKey, "")
	t.Setenv(EnvKeyFile, "")
	if _, err := LoadKEK(); !errors.Is(err, ErrNoKey) {
		t.Errorf("LoadKEK without configuration = %v, want ErrNoKey", err)
	}
}

func TestResolveRef(t *testing.T) {
	v, _ := testVault(t)
	ctx := context.Background()
	cred, err := v.Create(ctx, "integration-token", model.QuartermasterKindGenericSecret, "tok-123")
	if err != nil {
		t.Fatal(err)
	}
	if !IsReference("qm:"+cred.ID) || IsReference("plain") {
		t.Errorf("IsReference mismatch")
	}
	if got := ReferenceID(" qm:" + cred.ID + " "); got != cred.ID {
		t.Errorf("ReferenceID = %q", got)
	}
	// Plain values pass through untouched (legacy plaintext configs).
	if got, err := v.ResolveRef(ctx, "plain-value"); err != nil || got != "plain-value" {
		t.Errorf("plain ResolveRef = %q, %v", got, err)
	}
	// References resolve to the secret.
	if got, err := v.ResolveRef(ctx, "qm:"+cred.ID); err != nil || got != "tok-123" {
		t.Errorf("ResolveRef = %q, %v", got, err)
	}
	// Unknown references are an error, never a passthrough.
	if _, err := v.ResolveRef(ctx, "qm:cred_missing"); err == nil {
		t.Error("unknown reference must fail")
	}
	// A reference with no wired vault is an error too.
	var none *Service
	if _, err := none.ResolveRef(ctx, "qm:"+cred.ID); err == nil {
		t.Error("nil vault reference must fail")
	}
}
