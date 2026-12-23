package stores

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// JSONMetricSampleStore keeps downsampled cluster metric samples in one
// JSON envelope file (metric-samples.json).
type JSONMetricSampleStore struct {
	mu    sync.Mutex
	items []model.MetricSample
	save  func([]model.MetricSample) error
}

func NewJSONMetricSampleStore(path string) (*JSONMetricSampleStore, error) {
	items, save, err := newJSONEntityStore[model.MetricSample](path, "samples")
	if err != nil {
		return nil, err
	}
	return &JSONMetricSampleStore{items: items, save: save}, nil
}

func metricSampleKey(sm model.MetricSample) string {
	return sm.ClusterID + "|" + sm.Timestamp.UTC().Format(time.RFC3339)
}

// Append upserts samples (same cluster and timestamp replaces the row).
func (s *JSONMetricSampleStore) Append(_ context.Context, samples []model.MetricSample) error {
	if len(samples) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	byKey := make(map[string]model.MetricSample, len(s.items)+len(samples))
	for _, it := range s.items {
		byKey[metricSampleKey(it)] = it
	}
	for _, sm := range samples {
		byKey[metricSampleKey(sm)] = sm
	}
	next := make([]model.MetricSample, 0, len(byKey))
	for _, it := range byKey {
		next = append(next, it)
	}
	sort.Slice(next, func(i, j int) bool {
		if next[i].ClusterID != next[j].ClusterID {
			return next[i].ClusterID < next[j].ClusterID
		}
		return next[i].Timestamp.Before(next[j].Timestamp)
	})
	if err := s.save(next); err != nil {
		return err
	}
	s.items = next
	return nil
}

// List returns a cluster's samples at or after since, oldest first.
func (s *JSONMetricSampleStore) List(_ context.Context, clusterID string, since time.Time) ([]model.MetricSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.MetricSample, 0)
	for _, it := range s.items {
		if it.ClusterID == clusterID && !it.Timestamp.Before(since) {
			out = append(out, it)
		}
	}
	return out, nil
}

// Prune deletes samples older than before.
func (s *JSONMetricSampleStore) Prune(_ context.Context, before time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]model.MetricSample, 0, len(s.items))
	for _, it := range s.items {
		if it.Timestamp.Before(before) {
			continue
		}
		next = append(next, it)
	}
	if len(next) == len(s.items) {
		return nil
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.items = next
	return nil
}

func (s *JSONMetricSampleStore) Close() error { return nil }
