package backend

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Job history: every background job (cluster workflow or app install)
// is persisted to the shared store backend via the jobs manager's
// record hook (see jobs.Manager.SetRecordHook), and listed here with
// server-side pagination/filtering for the Jobs view:
//
//	GET /api/jobs?limit=25&offset=0&cluster=&domain=&user=&state=&from=&to=
//	  -> {jobs: [...], total: N, limit, offset}
//
// Retention (settings storage.jobsRetentionDays / env
// HARBORMASTER_JOBS_RETENTION_DAYS, 0 = unlimited) prunes old records at
// startup, on settings save, and opportunistically after writes.

func jobDomain(rec model.ClusterRecord) string {
	if d := strings.TrimSpace(rec.Domain); d != "" {
		return d
	}
	if d := strings.TrimSpace(rec.Config.ClusterDomain); d != "" {
		return d
	}
	return "default"
}

func (s *Server) recordJob(rec model.JobRecord) {
	if s.jobStore == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Snapshot the cluster's domain so the Jobs view can label and
	// filter by it (best effort; legacy records may lack it).
	if rec.Domain == "" && s.storeBackend != nil && s.storeBackend.Clusters != nil {
		if rec.ClusterID != "" {
			if cl, err := s.storeBackend.Clusters.Get(ctx, rec.ClusterID); err == nil {
				rec.Domain = jobDomain(cl)
			}
		} else if rec.Cluster != "" {
			if list, err := s.storeBackend.Clusters.GetByName(ctx, rec.Cluster); err == nil && len(list) > 0 {
				rec.Domain = jobDomain(list[0])
			}
		}
	}
	if err := s.jobStore.Upsert(ctx, rec); err != nil {
		slog.Warn("persist job history record failed", "job", rec.ID, "cluster", rec.Cluster, "error", err)
		// Still drop dedup state at terminal states, or failed
		// persists leak one startedJobs entry per job forever.
		switch rec.State {
		case "completed", "failed", "cancelled":
			s.startedJobs.Delete(rec.ID)
		}
		return
	}
	switch rec.State {
	case "running":
		// job.started fires once per job (the record hook can fire
		// again mid-job, e.g. when app info is attached).
		if _, dup := s.startedJobs.LoadOrStore(rec.ID, struct{}{}); !dup {
			title := fmt.Sprintf("%s started", rec.Action)
			if rec.Cluster != "" {
				title += " on " + rec.Cluster
			}
			alert := model.Alert{
				ID: rec.ID, Event: "job.started", Severity: "info",
				Title: title, ClusterID: rec.ClusterID,
				ClusterName: rec.Cluster, JobID: rec.ID, Action: rec.Action,
				Timestamp: time.Now().UTC(),
				Labels:    map[string]string{"state": "started", "action": rec.Action},
			}
			go s.h.DispatchAlert(alert)
		}
	case "completed", "failed", "cancelled":
		s.startedJobs.Delete(rec.ID)
		severity := "info"
		if rec.State == "failed" {
			severity = "critical"
		} else if rec.State == "cancelled" {
			severity = "warning"
		}
		title := fmt.Sprintf("%s %s", rec.Action, rec.State)
		if rec.Cluster != "" {
			title += " on " + rec.Cluster
		}
		alert := model.Alert{
			ID: rec.ID, Event: "job." + rec.State, Severity: severity,
			Title: title, Body: rec.Error, ClusterID: rec.ClusterID,
			ClusterName: rec.Cluster, JobID: rec.ID, Action: rec.Action,
			Error: rec.Error, Timestamp: time.Now().UTC(),
			Labels: map[string]string{"state": rec.State, "action": rec.Action},
		}
		go s.h.DispatchAlert(alert)
	}
	// Semantic app events alongside job.*, fired once per terminal app job.
	if rec.State == "completed" || rec.State == "failed" || rec.State == "cancelled" {
		event := ""
		verb := ""
		switch rec.Action {
		case "install":
			event = "app.installed"
			verb = "installed"
			if rec.State != "completed" {
				event = "app.install-failed"
				verb = "failed to install"
			}
		case "update":
			if rec.State == "completed" {
				event = "app.updated"
				verb = "updated"
			}
		}
		if event != "" {
			severity := "info"
			if rec.State == "failed" {
				severity = "critical"
			} else if rec.State == "cancelled" {
				severity = "warning"
			}
			name := rec.AppName
			if name == "" {
				name = rec.AppID
			}
			title := fmt.Sprintf("%s %s", name, verb)
			if rec.Cluster != "" {
				title += " on " + rec.Cluster
			}
			go s.h.DispatchAlert(model.Alert{
				ID: rec.ID, Event: event, Severity: severity, Title: title,
				Body: rec.Error, ClusterID: rec.ClusterID, ClusterName: rec.Cluster,
				JobID: rec.ID, Action: rec.Action, Error: rec.Error,
				Timestamp: time.Now().UTC(),
				Labels: map[string]string{
					"app": name, "appId": rec.AppID, "state": rec.State,
				},
			})
		}
	}
	// Semantic Velero events for completed/failed backup and restore jobs.
	if (rec.State == "completed" || rec.State == "failed") && (rec.Action == "backup" || rec.Action == "restore") {
		severity := "info"
		if rec.State == "failed" {
			severity = "critical"
		}
		title := fmt.Sprintf("Velero %s %s", rec.Action, rec.State)
		if rec.Cluster != "" {
			title += " on " + rec.Cluster
		}
		go s.h.DispatchAlert(model.Alert{
			ID: rec.ID, Event: rec.Action + "." + rec.State, Severity: severity,
			Title: title, Body: rec.Error, ClusterID: rec.ClusterID,
			ClusterName: rec.Cluster, JobID: rec.ID, Action: rec.Action,
			Error: rec.Error, Timestamp: time.Now().UTC(),
			Labels: map[string]string{"state": rec.State, "action": rec.Action},
		})
	}
	s.maybePruneJobs()
}

