package stores

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestSQLMetricSampleStoreIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		newFn  func(string) (*SQLMetricSampleStore, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", func(dsn string) (*SQLMetricSampleStore, error) {
			return NewSQLMetricSampleStore("pgx", dsn)
		}},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", func(dsn string) (*SQLMetricSampleStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLMetricSampleStore("mysql", driverDSN)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if dsn == "" {
				t.Skipf("%s not set; skipping %s integration test", tc.env, tc.name)
			}
			store, err := tc.newFn(dsn)
			if err != nil {
				t.Fatalf("open metric sample store: %v", err)
			}
			defer store.Close()

			ctx := context.Background()
			clusterID := fmt.Sprintf("integ-metrics-%d", time.Now().UnixNano())
			now := time.Now().UTC().Truncate(time.Minute)
			if err := store.Append(ctx, []model.MetricSample{
				{ClusterID: clusterID, Timestamp: now, CPUPercent: 12.5, MemPercent: 40, Pods: 7, CPUTotalCores: 8, MemTotalBytes: 16 << 30},
			}); err != nil {
				t.Fatalf("append: %v", err)
			}
			got, err := store.List(ctx, clusterID, now.Add(-time.Minute))
			if err != nil || len(got) != 1 {
				t.Fatalf("list = %+v, %v", got, err)
			}
			if got[0].CPUTotalCores != 8 || got[0].MemTotalBytes != 16<<30 || got[0].CPUPercent != 12.5 {
				t.Errorf("capacity round-trip mismatch: %+v", got[0])
			}
			// Same cluster + timestamp replaces the row, capacity included.
			if err := store.Append(ctx, []model.MetricSample{
				{ClusterID: clusterID, Timestamp: now, CPUPercent: 20, MemPercent: 50, Pods: 9, CPUTotalCores: 16, MemTotalBytes: 32 << 30},
			}); err != nil {
				t.Fatalf("append upsert: %v", err)
			}
			got, err = store.List(ctx, clusterID, now.Add(-time.Minute))
			if err != nil || len(got) != 1 || got[0].CPUTotalCores != 16 || got[0].MemTotalBytes != 32<<30 {
				t.Fatalf("after upsert = %+v, %v", got, err)
			}
			// Prune drops rows older than the cutoff.
			if err := store.Prune(ctx, now.Add(time.Second)); err != nil {
				t.Fatalf("prune: %v", err)
			}
			if got, err := store.List(ctx, clusterID, time.Time{}); err != nil || len(got) != 0 {
				t.Fatalf("after prune = %+v, %v", got, err)
			}
		})
	}
}
