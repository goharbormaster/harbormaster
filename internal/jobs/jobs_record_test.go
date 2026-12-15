package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func recordingManager() (*Manager, *[]model.JobRecord) {
	m := NewManager()
	recs := &[]model.JobRecord{}
	m.SetRecordHook(func(rec model.JobRecord) {
		*recs = append(*recs, rec)
	})
	return m, recs
}

func TestRecordHookLifecycle(t *testing.T) {
	m, recs := recordingManager()
	ctx := WithUser(context.Background(), UserMeta{
		Username: "alice", Subject: "user:u1", Provider: "managed", Groups: []string{"ops", "devs"},
	})
	job, _, cancel, ok := m.TryBeginContext(ctx, "demo", "deploy", 5, "init", "start", time.Minute)
	if !ok {
		t.Fatal("TryBeginContext not started")
	}
	defer cancel()

	if len(*recs) != 1 {
		t.Fatalf("records after begin = %d, want 1", len(*recs))
	}
	first := (*recs)[0]
	if first.ID == "" || first.State != StateRunning || first.Cluster != "demo" ||
		first.User != "alice" || first.Subject != "user:u1" || first.Provider != "managed" {
		t.Errorf("running record = %+v", first)
	}
	if len(first.Groups) != 2 || first.Groups[0] != "ops" {
		t.Errorf("record groups = %v, want [ops devs]", first.Groups)
	}
	if first.StartedAt.IsZero() || first.FinishedAt != nil {
		t.Errorf("running record times = %v / %v", first.StartedAt, first.FinishedAt)
	}
	if job.Snapshot().ID != first.ID {
		t.Errorf("snapshot ID = %q, want record ID %q", job.Snapshot().ID, first.ID)
	}

	job.Complete(nil, "")
	if len(*recs) != 2 {
		t.Fatalf("records after complete = %d, want 2", len(*recs))
	}
	done := (*recs)[1]
	if done.ID != first.ID || done.State != StateCompleted || done.FinishedAt == nil {
		t.Errorf("completed record = %+v", done)
	}
	if done.FinishedAt.Before(done.StartedAt) {
		t.Errorf("finished %v before started %v", done.FinishedAt, done.StartedAt)
	}

	// Terminal transitions emit exactly once.
	job.Fail("late failure")
	job.Complete(nil, "")
	if len(*recs) != 2 {
		t.Errorf("records after late terminal calls = %d, want still 2", len(*recs))
	}
}

func TestRecordHookCancelAndFail(t *testing.T) {
	m, recs := recordingManager()

	job, _, _, ok := m.TryBegin("demo", "destroy", 5, "init", "", time.Minute)
	if !ok {
		t.Fatal("begin failed")
	}
	m.Cancel("demo")
	if len(*recs) != 2 || (*recs)[1].State != "cancelled" {
		t.Fatalf("cancel records = %+v, want running+cancelled", *recs)
	}
	if (*recs)[1].Error != "Cancelled by user" {
		t.Errorf("cancel error = %q", (*recs)[1].Error)
	}
	_ = job

	job2, _, cancel2, ok := m.TryBegin("demo", "install", 0, "installing", "", time.Minute)
	if !ok {
		t.Fatal("second begin failed")
	}
	defer cancel2()
	job2.SetAppInfo("grafana", "Grafana")
	job2.Fail("boom")
	last := (*recs)[len(*recs)-1]
	if last.State != StateFailed || last.Error != "boom" || last.AppID != "grafana" || last.AppName != "Grafana" {
		t.Errorf("failed app record = %+v", last)
	}
	// SetAppInfo emitted an update with the same ID before the failure.
	found := false
	for _, r := range *recs {
		if r.ID == last.ID && r.AppName == "Grafana" && r.State == StateRunning {
			found = true
		}
	}
	if !found {
		t.Error("no running record with AppName after SetAppInfo")
	}
}

func TestRecordHookTerminalLogsPersisted(t *testing.T) {
	m, recs := recordingManager()
	job, _, cancel, ok := m.TryBegin("demo", "deploy", 5, "init", "first line", time.Minute)
	if !ok {
		t.Fatal("begin failed")
	}
	defer cancel()
	job.Log("second line")
	job.Fail("kaboom")

	if len(*recs) != 2 {
		t.Fatalf("records = %d, want 2", len(*recs))
	}
	running := (*recs)[0]
	if len(running.Logs) != 0 {
		t.Errorf("running record must not carry logs, got %v", running.Logs)
	}
	failed := (*recs)[1]
	if len(failed.Logs) != 3 {
		t.Fatalf("failed record logs = %v, want 3 lines (initial, second, ERROR)", failed.Logs)
	}
	if failed.Logs[2] != "[ERROR] kaboom" && !contains(failed.Logs[2], "ERROR: kaboom") {
		t.Errorf("last log line = %q, want ERROR line", failed.Logs[2])
	}

	// LookupByID finds the live snapshot for running-job log merging.
	if snap, found := m.LookupByID(running.ID); !found || snap.ID != running.ID || snap.State != StateFailed {
		t.Errorf("LookupByID = %+v found=%v", snap, found)
	}
	if _, found := m.LookupByID("nope"); found {
		t.Error("LookupByID(nope) must miss")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func TestUserFromContext(t *testing.T) {
	if _, ok := UserFromContext(context.Background()); ok {
		t.Error("empty context must report no user")
	}
	ctx := WithUser(context.Background(), UserMeta{Username: "bob", Subject: "s1", Provider: "oidc", Groups: []string{"g"}})
	meta, ok := UserFromContext(ctx)
	if !ok || meta.Username != "bob" || len(meta.Groups) != 1 {
		t.Errorf("meta = %+v ok=%v", meta, ok)
	}
	if _, ok := UserFromContext(nil); ok {
		t.Error("nil context must report no user (and not panic)")
	}
}
