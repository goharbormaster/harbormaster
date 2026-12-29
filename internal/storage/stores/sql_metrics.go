package stores

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// SQLMetricSampleStore keeps downsampled cluster metric samples in the
// shared SQL pool (one row per cluster and timestamp).
type SQLMetricSampleStore struct {
	driver string
	db     *sql.DB
	tuning SQLTuning
	shared bool
}

func NewSQLMetricSampleStore(driver, dsn string) (*SQLMetricSampleStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLMetricSampleStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func NewSQLMetricSampleStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLMetricSampleStore, error) {
	s := &SQLMetricSampleStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := runMigrations(ctx, db, driver); err != nil {
		return nil, err
	}
	return s, nil
}

// Append upserts samples (idempotent across concurrent HA replicas).
func (s *SQLMetricSampleStore) Append(parentCtx context.Context, samples []model.MetricSample) error {
	if len(samples) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	for _, sm := range samples {
		ts := sm.Timestamp.UTC().UnixMilli()
		var err error
		if s.driver == "mysql" {
			_, err = s.db.ExecContext(ctx,
				`INSERT INTO metric_samples (cluster_id, ts, cpu_percent, mem_percent, pods, cpu_total, mem_total, gpu_total, gpu_used) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
				 ON DUPLICATE KEY UPDATE cpu_percent = VALUES(cpu_percent), mem_percent = VALUES(mem_percent), pods = VALUES(pods), cpu_total = VALUES(cpu_total), mem_total = VALUES(mem_total), gpu_total = VALUES(gpu_total), gpu_used = VALUES(gpu_used)`,
				sm.ClusterID, ts, sm.CPUPercent, sm.MemPercent, sm.Pods, sm.CPUTotalCores, sm.MemTotalBytes, sm.GPUTotal, sm.GPUUsed)
		} else {
			_, err = s.db.ExecContext(ctx,
				`INSERT INTO metric_samples (cluster_id, ts, cpu_percent, mem_percent, pods, cpu_total, mem_total, gpu_total, gpu_used) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
				 ON CONFLICT (cluster_id, ts) DO UPDATE SET cpu_percent = EXCLUDED.cpu_percent, mem_percent = EXCLUDED.mem_percent, pods = EXCLUDED.pods, cpu_total = EXCLUDED.cpu_total, mem_total = EXCLUDED.mem_total, gpu_total = EXCLUDED.gpu_total, gpu_used = EXCLUDED.gpu_used`,
				sm.ClusterID, ts, sm.CPUPercent, sm.MemPercent, sm.Pods, sm.CPUTotalCores, sm.MemTotalBytes, sm.GPUTotal, sm.GPUUsed)
		}
		if err != nil {
			return fmt.Errorf("upsert metric sample: %w", err)
		}
	}
	return nil
}

// List returns a cluster's samples at or after since, oldest first.
func (s *SQLMetricSampleStore) List(parentCtx context.Context, clusterID string, since time.Time) ([]model.MetricSample, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT ts, cpu_percent, mem_percent, pods, cpu_total, mem_total, gpu_total, gpu_used FROM metric_samples WHERE cluster_id = %s AND ts >= %s ORDER BY ts ASC`,
			placeholderFor(s.driver, 1), placeholderFor(s.driver, 2)),
		clusterID, since.UTC().UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("query metric samples from %s store: %w", s.driver, err)
	}
	defer rows.Close()
	out := make([]model.MetricSample, 0)
	for rows.Next() {
		var (
			ts               int64
			cpu, mem, cTotal float64
			pods             int
			mTotal           int64
			gpuTotal, gpuUse int
		)
		if err := rows.Scan(&ts, &cpu, &mem, &pods, &cTotal, &mTotal, &gpuTotal, &gpuUse); err != nil {
			return nil, fmt.Errorf("scan metric sample row: %w", err)
		}
		out = append(out, model.MetricSample{
			ClusterID: clusterID, Timestamp: time.UnixMilli(ts).UTC(),
			CPUPercent: cpu, MemPercent: mem, Pods: pods, CPUTotalCores: cTotal, MemTotalBytes: mTotal,
			GPUTotal: gpuTotal, GPUUsed: gpuUse,
		})
	}
	return out, rows.Err()
}

// Prune deletes samples older than before.
func (s *SQLMetricSampleStore) Prune(parentCtx context.Context, before time.Time) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM metric_samples WHERE ts < %s`, placeholderFor(s.driver, 1)),
		before.UTC().UnixMilli())
	return err
}

func (s *SQLMetricSampleStore) Close() error {
	if s.shared {
		return nil
	}
	return s.db.Close()
}
