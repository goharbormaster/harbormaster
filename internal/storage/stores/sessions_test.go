package stores

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/redis/go-redis/v9"
)

// sessionStore is the subset of storage.SessionStore exercised here
// (duplicated to avoid importing the parent package from its stores).
type sessionStore interface {
	List(ctx context.Context) ([]model.Session, error)
	Put(ctx context.Context, sess model.Session) error
	Delete(ctx context.Context, id string) error
	DeleteExpired(ctx context.Context, now time.Time) error
	Close() error
}

func testSession(t *testing.T, id string, expiry time.Time) model.Session {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"username": "admin", "provider": "local"})
	if err != nil {
		t.Fatal(err)
	}
	return model.Session{ID: id, Identity: raw, Expiry: expiry, CreatedAt: time.Now().UTC().Add(-time.Minute)}
}

// exerciseSessionStore runs the shared semantics. fastForward is nil for
// stores pruned by DeleteExpired; Redis passes miniredis.FastForward since
// its keys expire by TTL instead.
func exerciseSessionStore(t *testing.T, store sessionStore, fastForward func(d time.Duration)) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	a := testSession(t, "sess-a", now.Add(time.Hour))
	a.CreatedAt = now.Add(-2 * time.Minute)
	b := testSession(t, "sess-b", now.Add(2*time.Hour))
	b.CreatedAt = now.Add(-time.Minute)
	for _, sess := range []model.Session{a, b} {
		if err := store.Put(ctx, sess); err != nil {
			t.Fatalf("put %s: %v", sess.ID, err)
		}
	}

	list, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "sess-a" || list[1].ID != "sess-b" {
		t.Fatalf("list = %+v, want [sess-a sess-b] sorted by created", list)
	}

	if err := store.Delete(ctx, "sess-a"); err != nil {
		t.Fatal(err)
	}
	if list, _ = store.List(ctx); len(list) != 1 || list[0].ID != "sess-b" {
		t.Fatalf("after delete list = %+v", list)
	}

	// Expired entries are pruned by DeleteExpired (Redis does it by TTL).
	if err := store.Put(ctx, testSession(t, "sess-old", now.Add(-time.Minute))); err != nil {
		t.Fatalf("put expired: %v", err)
	}
	if fastForward != nil {
		fastForward(3 * time.Hour)
	} else if err := store.DeleteExpired(ctx, now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("after prune list = %+v, want empty", list)
	}
}

func TestJSONSessionStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	store, err := NewJSONSessionStore(path)
	if err != nil {
		t.Fatal(err)
	}
	exerciseSessionStore(t, store, nil)

	// Persisted across reopen.
	if err := store.Put(context.Background(), testSession(t, "sess-keep", time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewJSONSessionStore(path)
	if err != nil {
		t.Fatal(err)
	}
	list, err := reopened.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "sess-keep" {
		t.Fatalf("reopened list = %+v", list)
	}
}

func TestRedisSessionStore(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	store := NewRedisSessionStore(client, "test:prefix")
	defer store.Close()

	if err := store.Put(context.Background(), testSession(t, "sess-ttl", time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL("test:prefix:sess-ttl"); ttl <= 0 || ttl > time.Hour {
		t.Fatalf("redis ttl = %v, want (0, 1h]", ttl)
	}
	// Already-expired sessions are not persisted at all.
	if err := store.Put(context.Background(), testSession(t, "sess-gone", time.Now().Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	if mr.Exists("test:prefix:sess-gone") {
		t.Fatal("expired session should not be written")
	}

	mr.FlushAll()
	exerciseSessionStore(t, store, mr.FastForward)
}
