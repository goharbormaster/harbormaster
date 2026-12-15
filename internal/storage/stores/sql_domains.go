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

func NewPostgresDomainStore(connURL string) (*SQLDomainStore, error) {
	return NewSQLDomainStore("pgx", connURL)
}

func NewSQLDomainStore(driver, dsn string) (*SQLDomainStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLDomainStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLDomainStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLDomainStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLDomainStore, error) {
	s := &SQLDomainStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLDomainStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLDomainStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS domains (
		name TEXT PRIMARY KEY,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS domains (
			name VARCHAR(255) PRIMARY KEY,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s domains schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLDomainStore) List(parentCtx context.Context) ([]model.Domain, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.Domain, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM domains ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("query domains from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan domain row: %w", err)
		}
		var d model.Domain
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("unmarshal domain payload: %w", err)
		}
		res = append(res, d)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate domain rows: %w", err)
	}
	return res, nil
}

func (s *SQLDomainStore) GetByName(parentCtx context.Context, name string) (model.Domain, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM domains WHERE name = %s`, placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, domainKey(name)).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.Domain{}, fmt.Errorf("%w: %q", ErrDomainNotFound, name)
		}
		return model.Domain{}, fmt.Errorf("get domain from %s store: %w", s.driver, err)
	}

	var d model.Domain
	if err := json.Unmarshal(raw, &d); err != nil {
		return model.Domain{}, fmt.Errorf("unmarshal domain %q payload: %w", name, err)
	}
	return d, nil
}

func (s *SQLDomainStore) Upsert(parentCtx context.Context, domain model.Domain) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	key := domainKey(domain.Name)
	raw, err := json.Marshal(domain)
	if err != nil {
		return fmt.Errorf("marshal domain record: %w", err)
	}
	now := time.Now().UTC()

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO domains (name, payload, created_at) VALUES (?, ?, ?)
			 ON DUPLICATE KEY UPDATE payload = VALUES(payload)`,
			key, string(raw), now,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO domains (name, payload, created_at) VALUES ($1, $2, $3)
		 ON CONFLICT (name) DO UPDATE SET payload = EXCLUDED.payload`,
		key, raw, now,
	)
	return err
}

func (s *SQLDomainStore) Delete(parentCtx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM domains WHERE name = %s`, placeholderFor(s.driver, 1))
	res, err := s.db.ExecContext(ctx, query, domainKey(name))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("%w: %q", ErrDomainNotFound, name)
	}
	return nil
}

func (s *SQLDomainStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