// pruneJobHistory deletes job records started before the retention
// cutoff. retentionDays <= 0 means unlimited (no pruning).
func (s *Server) pruneJobHistory(retentionDays int) {
	if s.jobStore == nil || retentionDays <= 0 {
		return
	}
	before := time.Now().AddDate(0, 0, -retentionDays)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, err := s.jobStore.Prune(ctx, before)
	if err != nil {
		slog.Warn("prune job history failed", "error", err)
		return
	}
	s.jobPruneLastNano.Store(time.Now().UnixNano())
	if n > 0 {
		slog.Info("pruned old job history records", "removed", n, "retentionDays", retentionDays)
	}
}

func (s *Server) maybePruneJobs() {
	retention := s.configSnapshot().JobsRetentionDays
	if retention <= 0 {
		return
	}
	now := time.Now().UnixNano()
	last := s.jobPruneLastNano.Load()
	if last != 0 && now-last < int64(time.Hour) {
		return
	}
	if !s.jobPruneLastNano.CompareAndSwap(last, now) {
		return
	}
	go s.pruneJobHistory(retention)
}

// interruptStaleRunningJobs marks records left in "running" by a
// previous process as failed (they can never transition now).
func (s *Server) interruptStaleRunningJobs() {
	if s.jobStore == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	recs, _, err := s.jobStore.List(ctx, model.JobFilter{State: "running"}, 0, 0)
	if err != nil {
		slog.Warn("list stale running jobs failed", "error", err)
		return
	}
	now := time.Now()
	for _, rec := range recs {
		rec.State = "failed"
		rec.Error = "Interrupted by server restart"
		rec.FinishedAt = &now
		if err := s.jobStore.Upsert(ctx, rec); err != nil {
			slog.Warn("mark stale job failed", "job", rec.ID, "error", err)
		}
	}
	if len(recs) > 0 {
		slog.Info("marked stale running jobs as failed after restart", "count", len(recs))
	}
}

// jobPrivileged reports whether the identity may see every job
// (settings/users administrators; admin via wildcard expansion).
func jobPrivileged(identity *auth.Identity) bool {
	return identity != nil &&
		(identity.HasPermission(auth.PermSettingsWrite) || identity.HasPermission(auth.PermUsersWrite))
}

// jobVisibleTo applies the group-based visibility rule to one record.
func jobVisibleTo(identity *auth.Identity, rec *model.JobRecord) bool {
	if identity == nil || jobPrivileged(identity) {
		return true
	}
	if rec.Subject != "" && rec.Subject == identity.Subject {
		return true
	}
	for _, g := range rec.Groups {
		for _, ig := range identity.Groups {
			if g == ig {
				return true
			}
		}
	}
	return false
}

