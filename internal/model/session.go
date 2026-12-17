package model

import (
	"encoding/json"
	"time"
)

// Session is a persisted login session: the opaque session ID, the
// JSON-encoded identity it carries (decoded by internal/auth, which
// owns the Identity type), and its expiry. Stored in the same backend
// as the other entities (sessions.json / hm_sessions table) so
// restarts and upgrades keep users signed in.
type Session struct {
	ID        string          `json:"id"`
	Identity  json.RawMessage `json:"identity"`
	Expiry    time.Time       `json:"expiry"`
	CreatedAt time.Time       `json:"createdAt"`
}
