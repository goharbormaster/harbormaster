// SQL schema versioning.
//
// Every SQL store shares one database, so the schema is described once,
// here, as a forward-only migration list. The list is applied at startup
// under a database-wide advisory lock (so several server instances
// starting at the same time cannot race) and every applied version is
// recorded in the schema_migrations ledger.
//
// Migration 1 is the baseline: the schema as it existed when versioning
// was introduced, written with IF NOT EXISTS so databases created before
// the ledger are adopted in place without touching their data. New schema
// changes append a migration; existing migrations are never edited.
package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// migrationsLockKey is the Postgres advisory-lock key ("HM_MIGR" in
// ASCII). MySQL uses the named lock below instead.
const migrationsLockKey = int64(0x484D5F4D494752)

const (
	migrationsLockName = "harbormaster_schema_migrations"
	// How long a starting instance waits for another instance's
	// migration run to finish before failing.
	migrationsLockTimeout = 60 // seconds (MySQL GET_LOCK)
)

// execer is the subset of *sql.Conn used by migration steps.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type migration struct {
	version int
	name    string
	apply   func(ctx context.Context, ex execer, driver string) error
}

// migrations is the ordered, append-only schema history.
var migrations = []migration{
	{version: 1, name: "baseline", apply: applyBaseline},
	{version: 2, name: "blueprints", apply: applyBlueprints},
	{version: 3, name: "network-management", apply: applyNetworkManagement},
	{version: 4, name: "metric-history", apply: applyMetricHistory},
	{version: 5, name: "metric-gpu", apply: applyMetricGPU},
	{version: 6, name: "metric-gpu-device", apply: applyMetricGPUDevice},
}

// applyMetricGPUDevice adds the accelerator device telemetry columns
// (utilization, memory, temperature, power, SM/tensor activity) so the GPU
// graphs can be rebuilt from stored history after a page refresh.
func applyMetricGPUDevice(ctx context.Context, ex execer, driver string) error {
	typ := "DOUBLE PRECISION"
	if isMySQLDriver(driver) {
		typ = "DOUBLE"
	}
	for _, col := range []string{
		"gpu_util", "gpu_mem_used", "gpu_mem_total", "gpu_temp", "gpu_power", "gpu_sm", "gpu_tensor",
	} {
		stmt := fmt.Sprintf(`ALTER TABLE metric_samples ADD COLUMN %s %s NOT NULL DEFAULT 0`, col, typ)
		if _, err := ex.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply metric gpu device DDL (%s): %w", col, err)
		}
	}
	return nil
}

// applyMetricGPU adds the accelerator columns to the metric history
// table (0 for clusters without GPUs).
func applyMetricGPU(ctx context.Context, ex execer, driver string) error {
	typ := "INTEGER"
	if isMySQLDriver(driver) {
		typ = "INT"
	}
	for _, col := range []string{"gpu_total", "gpu_used"} {
		stmt := fmt.Sprintf(`ALTER TABLE metric_samples ADD COLUMN %s %s NOT NULL DEFAULT 0`, col, typ)
		if _, err := ex.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply metric gpu DDL (%s): %w", col, err)
		}
	}
	return nil
}

// applyMetricHistory adds the downsampled cluster metric samples table
// behind the Monitoring charts.
func applyMetricHistory(ctx context.Context, ex execer, driver string) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS metric_samples (
			cluster_id TEXT NOT NULL,
			ts BIGINT NOT NULL,
			cpu_percent DOUBLE PRECISION NOT NULL,
			mem_percent DOUBLE PRECISION NOT NULL,
			pods INTEGER NOT NULL DEFAULT 0,
			cpu_total DOUBLE PRECISION NOT NULL DEFAULT 0,
			mem_total BIGINT NOT NULL DEFAULT 0,
			PRIMARY KEY (cluster_id, ts)
		)`,
	}
	if isMySQLDriver(driver) {
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS metric_samples (
				cluster_id VARCHAR(255) NOT NULL,
				ts BIGINT NOT NULL,
				cpu_percent DOUBLE NOT NULL,
				mem_percent DOUBLE NOT NULL,
				pods INT NOT NULL DEFAULT 0,
				cpu_total DOUBLE NOT NULL DEFAULT 0,
				mem_total BIGINT NOT NULL DEFAULT 0,
				PRIMARY KEY (cluster_id, ts)
			)`,
		}
	}
	for _, stmt := range stmts {
		if _, err := ex.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply metric history DDL: %w", err)
		}
	}
	return nil
}

