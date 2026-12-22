package stores

import (
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/redis/go-redis/v9"
)

// ErrNotFound is returned (wrapped) by Get when a cluster does not exist.
var ErrNotFound = errors.New("cluster not found")

// ErrAmbiguousCluster is returned (wrapped) when a cluster reference
// matches several clusters by name; callers must use a cluster ID.
var ErrAmbiguousCluster = errors.New("ambiguous cluster reference")

// ErrTokenNotFound is returned (wrapped) by token lookups when no token
// with the given ID/hash exists.
var ErrTokenNotFound = errors.New("api token not found")

// ErrUserNotFound is returned (wrapped) by user lookups when no managed
// user with the given ID exists.
var ErrUserNotFound = errors.New("user not found")

// ErrGroupNotFound is returned (wrapped) by group lookups when no managed
// group with the given ID/name exists.
var ErrGroupNotFound = errors.New("group not found")

// ErrJobNotFound is returned (wrapped) by job-history lookups when no
// record with the given ID exists.
var ErrJobNotFound = errors.New("job not found")

// ErrBareMetalHostNotFound is returned (wrapped) by bare-metal host
// lookups when no host with the given ID exists.
var ErrBareMetalHostNotFound = errors.New("bare-metal host not found")

// ErrDomainNotFound is returned (wrapped) by domain lookups when no
// managed domain record with the given name exists.
var ErrDomainNotFound = errors.New("domain not found")

// ErrQuartermasterEntryNotFound is returned (wrapped) by vault lookups when no
// credential record with the given ID exists.
var ErrQuartermasterEntryNotFound = errors.New("quartermaster entry not found")

// ErrBlueprintNotFound is returned (wrapped) by blueprint lookups when no
// saved blueprint with the given ID exists.
var ErrBlueprintNotFound = errors.New("cluster blueprint not found")

type JSONClusterStore struct {
	mu       sync.RWMutex
	filePath string
	clusters map[string]model.ClusterRecord
}

type SQLClusterStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	// shared marks a store borrowing a Backend-owned pool: Close is
	// then a no-op (the Backend closes the pool once).
	shared bool
}

type JSONTokenStore struct {
	mu       sync.RWMutex
	filePath string
	tokens   map[string]model.APIToken // by ID
}

type SQLTokenStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONUserStore struct {
	mu       sync.RWMutex
	filePath string
	users    map[string]model.UserAccount // by ID
}

type SQLUserStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONGroupStore struct {
	mu       sync.RWMutex
	filePath string
	groups   map[string]model.UserGroup // by ID (== name)
}

type SQLGroupStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONJobStore struct {
	mu       sync.RWMutex
	filePath string
	jobs     map[string]model.JobRecord // by ID
	// Write-behind coalescing (guarded by mu): non-terminal upserts
	// mark dirty and flush after a debounce instead of rewriting the
	// whole file per record hook; terminal upserts and Close flush
	// synchronously.
	dirty bool
	timer *time.Timer
}

type JSONBareMetalHostStore struct {
	mu       sync.RWMutex
	filePath string
	hosts    map[string]model.BareMetalHost // by ID
}

type JSONDomainStore struct {
	mu       sync.RWMutex
	filePath string
	domains  map[string]model.Domain // by lowercased name
}

type SQLJobStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type SQLDomainStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type SQLBareMetalHostStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONSessionStore struct {
	mu       sync.RWMutex
	filePath string
	sessions map[string]model.Session // by ID
}

type RedisSessionStore struct {
	client    *redis.Client
	keyPrefix string
}

type SQLSessionStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONQuartermasterStore struct {
	mu       sync.RWMutex
	filePath string
	entries  map[string]model.QuartermasterEntry // by ID
}

type SQLQuartermasterStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONBlueprintStore struct {
	mu         sync.RWMutex
	filePath   string
	blueprints map[string]model.ClusterBlueprint // by ID
}

type SQLBlueprintStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

// ErrNetworkPoolNotFound is returned (wrapped) by pool lookups when no
// pool with the given ID exists.
var ErrNetworkPoolNotFound = errors.New("network pool not found")

// ErrDNSRecordNotFound is returned (wrapped) by record lookups when no
// record with the given ID exists.
var ErrDNSRecordNotFound = errors.New("dns record not found")

// ErrDNSZoneNotFound is returned (wrapped) by zone lookups when no zone
// with the given domain exists.
var ErrDNSZoneNotFound = errors.New("dns zone not found")

type JSONNetworkPoolStore struct {
	mu     sync.RWMutex
	path   string
	pools  map[string]model.NetworkPool
	saveFn func([]model.NetworkPool) error
}

type SQLNetworkPoolStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONDNSRecordStore struct {
	mu      sync.RWMutex
	path    string
	records map[string]model.DNSRecord
	saveFn  func([]model.DNSRecord) error
}

type SQLDNSRecordStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

type JSONDNSZoneStore struct {
	mu     sync.RWMutex
	path   string
	zones  map[string]model.DNSZone
	saveFn func([]model.DNSZone) error
}

type SQLDNSZoneStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}
