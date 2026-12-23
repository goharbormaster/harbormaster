package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/redisclient"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

const defaultJSONStorePath = "clusters.json"

const (
	tokenStoreFileName   = "api-tokens.json"
	userStoreFileName    = "users.json"
	groupStoreFileName   = "groups.json"
	jobStoreFileName     = "jobs.json"
	sessionStoreFileName = "sessions.json"
)

// ErrNotFound is returned (wrapped) by Get when a cluster does not exist.
var ErrNotFound = stores.ErrNotFound

// ErrAmbiguousCluster is returned (wrapped) when a cluster reference
// matches several clusters by name; use a cluster ID instead.
var ErrAmbiguousCluster = stores.ErrAmbiguousCluster

// ErrTokenNotFound is returned (wrapped) by token lookups when no token
// with the given ID/hash exists.
var ErrTokenNotFound = stores.ErrTokenNotFound

// ErrUserNotFound is returned (wrapped) by user lookups when no managed
// user with the given ID exists.
var ErrUserNotFound = stores.ErrUserNotFound

// ErrGroupNotFound is returned (wrapped) by group lookups when no managed
// group with the given ID/name exists.
var ErrGroupNotFound = stores.ErrGroupNotFound

// ErrJobNotFound is returned (wrapped) by job-history lookups when no
// record with the given ID exists.
var ErrJobNotFound = stores.ErrJobNotFound

// ErrBareMetalHostNotFound is returned (wrapped) by bare-metal host
// lookups when no host with the given ID exists.
var ErrBareMetalHostNotFound = stores.ErrBareMetalHostNotFound

// ErrDomainNotFound is returned (wrapped) by domain lookups when no
// managed domain record with the given name exists.
var ErrDomainNotFound = stores.ErrDomainNotFound

// ErrQuartermasterEntryNotFound is returned (wrapped) by Quartermaster lookups when no
// entry record with the given ID exists.
var ErrQuartermasterEntryNotFound = stores.ErrQuartermasterEntryNotFound

// ErrBlueprintNotFound is returned (wrapped) by blueprint lookups when no
// saved blueprint with the given ID exists.
var ErrBlueprintNotFound = stores.ErrBlueprintNotFound

// ErrNetworkPoolNotFound is returned (wrapped) by pool lookups when no
// pool with the given ID exists.
var ErrNetworkPoolNotFound = stores.ErrNetworkPoolNotFound

// ErrDNSRecordNotFound is returned (wrapped) by DNS record lookups when
// no record with the given ID exists.
var ErrDNSRecordNotFound = stores.ErrDNSRecordNotFound

// ErrDNSZoneNotFound is returned (wrapped) by DNS zone lookups when no
// zone for the given domain exists.
var ErrDNSZoneNotFound = stores.ErrDNSZoneNotFound

const domainFileName = "domains.json"

// NewDomainStore creates the managed-domain store on the same
// backend as the cluster store: domains table for SQL DSNs (with a
// one-time import of an existing domains.json under dataDir), or
// domains.json next to the cluster JSON store.
func NewDomainStore(clusterDSN, dataDir string) (DomainStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		s, err := stores.NewSQLDomainStore(driver, driverDSN)
		if err != nil {
			return nil, err
		}
		if err := migrateDomainsJSON(context.Background(), s, jsonPathForDSN("", dataDir, domainFileName)); err != nil {
			_ = s.Close()
			return nil, err
		}
		return s, nil
	}
	return stores.NewJSONDomainStore(jsonPathForDSN(trimmed, dataDir, domainFileName))
}

const bareMetalHostFileName = "baremetal-hosts.json"

// NewBareMetalHostStore creates the bare-metal host inventory store
// on the same backend as the cluster store: baremetal_hosts table
// for SQL DSNs (with a one-time import of an existing
// baremetal-hosts.json under dataDir), or the JSON file next to the
// cluster JSON store.
func NewBareMetalHostStore(clusterDSN, dataDir string) (BareMetalHostStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		s, err := stores.NewSQLBareMetalHostStore(driver, driverDSN)
		if err != nil {
			return nil, err
		}
		if err := migrateBareMetalJSON(context.Background(), s, jsonPathForDSN("", dataDir, bareMetalHostFileName)); err != nil {
			_ = s.Close()
			return nil, err
		}
		return s, nil
	}
	return stores.NewJSONBareMetalHostStore(jsonPathForDSN(trimmed, dataDir, bareMetalHostFileName))
}

