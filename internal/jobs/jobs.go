// Package jobs provides the single background-job manager shared by cluster
// workflows (deploy/destroy/power/clean/reconfigure) and per-cluster app
// installations. It replaces two near-identical hand-rolled implementations
// (handlers.ClusterJob and apps.ClusterAppJob) with one: tracked state,
// progress/stage, a capped log buffer, cancellation, and snapshot polling
// compatible with the existing Web UI and CLI contracts.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// UserMeta identifies who ran a job (for the persisted job history).
// Username is the display/login name; Subject + Provider come from the
// caller's identity (local/managed/oidc/ldap/token).
type UserMeta struct {
	Username string
	Subject  string
	Provider string
	Groups   []string
	// Permissions carries the caller's expanded RBAC permissions
	// (set by the HTTP auth middleware) so handlers can apply the
	// job-visibility rule to live snapshots, not just history.
	Permissions []string
}

type userCtxKey struct{}

// WithUser attaches the job-running user to ctx (set by the HTTP auth
// middleware). TryBeginContext reads it back for the history record.
func WithUser(ctx context.Context, meta UserMeta) context.Context {
	return context.WithValue(ctx, userCtxKey{}, meta)
}

// UserFromContext extracts the UserMeta set by WithUser, if any.
func UserFromContext(ctx context.Context) (UserMeta, bool) {
	if ctx == nil {
		return UserMeta{}, false
	}
	meta, ok := ctx.Value(userCtxKey{}).(UserMeta)
	return meta, ok && (meta.Username != "" || meta.Subject != "")
}

// RecordHook receives a snapshot of a job record on every lifecycle
// transition (started running, app-info update, completed/failed/
// cancelled). The HTTP layer persists them to the job-history store.
type RecordHook func(rec model.JobRecord)

// Job states (wire values, formerly duplicated in handlers and apps).
const (
	StateIdle      = "idle"
	StateRunning   = "running"
	StateCompleted = "completed"
	StateFailed    = "failed"
)

const (
	maxLogLines   = 1000
	logTimeFormat = "15:04:05"
)

// Status is the JSON snapshot of a job. The first block of fields is the
// cluster-job contract ({state,action,progress,stage,logs,nodes,error,
// kubeconfig} — also exported as api.JobStatus); AppID/AppName/UpdatedAt
// carry the app-install contract on the same shape.
type Status struct {
	ID         string       `json:"id,omitempty"`
	Cluster    string       `json:"cluster,omitempty"`
	ClusterID  string       `json:"clusterId,omitempty"` // cluster primary key ("" when unknown/legacy)
	State      string       `json:"state"`
	Action     string       `json:"action"`
	Progress   int          `json:"progress"`
	Stage      string       `json:"stage"`
	Logs       []string     `json:"logs"`
	Nodes      []model.Node `json:"nodes,omitempty"`
	Error      string       `json:"error,omitempty"`
	Kubeconfig string       `json:"kubeconfig,omitempty"`

	AppID     string `json:"appId,omitempty"`
	AppName   string `json:"appName,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`

	// Runner identity (mirrors the persisted JobRecord fields) so
	// live status endpoints can apply the job-visibility rule.
	User    string   `json:"user,omitempty"`
	Subject string   `json:"subject,omitempty"`
	Groups  []string `json:"groups,omitempty"`
}

// maxConcurrentJobs bounds total simultaneously running jobs across
// all clusters (global backpressure: each running job drives plugin
// processes / SSH / helm subprocesses). Admission beyond the cap
// fails fast (TryBegin returns started=false) instead of queueing.
const maxConcurrentJobs = 16

// Manager tracks at most one running job per cluster.
type Manager struct {
	mu       sync.RWMutex
	jobs     map[string]*Job
	onLog    func(cluster string, level slog.Level, msg string)
	onRecord RecordHook
	// sem is the global admission semaphore (cap maxConcurrentJobs);
	// nil in struct-literal managers (tests) disables the cap.
	sem chan struct{}
}

