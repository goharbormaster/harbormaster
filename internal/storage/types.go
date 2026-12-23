package storage

import (
	"context"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// ClusterStore persists cluster records keyed by their ID (assigned
// at creation; names are display labels and need not be unique).
// Get looks up by ID and returns an error wrapping ErrNotFound when
// the cluster does not exist; GetByName returns every record with
// the given name (possibly several, possibly none). List/Get no
// longer swallow backend failures by masquerading as "empty"
// results.
type ClusterStore interface {
	List(ctx context.Context) ([]model.ClusterRecord, error)
	Get(ctx context.Context, id string) (model.ClusterRecord, error)
	GetByName(ctx context.Context, name string) ([]model.ClusterRecord, error)
	Upsert(ctx context.Context, record model.ClusterRecord) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// TokenStore persists per-user personal API tokens (model.APIToken). It
// shares the cluster store's backend (same DSN scheme): a JSON file next
// to the JSON cluster store, or the api_tokens table in Postgres/MySQL.
// Lookups by ID/hash return an error wrapping ErrTokenNotFound.
type TokenStore interface {
	List(ctx context.Context) ([]model.APIToken, error)
	GetByID(ctx context.Context, id string) (model.APIToken, error)
	GetByHash(ctx context.Context, hash string) (model.APIToken, error)
	Upsert(ctx context.Context, token model.APIToken) error
	Close() error
}

// UserStore persists managed (database) user accounts. It shares the
// cluster store's backend: users.json next to the JSON cluster store, or
// the users table in Postgres/MySQL. GetByID returns an error wrapping
// ErrUserNotFound.
type UserStore interface {
	List(ctx context.Context) ([]model.UserAccount, error)
	GetByID(ctx context.Context, id string) (model.UserAccount, error)
	Upsert(ctx context.Context, user model.UserAccount) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// GroupStore persists managed directory groups. Same backend sharing as
// UserStore (groups.json / groups table). GetByID returns an error
// wrapping ErrGroupNotFound.
type GroupStore interface {
	List(ctx context.Context) ([]model.UserGroup, error)
	GetByID(ctx context.Context, id string) (model.UserGroup, error)
	Upsert(ctx context.Context, group model.UserGroup) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// BareMetalHostStore persists the bare-metal host inventory
// (model.BareMetalHost). Hosts are fixed physical capacity added
// to clusters manually — the node autoscaler never allocates or
// releases them (it scales drydock VMs only).
type BareMetalHostStore interface {
	List(ctx context.Context) ([]model.BareMetalHost, error)
	GetByID(ctx context.Context, id string) (model.BareMetalHost, error)
	Upsert(ctx context.Context, host model.BareMetalHost) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// DomainStore persists managed domain records (model.Domain),
// keyed by lowercased name. Domains referenced by clusters work
// without a record (derived); records make them manageable.
type DomainStore interface {
	List(ctx context.Context) ([]model.Domain, error)
	GetByName(ctx context.Context, name string) (model.Domain, error)
	Upsert(ctx context.Context, domain model.Domain) error
	Delete(ctx context.Context, name string) error
	Close() error
}

// QuartermasterStore persists encrypted Quartermaster records
// (model.QuartermasterEntry: ciphertext + wrapped DEK only, never
// plaintext). GetByID returns an error wrapping
// ErrCredentialNotFound.
type QuartermasterStore interface {
	List(ctx context.Context) ([]model.QuartermasterEntry, error)
	GetByID(ctx context.Context, id string) (model.QuartermasterEntry, error)
	Upsert(ctx context.Context, cred model.QuartermasterEntry) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// SessionStore persists login sessions (model.Session) in the same
// backend as clusters (sessions.json / hm_sessions table), so restarts
// and upgrades keep users signed in. Identity is opaque JSON owned by
// internal/auth.
type SessionStore interface {
	List(ctx context.Context) ([]model.Session, error)
	Put(ctx context.Context, sess model.Session) error
	Delete(ctx context.Context, id string) error
	DeleteExpired(ctx context.Context, now time.Time) error
	Close() error
}

// JobStore persists background-job history (see model.JobRecord) in the
// same backend as clusters (jobs.json / jobs table). List returns one
// page (newest first) plus the total match count for pagination.
type JobStore interface {
	List(ctx context.Context, filter model.JobFilter, limit, offset int) ([]model.JobRecord, int, error)
	GetByID(ctx context.Context, id string) (model.JobRecord, error)
	Upsert(ctx context.Context, rec model.JobRecord) error
	Prune(ctx context.Context, before time.Time) (int, error)
	Close() error
}

// BlueprintStore persists saved cluster blueprints (see
// model.ClusterBlueprint) in the same backend as clusters
// (blueprints.json / blueprints table).
type BlueprintStore interface {
	List(ctx context.Context) ([]model.ClusterBlueprint, error)
	GetByID(ctx context.Context, id string) (model.ClusterBlueprint, error)
	Upsert(ctx context.Context, bp model.ClusterBlueprint) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// NetworkPoolStore persists underlay address pools (see
// model.NetworkPool) in the same backend as clusters (network_pools
// table / networks.json).
type NetworkPoolStore interface {
	List(ctx context.Context) ([]model.NetworkPool, error)
	GetByID(ctx context.Context, id string) (model.NetworkPool, error)
	Upsert(ctx context.Context, pool model.NetworkPool) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// DNSRecordStore persists DNS zone entries (see model.DNSRecord).
type DNSRecordStore interface {
	List(ctx context.Context) ([]model.DNSRecord, error)
	GetByID(ctx context.Context, id string) (model.DNSRecord, error)
	Upsert(ctx context.Context, rec model.DNSRecord) error
	Delete(ctx context.Context, id string) error
	Close() error
}

// DNSZoneStore persists per-domain zone bookkeeping (see model.DNSZone):
// SOA parameters and the monotonic serial.
type DNSZoneStore interface {
	List(ctx context.Context) ([]model.DNSZone, error)
	Get(ctx context.Context, domain string) (model.DNSZone, error)
	Upsert(ctx context.Context, zone model.DNSZone) error
	Delete(ctx context.Context, domain string) error
	Close() error
}

// MetricSampleStore persists downsampled cluster resource samples for the
// Monitoring charts (shared by every HA replica). Rows are keyed by
// cluster ID and timestamp, so concurrent samplers upsert idempotently.
type MetricSampleStore interface {
	// Append upserts samples (one row per cluster and timestamp).
	Append(ctx context.Context, samples []model.MetricSample) error
	// List returns a cluster's samples at or after since, oldest first.
	List(ctx context.Context, clusterID string, since time.Time) ([]model.MetricSample, error)
	// Prune deletes samples older than before.
	Prune(ctx context.Context, before time.Time) error
	Close() error
}
