package stores

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestMetricSampleStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "metric-samples.json")
	s, err := NewJSONMetricSampleStore(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Minute)
	if err := s.Append(ctx, []model.MetricSample{
		{ClusterID: "c1", Timestamp: now, CPUPercent: 1.5, MemPercent: 10, Pods: 3},
		{ClusterID: "c2", Timestamp: now, CPUPercent: 2.5, MemPercent: 20,
			GPUUtilPercent: 42, GPUMemUsedMB: 2560, GPUMemTotalMB: 16896, GPUTempC: 49, GPUPowerW: 22.5,
			GPUSMActivePercent: 12, GPUTensorActivePercent: 3},
	}); err != nil {
		t.Fatal(err)
	}
	// Upsert: same cluster + timestamp replaces the row.
	if err := s.Append(ctx, []model.MetricSample{{ClusterID: "c1", Timestamp: now, CPUPercent: 9}}); err != nil {
		t.Fatal(err)
	}
	// A reopened store sees the persisted data.
	s2, err := NewJSONMetricSampleStore(path)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s2.List(ctx, "c1", now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].CPUPercent != 9 {
		t.Fatalf("c1 samples = %+v", list)
	}
	// GPU device telemetry survives the store round-trip too.
	if list, _ := s2.List(ctx, "c2", now); len(list) != 1 || list[0].GPUUtilPercent != 42 ||
		list[0].GPUMemUsedMB != 2560 || list[0].GPUTempC != 49 || list[0].GPUPowerW != 22.5 {
		t.Fatalf("c2 samples = %+v", list)
	}
	// Prune drops old rows for every cluster.
	if err := s2.Prune(ctx, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if list, _ := s2.List(ctx, "c1", time.Time{}); len(list) != 0 {
		t.Fatalf("after prune = %+v", list)
	}
}
