package stores

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/redis/go-redis/v9"
)

// DefaultRedisSessionKeyPrefix namespaces session keys in a shared Redis.
const DefaultRedisSessionKeyPrefix = "hm:session:"

// NewRedisSessionStore persists login sessions in an operator-provided
// Redis (or Valkey) instance: one <prefix><id> key per session with the
// JSON record and a TTL equal to the session expiry, so Redis drops
// expired sessions by itself. keyPrefix defaults to
// DefaultRedisSessionKeyPrefix (a trailing ":" is added when missing).
// The store takes ownership of client.
func NewRedisSessionStore(client *redis.Client, keyPrefix string) *RedisSessionStore {
	prefix := keyPrefix
	if prefix == "" {
		prefix = DefaultRedisSessionKeyPrefix
	}
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}
	return &RedisSessionStore{client: client, keyPrefix: prefix}
}

func (s *RedisSessionStore) key(id string) string {
	return s.keyPrefix + id
}

func (s *RedisSessionStore) List(ctx context.Context) ([]model.Session, error) {
	res := make([]model.Session, 0)
	iter := s.client.Scan(ctx, 0, s.keyPrefix+"*", 100).Iterator()
	for iter.Next(ctx) {
		raw, err := s.client.Get(ctx, iter.Val()).Bytes()
		if err == redis.Nil {
			continue // expired between SCAN and GET
		}
		if err != nil {
			return nil, fmt.Errorf("read session %q: %w", iter.Val(), err)
		}
		var sess model.Session
		if err := json.Unmarshal(raw, &sess); err != nil {
			return nil, fmt.Errorf("unmarshal session %q: %w", iter.Val(), err)
		}
		res = append(res, sess)
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("scan sessions: %w", err)
	}
	slices.SortFunc(res, func(a, b model.Session) int {
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	return res, nil
}

func (s *RedisSessionStore) Put(ctx context.Context, sess model.Session) error {
	raw, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}
	ttl := time.Until(sess.Expiry)
	if ttl <= 0 {
		return nil // already expired: nothing to persist
	}
	if err := s.client.Set(ctx, s.key(sess.ID), raw, ttl).Err(); err != nil {
		return fmt.Errorf("write session %q: %w", sess.ID, err)
	}
	return nil
}

func (s *RedisSessionStore) Delete(ctx context.Context, id string) error {
	if err := s.client.Del(ctx, s.key(id)).Err(); err != nil {
		return fmt.Errorf("delete session %q: %w", id, err)
	}
	return nil
}

// DeleteExpired is a no-op: Redis expires session keys by TTL.
func (s *RedisSessionStore) DeleteExpired(ctx context.Context, now time.Time) error {
	return ctx.Err()
}

func (s *RedisSessionStore) Close() error {
	if s.client == nil {
		return nil
	}
	return s.client.Close()
}
