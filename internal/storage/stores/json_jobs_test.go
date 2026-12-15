package stores

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func seedJobs(t *testing.T, s *JSONJobStore) time.Time {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	recs := []model.JobRecord{
		{ID: "id-b", Cluster: "beta", User: "bob", Subject: "user:bob", Provider: "managed", Groups: []string{"devs"}, Action: "deploy", State: "completed", StartedAt: now.Add(-2 * time.Hour)},
		{ID: "id-a", Cluster: "alpha", User: "alice", Subject: "user:alice", Provider: "managed", Groups: []string{"ops"}, Action: "install", AppID: "grafana", State: "failed", Error: "boom", StartedAt: now.Add(-time.Hour)},
		{ID: "id-c", Cluster: "alpha", User: "carol", Subject: "user:carol", Provider: "managed", Groups: []string{"ops"}, Action: "destroy", State: "cancelled", StartedAt: now.Add(-30 * time.Minute)},
		{ID: "id-old", Cluster: "alpha", User: "alice", Subject: "user:alice", Provider: "managed", Groups: []string{"ops"}, Action: "deploy", State: "completed", StartedAt: now.Add(-10 * 24 * time.Hour)},
	}
	for _, r := range recs {
		if err := s.Upsert(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	return now
}

func jobIDs(recs []model.JobRecord) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.ID
	}
	return out
}

func TestJSONJobStoreListFilterSortPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "jobs.json")
	store, err := NewJSONJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	base := seedJobs(t, store)

	// Persistence across reopen.
	reopened, err := NewJSONJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	all, total, err := reopened.List(ctx, model.JobFilter{Sort: "startedAt", Desc: true}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || len(all) != 4 {
		t.Fatalf("all = %d total=%d, want 4/4", len(all), total)
	}
	// Newest first by default-desc startedAt.
	if got := jobIDs(all); got[0] != "id-c" || got[3] != "id-old" {
		t.Errorf("startedAt desc order = %v", got)
	}

	// Cluster substring filter (case-insensitive).
	alpha, total, _ := reopened.List(ctx, model.JobFilter{Cluster: "ALP", Sort: "startedAt", Desc: true}, 0, 0)
	if total != 3 {
		t.Errorf("cluster filter total = %d, want 3", total)
	}
	_ = alpha

	// State filter.
	failed, total, _ := reopened.List(ctx, model.JobFilter{State: "failed"}, 0, 0)
	if total != 1 || len(failed) != 1 || failed[0].ID != "id-a" {
		t.Errorf("state filter = %v total=%d", jobIDs(failed), total)
	}

	// Sort by cluster asc: alpha group first (started desc within ties).
	byCluster, _, _ := reopened.List(ctx, model.JobFilter{Sort: "cluster"}, 0, 0)
	if got := jobIDs(byCluster); len(got) != 4 || byCluster[3].Cluster != "beta" {
		t.Errorf("cluster asc order = %v", got)
	}
	// Sort by user desc: carol, bob, alice, alice.
	byUser, _, _ := reopened.List(ctx, model.JobFilter{Sort: "user", Desc: true}, 0, 0)
	if len(byUser) != 4 || byUser[0].User != "carol" || byUser[3].User != "alice" {
		t.Errorf("user desc order = %v", jobIDs(byUser))
	}

	// Pagination windows.
	page1, total, _ := reopened.List(ctx, model.JobFilter{Sort: "startedAt", Desc: true}, 2, 0)
	page2, _, _ := reopened.List(ctx, model.JobFilter{Sort: "startedAt", Desc: true}, 2, 2)
	if total != 4 || len(page1) != 2 || len(page2) != 2 || page1[0].ID == page2[0].ID {
		t.Errorf("pages = %v / %v total=%d", jobIDs(page1), jobIDs(page2), total)
	}
	pastEnd, total, _ := reopened.List(ctx, model.JobFilter{Sort: "startedAt", Desc: true}, 2, 99)
	if len(pastEnd) != 0 || total != 4 {
		t.Errorf("past-end page = %v total=%d, want []/4", jobIDs(pastEnd), total)
	}

	// Date range [From, To): seed times are base-2h (id-b), base-1h
	// (id-a), base-30m (id-c), base-10d (id-old). The window
	// [base-90m, base-30m) contains only id-a (id-c sits exactly on
	// the exclusive To boundary).
	from := base.Add(-90 * time.Minute)
	to := base.Add(-30 * time.Minute)
	inRange, total, _ := reopened.List(ctx, model.JobFilter{From: &from, To: &to, Sort: "startedAt", Desc: true}, 0, 0)
	if total != 1 || len(inRange) != 1 || inRange[0].ID != "id-a" {
		t.Errorf("date range = %v total=%d, want [id-a]/1", jobIDs(inRange), total)
	}
	// Open bounds work independently.
	fromOnly, _, _ := reopened.List(ctx, model.JobFilter{From: &from}, 0, 0)
	if len(fromOnly) != 2 {
		t.Errorf("from-only = %v, want 2 (id-a, id-c)", jobIDs(fromOnly))
	}
	toOnly, _, _ := reopened.List(ctx, model.JobFilter{To: &from}, 0, 0)
	if len(toOnly) != 2 {
		t.Errorf("to-only = %v, want 2 (id-b, id-old)", jobIDs(toOnly))
	}
}

