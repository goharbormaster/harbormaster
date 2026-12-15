package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestTryBeginRejectsConcurrentJobForSameCluster(t *testing.T) {
	m := NewManager()
	_, _, cancel, ok := m.TryBegin("demo", "deploy", 5, "init", "start", time.Minute)
	if !ok {
		t.Fatal("first TryBegin should succeed")
	}
	defer cancel()

	if _, _, _, ok := m.TryBegin("demo", "destroy", 5, "init", "", time.Minute); ok {
		t.Error("second concurrent job for same cluster must be rejected")
	}
	if _, _, cancel2, ok := m.TryBegin("other", "deploy", 5, "init", "", time.Minute); !ok {
		t.Error("job for a different cluster should be allowed")
	} else {
		cancel2()
	}
	if !m.IsRunning("demo") {
		t.Error("demo should be running")
	}
}

func TestJobLifecycleAndTerminalGuard(t *testing.T) {
	m := NewManager()
	job, _, cancel, ok := m.TryBegin("demo", "deploy", 5, "init", "hello", time.Minute)
	if !ok {
		t.Fatal("begin failed")
	}
	defer cancel()

	job.SetStage(50, "halfway")
	job.Log("working")
	job.Complete(nil, "kc.yaml")
	snap := job.Snapshot()
	if snap.State != StateCompleted || snap.Progress != 100 || snap.Kubeconfig != "kc.yaml" {
		t.Errorf("unexpected completed snapshot: %+v", snap)
	}
	if len(snap.Logs) != 3 {
		t.Errorf("want 3 log lines (hello, working, completed), got %v", snap.Logs)
	}

	// Terminal state is sticky: a late Fail must not flip a completed job.
	job.Fail("late error")
	if got := job.Snapshot(); got.State != StateCompleted {
		t.Errorf("Fail after Complete changed state to %q", got.State)
	}
	if m.IsRunning("demo") {
		t.Error("completed job must not report running")
	}
}

func TestJobFail(t *testing.T) {
	m := NewManager()
	job, _, cancel, _ := m.TryBegin("demo", "deploy", 5, "init", "", time.Minute)
	defer cancel()

	job.Fail("boom")
	snap := job.Snapshot()
	if snap.State != StateFailed || snap.Error != "boom" {
		t.Errorf("unexpected failed snapshot: %+v", snap)
	}
	found := false
	for _, l := range snap.Logs {
		if strings.Contains(l, "ERROR: boom") {
			found = true
		}
	}
	if !found {
		t.Errorf("error line missing from logs: %v", snap.Logs)
	}
}

func TestManagerCancel(t *testing.T) {
	m := NewManager()
	job, ctx, cancel, _ := m.TryBegin("demo", "deploy", 5, "init", "", time.Minute)
	defer cancel()
	closerCalled := make(chan struct{}, 1)
	job.SetCloser(func() { closerCalled <- struct{}{} })

	_, name, ok := m.Cancel("demo")
	if !ok || name != "demo" {
		t.Fatalf("Cancel = %q,%v", name, ok)
	}
	select {
	case <-ctx.Done():
	default:
		t.Error("job context not cancelled")
	}
	select {
	case <-closerCalled:
	case <-time.After(2 * time.Second):
		t.Error("closer not invoked")
	}
	snap := job.Snapshot()
	if snap.State != StateFailed || snap.Error != "Cancelled by user" {
		t.Errorf("unexpected cancelled snapshot: %+v", snap)
	}
	if _, _, ok := m.Cancel("demo"); ok {
		t.Error("cancelling a finished job must report false")
	}
	if _, _, ok := m.Cancel("nope"); ok {
		t.Error("cancelling unknown cluster must report false")
	}
}

