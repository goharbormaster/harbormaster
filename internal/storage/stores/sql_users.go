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

func NewPostgresUserStore(connURL string) (*SQLUserStore, error) {
	return NewSQLUserStore("pgx", connURL)
}

func NewSQLUserStore(driver, dsn string) (*SQLUserStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLUserStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLUserStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLUserStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLUserStore, error) {
	s := &SQLUserStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLUserStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLUserStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		username TEXT NOT NULL UNIQUE,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS users (
			id VARCHAR(255) PRIMARY KEY,
			username VARCHAR(255) NOT NULL UNIQUE,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s users schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLUserStore) List(parentCtx context.Context) ([]model.UserAccount, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.UserAccount, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM users ORDER BY username ASC`)
	if err != nil {
		return nil, fmt.Errorf("query users from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan user row: %w", err)
		}
		var u model.UserAccount
		if err := json.Unmarshal(raw, &u); err != nil {
			return nil, fmt.Errorf("unmarshal user payload: %w", err)
		}
		res = append(res, u)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user rows: %w", err)
	}
	return res, nil
}

func (s *SQLUserStore) GetByID(parentCtx context.Context, id string) (model.UserAccount, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM users WHERE id = %s`, placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.UserAccount{}, fmt.Errorf("%w: %q", ErrUserNotFound, id)
		}
		return model.UserAccount{}, fmt.Errorf("get user from %s store: %w", s.driver, err)
	}

	var u model.UserAccount
	if err := json.Unmarshal(raw, &u); err != nil {
		return model.UserAccount{}, fmt.Errorf("unmarshal user %q payload: %w", id, err)
	}
	return u, nil
}

func (s *SQLUserStore) Upsert(parentCtx context.Context, user model.UserAccount) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	} else {
		user.CreatedAt = user.CreatedAt.UTC()
	}

	raw, err := json.Marshal(user)
	if err != nil {
		return fmt.Errorf("marshal user record: %w", err)
	}

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO users (id, username, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE username = VALUES(username), payload = VALUES(payload)`,
			user.ID, user.Username, string(raw), user.CreatedAt,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO users (id, username, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET username = EXCLUDED.username, payload = EXCLUDED.payload`,
		user.ID, user.Username, raw, user.CreatedAt,
	)
	return err
}

func (s *SQLUserStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM users WHERE id = %s`, placeholderFor(s.driver, 1))
	_, err := s.db.ExecContext(ctx, query, id)
	return err
}

func (s *SQLUserStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