const quartermasterFileName = "quartermaster.json"

// NewCredentialStore creates the credential vault store on the same
// backend as the cluster store: credentials table for SQL DSNs
// (with a one-time import of an existing credentials.json under
// dataDir), or the credentials.json file next to the cluster JSON
// store.
func NewQuartermasterStore(clusterDSN, dataDir string) (QuartermasterStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		s, err := stores.NewSQLQuartermasterStore(driver, driverDSN)
		if err != nil {
			return nil, err
		}
		if err := migrateQuartermastersJSON(context.Background(), s, jsonPathForDSN("", dataDir, quartermasterFileName)); err != nil {
			_ = s.Close()
			return nil, err
		}
		return s, nil
	}
	return stores.NewJSONQuartermasterStore(jsonPathForDSN(trimmed, dataDir, quartermasterFileName))
}

func NewClusterStore(dsn string) (ClusterStore, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return stores.NewJSONClusterStore(defaultJSONStorePath)
	}

	lower := strings.ToLower(trimmed)

	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		return stores.NewSQLClusterStore("pgx", trimmed)

	case strings.HasPrefix(lower, "mysql://"):
		if strings.TrimSpace(trimmed[len("mysql://"):]) == "" {
			return nil, fmt.Errorf("empty MySQL DSN after mysql:// scheme")
		}
		driverDSN, err := stores.MySQLDriverDSN(trimmed)
		if err != nil {
			return nil, err
		}
		return stores.NewSQLClusterStore("mysql", driverDSN)

	case strings.HasPrefix(lower, "file://"):
		path := strings.TrimSpace(trimmed[len("file://"):])
		if path == "" {
			path = defaultJSONStorePath
		}
		return stores.NewJSONClusterStore(path)

	case strings.Contains(trimmed, "://"):
		scheme, _, _ := strings.Cut(trimmed, "://")
		return nil, fmt.Errorf("unsupported cluster store scheme %q (expected postgres://, mysql://, or file path)", scheme)

	default:
		return stores.NewJSONClusterStore(trimmed)
	}
}

// sqlBackendForDSN resolves a cluster-store DSN to a SQL driver+DSN.
// isSQL is false for file DSNs (including empty/plain paths); an
// unsupported URL scheme is an error.
func sqlBackendForDSN(trimmed string) (driver, driverDSN string, isSQL bool, err error) {
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		return "pgx", trimmed, true, nil
	case strings.HasPrefix(lower, "mysql://"):
		if strings.TrimSpace(trimmed[len("mysql://"):]) == "" {
			return "", "", false, fmt.Errorf("empty MySQL DSN after mysql:// scheme")
		}
		driverDSN, err := stores.MySQLDriverDSN(trimmed)
		if err != nil {
			return "", "", false, err
		}
		return "mysql", driverDSN, true, nil
	case strings.Contains(trimmed, "://") && !strings.HasPrefix(lower, "file://"):
		scheme, _, _ := strings.Cut(trimmed, "://")
		return "", "", false, fmt.Errorf("unsupported store scheme %q (expected postgres://, mysql://, or file path)", scheme)
	default:
		return "", "", false, nil
	}
}

// jsonPathForDSN derives the JSON file for an auxiliary store (tokens,
// users, groups) sharing a cluster-store DSN: next to the cluster file,
// or under dataDir when the DSN is empty. Only call for non-SQL DSNs.
func jsonPathForDSN(trimmed, dataDir, fileName string) string {
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "file://") {
		path := strings.TrimSpace(trimmed[len("file://"):])
		if path == "" {
			path = defaultJSONStorePath
		}
		return siblingJSONPath(path, fileName)
	}
	if trimmed == "" {
		if strings.TrimSpace(dataDir) != "" {
			return filepath.Join(dataDir, fileName)
		}
		return fileName
	}
	return siblingJSONPath(trimmed, fileName)
}

// siblingJSONPath derives the auxiliary JSON file sitting next to a
// cluster JSON store file (e.g. <dir>/clusters.json -> <dir>/users.json).
func siblingJSONPath(clusterPath, fileName string) string {
	return filepath.Join(filepath.Dir(clusterPath), fileName)
}

