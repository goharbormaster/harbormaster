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

func NewPostgresCredentialStore(connURL string) (*SQLQuartermasterStore, error) {
	return NewSQLQuartermasterStore("pgx", connURL)
}

func NewSQLQuartermasterStore(driver, dsn string) (*SQLQuartermasterStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLQuartermasterStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLQuartermasterStoreWithDB builds the store on a caller-owned pool
// (see NewSQLDomainStoreWithDB).
func NewSQLQuartermasterStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLQuartermasterStore, error) {
	s := &SQLQuartermasterStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLQuartermasterStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLQuartermasterStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS quartermasters (
		id TEXT PRIMARY KEY,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS quartermasters (
			id VARCHAR(255) PRIMARY KEY,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s quartermasters schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLQuartermasterStore) List(parentCtx context.Context) ([]model.QuartermasterEntry, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.QuartermasterEntry, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM quartermasters ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query quartermasters from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan quartermaster row: %w", err)
		}
		var c model.QuartermasterEntry
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("unmarshal quartermaster entry payload: %w", err)
		}
		res = append(res, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate quartermaster rows: %w", err)
	}
	return res, nil
}

func (s *SQLQuartermasterStore) GetByID(parentCtx context.Context, id string) (model.QuartermasterEntry, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM quartermasters WHERE id = %s`, placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.QuartermasterEntry{}, fmt.Errorf("%w: %q", ErrQuartermasterEntryNotFound, id)
		}
		return model.QuartermasterEntry{}, fmt.Errorf("get quartermaster entry from %s store: %w", s.driver, err)
	}

	var c model.QuartermasterEntry
	if err := json.Unmarshal(raw, &c); err != nil {
		return model.QuartermasterEntry{}, fmt.Errorf("unmarshal quartermaster entry %q payload: %w", id, err)
	}
	return c, nil
}

func (s *SQLQuartermasterStore) Upsert(parentCtx context.Context, cred model.QuartermasterEntry) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	raw, err := json.Marshal(cred)
	if err != nil {
		return fmt.Errorf("marshal quartermaster record: %w", err)
	}
	now := time.Now().UTC()

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO quartermasters (id, payload, created_at) VALUES (?, ?, ?)
			 ON DUPLICATE KEY UPDATE payload = VALUES(payload)`,
			cred.ID, string(raw), now,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO quartermasters (id, payload, created_at) VALUES ($1, $2, $3)
		 ON CONFLICT (id) DO UPDATE SET payload = EXCLUDED.payload`,
		cred.ID, raw, now,
	)
	return err
}

func (s *SQLQuartermasterStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM quartermasters WHERE id = %s`, placeholderFor(s.driver, 1))
	res, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("%w: %q", ErrQuartermasterEntryNotFound, id)
	}
	return nil
}

func (s *SQLQuartermasterStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
