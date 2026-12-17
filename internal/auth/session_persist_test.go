package auth

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/goharbormaster/harbormaster/internal/config"
)

func sessionTestConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		AuthUsername: "admin",
		AuthPassword: "correct-horse",
		DataDir:      t.TempDir(),
	}
}

func TestSessionsPersistAcrossRestart(t *testing.T) {
	cfg := sessionTestConfig(t)
	svc1, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc1.CreateSession()
	if err != nil {
		t.Fatal(err)
	}

	svc2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !svc2.ValidSession(id) {
		t.Fatal("session lost across restart")
	}
	if _, ok := svc2.SessionIdentity(id); !ok {
		t.Fatal("identity lost across restart")
	}

	if err := svc2.DeleteSession(id); err != nil {
		t.Fatal(err)
	}
	svc3, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if svc3.ValidSession(id) {
		t.Error("deleted session resurrected after restart")
	}
}

func TestExpiredSessionsDroppedOnRestore(t *testing.T) {
	cfg := sessionTestConfig(t)
	svc1, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	svc1.ttl = time.Millisecond
	id, err := svc1.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	svc2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if svc2.ValidSession(id) {
		t.Error("expired session restored")
	}
}

func TestSessionsPersistInRedis(t *testing.T) {
	mr := miniredis.RunT(t)
	cfg := sessionTestConfig(t)
	cfg.RedisURL = "redis://" + mr.Addr()

	svc1, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc1.CreateSession()
	if err != nil {
		t.Fatal(err)
	}

	svc2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc2.sessionStore.Close()
	if !svc2.ValidSession(id) {
		t.Fatal("redis-backed session lost across restart")
	}
	if err := svc2.DeleteSession(id); err != nil {
		t.Fatal(err)
	}
	svc3, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc3.sessionStore.Close()
	if svc3.ValidSession(id) {
		t.Error("deleted redis session resurrected")
	}
}