// NewTokenStore creates the personal-API-token store on the same backend
// as the cluster store: clusterDSN is the (already resolved) cluster
// store DSN. Postgres/MySQL DSNs yield a SQL store (api_tokens table);
// file DSNs yield a JSON store at api-tokens.json next to the cluster
// file. dataDir locates the legacy pre-storage token file
// (<dataDir>/api-tokens.json) for one-time migration into the new
// backend; with the default DSN resolution the JSON path is that same
// file, so no migration is needed.
func NewTokenStore(clusterDSN, dataDir string) (TokenStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)

	var store TokenStore
	jsonPath := "" // set only for the JSON backend
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		s, err := stores.NewSQLTokenStore(driver, driverDSN)
		if err != nil {
			return nil, err
		}
		store = s
	} else {
		jsonPath = jsonPathForDSN(trimmed, dataDir, tokenStoreFileName)
		s, err := stores.NewJSONTokenStore(jsonPath)
		if err != nil {
			return nil, err
		}
		store = s
	}

	if err := migrateLegacyTokenFile(context.Background(), store, jsonPath, dataDir); err != nil {
		_ = store.Close()
		return nil, err
	}
	return store, nil
}

// NewSessionStore creates the login-session store on the same backend
// as the cluster store (hm_sessions table, or sessions.json next to the
// cluster file), so restarts and upgrades keep users signed in.
func NewSessionStore(clusterDSN, dataDir string) (SessionStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLSessionStore(driver, driverDSN)
	}
	return stores.NewJSONSessionStore(jsonPathForDSN(trimmed, dataDir, sessionStoreFileName))
}

// NewRedisSessionStore creates the login-session store on an
// operator-provided Redis/Valkey instance (redis:// or rediss://).
// Optional: callers use it only when HARBORMASTER_REDIS_URL is set.
// keyPrefix namespaces session keys (empty = hm:session:), and
// pingTimeout bounds the startup connectivity check (0 = 5s).
func NewRedisSessionStore(redisURL, keyPrefix string, pingTimeout time.Duration) (SessionStore, error) {
	client, err := redisclient.New(redisURL, redisclient.Options{PingTimeout: pingTimeout})
	if err != nil {
		return nil, err
	}
	return stores.NewRedisSessionStore(client, keyPrefix), nil
}

// NewUserStore creates the managed-user store on the same backend as the
// cluster store (users table, or users.json next to the cluster file).
func NewUserStore(clusterDSN, dataDir string) (UserStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLUserStore(driver, driverDSN)
	}
	return stores.NewJSONUserStore(jsonPathForDSN(trimmed, dataDir, userStoreFileName))
}

// NewGroupStore creates the managed-group store on the same backend as
// the cluster store (groups table, or groups.json next to the cluster
// file).
func NewGroupStore(clusterDSN, dataDir string) (GroupStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLGroupStore(driver, driverDSN)
	}
	return stores.NewJSONGroupStore(jsonPathForDSN(trimmed, dataDir, groupStoreFileName))
}

// NewJobStore creates the job-history store on the same backend as the
// cluster store (jobs table, or jobs.json next to the cluster file).
func NewJobStore(clusterDSN, dataDir string) (JobStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLJobStore(driver, driverDSN)
	}
	return stores.NewJSONJobStore(jsonPathForDSN(trimmed, dataDir, jobStoreFileName))
}

const blueprintStoreFileName = "blueprints.json"

// Network management entity files (JSON backend).
const (
	networkPoolStoreFileName  = "networks.json"
	dnsRecordStoreFileName    = "dns-records.json"
	dnsZoneStoreFileName      = "dns-zones.json"
	metricSampleStoreFileName = "metric-samples.json"
)

// NewNetworkPoolStore creates the underlay address-pool store on the same
// backend as the cluster store.
func NewNetworkPoolStore(clusterDSN, dataDir string) (NetworkPoolStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLNetworkPoolStore(driver, driverDSN)
	}
	return stores.NewJSONNetworkPoolStore(jsonPathForDSN(trimmed, dataDir, networkPoolStoreFileName))
}

// NewDNSRecordStore creates the DNS zone-entry store.
func NewDNSRecordStore(clusterDSN, dataDir string) (DNSRecordStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLDNSRecordStore(driver, driverDSN)
	}
	return stores.NewJSONDNSRecordStore(jsonPathForDSN(trimmed, dataDir, dnsRecordStoreFileName))
}