func TestJSONJobStoreVisibility(t *testing.T) {
	store, err := NewJSONJobStore(filepath.Join(t.TempDir(), "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seedJobs(t, store)

	// Unrestricted (internal/privileged) sees everything.
	all, total, _ := store.List(ctx, model.JobFilter{}, 0, 0)
	if total != 4 || len(all) != 4 {
		t.Fatalf("unrestricted = %d/%d", len(all), total)
	}
	// Alice (ops): her own two jobs (incl. the old one).
	alice, total, _ := store.List(ctx, model.JobFilter{Subjects: []string{"user:alice"}, Groups: []string{"ops"}}, 0, 0)
	if total != 3 { // alice x2 + carol (same group ops)
		t.Errorf("alice visible total = %d, want 3 (%v)", total, jobIDs(alice))
	}
	// Bob (devs): only his own.
	bob, total, _ := store.List(ctx, model.JobFilter{Subjects: []string{"user:bob"}, Groups: []string{"devs"}}, 0, 0)
	if total != 1 || bob[0].ID != "id-b" {
		t.Errorf("bob visible = %v total=%d, want [id-b]/1", jobIDs(bob), total)
	}
	// Subject with no groups: own jobs only.
	_, total, _ = store.List(ctx, model.JobFilter{Subjects: []string{"user:bob"}}, 0, 0)
	if total != 1 {
		t.Errorf("subject-only visible total = %d, want 1", total)
	}
}

func TestJSONJobStoreGetByID(t *testing.T) {
	store, err := NewJSONJobStore(filepath.Join(t.TempDir(), "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seedJobs(t, store)

	got, err := store.GetByID(ctx, "id-a")
	if err != nil || got.User != "alice" || got.State != "failed" {
		t.Errorf("GetByID = %+v, %v", got, err)
	}
	if _, err := store.GetByID(ctx, "missing"); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("GetByID missing err = %v, want ErrJobNotFound", err)
	}
}

func TestJSONJobStorePrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	store, err := NewJSONJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seedJobs(t, store)

	before := time.Now().UTC().Add(-24 * time.Hour)
	n, err := store.Prune(ctx, before)
	if err != nil || n != 1 {
		t.Fatalf("prune = %d, %v; want 1, nil (only id-old)", n, err)
	}
	_, total, _ := store.List(ctx, model.JobFilter{}, 0, 0)
	if total != 3 {
		t.Errorf("after prune total = %d, want 3", total)
	}
	// Idempotent + persisted.
	if n, _ := store.Prune(ctx, before); n != 0 {
		t.Errorf("second prune = %d, want 0", n)
	}
	reopened, err := NewJSONJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	_, total, _ = reopened.List(ctx, model.JobFilter{}, 0, 0)
	if total != 3 {
		t.Errorf("reopened after prune total = %d, want 3", total)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := store.List(cctx, model.JobFilter{}, 0, 0); err == nil {
		t.Error("List with cancelled ctx must fail")
	}
	if err := store.Upsert(cctx, model.JobRecord{ID: "x"}); err == nil {
		t.Error("Upsert with cancelled ctx must fail")
	}
}

func TestJSONJobStoreWriteBehindCoalescing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	store, err := NewJSONJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := model.JobRecord{ID: "run-1", Cluster: "alpha", Action: "deploy", State: "running", StartedAt: time.Now(), Progress: 10}
	if err := store.Upsert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	// Running-state upserts coalesce: no synchronous file write.
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("running upsert flushed synchronously (stat err = %v), want coalesced", err)
	}
	// Terminal upsert flushes immediately.
	rec.State = "completed"
	rec.Progress = 100
	if err := store.Upsert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after terminal upsert: %v", err)
	}
	if !strings.Contains(string(data), "run-1") {
		t.Error("terminal record missing from flushed file")
	}
	// A later running update flushes on Close.
	rec.State = "running"
	rec.Progress = 55
	if err := store.Upsert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewJSONJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.GetByID(ctx, "run-1")
	if err != nil || got.Progress != 55 {
		t.Errorf("after Close flush = %+v, %v; want progress 55", got, err)
	}
}
