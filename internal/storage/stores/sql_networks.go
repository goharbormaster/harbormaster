package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// --- Network pools ---------------------------------------------------------

func NewSQLNetworkPoolStore(driver, dsn string) (*SQLNetworkPoolStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLNetworkPoolStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func NewSQLNetworkPoolStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLNetworkPoolStore, error) {
	s := &SQLNetworkPoolStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := runMigrations(ctx, db, driver); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLNetworkPoolStore) List(parentCtx context.Context) ([]model.NetworkPool, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM network_pools ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query network pools from %s store: %w", s.driver, err)
	}
	defer rows.Close()
	res := make([]model.NetworkPool, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan network pool row: %w", err)
		}
		var p model.NetworkPool
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("unmarshal network pool payload: %w", err)
		}
		res = append(res, p)
	}
	return res, rows.Err()
}

func (s *SQLNetworkPoolStore) GetByID(parentCtx context.Context, id string) (model.NetworkPool, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	var raw []byte
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT payload FROM network_pools WHERE id = %s`, placeholderFor(s.driver, 1)), id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.NetworkPool{}, fmt.Errorf("%w: %q", ErrNetworkPoolNotFound, id)
		}
		return model.NetworkPool{}, fmt.Errorf("get network pool from %s store: %w", s.driver, err)
	}
	var p model.NetworkPool
	if err := json.Unmarshal(raw, &p); err != nil {
		return model.NetworkPool{}, fmt.Errorf("unmarshal network pool %q payload: %w", id, err)
	}
	return p, nil
}

func (s *SQLNetworkPoolStore) Upsert(parentCtx context.Context, pool model.NetworkPool) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	raw, err := json.Marshal(pool)
	if err != nil {
		return fmt.Errorf("marshal network pool: %w", err)
	}
	if s.driver == "mysql" {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO network_pools (id, name, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE name = VALUES(name), payload = VALUES(payload), created_at = VALUES(created_at)`,
			pool.ID, pool.Name, string(raw), pool.CreatedAt)
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO network_pools (id, name, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, payload = EXCLUDED.payload, created_at = EXCLUDED.created_at`,
		pool.ID, pool.Name, raw, pool.CreatedAt)
	return err
}

func (s *SQLNetworkPoolStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM network_pools WHERE id = %s`, placeholderFor(s.driver, 1)), id)
	return err
}

func (s *SQLNetworkPoolStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}

// --- DNS records -----------------------------------------------------------

func NewSQLDNSRecordStore(driver, dsn string) (*SQLDNSRecordStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLDNSRecordStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func NewSQLDNSRecordStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLDNSRecordStore, error) {
	s := &SQLDNSRecordStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := runMigrations(ctx, db, driver); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLDNSRecordStore) List(parentCtx context.Context) ([]model.DNSRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM dns_records ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query dns records from %s store: %w", s.driver, err)
	}
	defer rows.Close()
	res := make([]model.DNSRecord, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan dns record row: %w", err)
		}
		var rec model.DNSRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("unmarshal dns record payload: %w", err)
		}
		res = append(res, rec)
	}
	return res, rows.Err()
}

func (s *SQLDNSRecordStore) GetByID(parentCtx context.Context, id string) (model.DNSRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	var raw []byte
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT payload FROM dns_records WHERE id = %s`, placeholderFor(s.driver, 1)), id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.DNSRecord{}, fmt.Errorf("%w: %q", ErrDNSRecordNotFound, id)
		}
		return model.DNSRecord{}, fmt.Errorf("get dns record from %s store: %w", s.driver, err)
	}
	var rec model.DNSRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return model.DNSRecord{}, fmt.Errorf("unmarshal dns record %q payload: %w", id, err)
	}
	return rec, nil
}

func (s *SQLDNSRecordStore) Upsert(parentCtx context.Context, rec model.DNSRecord) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("marshal dns record: %w", err)
	}
	if s.driver == "mysql" {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO dns_records (id, domain, payload, created_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE domain = VALUES(domain), payload = VALUES(payload), created_at = VALUES(created_at)`,
			rec.ID, rec.Domain, string(raw), rec.CreatedAt)
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO dns_records (id, domain, payload, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET domain = EXCLUDED.domain, payload = EXCLUDED.payload, created_at = EXCLUDED.created_at`,
		rec.ID, rec.Domain, raw, rec.CreatedAt)
	return err
}

func (s *SQLDNSRecordStore) Delete(parentCtx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM dns_records WHERE id = %s`, placeholderFor(s.driver, 1)), id)
	return err
}

func (s *SQLDNSRecordStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}

// --- DNS zones -------------------------------------------------------------

func NewSQLDNSZoneStore(driver, dsn string) (*SQLDNSZoneStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLDNSZoneStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func NewSQLDNSZoneStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLDNSZoneStore, error) {
	s := &SQLDNSZoneStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := runMigrations(ctx, db, driver); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLDNSZoneStore) List(parentCtx context.Context) ([]model.DNSZone, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM dns_zones ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("query dns zones from %s store: %w", s.driver, err)
	}
	defer rows.Close()
	res := make([]model.DNSZone, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan dns zone row: %w", err)
		}
		var z model.DNSZone
		if err := json.Unmarshal(raw, &z); err != nil {
			return nil, fmt.Errorf("unmarshal dns zone payload: %w", err)
		}
		res = append(res, z)
	}
	return res, rows.Err()
}

func (s *SQLDNSZoneStore) Get(parentCtx context.Context, domain string) (model.DNSZone, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	var raw []byte
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT payload FROM dns_zones WHERE domain = %s`, placeholderFor(s.driver, 1)), model.NormalizeDNSDomain(domain)).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.DNSZone{}, fmt.Errorf("%w: %q", ErrDNSZoneNotFound, domain)
		}
		return model.DNSZone{}, fmt.Errorf("get dns zone from %s store: %w", s.driver, err)
	}
	var z model.DNSZone
	if err := json.Unmarshal(raw, &z); err != nil {
		return model.DNSZone{}, fmt.Errorf("unmarshal dns zone %q payload: %w", domain, err)
	}
	return z, nil
}

func (s *SQLDNSZoneStore) Upsert(parentCtx context.Context, zone model.DNSZone) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	zone.Domain = model.NormalizeDNSDomain(zone.Domain)
	raw, err := json.Marshal(zone)
	if err != nil {
		return fmt.Errorf("marshal dns zone: %w", err)
	}
	if s.driver == "mysql" {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO dns_zones (domain, payload, created_at) VALUES (?, ?, ?)
			 ON DUPLICATE KEY UPDATE payload = VALUES(payload), created_at = VALUES(created_at)`,
			zone.Domain, string(raw), zone.CreatedAt)
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO dns_zones (domain, payload, created_at) VALUES ($1, $2, $3)
		 ON CONFLICT (domain) DO UPDATE SET payload = EXCLUDED.payload, created_at = EXCLUDED.created_at`,
		zone.Domain, raw, zone.CreatedAt)
	return err
}

func (s *SQLDNSZoneStore) Delete(parentCtx context.Context, domain string) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM dns_zones WHERE domain = %s`, placeholderFor(s.driver, 1)), model.NormalizeDNSDomain(domain))
	return err
}

func (s *SQLDNSZoneStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