// NewDNSZoneStore creates the per-domain zone bookkeeping store.
func NewDNSZoneStore(clusterDSN, dataDir string) (DNSZoneStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLDNSZoneStore(driver, driverDSN)
	}
	return stores.NewJSONDNSZoneStore(jsonPathForDSN(trimmed, dataDir, dnsZoneStoreFileName))
}

// NewMetricSampleStore creates the Monitoring metric-history store.
func NewMetricSampleStore(clusterDSN, dataDir string) (MetricSampleStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLMetricSampleStore(driver, driverDSN)
	}
	return stores.NewJSONMetricSampleStore(jsonPathForDSN(trimmed, dataDir, metricSampleStoreFileName))
}

// NewBlueprintStore creates the saved-cluster-blueprint store on the same
// backend as the cluster store (blueprints table, or blueprints.json next
// to the cluster file).
func NewBlueprintStore(clusterDSN, dataDir string) (BlueprintStore, error) {
	trimmed := strings.TrimSpace(clusterDSN)
	if driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed); err != nil {
		return nil, err
	} else if isSQL {
		return stores.NewSQLBlueprintStore(driver, driverDSN)
	}
	return stores.NewJSONBlueprintStore(jsonPathForDSN(trimmed, dataDir, blueprintStoreFileName))
}

// Backend is the unified store set opened from one DSN: every
// HarborMaster entity store (clusters, tokens, users, groups, jobs,
// domains, bare-metal hosts) lives on the same selected backend —
// sibling JSON files for file DSNs, SQL tables on one shared
// connection pool for postgres:// / mysql:// DSNs. Settings are
// opened separately via settings.OpenStore on the same DSN (see
// internal/settings). Close is idempotent and closes the shared
// pool once (shared SQL stores themselves are no-ops on Close).
type Backend struct {
	Clusters       ClusterStore
	Tokens         TokenStore
	Users          UserStore
	Groups         GroupStore
	Jobs           JobStore
	Domains        DomainStore
	BareMetalHosts BareMetalHostStore
	Quartermasters QuartermasterStore
	Sessions       SessionStore
	Blueprints     BlueprintStore
	NetworkPools   NetworkPoolStore
	DNSRecords     DNSRecordStore
	DNSZones       DNSZoneStore
	MetricSamples  MetricSampleStore

	db        *sql.DB
	closeOnce sync.Once
	closeErr  error
}

// OpenBackend opens all entity stores for dsn (see Backend).
func OpenBackend(dsn, dataDir string) (*Backend, error) {
	trimmed := strings.TrimSpace(dsn)
	driver, driverDSN, isSQL, err := sqlBackendForDSN(trimmed)
	if err != nil {
		return nil, err
	}
	if isSQL {
		return openSQLBackend(driver, driverDSN, dataDir)
	}
	return openJSONBackend(trimmed, dataDir)
}

func openSQLBackend(driver, driverDSN, dataDir string) (*Backend, error) {
	tuning, err := stores.SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := stores.OpenPooledSQL(driver, driverDSN, tuning)
	if err != nil {
		return nil, err
	}
	b := &Backend{db: db}
	fail := func(err error) (*Backend, error) {
		_ = b.Close()
		return nil, err
	}
	if b.Clusters, err = stores.NewSQLClusterStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.Tokens, err = stores.NewSQLTokenStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if err := migrateLegacyTokenFile(context.Background(), b.Tokens, "", dataDir); err != nil {
		return fail(err)
	}
	if b.Users, err = stores.NewSQLUserStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.Groups, err = stores.NewSQLGroupStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.Jobs, err = stores.NewSQLJobStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.Domains, err = stores.NewSQLDomainStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if err := migrateDomainsJSON(context.Background(), b.Domains, jsonPathForDSN("", dataDir, domainFileName)); err != nil {
		return fail(err)
	}
	if b.BareMetalHosts, err = stores.NewSQLBareMetalHostStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if err := migrateBareMetalJSON(context.Background(), b.BareMetalHosts, jsonPathForDSN("", dataDir, bareMetalHostFileName)); err != nil {
		return fail(err)
	}
	if b.Quartermasters, err = stores.NewSQLQuartermasterStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if err := migrateQuartermastersJSON(context.Background(), b.Quartermasters, jsonPathForDSN("", dataDir, quartermasterFileName)); err != nil {
		return fail(err)
	}
	if b.Sessions, err = stores.NewSQLSessionStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.Blueprints, err = stores.NewSQLBlueprintStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.NetworkPools, err = stores.NewSQLNetworkPoolStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.DNSRecords, err = stores.NewSQLDNSRecordStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.DNSZones, err = stores.NewSQLDNSZoneStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	if b.MetricSamples, err = stores.NewSQLMetricSampleStoreWithDB(db, driver, tuning); err != nil {
		return fail(err)
	}
	return b, nil
}

