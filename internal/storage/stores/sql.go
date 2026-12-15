package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
)

func NewPostgresClusterStore(connURL string) (*SQLClusterStore, error) {
	return NewSQLClusterStore("pgx", connURL)
}

// MySQLDriverDSN converts a user-supplied MySQL DSN into the native
// go-sql-driver/mysql format. It accepts:
//   - URL style:        mysql://user:pass@host:3306/db?param=value
//   - driver-native:    user:pass@tcp(host:3306)/db (with or without mysql://)
//
// URL-style DSNs are parsed and re-rendered via mysql.Config so host, port,
// credentials and query params are handled consistently.
func MySQLDriverDSN(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty MySQL DSN")
	}
	if strings.Contains(trimmed, "@tcp(") || strings.Contains(trimmed, "@unix(") {
		// Already driver-native (strip an optional mysql:// scheme).
		return strings.TrimPrefix(trimmed, "mysql://"), nil
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("parse MySQL DSN: %w", err)
	}
	if u.Scheme != "mysql" {
		return "", fmt.Errorf("MySQL DSN must be a mysql:// URL or driver-native user:pass@tcp(host)/db")
	}
	if u.User == nil || u.User.Username() == "" {
		return "", fmt.Errorf("MySQL DSN must include a username")
	}

	cfg := mysql.NewConfig()
	cfg.User = u.User.Username()
	if pw, ok := u.User.Password(); ok {
		cfg.Passwd = pw
	}
	cfg.Net = "tcp"
	port := u.Port()
	if port == "" {
		port = "3306"
	}
	cfg.Addr = net.JoinHostPort(u.Hostname(), port)
	cfg.DBName = strings.TrimPrefix(u.Path, "/")
	cfg.ParseTime = true
	if cfg.Params == nil {
		cfg.Params = make(map[string]string)
	}
	for key, values := range u.Query() {
		if key == "parseTime" || len(values) == 0 {
			continue // handled by cfg.ParseTime
		}
		cfg.Params[key] = values[0]
	}
	return cfg.FormatDSN(), nil
}

func NewSQLClusterStore(driver, dsn string) (*SQLClusterStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLClusterStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLClusterStoreWithDB builds the store on a caller-owned pool
// (storage.Backend shares one pool across all stores; Close is then
// a no-op and schema migration failures do not close the pool).
func NewSQLClusterStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLClusterStore, error) {
	s := &SQLClusterStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// OpenPooledSQL opens a pooled *sql.DB (tuning applied, pinged) for a
// caller that shares one pool across several stores (storage.Backend).
func OpenPooledSQL(driver, dsn string, tuning SQLTuning) (*sql.DB, error) {
	return openSQL(driver, dsn, tuning)
}

// openSQL opens a pooled *sql.DB (tuned per SQLTuning) and verifies
// connectivity with a ping.
func openSQL(driver, dsn string, tuning SQLTuning) (*sql.DB, error) {
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s database: %w", driver, err)
	}

	db.SetMaxOpenConns(tuning.MaxOpenConns)
	db.SetMaxIdleConns(tuning.MaxIdleConns)
	db.SetConnMaxLifetime(tuning.ConnMaxLifetime)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping %s database: %w", driver, err)
	}
	return db, nil
}

func (s *SQLClusterStore) isMySQL() bool {
	return s.driver == "mysql"
}

// placeholderFor returns the n-th bind placeholder for a driver
// (Postgres $n, MySQL ?).
func placeholderFor(driver string, n int) string {
	if driver == "mysql" {
		return "?"
	}
	return fmt.Sprintf("$%d", n)
}