// handleGetJob returns one history record (404 when missing or not
// visible — existence is not leaked). Running records get their logs
// merged from the live job snapshot.
func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	if s.jobStore == nil {
		writeAuthError(w, http.StatusInternalServerError, "job history unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	rec, err := s.jobStore.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrJobNotFound) {
			writeAuthError(w, http.StatusNotFound, "job not found")
			return
		}
		slog.Warn("get job history record failed", "job", id, "error", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to load job")
		return
	}
	identity, _ := s.authenticate(r)
	if !jobVisibleTo(identity, &rec) {
		writeAuthError(w, http.StatusNotFound, "job not found")
		return
	}
	if rec.State == "running" {
		if snap, ok := s.h.JobStatusByID(rec.ID); ok {
			rec.Logs = snap.Logs
			rec.Progress = snap.Progress
			switch {
			case snap.Error == "Cancelled by user":
				rec.State = "cancelled"
			case snap.State == "completed" || snap.State == "failed":
				rec.State = snap.State
			}
			if rec.Error == "" {
				rec.Error = snap.Error
			}
		}
	}
	writeSettingsJSON(w, http.StatusOK, rec)
}

// handleCancelJob cancels one live job by ID
// (POST /api/jobs/{id}/cancel, jobs:cancel permission).
//
// Existence is not leaked: unknown and not-visible jobs both 404.
// A known, visible job that is no longer running is a 409.
func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeAuthError(w, http.StatusBadRequest, "job id is required")
		return
	}
	recordRunning := false
	if s.jobStore != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		rec, err := s.jobStore.GetByID(ctx, id)
		if err == nil {
			identity, _ := s.authenticate(r)
			if !jobVisibleTo(identity, &rec) {
				writeAuthError(w, http.StatusNotFound, "job not found")
				return
			}
			if rec.State != "running" {
				writeAuthError(w, http.StatusConflict, "job is not running")
				return
			}
			recordRunning = true
		} else if errors.Is(err, storage.ErrJobNotFound) {
			// Fall through to the live-job check below.
		} else {
			slog.Warn("cancel job: load history record failed", "job", id, "error", err)
			writeAuthError(w, http.StatusInternalServerError, "failed to load job")
			return
		}
	}
	if !s.h.CancelJobByID(id) {
		if recordRunning {
			writeAuthError(w, http.StatusConflict, "job is not running")
			return
		}
		writeAuthError(w, http.StatusNotFound, "job not found")
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]string{"status": "cancelling", "id": id})
}

// parseJobListFilter parses the shared list/export query parameters
// (filters, sort, pagination, group visibility). errMsg is a
// client-facing validation message when non-empty.
func (s *Server) parseJobListFilter(r *http.Request) (model.JobFilter, int, int, string) {
	q := r.URL.Query()
	limit := 25
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 100 {
		limit = 100
	}
	offset := 0
	if v := strings.TrimSpace(q.Get("offset")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	filter := model.JobFilter{
		Cluster: strings.TrimSpace(q.Get("cluster")),
		Domain:  strings.TrimSpace(q.Get("domain")),
		User:    strings.TrimSpace(q.Get("user")),
		State:   strings.TrimSpace(q.Get("state")),
		Sort:    strings.TrimSpace(q.Get("sort")),
		Desc:    strings.TrimSpace(q.Get("dir")) != "asc",
	}
	switch filter.State {
	case "", "running", "completed", "failed", "cancelled":
	default:
		return filter, limit, offset, "invalid state filter"
	}
	// Date bounds: ?from=/?to= accept an RFC3339 timestamp or a plain
	// YYYY-MM-DD date (UTC). The interval is half-open [from, to), so
	// a date-only `to` expands to the NEXT midnight — making
	// from=2026-12-11&to=2026-12-11 select that whole UTC day. The
	// Jobs UI sends local-midnight RFC3339 values instead of dates.
	parseBound := func(raw string, isTo bool) (*time.Time, error) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil, nil
		}
		if t, err := time.Parse("2006-01-02", raw); err == nil {
			if isTo {
				t = t.AddDate(0, 0, 1)
			}
			return &t, nil
		}
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, err
		}
		return &t, nil
	}
	fromDate, err := parseBound(q.Get("from"), false)
	if err != nil {
		return filter, limit, offset, "invalid from date (want YYYY-MM-DD or RFC3339)"
	}
	toDate, err := parseBound(q.Get("to"), true)
	if err != nil {
		return filter, limit, offset, "invalid to date (want YYYY-MM-DD or RFC3339)"
	}
	if fromDate != nil && toDate != nil && !fromDate.Before(*toDate) {
		return filter, limit, offset, "from must be before to"
	}
	filter.From = fromDate
	filter.To = toDate
	switch filter.Sort {
	case "", "startedAt", "cluster", "domain", "user", "action", "state":
	default:
		return filter, limit, offset, "invalid sort field"
	}

	// Group-based visibility: privileged identities (settings:write or
	// users:write holders — admin included via wildcard expansion) see
	// every job; everyone else sees only jobs they ran themselves or
	// jobs run by members of their groups (runner groups are
	// snapshotted onto the record at start). Auth-disabled mode has no
	// identity and sees everything (loopback dev).
	if identity, ok := s.authenticate(r); ok && identity != nil && !jobPrivileged(identity) {
		filter.Subjects = []string{identity.Subject}
		filter.Groups = identity.Groups
	}
	return filter, limit, offset, ""
}