// Job is one running (or finished) background operation for a cluster.
type Job struct {
	mu         sync.RWMutex
	id         string
	cluster    string
	clusterID  string
	status     Status
	cancel     context.CancelFunc
	closeFn    func()
	onLog      func(cluster string, level slog.Level, msg string)
	onRecord   RecordHook
	user       UserMeta
	startedAt  time.Time
	finishedAt *time.Time
	cancelled  bool
	updatedAt  time.Time
	// release returns the global admission slot exactly once, at the
	// first terminal transition (Complete/Fail/Cancel).
	release     func()
	releaseOnce sync.Once
}

func (j *Job) releaseSem() {
	if j.release != nil {
		j.releaseOnce.Do(j.release)
	}
}

func NewManager() *Manager {
	return &Manager{jobs: make(map[string]*Job), sem: make(chan struct{}, maxConcurrentJobs)}
}

// SetLogHook registers a sink receiving every Log/Fail line (used by the
// HTTP layer to mirror job logs into the server log via slog).
func (m *Manager) SetLogHook(fn func(cluster string, level slog.Level, msg string)) {
	m.mu.Lock()
	m.onLog = fn
	jobs := make([]*Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	m.mu.Unlock()

	for _, j := range jobs {
		j.mu.Lock()
		j.onLog = fn
		j.mu.Unlock()
	}
}

// SetRecordHook registers the job-history sink (see RecordHook). It is
// propagated to already-tracked jobs like SetLogHook.
func (m *Manager) SetRecordHook(fn RecordHook) {
	m.mu.Lock()
	m.onRecord = fn
	jobs := make([]*Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	m.mu.Unlock()

	for _, j := range jobs {
		j.mu.Lock()
		j.onRecord = fn
		j.mu.Unlock()
	}
}

func newJobID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

func newJob(onLog func(cluster string, level slog.Level, msg string), onRecord RecordHook, user UserMeta, clusterID, clusterName, action string, progress int, stage, initialLog string, cancel context.CancelFunc) *Job {
	id := newJobID()
	j := &Job{
		id:        id,
		cluster:   clusterName,
		clusterID: clusterID,
		onLog:     onLog,
		onRecord:  onRecord,
		user:      user,
		startedAt: time.Now(),
		cancel:    cancel,
		status: Status{
			ID:        id,
			Cluster:   clusterName,
			ClusterID: clusterID,
			State:     StateRunning,
			Action:    action,
			Progress:  progress,
			Stage:     stage,
			Logs:      []string{},
			User:      user.Username,
			Subject:   user.Subject,
			Groups:    append([]string(nil), user.Groups...),
		},
	}
	j.mu.Lock()
	if initialLog != "" {
		j.appendLogLocked(initialLog)
	} else {
		j.touchLocked()
	}
	j.mu.Unlock()
	return j
}

// recordLocked builds the history record for the job's current state.
// Caller must hold j.mu.
func (j *Job) recordLocked() model.JobRecord {
	state := j.status.State
	if j.cancelled {
		state = "cancelled"
	}
	rec := model.JobRecord{
		ID:         j.id,
		Cluster:    j.cluster,
		ClusterID:  j.clusterID,
		User:       j.user.Username,
		Subject:    j.user.Subject,
		Provider:   j.user.Provider,
		Groups:     append([]string(nil), j.user.Groups...),
		Action:     j.status.Action,
		AppID:      j.status.AppID,
		AppName:    j.status.AppName,
		State:      state,
		Error:      j.status.Error,
		Progress:   j.status.Progress,
		StartedAt:  j.startedAt,
		FinishedAt: j.finishedAt,
	}
	if j.finishedAt != nil && len(j.status.Logs) > 0 {
		// Persist a bounded tail of the log buffer with the terminal
		// record so the Jobs view can show what happened afterwards.
		const maxPersistedLogLines = 300
		logs := j.status.Logs
		if len(logs) > maxPersistedLogLines {
			logs = logs[len(logs)-maxPersistedLogLines:]
		}
		rec.Logs = append([]string(nil), logs...)
	}
	return rec
}

// emitRecordLocked snapshots the record + hook under lock; the caller
// invokes emitRecord(hook, rec) after unlocking.
func (j *Job) emitRecordLocked() (RecordHook, model.JobRecord) {
	return j.onRecord, j.recordLocked()
}

func emitRecord(hook RecordHook, rec model.JobRecord) {
	if hook != nil {
		hook(rec)
	}
}

// TryBegin starts a job for clusterName unless one is already running.
// The returned context is cancelled by Cancel or when timeout elapses.
func (m *Manager) TryBegin(clusterName, action string, progress int, stage, initialLog string, timeout time.Duration) (*Job, context.Context, context.CancelFunc, bool) {
	return m.TryBeginContext(context.Background(), clusterName, action, progress, stage, initialLog, timeout)
}

// TryBeginContext is TryBegin with the job-running user taken from ctx
// (see WithUser) for the persisted history record.
func (m *Manager) TryBeginContext(ctx context.Context, clusterName, action string, progress int, stage, initialLog string, timeout time.Duration) (*Job, context.Context, context.CancelFunc, bool) {
	return m.TryBeginForCluster(ctx, "", clusterName, action, progress, stage, initialLog, timeout)
}

// TryBeginForCluster is TryBeginContext keyed by cluster ID (the
// primary identity): two clusters sharing a display name can run
// jobs concurrently. With an empty clusterID the job is keyed by
// name, exactly like TryBeginContext.
func (m *Manager) TryBeginForCluster(ctx context.Context, clusterID, clusterName, action string, progress int, stage, initialLog string, timeout time.Duration) (*Job, context.Context, context.CancelFunc, bool) {
	user, _ := UserFromContext(ctx)
	key := clusterID
	if key == "" {
		key = clusterName
	}

	m.mu.Lock()
	if m.jobs == nil {
		m.jobs = make(map[string]*Job)
	}
	if existing, ok := m.jobs[key]; ok && existing.IsRunning() {
		m.mu.Unlock()
		return nil, nil, nil, false
	}
	// A same-name job begun without an ID occupies the name key; treat
	// it as the same cluster for concurrency purposes.
	if clusterID != "" {
		if existing, ok := m.jobs[clusterName]; ok && existing.IsRunning() && existing.clusterID == "" {
			m.mu.Unlock()
			return nil, nil, nil, false
		}
	}

	// Global admission cap (backpressure): fail fast rather than
	// queue when too many jobs are already running server-wide.
	if m.sem != nil {
		select {
		case m.sem <- struct{}{}:
		default:
			m.mu.Unlock()
			return nil, nil, nil, false
		}
	}

	var (
		jobCtx context.Context
		cancel context.CancelFunc
	)
	if timeout > 0 {
		jobCtx, cancel = context.WithTimeout(context.Background(), timeout)
	} else {
		jobCtx, cancel = context.WithCancel(context.Background())
	}

	// Bound retained finished jobs (each can hold up to 1000 log
	// lines): evict oldest finished entries beyond the cap.
	if len(m.jobs) > 512 {
		var finished []string
		for k, j := range m.jobs {
			if !j.IsRunning() {
				finished = append(finished, k)
			}
		}
		// Delete oldest by finishedAt until back under the cap.
		for len(m.jobs) > 512 && len(finished) > 0 {
			oldestIdx := 0
			var oldest time.Time
			for i, k := range finished {
				ft := m.jobs[k].finishedAt
				if ft != nil && (oldest.IsZero() || ft.Before(oldest)) {
					oldest = *ft
					oldestIdx = i
				}
			}
			delete(m.jobs, finished[oldestIdx])
			finished = append(finished[:oldestIdx], finished[oldestIdx+1:]...)
		}
	}

	job := newJob(m.onLog, m.onRecord, user, clusterID, clusterName, action, progress, stage, initialLog, cancel)
	if m.sem != nil {
		sem := m.sem
		job.release = func() {
			select {
			case <-sem:
			default:
			}
		}
	}
	m.jobs[key] = job
	hook, rec := job.emitRecordLocked()
	m.mu.Unlock()

	emitRecord(hook, rec)
	return job, jobCtx, cancel, true
}

// jobKey resolves the map key a lookup should try first: the exact
// key, or — for name lookups against ID-keyed jobs (and vice versa)
// — the first job whose cluster name matches. Caller must hold m.mu
// (read or write).
func (m *Manager) jobByKeyOrNameLocked(key string) *Job {
	if job, ok := m.jobs[key]; ok {
		return job
	}
	for _, job := range m.jobs {
		if job.cluster == key {
			return job
		}
	}
	return nil
}

// Snapshot returns the status for one cluster (by ID, or by name for
// legacy/name-keyed lookups), or — with an empty key — the most
// recently updated running job (idle if none is running).
func (m *Manager) Snapshot(clusterName string) Status {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if clusterName != "" {
		if job := m.jobByKeyOrNameLocked(clusterName); job != nil {
			return job.Snapshot()
		}
		return Status{
			Cluster: clusterName,
			State:   StateIdle,
			Stage:   "Idle — waiting for action",
			Logs:    []string{},
		}
	}

	runningCount := 0
	var latest *Job
	var latestAt time.Time
	for _, job := range m.jobs {
		job.mu.RLock()
		running := job.status.State == StateRunning
		updated := job.updatedAt
		job.mu.RUnlock()
		if running {
			runningCount++
			if latest == nil || updated.After(latestAt) {
				latest = job
				latestAt = updated
			}
		}
	}

	if runningCount > 0 && latest != nil {
		snap := latest.Snapshot()
		if runningCount > 1 {
			snap.Stage = fmt.Sprintf("%d cluster jobs running...", runningCount)
		}
		return snap
	}

	return Status{
		State: StateIdle,
		Stage: "Idle",
		Logs:  []string{},
	}
}

// isAppStatus reports whether a job snapshot belongs to a per-cluster
// app operation (install/update) rather than a cluster lifecycle job
// (deploy/destroy/power/...). App jobs carry an AppID (set right after
// begin); the action check covers the brief window before that.
func isAppStatus(s Status) bool {
	return s.AppID != "" || s.Action == "install" || s.Action == "update"
}

// SnapshotAppJob returns the snapshot for a cluster's app job, or an
// idle status when the cluster's current/last job is not an app
// operation. The Apps UI polls this endpoint to adopt a running
// install; returning arbitrary cluster jobs there made it capture
// deploy logs into its persistent app-log sink, after which the
// cluster Logs tab kept showing those stale lines (in localStorage)
// instead of the live job's logs.
func (m *Manager) SnapshotAppJob(clusterName string) Status {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if clusterName != "" {
		if job := m.jobByKeyOrNameLocked(clusterName); job != nil {
			if snap := job.Snapshot(); isAppStatus(snap) {
				return snap
			}
		}
		return Status{
			Cluster: clusterName,
			State:   StateIdle,
			Stage:   "Idle — waiting for action",
			Logs:    []string{},
		}
	}

	var latest *Job
	var latestAt time.Time
	for _, job := range m.jobs {
		job.mu.RLock()
		running := job.status.State == StateRunning
		updated := job.updatedAt
		app := isAppStatus(job.status)
		job.mu.RUnlock()
		if running && app && (latest == nil || updated.After(latestAt)) {
			latest = job
			latestAt = updated
		}
	}
	if latest != nil {
		return latest.Snapshot()
	}
	return Status{State: StateIdle, Stage: "Idle", Logs: []string{}}
}

// LookupByID returns the live snapshot for the job with the given ID
// (used to merge live logs into running history records).
func (m *Manager) LookupByID(id string) (Status, bool) {
	if id == "" {
		return Status{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, job := range m.jobs {
		if job.id == id {
			return job.Snapshot(), true
		}
	}
	return Status{}, false
}

// IsRunning reports whether a job is currently running for the cluster
// (keyed by cluster ID, falling back to name matching).
func (m *Manager) IsRunning(clusterName string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job := m.jobByKeyOrNameLocked(clusterName)
	return job != nil && job.IsRunning()
}

// Len returns the number of tracked jobs (running and finished).
func (m *Manager) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.jobs)
}

// Cancel terminates the running job for the given cluster key (ID, or
// name for legacy lookups; or, with an empty key, any running job). It
// returns the affected cluster's ID and name and whether a job was
// cancelled. The job's context is cancelled and its registered closer
// (e.g. plugin process kill) is invoked asynchronously.
func (m *Manager) Cancel(clusterName string) (string, string, bool) {
	m.mu.RLock()
	var target *Job
	if clusterName != "" {
		target = m.jobByKeyOrNameLocked(clusterName)
	} else {
		for _, job := range m.jobs {
			if job.IsRunning() {
				target = job
				break
			}
		}
	}
	m.mu.RUnlock()

	return m.cancelTarget(target)
}

// CancelByID cancels the running job with the given ID (used by
// POST /api/jobs/{id}/cancel). It returns the affected cluster's ID
// and name and whether a running job was cancelled.
func (m *Manager) CancelByID(id string) (string, string, bool) {
	if id == "" {
		return "", "", false
	}
	m.mu.RLock()
	var target *Job
	for _, job := range m.jobs {
		if job.id == id && job.IsRunning() {
			target = job
			break
		}
	}
	m.mu.RUnlock()
	return m.cancelTarget(target)
}

func (m *Manager) cancelTarget(target *Job) (string, string, bool) {
	if target == nil {
		return "", "", false
	}
	target.mu.Lock()
	if target.status.State != StateRunning {
		target.mu.Unlock()
		return "", "", false
	}
	cancel := target.cancel
	closeFn := target.closeFn
	target.cancel = nil
	target.closeFn = nil
	target.status.State = StateFailed
	target.cancelled = true
	target.status.Error = "Cancelled by user"
	target.status.Stage = "Cancelled by user"
	now := time.Now()
	target.finishedAt = &now
	target.appendLogLocked("Cancellation requested by user — aborting job...")
	hook, rec := target.emitRecordLocked()
	target.mu.Unlock()

	emitRecord(hook, rec)
	target.releaseSem()
	if cancel != nil {
		cancel()
	}
	if closeFn != nil {
		go closeFn()
	}
	return target.clusterID, target.cluster, true
}

// AppendExternalLog routes an untagged log line into a job's log buffer:
// the tagged cluster's job (by ID or name) if one exists, otherwise the
// single running job (never leaking across concurrent jobs). Plugin
// lines are tagged with the cluster's machine segment, which matches
// neither key when the segment carries an ID suffix — the
// single-running-job fallback covers that case.
func (m *Manager) AppendExternalLog(clusterName, msg string) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if clusterName != "" {
		if job := m.jobByKeyOrNameLocked(clusterName); job != nil {
			job.AppendExternal(msg)
			return
		}
		// Unmatched tag (e.g. machine segment with ID suffix): fall
		// through to the single-running-job rule below.
	}

	var active []*Job
	for _, job := range m.jobs {
		if job.IsRunning() {
			active = append(active, job)
		}
	}
	if len(active) == 1 {
		active[0].AppendExternal(msg)
	}
}

// --- Job ---

func (j *Job) Cluster() string { return j.cluster }

// ClusterID returns the primary key of the cluster the job runs for
// ("" for jobs begun without one).
func (j *Job) ClusterID() string { return j.clusterID }

func (j *Job) AppName() string {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.status.AppName
}

func (j *Job) IsRunning() bool {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.status.State == StateRunning
}

func (j *Job) SetAppInfo(appID, appName string) {
	j.mu.Lock()
	j.status.AppID = appID
	j.status.AppName = appName
	j.touchLocked()
	hook, rec := j.emitRecordLocked()
	j.mu.Unlock()
	emitRecord(hook, rec)
}

func (j *Job) SetStage(pct int, stage string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.Progress = pct
	j.status.Stage = stage
	j.touchLocked()
}

func (j *Job) SetCloser(fn func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.closeFn = fn
}

func (j *Job) logHook() func(cluster string, level slog.Level, msg string) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.onLog
}