func openJSONBackend(trimmed, dataDir string) (*Backend, error) {
	b := &Backend{}
	var err error
	if b.Clusters, err = NewClusterStore(trimmed); err != nil {
		return nil, err
	}
	if b.Tokens, err = NewTokenStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Users, err = NewUserStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Groups, err = NewGroupStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Jobs, err = NewJobStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Domains, err = NewDomainStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.BareMetalHosts, err = NewBareMetalHostStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Quartermasters, err = NewQuartermasterStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Sessions, err = NewSessionStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.Blueprints, err = NewBlueprintStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.NetworkPools, err = NewNetworkPoolStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.DNSRecords, err = NewDNSRecordStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.DNSZones, err = NewDNSZoneStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.MetricSamples, err = NewMetricSampleStore(trimmed, dataDir); err != nil {
		_ = b.Close()
		return nil, err
	}
	return b, nil
}

// Close closes every store and the shared SQL pool (idempotent).
func (b *Backend) Close() error {
	b.closeOnce.Do(func() {
		closers := []struct {
			name string
			fn   func() error
		}{
			{"clusters", func() error {
				if b.Clusters != nil {
					return b.Clusters.Close()
				}
				return nil
			}},
			{"tokens", func() error {
				if b.Tokens != nil {
					return b.Tokens.Close()
				}
				return nil
			}},
			{"users", func() error {
				if b.Users != nil {
					return b.Users.Close()
				}
				return nil
			}},
			{"groups", func() error {
				if b.Groups != nil {
					return b.Groups.Close()
				}
				return nil
			}},
			{"jobs", func() error {
				if b.Jobs != nil {
					return b.Jobs.Close()
				}
				return nil
			}},
			{"domains", func() error {
				if b.Domains != nil {
					return b.Domains.Close()
				}
				return nil
			}},
			{"baremetalHosts", func() error {
				if b.BareMetalHosts != nil {
					return b.BareMetalHosts.Close()
				}
				return nil
			}},
			{"quartermasters", func() error {
				if b.Quartermasters != nil {
					return b.Quartermasters.Close()
				}
				return nil
			}},
			{"sessions", func() error {
				if b.Sessions != nil {
					return b.Sessions.Close()
				}
				return nil
			}},
			{"blueprints", func() error {
				if b.Blueprints != nil {
					return b.Blueprints.Close()
				}
				return nil
			}},
			{"networkPools", func() error {
				if b.NetworkPools != nil {
					return b.NetworkPools.Close()
				}
				return nil
			}},
			{"dnsRecords", func() error {
				if b.DNSRecords != nil {
					return b.DNSRecords.Close()
				}
				return nil
			}},
			{"dnsZones", func() error {
				if b.DNSZones != nil {
					return b.DNSZones.Close()
				}
				return nil
			}},
			{"metricSamples", func() error {
				if b.MetricSamples != nil {
					return b.MetricSamples.Close()
				}
				return nil
			}},
		}
		for _, c := range closers {
			if err := c.fn(); err != nil && b.closeErr == nil {
				b.closeErr = fmt.Errorf("close %s store: %w", c.name, err)
			}
		}
		if b.db != nil {
			if err := b.db.Close(); err != nil && b.closeErr == nil {
				b.closeErr = err
			}
		}
	})
	return b.closeErr
}

// migrateDomainsJSON imports domains from an existing JSON file into
// a (typically SQL) store, once: records already present are skipped
// and the file is renamed to <path>.migrated on success. Missing or
// empty files are a no-op.
func migrateDomainsJSON(ctx context.Context, store DomainStore, jsonPath string) error {
	js, err := stores.NewJSONDomainStore(jsonPath)
	if err != nil {
		return err
	}
	list, err := js.List(ctx)
	if err != nil {
		return fmt.Errorf("read legacy domain store %q: %w", jsonPath, err)
	}
	for _, d := range list {
		if _, err := store.GetByName(ctx, d.Name); err == nil {
			continue
		} else if !errors.Is(err, ErrDomainNotFound) {
			return fmt.Errorf("check legacy domain %q: %w", d.Name, err)
		}
		if err := store.Upsert(ctx, d); err != nil {
			return fmt.Errorf("import legacy domain %q: %w", d.Name, err)
		}
	}
	if len(list) > 0 {
		_ = os.Rename(jsonPath, jsonPath+".migrated")
	}
	return nil
}

