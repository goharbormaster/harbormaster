package handlers

import (
	"context"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// Job lifecycle is owned by internal/jobs.Manager (shared with app
// installs). These wrappers keep the handler call sites unchanged and add
// the cluster-store side effect of a cancellation.

func (s *Server) tryBeginClusterJob(
	ctx context.Context,
	rec model.ClusterRecord,
	action string,
	progress int,
	stage, initialLog string,
	timeout time.Duration,
) (*jobs.Job, context.Context, context.CancelFunc, bool) {
	return s.jobMgr.TryBeginForCluster(ctx, rec.ID, rec.Name, action, progress, stage, initialLog, timeout)
}

// idleJobStatus is the empty snapshot served for unknown clusters
// and for jobs the caller may not see (visibility rule below).
func idleJobStatus(cluster string) jobs.Status {
	return jobs.Status{
		Cluster: cluster,
		State:   jobs.StateIdle,
		Stage:   "Idle — waiting for action",
		Logs:    []string{},
	}
}

// jobSnapshotVisible applies the job-history visibility rule to live
// snapshots: privileged identities (settings:write/users:write,
// admin via wildcard) see everything; others see jobs they ran or
// jobs run by members of their groups. No identity in ctx (auth-
// disabled loopback dev mode) sees everything, mirroring history.
func jobSnapshotVisible(ctx context.Context, snap jobs.Status) bool {
	meta, ok := jobs.UserFromContext(ctx)
	if !ok {
		return true
	}
	for _, p := range meta.Permissions {
		if p == "*" || p == string(auth.PermSettingsWrite) || p == string(auth.PermUsersWrite) {
			return true
		}
	}
	if snap.Subject != "" && snap.Subject == meta.Subject {
		return true
	}
	for _, g := range snap.Groups {
		for _, ig := range meta.Groups {
			if g == ig {
				return true
			}
		}
	}
	return false
}

// snapshotClusterJobStatus returns the job status for a cluster
// reference (ID or unique name); unknown references keep the legacy
// idle-by-name snapshot. Snapshots of jobs the caller may not see
// collapse to the idle snapshot (shape kept for polling UIs).
func (s *Server) snapshotClusterJobStatus(ctx context.Context, ref string) jobs.Status {
	var snap jobs.Status
	if rec, err := s.resolveCluster(context.Background(), ref); err == nil {
		snap = s.jobMgr.Snapshot(rec.ID)
	} else {
		snap = s.jobMgr.Snapshot(ref)
	}
	if !jobSnapshotVisible(ctx, snap) {
		return idleJobStatus(snap.Cluster)
	}
	return snap
}

// JobStatusByID returns the live snapshot for a job ID (used by the
// backend's job-history detail endpoint to merge live logs).
func (s *Server) JobStatusByID(id string) (jobs.Status, bool) {
	return s.jobMgr.LookupByID(id)
}

// CancelJobByID cancels the live job with the given ID (used by
// POST /api/jobs/{id}/cancel). It mirrors the former by-cluster
// cancel's side effect: a cluster left provisioning/destroying/
// reconfiguring by the cancelled lifecycle job is marked failed.
func (s *Server) CancelJobByID(id string) bool {
	st, ok := s.jobMgr.LookupByID(id)
	if !ok {
		return false
	}
	clusterID, _, ok := s.jobMgr.CancelByID(id)
	if !ok {
		return false
	}
	targetID := st.ClusterID
	if targetID == "" {
		targetID = clusterID
	}
	s.markClusterFailedAfterCancel(targetID)
	return true
}

func (s *Server) markClusterFailedAfterCancel(targetID string) {
	if targetID == "" {
		return
	}
	if stored, err := s.store.Get(context.Background(), targetID); err == nil &&
		(stored.Status == model.ClusterStatusProvisioning || stored.Status == model.ClusterStatusDestroying || stored.Status == model.ClusterStatusReconfiguring) {
		stored.Status = model.ClusterStatusFailed
		_ = s.store.Upsert(context.Background(), stored)
	}
}