func TestManagerSnapshotIdleAndLatestRunning(t *testing.T) {
	m := NewManager()
	if snap := m.Snapshot("ghost"); snap.State != StateIdle || snap.Cluster != "ghost" {
		t.Errorf("idle snapshot for unknown cluster: %+v", snap)
	}
	if snap := m.Snapshot(""); snap.State != StateIdle {
		t.Errorf("global idle snapshot: %+v", snap)
	}

	_, _, cancel1, _ := m.TryBegin("a", "deploy", 1, "stage-a", "", time.Minute)
	defer cancel1()
	time.Sleep(5 * time.Millisecond)
	jobB, _, cancel2, _ := m.TryBegin("b", "deploy", 2, "stage-b", "", time.Minute)
	defer cancel2()
	jobB.Log("b log")

	snap := m.Snapshot("")
	if snap.Cluster != "b" {
		t.Errorf("latest-running snapshot should pick most recently updated job b, got %q", snap.Cluster)
	}
	if !strings.Contains(snap.Stage, "2 cluster jobs running") {
		t.Errorf("multi-running stage = %q", snap.Stage)
	}
}

func TestAppendExternalLogRouting(t *testing.T) {
	m := NewManager()
	jobA, _, cancelA, _ := m.TryBegin("a", "deploy", 1, "s", "", time.Minute)
	defer cancelA()
	_, _, cancelB, _ := m.TryBegin("b", "deploy", 1, "s", "", time.Minute)
	defer cancelB()

	// Untagged with two running jobs: must not leak into either.
	m.AppendExternalLog("", "untagged")
	if len(jobA.Snapshot().Logs) != 0 {
		t.Errorf("untagged line leaked into job A: %v", jobA.Snapshot().Logs)
	}
	// Tagged: only that cluster's job.
	m.AppendExternalLog("a", "for-a")
	if len(jobA.Snapshot().Logs) != 1 {
		t.Errorf("tagged line missing in job A: %v", jobA.Snapshot().Logs)
	}
}

func TestLogHookReceivesLines(t *testing.T) {
	m := NewManager()
	var lines []string
	m.SetLogHook(func(cluster string, level slog.Level, msg string) {
		lines = append(lines, fmt.Sprintf("%s:%s", cluster, msg))
	})
	job, _, cancel, _ := m.TryBegin("demo", "deploy", 1, "s", "", time.Minute)
	defer cancel()
	job.Log("hello hook")
	job.Fail("bad")
	if len(lines) != 2 || lines[0] != "demo:hello hook" || lines[1] != "demo:bad" {
		t.Errorf("hook lines = %v", lines)
	}
}

func TestLogBufferCapped(t *testing.T) {
	m := NewManager()
	job, _, cancel, _ := m.TryBegin("demo", "deploy", 1, "s", "", time.Minute)
	defer cancel()
	for i := 0; i < maxLogLines+5; i++ {
		job.Log(fmt.Sprintf("line-%d", i))
	}
	snap := job.Snapshot()
	if len(snap.Logs) != maxLogLines {
		t.Fatalf("logs = %d, want cap %d", len(snap.Logs), maxLogLines)
	}
	if !strings.Contains(snap.Logs[len(snap.Logs)-1], fmt.Sprintf("line-%d", maxLogLines+4)) {
		t.Errorf("newest line missing after trim: %q", snap.Logs[len(snap.Logs)-1])
	}
}

