package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func NewPostgresSessionStore(connURL string) (*SQLSessionStore, error) {
	return NewSQLSessionStore("pgx", connURL)
}

func NewSQLSessionStore(driver, dsn string) (*SQLSessionStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLSessionStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLSessionStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLSessionStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLSessionStore, error) {
	s := &SQLSessionStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLSessionStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLSessionStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS hm_sessions (
		id TEXT PRIMARY KEY,
		payload JSONB NOT NULL,
		expiry TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS hm_sessions (
			id VARCHAR(255) PRIMARY KEY,
			payload LONGTEXT NOT NULL,
			expiry TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s hm_sessions schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLSessionStore) placeholder(n int) string {
	return placeholderFor(s.driver, n)
}

func (s *SQLSessionStore) List(parentCtx context.Context) ([]model.Session, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.Session, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM hm_sessions ORDER BY expiry ASC`)
	if err != nil {
		return nil, fmt.Errorf("query sessions from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan session row: %w", err)
		}
		var sess model.Session
		if err := json.Unmarshal(raw, &sess); err != nil {
			return nil, fmt.Errorf("unmarshal session payload: %w", err)
		}
		res = append(res, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate session rows: %w", err)
	}
	return res, nil
}

func (s *SQLSessionStore) Put(parentCtx context.Context, sess model.Session) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	raw, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}
	expiry := sess.Expiry.UTC()

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO hm_sessions (id, payload, expiry) VALUES (?, ?, ?)
			 ON DUPLICATE KEY UPDATE payload = VALUES(payload), expiry = VALUES(expiry)`,
			sess.ID, string(raw), expiry,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO hm_sessions (id, payload, expiry) VALUES ($1, $2, $3)
		 ON CONFLICT (id) DO UPDATE SET payload = EXCLUDED.payload, expiry = EXCLUDED.expiry`,
		sess.ID, raw, expiry,
	)
	return err
}

func (s *SQLSessionStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM hm_sessions WHERE id = %s`, s.placeholder(1)), id)
	if err != nil {
		return fmt.Errorf("delete session from %s store: %w", s.driver, err)
	}
	return nil
}

func (s *SQLSessionStore) DeleteExpired(parentCtx context.Context, now time.Time) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM hm_sessions WHERE expiry < %s`, s.placeholder(1)), now.UTC())
	if err != nil {
		return fmt.Errorf("prune sessions from %s store: %w", s.driver, err)
	}
	return nil
}

func (s *SQLSessionStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
