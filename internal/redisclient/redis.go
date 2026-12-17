// Package redisclient opens the optional operator-provided Redis
// connection used for shared state across HarborMaster processes.
// Today it backs the login-session store; rate limits, caches and HA
// coordination are planned follow-ups (see ROADMAP.md and
// concepts/redis.md). Redis is never required: an empty URL means the
// feature stays on its default backend (the selected entity store).
package redisclient

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// defaultPingTimeout bounds the startup connectivity check when the
// caller passes no explicit timeout.
const defaultPingTimeout = 5 * time.Second

// Options tunes the client beyond what the URL carries.
type Options struct {
	// PingTimeout bounds the startup connectivity check (0 = 5s).
	PingTimeout time.Duration
}

// New parses a redis:// or rediss:// (TLS) URL and verifies that the
// server answers before returning the client. The caller owns the
// client and must Close it.
func New(url string, opts Options) (*redis.Client, error) {
	trimmed := strings.TrimSpace(url)
	if trimmed == "" {
		return nil, fmt.Errorf("redis url is empty")
	}
	parsed, err := redis.ParseURL(trimmed)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	client := redis.NewClient(parsed)
	pingTimeout := opts.PingTimeout
	if pingTimeout <= 0 {
		pingTimeout = defaultPingTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("connect redis: %w", err)
	}
	return client, nil
}
