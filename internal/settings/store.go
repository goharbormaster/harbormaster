package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

// Store persists the operator settings on the selected backend:
// the JSON settings file, or the hm_settings table when the entity
// store DSN is SQL (see storage.OpenBackend). Load mirrors the
// file Load semantics: missing data yields (Default(), false, nil)
// and partial documents layer over defaults.
type Store interface {
	Load() (Settings, bool, error)
	Save(st Settings) error
	Close() error
	// SQL reports whether this store is SQL-backed. When it is, the
	// DSN the server was started with (env/flag) is authoritative
	// for locating the settings — a persisted storage.storeDSN does
	// not relocate them (see cmd/serve).
	SQL() bool
}

// FileStore is the settings.json-backed Store (0600, atomic writes).
type FileStore struct {
	path string
}

func (s *FileStore) Load() (Settings, bool, error) { return Load(s.path) }
func (s *FileStore) Save(st Settings) error        { return Save(s.path, st) }
func (s *FileStore) Close() error                  { return nil }
func (s *FileStore) SQL() bool                     { return false }

// SQLStore persists settings as a single-row JSON document in the
// hm_settings table of the selected Postgres/MySQL database.
type SQLStore struct {
	driver string
	db     *sql.DB
}

func (s *SQLStore) SQL() bool { return true }

func (s *SQLStore) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *SQLStore) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS hm_settings (
		id INT PRIMARY KEY,
		version INT NOT NULL,
		payload JSONB NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL
	);`
	if s.driver == "mysql" {
		ddl = `
		CREATE TABLE IF NOT EXISTS hm_settings (
			id INT PRIMARY KEY,
			version INT NOT NULL,
			payload LONGTEXT NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);`
	}
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("migrate %s hm_settings schema: %w", s.driver, err)
	}
	return nil
}

func (s *SQLStore) Load() (Settings, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT payload FROM hm_settings WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Default(), false, nil
	}
	if err != nil {
		return Default(), false, fmt.Errorf("load settings from %s store: %w", s.driver, err)
	}
	st := Default()
	if err := json.Unmarshal(raw, &st); err != nil {
		return Default(), true, fmt.Errorf("parse settings from %s store: %w", s.driver, err)
	}
	if st.Version == 0 {
		st.Version = CurrentVersion
	}
	return st, true, nil
}

func (s *SQLStore) Save(st Settings) error {
	if st.Version == 0 {
		st.Version = CurrentVersion
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	now := time.Now().UTC()
	if s.driver == "mysql" {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO hm_settings (id, version, payload, updated_at) VALUES (1, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE version = VALUES(version), payload = VALUES(payload), updated_at = VALUES(updated_at)`,
			st.Version, string(raw), now)
	} else {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO hm_settings (id, version, payload, updated_at) VALUES (1, $1, $2, $3)
			 ON CONFLICT (id) DO UPDATE SET version = EXCLUDED.version, payload = EXCLUDED.payload, updated_at = EXCLUDED.updated_at`,
			st.Version, raw, now)
	}
	if err != nil {
		return fmt.Errorf("save settings to %s store: %w", s.driver, err)
	}
	return nil
}

// OpenStore selects the settings backend from the entity-store DSN:
// postgres:// / mysql:// DSNs yield the SQL store (importing an
// existing settings.json file once when the table is empty, then
// renaming it to <path>.migrated); empty/file/plain-path DSNs yield
// the file store at filePath. Unsupported URL schemes are an error,
// mirroring the entity-store DSN rule.
func OpenStore(dsn, filePath string) (Store, error) {
	trimmed := strings.TrimSpace(dsn)
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		return openSQLStore("pgx", trimmed, filePath)
	case strings.HasPrefix(lower, "mysql://"):
		if strings.TrimSpace(trimmed[len("mysql://"):]) == "" {
			return nil, fmt.Errorf("empty MySQL DSN after mysql:// scheme")
		}
		driverDSN, err := stores.MySQLDriverDSN(trimmed)
		if err != nil {
			return nil, err
		}
		return openSQLStore("mysql", driverDSN, filePath)
	case strings.Contains(trimmed, "://") && !strings.HasPrefix(lower, "file://"):
		scheme, _, _ := strings.Cut(trimmed, "://")
		return nil, fmt.Errorf("unsupported store scheme %q (expected postgres://, mysql://, or file path)", scheme)
	default:
		return &FileStore{path: filePath}, nil
	}
}

func openSQLStore(driver, driverDSN, filePath string) (Store, error) {
	tuning, err := stores.SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := stores.OpenPooledSQL(driver, driverDSN, tuning)
	if err != nil {
		return nil, err
	}
	s := &SQLStore{driver: driver, db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	// One-time import: seed an empty table from settings.json.
	if _, exists, err := s.Load(); err != nil {
		_ = db.Close()
		return nil, err
	} else if !exists {
		if fst, fexists, ferr := Load(filePath); ferr == nil && fexists {
			if err := s.Save(fst); err == nil {
				_ = os.Rename(filePath, filePath+".migrated")
			}
		}
	}
	return s, nil
}