// applyNetworkManagement adds the network inventory and DNS tables
// (NetworkPool, DNSRecord, DNSZone).
func applyNetworkManagement(ctx context.Context, ex execer, driver string) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS network_pools (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS dns_records (
			id TEXT PRIMARY KEY,
			domain TEXT NOT NULL,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dns_records_domain ON dns_records (domain)`,
		`CREATE TABLE IF NOT EXISTS dns_zones (
			domain TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
	}
	if isMySQLDriver(driver) {
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS network_pools (
				id VARCHAR(255) PRIMARY KEY,
				name VARCHAR(255) NOT NULL,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS dns_records (
				id VARCHAR(255) PRIMARY KEY,
				domain VARCHAR(255) NOT NULL,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL,
				INDEX idx_dns_records_domain (domain(128))
			)`,
			`CREATE TABLE IF NOT EXISTS dns_zones (
				domain VARCHAR(255) PRIMARY KEY,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
		}
	}
	for _, stmt := range stmts {
		if _, err := ex.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply network management DDL: %w", err)
		}
	}
	return nil
}

func isMySQLDriver(driver string) bool { return driver == "mysql" }

// runMigrations applies every pending migration to db. It is safe to call
// concurrently (and from every store constructor sharing the pool): the
// advisory lock serializes runs and the ledger makes later calls no-ops.
func runMigrations(ctx context.Context, db *sql.DB, driver string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire schema migration connection: %w", err)
	}
	defer conn.Close()

	if err := lockMigrations(ctx, conn, driver); err != nil {
		return err
	}
	defer unlockMigrations(conn, driver)

	if err := ensureMigrationsLedger(ctx, conn, driver); err != nil {
		return err
	}
	applied, err := appliedMigrations(ctx, conn)
	if err != nil {
		return err
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if err := m.apply(ctx, conn, driver); err != nil {
			return fmt.Errorf("schema migration %d (%s): %w", m.version, m.name, err)
		}
		insert := `INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`
		if isMySQLDriver(driver) {
			insert = `INSERT INTO schema_migrations (version, name) VALUES (?, ?)`
		}
		if _, err := conn.ExecContext(ctx, insert, m.version, m.name); err != nil {
			return fmt.Errorf("record schema migration %d (%s): %w", m.version, m.name, err)
		}
	}
	return nil
}

