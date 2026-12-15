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

func NewPostgresGroupStore(connURL string) (*SQLGroupStore, error) {
	return NewSQLGroupStore("pgx", connURL)
}

func NewSQLGroupStore(driver, dsn string) (*SQLGroupStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLGroupStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLGroupStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLGroupStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLGroupStore, error) {
	s := &SQLGroupStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLGroupStore) isMySQL() bool {
	return s.driver == "mysql"
}

// groupsTable returns the groups table name, backtick-quoted on
// MySQL where GROUPS is a reserved word.
func (s *SQLGroupStore) groupsTable() string {
	if s.isMySQL() {
		return "`groups`"
	}
	return "groups"
}

func (s *SQLGroupStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS groups (
		id TEXT PRIMARY KEY,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS ` + "`groups`" + ` (
			id VARCHAR(255) PRIMARY KEY,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s groups schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLGroupStore) List(parentCtx context.Context) ([]model.UserGroup, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.UserGroup, 0)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT payload FROM %s ORDER BY created_at ASC`, s.groupsTable()))
	if err != nil {
		return nil, fmt.Errorf("query groups from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan group row: %w", err)
		}
		var g model.UserGroup
		if err := json.Unmarshal(raw, &g); err != nil {
			return nil, fmt.Errorf("unmarshal group payload: %w", err)
		}
		res = append(res, g)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate group rows: %w", err)
	}
	return res, nil
}

func (s *SQLGroupStore) GetByID(parentCtx context.Context, id string) (model.UserGroup, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM %s WHERE id = %s`, s.groupsTable(), placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.UserGroup{}, fmt.Errorf("%w: %q", ErrGroupNotFound, id)
		}
		return model.UserGroup{}, fmt.Errorf("get group from %s store: %w", s.driver, err)
	}

	var g model.UserGroup
	if err := json.Unmarshal(raw, &g); err != nil {
		return model.UserGroup{}, fmt.Errorf("unmarshal group %q payload: %w", id, err)
	}
	return g, nil
}

func (s *SQLGroupStore) Upsert(parentCtx context.Context, group model.UserGroup) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	if group.CreatedAt.IsZero() {
		group.CreatedAt = time.Now().UTC()
	} else {
		group.CreatedAt = group.CreatedAt.UTC()
	}

	raw, err := json.Marshal(group)
	if err != nil {
		return fmt.Errorf("marshal group record: %w", err)
	}

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			fmt.Sprintf(`INSERT INTO %s (id, payload, created_at) VALUES (?, ?, ?)
			 ON DUPLICATE KEY UPDATE payload = VALUES(payload)`, s.groupsTable()),
			group.ID, string(raw), group.CreatedAt,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO groups (id, payload, created_at) VALUES ($1, $2, $3)
		 ON CONFLICT (id) DO UPDATE SET payload = EXCLUDED.payload`,
		group.ID, raw, group.CreatedAt,
	)
	return err
}

func (s *SQLGroupStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM %s WHERE id = %s`, s.groupsTable(), placeholderFor(s.driver, 1))
	_, err := s.db.ExecContext(ctx, query, id)
	return err
}

func (s *SQLGroupStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