// clustersDDL returns the current-schema CREATE TABLE for table (the
// ID-keyed layout: id is the primary key, name is a non-unique,
// indexed display label).
func (s *SQLClusterStore) clustersDDL(table string) string {
	if s.isMySQL() {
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

func (s *SQLClusterStore) ensureNameIndex(ctx context.Context) error {
	if s.isMySQL() {
		var n int
		err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics WHERE table_name = 'clusters' AND index_name = 'idx_clusters_name'`).Scan(&n)
		if err != nil {
			return fmt.Errorf("check clusters name index: %w", err)
		}
		if n > 0 {
			return nil
		}
		_, err = s.db.ExecContext(ctx, `CREATE INDEX idx_clusters_name ON clusters (name)`)
		if err != nil {
			return fmt.Errorf("create clusters name index: %w", err)
		}
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_clusters_name ON clusters (name)`); err != nil {
		return fmt.Errorf("create clusters name index: %w", err)
	}
	return nil
}

func (s *SQLClusterStore) migrate(ctx context.Context) error {
	// Detect the current clusters table shape. information_schema is
	// available in both Postgres and MySQL.
	var columnCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'clusters' AND column_name = 'id'`).
		Scan(&columnCount); err == nil && columnCount > 0 {
		// Already ID-keyed (or a partially migrated copy under the
		// real name is impossible here — the rename is last).
		return s.ensureNameIndex(ctx)
	}

	var tableCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_name = 'clusters'`).
		Scan(&tableCount); err != nil {
		return fmt.Errorf("inspect clusters schema: %w", err)
	}
	if tableCount == 0 {
		if _, err := s.db.ExecContext(ctx, s.clustersDDL("clusters")); err != nil {
			return fmt.Errorf("migrate %s schema: %w", s.driver, err)
		}
		return s.ensureNameIndex(ctx)
	}

	// Legacy name-keyed table: copy into the ID-keyed layout,
	// assigning IDs to payloads that predate them, then swap.
	if _, err := s.db.ExecContext(ctx, `DROP TABLE IF EXISTS clusters_migrating`); err != nil {
		return fmt.Errorf("drop stale clusters_migrating: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, s.clustersDDL("clusters_migrating")); err != nil {
		return fmt.Errorf("create clusters_migrating: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT name, payload, created_at FROM clusters`)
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

	pID := placeholderFor(s.driver, 1)
	pName := placeholderFor(s.driver, 2)
	pPayload := placeholderFor(s.driver, 3)
	pCreated := placeholderFor(s.driver, 4)
	insert := fmt.Sprintf(`INSERT INTO clusters_migrating (id, name, payload, created_at) VALUES (%s, %s, %s, %s)`, pID, pName, pPayload, pCreated)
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
		if _, err := s.db.ExecContext(ctx, insert, rec.ID, r.name, string(raw), r.createdAt); err != nil {
			return fmt.Errorf("insert migrated cluster %q: %w", r.name, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `DROP TABLE clusters`); err != nil {
		return fmt.Errorf("drop legacy clusters table: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE clusters_migrating RENAME TO clusters`); err != nil {
		return fmt.Errorf("rename clusters_migrating: %w", err)
	}
	return s.ensureNameIndex(ctx)
}

func (s *SQLClusterStore) List(parentCtx context.Context) ([]model.ClusterRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.ClusterRecord, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM clusters ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query clusters from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan cluster row: %w", err)
		}
		var rec model.ClusterRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("unmarshal cluster payload: %w", err)
		}
		res = append(res, rec)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cluster rows: %w", err)
	}
	return res, nil
}

func (s *SQLClusterStore) Get(parentCtx context.Context, id string) (model.ClusterRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM clusters WHERE id = %s`, placeholderFor(s.driver, 1))

	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.ClusterRecord{}, fmt.Errorf("%w: %q", ErrNotFound, id)
		}
		return model.ClusterRecord{}, fmt.Errorf("get cluster %q from %s store: %w", id, s.driver, err)
	}

	var rec model.ClusterRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return model.ClusterRecord{}, fmt.Errorf("unmarshal cluster %q payload: %w", id, err)
	}
	return rec, nil
}

func (s *SQLClusterStore) GetByName(parentCtx context.Context, name string) ([]model.ClusterRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM clusters WHERE name = %s ORDER BY created_at ASC, id ASC`, placeholderFor(s.driver, 1))
	rows, err := s.db.QueryContext(ctx, query, name)
	if err != nil {
		return nil, fmt.Errorf("query clusters by name from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	res := make([]model.ClusterRecord, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan cluster row: %w", err)
		}
		var rec model.ClusterRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("unmarshal cluster payload: %w", err)
		}
		res = append(res, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate clusters by name: %w", err)
	}
	return res, nil
}

func (s *SQLClusterStore) Upsert(parentCtx context.Context, record model.ClusterRecord) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	if record.ID == "" {
		id, err := model.GenerateClusterID()
		if err != nil {
			return err
		}
		record.ID = id
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	} else {
		record.CreatedAt = record.CreatedAt.UTC()
	}

	raw, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("marshal cluster record: %w", err)
	}

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO clusters (id, name, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE name = VALUES(name), payload = VALUES(payload), created_at = VALUES(created_at)`,
			record.ID, record.Name, string(raw), record.CreatedAt,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO clusters (id, name, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, payload = EXCLUDED.payload, created_at = EXCLUDED.created_at`,
		record.ID, record.Name, raw, record.CreatedAt,
	)
	return err
}

func (s *SQLClusterStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM clusters WHERE id = %s`, placeholderFor(s.driver, 1))
	_, err := s.db.ExecContext(ctx, query, id)
	return err
}

func (s *SQLClusterStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