// Two clusters sharing a display name run jobs concurrently when
// keyed by ID; name lookups still resolve, and cancel by ID returns
// the right cluster identity.
func TestManagerIDKeyedJobsSameName(t *testing.T) {
	m := NewManager()
	job1, _, cancel1, ok1 := m.TryBeginForCluster(context.Background(), "id-1", "demo", "deploy", 1, "s1", "", time.Minute)
	defer cancel1()
	job2, _, cancel2, ok2 := m.TryBeginForCluster(context.Background(), "id-2", "demo", "deploy", 1, "s2", "", time.Minute)
	defer cancel2()
	if !ok1 || !ok2 {
		t.Fatalf("both ID-keyed jobs should start: %v %v", ok1, ok2)
	}
	if _, _, _, ok := m.TryBeginForCluster(context.Background(), "id-1", "demo", "deploy", 1, "s", "", time.Minute); ok {
		t.Error("second job for id-1 must collide")
	}
	if snap := m.Snapshot("id-2"); snap.ClusterID != "id-2" || snap.Cluster != "demo" {
		t.Errorf("Snapshot(id-2) = %+v", snap)
	}
	if snap := m.Snapshot("demo"); snap.State != StateRunning {
		t.Errorf("Snapshot(demo) by name should find a running job: %+v", snap)
	}
	if !m.IsRunning("id-1") || !m.IsRunning("demo") {
		t.Error("IsRunning by ID and by name should both be true")
	}

	clusterID, clusterName, ok := m.Cancel("id-2")
	if !ok || clusterID != "id-2" || clusterName != "demo" {
		t.Fatalf("Cancel(id-2) = %q,%q,%v", clusterID, clusterName, ok)
	}
	if job2.Snapshot().State != StateFailed {
		t.Error("job2 should be cancelled/failed")
	}
	if job1.Snapshot().State != StateRunning {
		t.Error("job1 must be unaffected by cancelling id-2")
	}

	// Legacy name-keyed job blocks an ID-keyed begin for the same
	// cluster (name-key job has no ID), guarding double-runs during
	// mixed-version operation.
	m2 := NewManager()
	_, _, cancelL, _ := m2.TryBegin("demo", "deploy", 1, "s", "", time.Minute)
	defer cancelL()
	if _, _, _, ok := m2.TryBeginForCluster(context.Background(), "id-9", "demo", "deploy", 1, "s", "", time.Minute); ok {
		t.Error("ID-keyed begin must collide with running name-keyed job")
	}
}

// SnapshotAppJob must not present cluster lifecycle jobs as app jobs
// (the Apps UI adopts whatever /apps/status returns and sinks its
// logs persistently — that leaked deploy logs into the Logs tab).
func TestSnapshotAppJobIgnoresClusterJobs(t *testing.T) {
	m := NewManager()
	deploy, _, cancelD, _ := m.TryBegin("demo", "deploy", 5, "Provisioning", "boot", time.Minute)
	defer cancelD()
	deploy.Log("creating VM")

	if snap := m.SnapshotAppJob("demo"); snap.State != StateIdle || len(snap.Logs) != 0 {
		t.Errorf("deploy job leaked into app snapshot: %+v", snap)
	}
	if snap := m.Snapshot("demo"); snap.State != StateRunning || len(snap.Logs) != 2 {
		t.Errorf("generic snapshot should still return the deploy job: %+v", snap)
	}

	m.Cancel("demo")
	app, _, cancelA, _ := m.TryBegin("demo", "install", 0, "Installing widget...", "", time.Minute)
	defer cancelA()
	if snap := m.SnapshotAppJob("demo"); snap.State != StateRunning || snap.Action != "install" {
		t.Errorf("app job not visible before SetAppInfo: %+v", snap)
	}
	app.SetAppInfo("widget", "Widget")
	app.Log("helm install widget")
	snap := m.SnapshotAppJob("demo")
	if snap.State != StateRunning || snap.AppID != "widget" || len(snap.Logs) != 1 {
		t.Errorf("app job snapshot = %+v", snap)
	}

	// A finished app job stays visible (the UI shows its final logs);
	// a newer deploy job replacing it reports idle again.
	app.Complete(nil, "")
	if snap := m.SnapshotAppJob("demo"); snap.State != StateCompleted {
		t.Errorf("finished app job should stay visible, got %+v", snap)
	}
	_, _, cancelD2, ok := m.TryBegin("demo", "deploy", 5, "Provisioning", "", time.Minute)
	if !ok {
		t.Fatal("redeploy should begin after app job completed")
	}
	defer cancelD2()
	if snap := m.SnapshotAppJob("demo"); snap.State != StateIdle {
		t.Errorf("new deploy job must hide the finished app job, got %+v", snap)
	}
}

func TestContextTimeout(t *testing.T) {
	m := NewManager()
	_, ctx, cancel, _ := m.TryBegin("demo", "deploy", 1, "s", "", 20*time.Millisecond)
	defer cancel()
	select {
	case <-ctx.Done():
		if ctx.Err() != context.DeadlineExceeded {
			t.Errorf("want deadline exceeded, got %v", ctx.Err())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("context did not time out")
	}
}