// migrateBareMetalJSON is migrateDomainsJSON for the bare-metal
// host inventory.
func migrateBareMetalJSON(ctx context.Context, store BareMetalHostStore, jsonPath string) error {
	js, err := stores.NewJSONBareMetalHostStore(jsonPath)
	if err != nil {
		return err
	}
	list, err := js.List(ctx)
	if err != nil {
		return fmt.Errorf("read legacy bare-metal host store %q: %w", jsonPath, err)
	}
	for _, h := range list {
		if _, err := store.GetByID(ctx, h.ID); err == nil {
			continue
		} else if !errors.Is(err, ErrBareMetalHostNotFound) {
			return fmt.Errorf("check legacy bare-metal host %q: %w", h.ID, err)
		}
		if err := store.Upsert(ctx, h); err != nil {
			return fmt.Errorf("import legacy bare-metal host %q: %w", h.ID, err)
		}
	}
	if len(list) > 0 {
		_ = os.Rename(jsonPath, jsonPath+".migrated")
	}
	return nil
}

// migrateQuartermastersJSON is migrateDomainsJSON for the Quartermaster
// entry records.
func migrateQuartermastersJSON(ctx context.Context, store QuartermasterStore, jsonPath string) error {
	js, err := stores.NewJSONQuartermasterStore(jsonPath)
	if err != nil {
		return err
	}
	list, err := js.List(ctx)
	if err != nil {
		return fmt.Errorf("read legacy quartermaster store %q: %w", jsonPath, err)
	}
	for _, c := range list {
		if _, err := store.GetByID(ctx, c.ID); err == nil {
			continue
		} else if !errors.Is(err, ErrQuartermasterEntryNotFound) {
			return fmt.Errorf("check legacy quartermaster entry %q: %w", c.ID, err)
		}
		if err := store.Upsert(ctx, c); err != nil {
			return fmt.Errorf("import legacy quartermaster entry %q: %w", c.ID, err)
		}
	}
	if len(list) > 0 {
		_ = os.Rename(jsonPath, jsonPath+".migrated")
	}
	return nil
}

// tokenJSONPathFor derives the token JSON file sitting next to a cluster
// JSON store file (e.g. <dir>/clusters.json -> <dir>/api-tokens.json).
func tokenJSONPathFor(clusterPath string) string {
	return siblingJSONPath(clusterPath, tokenStoreFileName)
}

// migrateLegacyTokenFile imports tokens from the pre-storage-layer file
// (<dataDir>/api-tokens.json) into store, once. Tokens already present
// (by ID) are skipped, so a crash before the rename below is harmless
// (the next start re-runs and finds them all present); the legacy file
// is then renamed to api-tokens.json.migrated (best effort).
func migrateLegacyTokenFile(ctx context.Context, store TokenStore, jsonPath, dataDir string) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	legacyPath := filepath.Join(dataDir, tokenStoreFileName)
	if jsonPath != "" && samePath(legacyPath, jsonPath) {
		return nil // the JSON store already IS the legacy file
	}
	data, err := os.ReadFile(legacyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read legacy api tokens %q: %w", legacyPath, err)
	}
	var env struct {
		Tokens []model.APIToken `json:"tokens"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse legacy api tokens %q: %w", legacyPath, err)
	}
	for _, tok := range env.Tokens {
		if _, err := store.GetByID(ctx, tok.ID); err == nil {
			continue // already migrated
		} else if !errors.Is(err, ErrTokenNotFound) {
			return fmt.Errorf("check legacy token %q: %w", tok.ID, err)
		}
		if err := store.Upsert(ctx, tok); err != nil {
			return fmt.Errorf("import legacy token %q: %w", tok.ID, err)
		}
	}
	// Best effort: failure just means the idempotent import re-runs.
	_ = os.Rename(legacyPath, legacyPath+".migrated")
	return nil
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil {
		return absA == absB
	}
	return a == b
}