func lockMigrations(ctx context.Context, conn *sql.Conn, driver string) error {
	if isMySQLDriver(driver) {
		var got sql.NullInt64
		if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, ?)`, migrationsLockName, migrationsLockTimeout).Scan(&got); err != nil {
			return fmt.Errorf("acquire schema migration lock: %w", err)
		}
		if !got.Valid || got.Int64 != 1 {
			return fmt.Errorf("acquire schema migration lock: timed out after %ds", migrationsLockTimeout)
		}
		return nil
	}
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationsLockKey); err != nil {
		return fmt.Errorf("acquire schema migration lock: %w", err)
	}
	return nil
}

func unlockMigrations(conn *sql.Conn, driver string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if isMySQLDriver(driver) {
		_, _ = conn.ExecContext(ctx, `SELECT RELEASE_LOCK(?)`, migrationsLockName)
		return
	}
	_, _ = conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, migrationsLockKey)
}

func ensureMigrationsLedger(ctx context.Context, conn *sql.Conn, driver string) error {
	ddl := `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INT PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`
	if isMySQLDriver(driver) {
		ddl = `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INT PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`
	}
	if _, err := conn.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create schema_migrations ledger: %w", err)
	}
	return nil
}

func appliedMigrations(ctx context.Context, conn *sql.Conn) (map[int]bool, error) {
	rows, err := conn.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations ledger: %w", err)
	}
	defer rows.Close()
	out := make(map[int]bool)
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scan schema_migrations row: %w", err)
		}
		out[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema_migrations: %w", err)
	}
	return out, nil
}

// applyBaseline adopts an existing database as version 1: it normalizes a
// legacy name-keyed clusters table first, then creates every missing table
// and index.
func applyBaseline(ctx context.Context, ex execer, driver string) error {
	if err := reshapeLegacyClusters(ctx, ex, driver); err != nil {
		return err
	}
	for _, stmt := range baselineStatements(driver) {
		if _, err := ex.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply baseline DDL: %w", err)
		}
	}
	return ensureClustersNameIndex(ctx, ex, driver)
}

// applyBlueprints adds the saved-cluster-blueprints table (v1.1.0+).
func applyBlueprints(ctx context.Context, ex execer, driver string) error {
	ddl := `CREATE TABLE IF NOT EXISTS blueprints (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	)`
	if isMySQLDriver(driver) {
		ddl = `CREATE TABLE IF NOT EXISTS blueprints (
			id VARCHAR(255) PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		)`
	}
	if _, err := ex.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create blueprints table: %w", err)
	}
	return nil
}

// baselineStatements is the schema as of the versioning introduction,
// driver-specific exactly as the stores used to create it.
func baselineStatements(driver string) []string {
	if isMySQLDriver(driver) {
		return []string{
			`CREATE TABLE IF NOT EXISTS clusters (
				id VARCHAR(64) PRIMARY KEY,
				name VARCHAR(255) NOT NULL,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS users (
				id VARCHAR(255) PRIMARY KEY,
				username VARCHAR(255) NOT NULL UNIQUE,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS api_tokens (
				id VARCHAR(255) PRIMARY KEY,
				token_hash VARCHAR(64) NOT NULL UNIQUE,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS hm_sessions (
				id VARCHAR(255) PRIMARY KEY,
				payload LONGTEXT NOT NULL,
				expiry TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS quartermasters (
				id VARCHAR(255) PRIMARY KEY,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS jobs (
				id VARCHAR(255) PRIMARY KEY,
				cluster VARCHAR(255) NOT NULL,
				username VARCHAR(255) NOT NULL,
				subject VARCHAR(512) NOT NULL,
				action VARCHAR(64) NOT NULL,
				state VARCHAR(32) NOT NULL,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL,
				INDEX idx_jobs_created_at (created_at),
				INDEX idx_jobs_cluster (cluster(128)),
				INDEX idx_jobs_state (state)
			)`,
			`CREATE TABLE IF NOT EXISTS job_groups (
				job_id VARCHAR(255) NOT NULL,
				group_name VARCHAR(255) NOT NULL,
				PRIMARY KEY (job_id, group_name),
				INDEX idx_job_groups_group (group_name(128))
			)`,
			"CREATE TABLE IF NOT EXISTS `groups` (\n" +
				"\t\t\t\tid VARCHAR(255) PRIMARY KEY,\n" +
				"\t\t\t\tpayload LONGTEXT NOT NULL,\n" +
				"\t\t\t\tcreated_at TIMESTAMP NOT NULL\n" +
				"\t\t\t)",
			`CREATE TABLE IF NOT EXISTS domains (
				name VARCHAR(255) PRIMARY KEY,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS baremetal_hosts (
				id VARCHAR(255) PRIMARY KEY,
				hostname VARCHAR(255) NOT NULL,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL
			)`,
		}
	}
	return []string{
		`CREATE TABLE IF NOT EXISTS clusters (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS api_tokens (
			id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL UNIQUE,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS hm_sessions (
			id TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			expiry TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS quartermasters (
			id TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			cluster TEXT NOT NULL,
			username TEXT NOT NULL,
			subject TEXT NOT NULL,
			action TEXT NOT NULL,
			state TEXT NOT NULL,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_cluster ON jobs (cluster)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_state ON jobs (state)`,
		`CREATE TABLE IF NOT EXISTS job_groups (
			job_id TEXT NOT NULL,
			group_name TEXT NOT NULL,
			PRIMARY KEY (job_id, group_name)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_groups_group ON job_groups (group_name)`,
		`CREATE TABLE IF NOT EXISTS groups (
			id TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS domains (
			name TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS baremetal_hosts (
			id TEXT PRIMARY KEY,
			hostname TEXT NOT NULL,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
	}
}

// clustersDDL returns the current-schema CREATE TABLE for table (the
// ID-keyed layout: id is the primary key, name is a non-unique,
// indexed display label).
func clustersDDL(driver, table string) string {
	if isMySQLDriver(driver) {
		return fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			id VARCHAR(64) PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`, table)
	}
	return fmt.Sprintf(`
	CREATE TABLE IF NOT EXISTS %s (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`, table)
}

func ensureClustersNameIndex(ctx context.Context, ex execer, driver string) error {
	if isMySQLDriver(driver) {
		var n int
		err := ex.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics WHERE table_name = 'clusters' AND index_name = 'idx_clusters_name'`).Scan(&n)
		if err != nil {
			return fmt.Errorf("check clusters name index: %w", err)
		}
		if n > 0 {
			return nil
		}
		if _, err := ex.ExecContext(ctx, `CREATE INDEX idx_clusters_name ON clusters (name)`); err != nil {
			return fmt.Errorf("create clusters name index: %w", err)
		}
		return nil
	}
	if _, err := ex.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_clusters_name ON clusters (name)`); err != nil {
		return fmt.Errorf("create clusters name index: %w", err)
	}
	return nil
}

// reshapeLegacyClusters upgrades a pre-ID-keyed clusters table in place
// (the startup migration every cluster store used to run): copy rows into
// the ID-keyed layout, assigning IDs to payloads that predate them, then
// swap. It is a no-op for current-shape and empty databases.
func reshapeLegacyClusters(ctx context.Context, ex execer, driver string) error {
	// information_schema is available in both Postgres and MySQL.
	var columnCount int
	if err := ex.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'clusters' AND column_name = 'id'`).
		Scan(&columnCount); err == nil && columnCount > 0 {
		return nil // already ID-keyed
	}

	var tableCount int
	if err := ex.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_name = 'clusters'`).
		Scan(&tableCount); err != nil {
		return fmt.Errorf("inspect clusters schema: %w", err)
	}
	if tableCount == 0 {
		return nil // fresh database; baseline DDL creates the table
	}

	// Legacy name-keyed table: copy into the ID-keyed layout, then swap.
	if _, err := ex.ExecContext(ctx, `DROP TABLE IF EXISTS clusters_migrating`); err != nil {
		return fmt.Errorf("drop stale clusters_migrating: %w", err)
	}
	if _, err := ex.ExecContext(ctx, clustersDDL(driver, "clusters_migrating")); err != nil {
		return fmt.Errorf("create clusters_migrating: %w", err)
	}
	rows, err := ex.QueryContext(ctx, `SELECT name, payload, created_at FROM clusters`)
	if err != nil {
		return fmt.Errorf("read legacy clusters: %w", err)
	}
	type legacyRow struct {
		name      string
		payload   []byte
		createdAt time.Time
	}
	var legacy []legacyRow
	for rows.Next() {
		var r legacyRow
		if err := rows.Scan(&r.name, &r.payload, &r.createdAt); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan legacy cluster row: %w", err)
		}
		legacy = append(legacy, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate legacy clusters: %w", err)
	}
	_ = rows.Close()

	insert := fmt.Sprintf(`INSERT INTO clusters_migrating (id, name, payload, created_at) VALUES (%s, %s, %s, %s)`,
		placeholderFor(driver, 1), placeholderFor(driver, 2), placeholderFor(driver, 3), placeholderFor(driver, 4))
	for _, r := range legacy {
		var rec model.ClusterRecord
		if err := json.Unmarshal(r.payload, &rec); err != nil {
			return fmt.Errorf("unmarshal legacy cluster %q payload: %w", r.name, err)
		}
		if rec.ID == "" {
			id, err := model.GenerateClusterID()
			if err != nil {
				return err
			}
			rec.ID = id
		}
		raw, err := json.Marshal(rec)
		if err != nil {
			return fmt.Errorf("marshal migrated cluster %q: %w", r.name, err)
		}
		if _, err := ex.ExecContext(ctx, insert, rec.ID, r.name, string(raw), r.createdAt); err != nil {
			return fmt.Errorf("insert migrated cluster %q: %w", r.name, err)
		}
	}
	if _, err := ex.ExecContext(ctx, `DROP TABLE clusters`); err != nil {
		return fmt.Errorf("drop legacy clusters table: %w", err)
	}
	if _, err := ex.ExecContext(ctx, `ALTER TABLE clusters_migrating RENAME TO clusters`); err != nil {
		return fmt.Errorf("rename clusters_migrating: %w", err)
	}
	return nil
}
