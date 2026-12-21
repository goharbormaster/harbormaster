package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func NewSQLBlueprintStore(driver, dsn string) (*SQLBlueprintStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLBlueprintStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLBlueprintStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLBlueprintStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLBlueprintStore, error) {
	s := &SQLBlueprintStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLBlueprintStore) migrate(ctx context.Context) error {
	return runMigrations(ctx, s.db, s.driver)
}

func (s *SQLBlueprintStore) List(parentCtx context.Context) ([]model.ClusterBlueprint, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	res := make([]model.ClusterBlueprint, 0)
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM blueprints ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query blueprints from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan blueprint row: %w", err)
		}
		var bp model.ClusterBlueprint
		if err := json.Unmarshal(raw, &bp); err != nil {
			return nil, fmt.Errorf("unmarshal blueprint payload: %w", err)
		}
		res = append(res, bp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate blueprint rows: %w", err)
	}
	return res, nil
}

func (s *SQLBlueprintStore) GetByID(parentCtx context.Context, id string) (model.ClusterBlueprint, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM blueprints WHERE id = %s`, placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.ClusterBlueprint{}, fmt.Errorf("%w: %q", ErrBlueprintNotFound, id)
		}
		return model.ClusterBlueprint{}, fmt.Errorf("get blueprint from %s store: %w", s.driver, err)
	}

	var bp model.ClusterBlueprint
	if err := json.Unmarshal(raw, &bp); err != nil {
		return model.ClusterBlueprint{}, fmt.Errorf("unmarshal blueprint %q payload: %w", id, err)
	}
	return bp, nil
}

func (s *SQLBlueprintStore) Upsert(parentCtx context.Context, bp model.ClusterBlueprint) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	raw, err := json.Marshal(bp)
	if err != nil {
		return fmt.Errorf("marshal blueprint: %w", err)
	}

	if s.driver == "mysql" {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO blueprints (id, name, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE name = VALUES(name), payload = VALUES(payload), created_at = VALUES(created_at)`,
			bp.ID, bp.Name, string(raw), bp.CreatedAt)
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO blueprints (id, name, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, payload = EXCLUDED.payload, created_at = EXCLUDED.created_at`,
		bp.ID, bp.Name, raw, bp.CreatedAt)
	return err
}

func (s *SQLBlueprintStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM blueprints WHERE id = %s`, placeholderFor(s.driver, 1))
	_, err := s.db.ExecContext(ctx, query, id)
	return err
}

func (s *SQLBlueprintStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
