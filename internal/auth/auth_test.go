package auth

import (
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := New(config.Config{
		AuthUsername: "admin",
		AuthPassword: "correct-horse",
		AuthToken:    "test-token-123",
		DataDir:      t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestVerifyPassword(t *testing.T) {
	svc := newTestService(t)
	if !svc.Enabled() {
		t.Fatal("service should be enabled")
	}
	if !svc.VerifyPassword("admin", "correct-horse") {
		t.Error("correct credentials rejected")
	}
	if svc.VerifyPassword("admin", "wrong") {
		t.Error("wrong password accepted")
	}
	if svc.VerifyPassword("root", "correct-horse") {
		t.Error("wrong username accepted")
	}
	if svc.VerifyPassword("", "") {
		t.Error("empty credentials accepted")
	}
}

func TestVerifyPasswordEmailAlias(t *testing.T) {
	svc, err := New(config.Config{
		AuthUsername: "admin",
		AuthPassword: "correct-horse",
		AuthEmail:    "boss@example.com",
		DataDir:      t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !svc.VerifyPassword("boss@example.com", "correct-horse") {
		t.Error("email identifier should be accepted")
	}
	if !svc.VerifyPassword("Boss@Example.COM", "correct-horse") {
		t.Error("email identifier should be case-insensitive")
	}
	if !svc.VerifyPassword("admin", "correct-horse") {
		t.Error("username identifier should still work")
	}
	if svc.VerifyPassword("boss@example.com", "wrong") {
		t.Error("wrong password via email accepted")
	}
	if svc.VerifyPassword("other@example.com", "correct-horse") {
		t.Error("unconfigured email accepted")
	}
	id := svc.LocalIdentity()
	if id.Email != "boss@example.com" || id.Username != "admin" {
		t.Errorf("local identity = %+v", id)
	}
}

func TestLocalIdentityProfileFieldsAndSessionRefresh(t *testing.T) {
	cfg := config.Config{
		AuthUsername: "admin", AuthPassword: "correct-horse", AuthEmail: "ada@example.com",
		DataDir:       t.TempDir(),
		UserFirstName: "Ada", UserLastName: "Lovelace", UserDisplayName: "Ada L.",
		UserTitle: "Platform Engineer", UserBio: "First programmer.",
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	id := svc.LocalIdentity()
	if id.FirstName != "Ada" || id.LastName != "Lovelace" || id.DisplayName != "Ada L." ||
		id.Title != "Platform Engineer" || id.Bio != "First programmer." || id.Email != "ada@example.com" {
		t.Errorf("local identity profile mismatch: %+v", id)
	}

	// A rebuilt service (settings save) with edited profile adopts the
	// old session; the adopted local identity shows the new fields.
	sessionID, err := svc.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	cfg.UserDisplayName = "Countess of Lovelace"
	cfg.UserTitle = "Chief Engineer"
	svc2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	svc2.AdoptSessionsFrom(svc)
	got, ok := svc2.SessionIdentity(sessionID)
	if !ok {
		t.Fatal("adopted session lost")
	}
	if got.DisplayName != "Countess of Lovelace" || got.Title != "Chief Engineer" {
		t.Errorf("adopted local session should show refreshed profile: %+v", got)
	}
	if got.Username != "admin" || got.Provider != "local" {
		t.Errorf("adopted identity core fields disturbed: %+v", got)
	}
}

func TestVerifyToken(t *testing.T) {
	svc := newTestService(t)
	if !svc.VerifyToken("test-token-123") {
		t.Error("correct token rejected")
	}
	if svc.VerifyToken("test-token-124") {
		t.Error("wrong token accepted")
	}
	if svc.VerifyToken("") {
		t.Error("empty token accepted")
	}
}

func TestSessions(t *testing.T) {
	svc := newTestService(t)
	id, err := svc.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if id == "" || !svc.ValidSession(id) {
		t.Error("fresh session should be valid")
	}
	if svc.ValidSession("nope") || svc.ValidSession("") {
		t.Error("unknown/empty session must be invalid")
	}
	svc.DeleteSession(id)
	if svc.ValidSession(id) {
		t.Error("deleted session still valid")
	}
}

func TestSessionExpiry(t *testing.T) {
	svc := newTestService(t)
	svc.ttl = -time.Minute // already expired
	id, err := svc.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if svc.ValidSession(id) {
		t.Error("expired session must be invalid")
	}
}

func TestDisabledWithoutCredentials(t *testing.T) {
	svc, err := New(config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if svc.Enabled() {
		t.Error("service without credentials must be disabled")
	}
	if svc.VerifyPassword("a", "b") || svc.VerifyToken("x") {
		t.Error("disabled service must not verify anything")
	}
}

func TestTokenOnlyService(t *testing.T) {
	svc, err := New(config.Config{DataDir: t.TempDir(), AuthToken: "only-token"})
	if err != nil {
		t.Fatal(err)
	}
	if !svc.Enabled() || !svc.VerifyToken("only-token") {
		t.Error("token-only service should verify its token")
	}
	if svc.VerifyPassword("any", "any") {
		t.Error("password login must be disabled in token-only mode")
	}
}
