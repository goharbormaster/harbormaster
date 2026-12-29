package stores

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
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

// metricSampleColumns is the single column order shared by the insert,
// upsert and select statements; metricSampleArgs returns the values in the
// same order.
var metricSampleColumns = []string{
	"cluster_id", "ts", "cpu_percent", "mem_percent", "pods", "cpu_total", "mem_total",
	"gpu_total", "gpu_used", "gpu_util", "gpu_mem_used", "gpu_mem_total", "gpu_temp",
	"gpu_power", "gpu_sm", "gpu_tensor",
}

func metricSampleArgs(sm model.MetricSample, ts int64) []any {
	return []any{
		sm.ClusterID, ts, sm.CPUPercent, sm.MemPercent, sm.Pods, sm.CPUTotalCores, sm.MemTotalBytes,
		sm.GPUTotal, sm.GPUUsed, sm.GPUUtilPercent, sm.GPUMemUsedMB, sm.GPUMemTotalMB, sm.GPUTempC,
		sm.GPUPowerW, sm.GPUSMActivePercent, sm.GPUTensorActivePercent,
	}
}

// upsertQuery builds the driver-specific idempotent insert from
// metricSampleColumns (cluster_id and ts are the conflict key).
func (s *SQLMetricSampleStore) upsertQuery() string {
	placeholders := make([]string, len(metricSampleColumns))
	updates := make([]string, 0, len(metricSampleColumns)-2)
	for i, col := range metricSampleColumns {
		placeholders[i] = placeholderFor(s.driver, i+1)
		if i < 2 {
			continue
		}
		if s.driver == "mysql" {
			updates = append(updates, fmt.Sprintf("%s = VALUES(%s)", col, col))
		} else {
			updates = append(updates, fmt.Sprintf("%s = EXCLUDED.%s", col, col))
		}
	}
	q := fmt.Sprintf(`INSERT INTO metric_samples (%s) VALUES (%s)`,
		strings.Join(metricSampleColumns, ", "), strings.Join(placeholders, ", "))
	if s.driver == "mysql" {
		return q + " ON DUPLICATE KEY UPDATE " + strings.Join(updates, ", ")
	}
	return q + " ON CONFLICT (cluster_id, ts) DO UPDATE SET " + strings.Join(updates, ", ")
}

// Append upserts samples (idempotent across concurrent HA replicas).
func (s *SQLMetricSampleStore) Append(parentCtx context.Context, samples []model.MetricSample) error {
	if len(samples) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	query := s.upsertQuery()
	for _, sm := range samples {
		if _, err := s.db.ExecContext(ctx, query, metricSampleArgs(sm, sm.Timestamp.UTC().UnixMilli())...); err != nil {
			return fmt.Errorf("upsert metric sample: %w", err)
		}
	}
	return nil
}

// List returns a cluster's samples at or after since, oldest first.
func (s *SQLMetricSampleStore) List(parentCtx context.Context, clusterID string, since time.Time) ([]model.MetricSample, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()
	// cluster_id is bound, not selected, so the scan order starts at ts and
	// then follows metricSampleColumns.
	selectCols := metricSampleColumns[1:]
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM metric_samples WHERE cluster_id = %s AND ts >= %s ORDER BY ts ASC`,
			strings.Join(selectCols, ", "), placeholderFor(s.driver, 1), placeholderFor(s.driver, 2)),
		clusterID, since.UTC().UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("query metric samples from %s store: %w", s.driver, err)
	}
	defer rows.Close()
	out := make([]model.MetricSample, 0)
	for rows.Next() {
		var (
			ts                                                                    int64
			cpu, mem, cTotal                                                      float64
			pods                                                                  int
			mTotal                                                                int64
			gpuTotal, gpuUse                                                      int
			gpuUtil, gpuMemUsed, gpuMemTotal, gpuTemp, gpuPower, gpuSM, gpuTensor float64
		)
		if err := rows.Scan(&ts, &cpu, &mem, &pods, &cTotal, &mTotal, &gpuTotal, &gpuUse,
			&gpuUtil, &gpuMemUsed, &gpuMemTotal, &gpuTemp, &gpuPower, &gpuSM, &gpuTensor); err != nil {
			return nil, fmt.Errorf("scan metric sample row: %w", err)
		}
		out = append(out, model.MetricSample{
			ClusterID: clusterID, Timestamp: time.UnixMilli(ts).UTC(),
			CPUPercent: cpu, MemPercent: mem, Pods: pods, CPUTotalCores: cTotal, MemTotalBytes: mTotal,
			GPUTotal: gpuTotal, GPUUsed: gpuUse,
			GPUUtilPercent: gpuUtil, GPUMemUsedMB: gpuMemUsed, GPUMemTotalMB: gpuMemTotal,
			GPUTempC: gpuTemp, GPUPowerW: gpuPower, GPUSMActivePercent: gpuSM, GPUTensorActivePercent: gpuTensor,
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