// Log appends a line to the job log and mirrors it through the log hook.
func (j *Job) Log(msg string) {
	if hook := j.logHook(); hook != nil {
		hook(j.cluster, slog.LevelInfo, msg)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.appendLogLocked(msg)
}

// Fail marks the job failed (once) and appends the error to its log.
func (j *Job) Fail(errMsg string) {
	if hook := j.logHook(); hook != nil {
		hook(j.cluster, slog.LevelError, errMsg)
	}
	j.mu.Lock()
	if j.status.State == StateCompleted || j.status.State == StateFailed {
		j.mu.Unlock()
		return
	}
	j.status.State = StateFailed
	j.status.Error = errMsg
	j.status.Stage = errMsg
	now := time.Now()
	j.finishedAt = &now
	j.appendLogLocked("ERROR: " + errMsg)
	j.cancel = nil
	hook, rec := j.emitRecordLocked()
	j.mu.Unlock()
	j.releaseSem()
	emitRecord(hook, rec)
}

// Complete marks the job successfully finished (once).
func (j *Job) Complete(nodes []model.Node, kubeconfig string) {
	j.mu.Lock()
	if j.status.State == StateCompleted || j.status.State == StateFailed {
		j.mu.Unlock()
		return
	}
	j.status.State = StateCompleted
	j.status.Progress = 100
	j.status.Stage = "Completed"
	j.status.Nodes = nodes
	j.status.Kubeconfig = kubeconfig
	now := time.Now()
	j.finishedAt = &now
	j.appendLogLocked("Operation completed successfully.")
	j.cancel = nil
	hook, rec := j.emitRecordLocked()
	j.mu.Unlock()
	j.releaseSem()
	emitRecord(hook, rec)
}

// AppendExternal appends a line only while the job is running.
func (j *Job) AppendExternal(msg string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.State != StateRunning {
		return
	}
	j.appendLogLocked(msg)
}

// Snapshot returns a copy of the job status safe for concurrent reads.
func (j *Job) Snapshot() Status {
	j.mu.RLock()
	defer j.mu.RUnlock()
	cp := j.status
	cp.Logs = append([]string(nil), j.status.Logs...)
	if len(j.status.Nodes) > 0 {
		cp.Nodes = append([]model.Node(nil), j.status.Nodes...)
	}
	return cp
}

func (j *Job) appendLogLocked(msg string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format(logTimeFormat), trimRightNewlines(msg))
	j.status.Logs = append(j.status.Logs, line)
	if len(j.status.Logs) > maxLogLines {
		trimmed := make([]string, maxLogLines)
		copy(trimmed, j.status.Logs[len(j.status.Logs)-maxLogLines:])
		j.status.Logs = trimmed
	}
	j.touchLocked()
}

func trimRightNewlines(s string) string {
	return strings.TrimRight(s, "\r\n")
}

func (j *Job) touchLocked() {
	j.updatedAt = time.Now()
	j.status.UpdatedAt = j.updatedAt.Format(logTimeFormat)
}
