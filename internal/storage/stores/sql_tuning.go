package stores

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// SQL pool/statement tuning for the SQL-backed stores. Every knob has a
// built-in default (below) and can be overridden by environment
// variable; invalid values fail store construction at startup.
const (
	// EnvSQLMaxOpenConns caps open connections per store pool.
	EnvSQLMaxOpenConns = "HARBORMASTER_STORE_SQL_MAX_OPEN_CONNS"
	// EnvSQLMaxIdleConns caps idle connections per store pool.
	EnvSQLMaxIdleConns = "HARBORMASTER_STORE_SQL_MAX_IDLE_CONNS"
	// EnvSQLConnMaxLifetime is the max connection lifetime (Go duration;
	// 0s means connections never expire by age).
	EnvSQLConnMaxLifetime = "HARBORMASTER_STORE_SQL_CONN_MAX_LIFETIME"
	// EnvSQLPingTimeout bounds the startup connectivity ping.
	EnvSQLPingTimeout = "HARBORMASTER_STORE_SQL_PING_TIMEOUT"
	// EnvSQLQueryTimeout bounds each individual query.
	EnvSQLQueryTimeout = "HARBORMASTER_STORE_SQL_QUERY_TIMEOUT"

	// Defaults are per-store-pool; the server opens five pools
	// (clusters/tokens/users/groups/jobs), so 5 open × 5 pools = 25
	// connections per process worst case — sane against a stock
	// Postgres/MySQL max_connections. Raise via env per deployment.
	DefaultSQLMaxOpenConns    = 5
	DefaultSQLMaxIdleConns    = 2
	DefaultSQLConnMaxLifetime = 30 * time.Minute
	DefaultSQLPingTimeout     = 10 * time.Second
	DefaultSQLQueryTimeout    = 15 * time.Second
)

// SQLTuning carries the resolved pool/statement settings for one SQL
// store. Zero fields fall back to the defaults (see the timeout
// accessors), so a zero SQLTuning is usable.
type SQLTuning struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	PingTimeout     time.Duration
	QueryTimeout    time.Duration
}

// DefaultSQLTuning returns the built-in defaults.
func DefaultSQLTuning() SQLTuning {
	return SQLTuning{
		MaxOpenConns:    DefaultSQLMaxOpenConns,
		MaxIdleConns:    DefaultSQLMaxIdleConns,
		ConnMaxLifetime: DefaultSQLConnMaxLifetime,
		PingTimeout:     DefaultSQLPingTimeout,
		QueryTimeout:    DefaultSQLQueryTimeout,
	}
}

func (t SQLTuning) pingTimeout() time.Duration {
	if t.PingTimeout <= 0 {
		return DefaultSQLPingTimeout
	}
	return t.PingTimeout
}

func (t SQLTuning) queryTimeout() time.Duration {
	if t.QueryTimeout <= 0 {
		return DefaultSQLQueryTimeout
	}
	return t.QueryTimeout
}

// SQLTuningFromEnv resolves tuning from the environment over the
// defaults. Unset/blank variables keep their defaults; malformed or
// out-of-range values are an error naming the variable.
func SQLTuningFromEnv() (SQLTuning, error) {
	return sqlTuningFromEnv(os.Getenv)
}

func sqlTuningFromEnv(getenv func(string) string) (SQLTuning, error) {
	t := DefaultSQLTuning()

	var err error
	if t.MaxOpenConns, err = envInt(getenv, EnvSQLMaxOpenConns, t.MaxOpenConns); err != nil {
		return SQLTuning{}, err
	}
	if t.MaxIdleConns, err = envInt(getenv, EnvSQLMaxIdleConns, t.MaxIdleConns); err != nil {
		return SQLTuning{}, err
	}
	if t.ConnMaxLifetime, err = envDuration(getenv, EnvSQLConnMaxLifetime, t.ConnMaxLifetime); err != nil {
		return SQLTuning{}, err
	}
	if t.PingTimeout, err = envDuration(getenv, EnvSQLPingTimeout, t.PingTimeout); err != nil {
		return SQLTuning{}, err
	}
	if t.QueryTimeout, err = envDuration(getenv, EnvSQLQueryTimeout, t.QueryTimeout); err != nil {
		return SQLTuning{}, err
	}

	if t.MaxOpenConns <= 0 {
		return SQLTuning{}, fmt.Errorf("%s must be > 0, got %d", EnvSQLMaxOpenConns, t.MaxOpenConns)
	}
	if t.MaxIdleConns < 0 {
		return SQLTuning{}, fmt.Errorf("%s must be >= 0, got %d", EnvSQLMaxIdleConns, t.MaxIdleConns)
	}
	if t.MaxIdleConns > t.MaxOpenConns {
		return SQLTuning{}, fmt.Errorf("%s (%d) must not exceed %s (%d)",
			EnvSQLMaxIdleConns, t.MaxIdleConns, EnvSQLMaxOpenConns, t.MaxOpenConns)
	}
	if t.ConnMaxLifetime < 0 {
		return SQLTuning{}, fmt.Errorf("%s must be >= 0s, got %s", EnvSQLConnMaxLifetime, t.ConnMaxLifetime)
	}
	if t.PingTimeout <= 0 {
		return SQLTuning{}, fmt.Errorf("%s must be > 0s, got %s", EnvSQLPingTimeout, t.PingTimeout)
	}
	if t.QueryTimeout <= 0 {
		return SQLTuning{}, fmt.Errorf("%s must be > 0s, got %s", EnvSQLQueryTimeout, t.QueryTimeout)
	}
	return t, nil
}

func envInt(getenv func(string) string, name string, def int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid integer %q", name, raw)
	}
	return v, nil
}

func envDuration(getenv func(string) string, name string, def time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return def, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid duration %q (expected e.g. 30s, 5m)", name, raw)
	}
	return v, nil
}
