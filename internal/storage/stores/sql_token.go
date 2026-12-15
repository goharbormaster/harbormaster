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

func NewPostgresTokenStore(connURL string) (*SQLTokenStore, error) {
	return NewSQLTokenStore("pgx", connURL)
}

func NewSQLTokenStore(driver, dsn string) (*SQLTokenStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLTokenStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLTokenStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLTokenStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLTokenStore, error) {
	s := &SQLTokenStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLTokenStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLTokenStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS api_tokens (
		id TEXT PRIMARY KEY,
		token_hash TEXT NOT NULL UNIQUE,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL
	);`

	if s.isMySQL() {
		ddl = `
		CREATE TABLE IF NOT EXISTS api_tokens (
			id VARCHAR(255) PRIMARY KEY,
			token_hash VARCHAR(64) NOT NULL UNIQUE,
			payload LONGTEXT NOT NULL,
			created_at TIMESTAMP NOT NULL
		);`
	}

	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s api_tokens schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLTokenStore) placeholder(n int) string {
	return placeholderFor(s.driver, n)
}

func (s *SQLTokenStore) List(parentCtx context.Context) ([]model.APIToken, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.APIToken, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM api_tokens ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query api tokens from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan api token row: %w", err)
		}
		var tok model.APIToken
		if err := json.Unmarshal(raw, &tok); err != nil {
			return nil, fmt.Errorf("unmarshal api token payload: %w", err)
		}
		res = append(res, tok)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate api token rows: %w", err)
	}
	return res, nil
}

func (s *SQLTokenStore) getOne(parentCtx context.Context, query string, arg any, notFound string) (model.APIToken, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, arg).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.APIToken{}, fmt.Errorf("%w: %s", ErrTokenNotFound, notFound)
		}
		return model.APIToken{}, fmt.Errorf("get api token from %s store: %w", s.driver, err)
	}

	var tok model.APIToken
	if err := json.Unmarshal(raw, &tok); err != nil {
		return model.APIToken{}, fmt.Errorf("unmarshal api token payload: %w", err)
	}
	return tok, nil
}

func (s *SQLTokenStore) GetByID(ctx context.Context, id string) (model.APIToken, error) {
	return s.getOne(ctx,
		fmt.Sprintf(`SELECT payload FROM api_tokens WHERE id = %s`, s.placeholder(1)),
		id, fmt.Sprintf("%q", id))
}

func (s *SQLTokenStore) GetByHash(ctx context.Context, hash string) (model.APIToken, error) {
	return s.getOne(ctx,
		fmt.Sprintf(`SELECT payload FROM api_tokens WHERE token_hash = %s`, s.placeholder(1)),
		hash, "hash mismatch")
}

func (s *SQLTokenStore) Upsert(parentCtx context.Context, token model.APIToken) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	} else {
		token.CreatedAt = token.CreatedAt.UTC()
	}

	raw, err := json.Marshal(token)
	if err != nil {
		return fmt.Errorf("marshal api token: %w", err)
	}

	if s.isMySQL() {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO api_tokens (id, token_hash, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE token_hash = VALUES(token_hash), payload = VALUES(payload), created_at = VALUES(created_at)`,
			token.ID, token.Hash, string(raw), token.CreatedAt,
		)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO api_tokens (id, token_hash, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET token_hash = EXCLUDED.token_hash, payload = EXCLUDED.payload, created_at = EXCLUDED.created_at`,
		token.ID, token.Hash, raw, token.CreatedAt,
	)
	return err
}

func (s *SQLTokenStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
