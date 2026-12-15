package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func NewPostgresBareMetalHostStore(connURL string) (*SQLBareMetalHostStore, error) {
	return NewSQLBareMetalHostStore("pgx", connURL)
}

func NewSQLBareMetalHostStore(driver, dsn string) (*SQLBareMetalHostStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLBareMetalHostStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLBareMetalHostStoreWithDB builds the store on a caller-owned
// pool (see NewSQLClusterStoreWithDB).
func NewSQLBareMetalHostStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLBareMetalHostStore, error) {
	s := &SQLBareMetalHostStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLBareMetalHostStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLBareMetalHostStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS baremetal_hosts (
		id TEXT PRIMARY KEY,
		hostname TEXT NOT NULL,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS baremetal_hosts (
			id VARCHAR(255) PRIMARY KEY,
			hostname VARCHAR(255) NOT NULL,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s baremetal_hosts schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLBareMetalHostStore) List(parentCtx context.Context) ([]model.BareMetalHost, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.BareMetalHost, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM baremetal_hosts ORDER BY hostname ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query bare-metal hosts from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan bare-metal host row: %w", err)
		}
		var h model.BareMetalHost
		if err := json.Unmarshal(raw, &h); err != nil {
			return nil, fmt.Errorf("unmarshal bare-metal host payload: %w", err)
		}
		res = append(res, cloneBareMetalHost(h))
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bare-metal host rows: %w", err)
	}
	return res, nil
}

func (s *SQLBareMetalHostStore) GetByID(parentCtx context.Context, id string) (model.BareMetalHost, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM baremetal_hosts WHERE id = %s`, placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.BareMetalHost{}, fmt.Errorf("%w: %q", ErrBareMetalHostNotFound, id)
		}
		return model.BareMetalHost{}, fmt.Errorf("get bare-metal host from %s store: %w", s.driver, err)
	}

	var h model.BareMetalHost
	if err := json.Unmarshal(raw, &h); err != nil {
		return model.BareMetalHost{}, fmt.Errorf("unmarshal bare-metal host %q payload: %w", id, err)
	}
	return cloneBareMetalHost(h), nil
}

func (s *SQLBareMetalHostStore) Upsert(parentCtx context.Context, host model.BareMetalHost) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	raw, err := json.Marshal(host)
	if err != nil {
		return fmt.Errorf("marshal bare-metal host record: %w", err)
	}
	now := time.Now().UTC()

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO baremetal_hosts (id, hostname, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE hostname = VALUES(hostname), payload = VALUES(payload)`,
			host.ID, host.Hostname, string(raw), now,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO baremetal_hosts (id, hostname, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET hostname = EXCLUDED.hostname, payload = EXCLUDED.payload`,
		host.ID, host.Hostname, raw, now,
	)
	return err
}

func (s *SQLBareMetalHostStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM baremetal_hosts WHERE id = %s`, placeholderFor(s.driver, 1))
	res, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("%w: %q", ErrBareMetalHostNotFound, id)
	}
	return nil
}

func (s *SQLBareMetalHostStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