// handleExportJobs exports job history (filtered exactly like the
// list endpoint) as JSON or CSV for SIEM/audit pipelines. JSON also
// embeds recorded settings-change audit events. Capped at 10000
// records (truncated flag set when more match).
func (s *Server) handleExportJobs(w http.ResponseWriter, r *http.Request) {
	if s.jobStore == nil {
		writeAuthError(w, http.StatusInternalServerError, "job history unavailable")
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	switch format {
	case "", "json":
		format = "json"
	case "csv":
	default:
		writeAuthError(w, http.StatusBadRequest, "format must be json or csv")
		return
	}
	filter, _, _, errMsg := s.parseJobListFilter(r)
	if errMsg != "" {
		writeAuthError(w, http.StatusBadRequest, errMsg)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	const pageSize = 500
	const maxExport = 10000
	var all []model.JobRecord
	total := 0
	for offset := 0; offset < maxExport; offset += pageSize {
		page, t, err := s.jobStore.List(ctx, filter, pageSize, offset)
		if err != nil {
			slog.Warn("export job history failed", "error", err)
			writeAuthError(w, http.StatusInternalServerError, "failed to export jobs")
			return
		}
		total = t
		all = append(all, page...)
		if len(page) < pageSize || len(all) >= total {
			break
		}
	}
	if all == nil {
		all = []model.JobRecord{}
	}
	truncated := total > len(all)
	s.recordAuditEvent(r, "jobs.export", fmt.Sprintf("format=%s count=%d total=%d", format, len(all), total))

	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=harbormaster-jobs-export.csv")
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"id", "cluster", "clusterId", "domain", "user", "subject", "provider", "action", "appId", "appName", "state", "startedAt", "finishedAt", "error", "groups"})
		for _, j := range all {
			finished := ""
			if j.FinishedAt != nil {
				finished = j.FinishedAt.Format(time.RFC3339)
			}
			_ = cw.Write([]string{j.ID, j.Cluster, j.ClusterID, j.Domain, j.User, j.Subject, j.Provider, j.Action, j.AppID, j.AppName, j.State, j.StartedAt.Format(time.RFC3339), finished, j.Error, strings.Join(j.Groups, ";")})
		}
		cw.Flush()
		return
	}
	// Settings-change audit events are only included for callers
	// holding settings:read (dev mode without an identity keeps
	// the previous behavior); jobs:read alone must not leak them.
	var settingsEvents []auditEvent
	if id, has := IdentityFromContext(r.Context()); !has || id.HasPermission(auth.PermSettingsRead) {
		settingsEvents = s.loadAuditEvents()
	}
	w.Header().Set("Content-Disposition", "attachment; filename=harbormaster-jobs-export.json")
	writeSettingsJSON(w, http.StatusOK, map[string]any{
		"exportedAt":     time.Now().UTC().Format(time.RFC3339),
		"format":         format,
		"count":          len(all),
		"total":          total,
		"truncated":      truncated,
		"jobs":           all,
		"settingsEvents": settingsEvents,
	})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	if s.jobStore == nil {
		writeAuthError(w, http.StatusInternalServerError, "job history unavailable")
		return
	}
	filter, limit, offset, errMsg := s.parseJobListFilter(r)
	if errMsg != "" {
		writeAuthError(w, http.StatusBadRequest, errMsg)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	jobs, total, err := s.jobStore.List(ctx, filter, limit, offset)
	if err != nil {
		slog.Warn("list job history failed", "error", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to list jobs")
		return
	}
	if jobs == nil {
		jobs = []model.JobRecord{}
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{
		"jobs":   jobs,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}
