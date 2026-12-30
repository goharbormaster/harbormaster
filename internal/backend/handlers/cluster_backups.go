package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

const backupsListTimeout = 30 * time.Second

// backupContentsTimeout bounds downloading and parsing one backup's
// archive plus its log; the tarball grows with the cluster.
const backupContentsTimeout = 3 * time.Minute

const (
	// defaultBackupTTL matches Velero's own default.
	defaultBackupTTL = "720h0m0s"
	// backupPollInterval / backupPollTimeout pace status reads while a
	// backup job runs (a backup can take hours; polling is cheap).
	backupPollInterval = 5 * time.Second
	backupPollTimeout  = 15 * time.Second
	// backupScheduleTickInterval is how often due auto-backups are
	// checked; the actual cadence is the per-cluster interval.
	backupScheduleTickInterval = time.Minute
)

// backupsResponse is GET /api/clusters/{id}/backups: Velero
// presence, backup storage location health, the Backup list and the
// cluster's auto-backup interval.
type backupsResponse struct {
	Installed       bool                       `json:"installed"`
	IntervalMinutes int                        `json:"intervalMinutes"`
	Locations       []k8s.VeleroBackupLocation `json:"locations"`
	Backups         []k8s.VeleroBackup         `json:"backups"`
}

// HandleListBackups serves GET /api/clusters/{id}/backups. Read-only
// over velero.io/v1 Backup and BackupStorageLocation objects; a
// cluster without the Velero CRDs (or without any backup storage
// location) answers installed=false instead of an error so the tab can
// offer the catalog install.
func (s *Server) HandleListBackups(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to connect to cluster: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupsListTimeout)
	defer cancel()

	res := backupsResponse{IntervalMinutes: rec.BackupIntervalMinutes, Locations: []k8s.VeleroBackupLocation{}, Backups: []k8s.VeleroBackup{}}
	backups, err := client.ListVeleroBackups(ctx)
	if errors.Is(err, k8s.ErrVeleroNotInstalled) {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to list Velero backups: "+err.Error())
		return
	}
	locations, err := client.ListVeleroBackupLocations(ctx)
	if errors.Is(err, k8s.ErrVeleroNotInstalled) {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to list Velero backup storage locations: "+err.Error())
		return
	}
	// CRDs can exist after a failed Helm install. Without a storage
	// location Velero cannot back anything up, so treat it as not ready.
	if !veleroReady(locations) {
		writeJSON(w, http.StatusOK, res)
		return
	}
	res.Installed = true
	res.Locations = locations
	res.Backups = backups
	writeJSON(w, http.StatusOK, res)
}

// veleroReady reports whether Velero has somewhere to store backups.
// A BackupStorageLocation with an unhealthy phase still counts: the
// tab shows its status so the operator can fix it.
func veleroReady(locations []k8s.VeleroBackupLocation) bool {
	return len(locations) > 0
}

// createBackupRequest is POST /api/clusters/{id}/backups. Zero fields
// mean "everything, Velero defaults" (all namespaces, 720h TTL,
// default storage location).
type createBackupRequest struct {
	IncludedNamespaces []string `json:"includedNamespaces,omitempty"`
	TTL                string   `json:"ttl,omitempty"`
	StorageLocation    string   `json:"storageLocation,omitempty"`
}

// HandleCreateBackup serves POST /api/clusters/{id}/backups: creates a
// Velero Backup CR and tracks it as a per-cluster job that mirrors the
// CR's progress until it reaches a terminal phase. Cancelling the job
// stops tracking only - Velero keeps executing the backup.
func (s *Server) HandleCreateBackup(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req createBackupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if req.TTL != "" {
		if d, err := time.ParseDuration(req.TTL); err != nil || d < time.Hour {
			writeError(w, http.StatusBadRequest, "ttl must be a duration of at least 1h, e.g. 720h")
			return
		}
	}
	namespaces := make([]string, 0, len(req.IncludedNamespaces))
	for _, ns := range req.IncludedNamespaces {
		if ns = strings.TrimSpace(ns); ns != "" {
			namespaces = append(namespaces, ns)
		}
	}
	req.IncludedNamespaces = namespaces

	if job := s.launchBackupJob(r.Context(), rec, req); job != nil {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "backup-started", "jobId": job.Snapshot().ID})
		return
	}
	writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
}

// launchBackupJob starts the on-demand backup job for an already-parsed
// request (shared by the HTTP handler and the scheduler). It returns
// nil when the cluster already has a running job.
func (s *Server) launchBackupJob(ctx context.Context, rec model.ClusterRecord, req createBackupRequest) *jobs.Job {
	job, jobCtx, cancel, started := s.tryBeginClusterJob(ctx, rec,
		"backup", 0, "Starting Velero backup...",
		fmt.Sprintf("=== Starting Velero backup of cluster %q ===", rec.Name), 0)
	if !started {
		return nil
	}
	go s.runBackupJob(jobCtx, cancel, job, rec, req)
	return job
}

// backupScheduleRequest is POST /api/clusters/{id}/backups/schedule.
type backupScheduleRequest struct {
	IntervalMinutes int `json:"intervalMinutes"`
}

// HandleSetBackupSchedule persists the cluster's Velero auto-backup
// cadence (0 = off). The background ticker starts backups when due.
func (s *Server) HandleSetBackupSchedule(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	var req backupScheduleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if !model.AllowedBackupIntervals[req.IntervalMinutes] {
		writeError(w, http.StatusBadRequest, "intervalMinutes must be one of 0 (off), 30, 60, 360, 1440")
		return
	}
	rec.BackupIntervalMinutes = req.IntervalMinutes
	if err := s.store.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save backup interval: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"intervalMinutes": req.IntervalMinutes})
}

// backupDue reports whether a scheduled backup is due for a cluster
// whose last scheduled run (by this server) was at last.
func backupDue(intervalMin int, last, now time.Time) bool {
	if intervalMin <= 0 {
		return false
	}
	return last.IsZero() || now.Sub(last) >= time.Duration(intervalMin)*time.Minute
}

// backupScheduleLoop periodically starts due auto-backups for
// clusters with a configured interval. Manual backups remain
// available anytime.
func (s *Server) backupScheduleLoop() {
	defer s.loopsWG.Done()
	ticker := time.NewTicker(backupScheduleTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.backupDone:
			return
		case <-ticker.C:
			s.runBackupScheduleTick()
		}
	}
}

func (s *Server) runBackupScheduleTick() {
	if s.store == nil {
		return
	}
	if s.backupLastAt == nil {
		s.backupLastAt = make(map[string]time.Time)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	clusters, err := s.store.List(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, rec := range clusters {
		if rec.BackupIntervalMinutes <= 0 || rec.Kubeconfig == "" {
			continue
		}
		if !model.IsInspectable(rec.Status) {
			continue
		}
		if !backupDue(rec.BackupIntervalMinutes, s.backupLastAt[rec.ID], now) {
			continue
		}
		// Busy clusters error here and are retried next tick.
		if s.launchBackupJob(ctx, rec, createBackupRequest{}) == nil {
			continue
		}
		// ponytail: in-memory last-run (same as vuln auto-scan); resets on
		// restart. Persist if restart-immediate backups become a problem.
		s.backupLastAt[rec.ID] = now
	}
}

// HandleDeleteBackup serves DELETE /api/clusters/{id}/backups/{name}:
// deletes a Backup CR, and with it Velero's stored backup data. The
// namespace query is optional (defaults to Velero's namespace).
func (s *Server) HandleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "Backup name is required")
		return
	}
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to connect to cluster: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupsListTimeout)
	defer cancel()

	// Backups can live in any namespace, so the caller names it; fall
	// back to Velero's namespace when omitted.
	namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if namespace == "" {
		namespace, err = client.VeleroNamespace(ctx)
		if err != nil {
			writeError(w, http.StatusBadGateway, "Failed to resolve the Velero namespace: "+err.Error())
			return
		}
	}
	if err := client.DeleteVeleroBackup(ctx, namespace, name); err != nil {
		if apierrors.IsNotFound(err) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("Backup %q not found in namespace %q", name, namespace))
			return
		}
		writeError(w, http.StatusBadGateway, "Failed to delete the Velero backup: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "name": name, "namespace": namespace})
}

// backupContentsResponse is GET /api/clusters/{id}/backups/{name}/contents:
// the stored backup's resource inventory plus its log's error/warning
// lines. LogError is set when only the log could not be read.
type backupContentsResponse struct {
	Resources []k8s.VeleroBackupResource `json:"resources"`
	Errors    []string                   `json:"errors"`
	Warnings  []string                   `json:"warnings"`
	LogError  string                     `json:"logError,omitempty"`
}

// ponytail: short in-memory cache so reopening the dialog does not
// re-download a backup archive; backups are immutable once completed.
// Move it to the store if several server instances must share it.
const backupContentsCacheTTL = 5 * time.Minute

type backupContentsCacheEntry struct {
	at   time.Time
	data backupContentsResponse
}

var (
	backupContentsCacheMu sync.Mutex
	backupContentsCache   = map[string]backupContentsCacheEntry{}
)

func loadBackupContents(key string) (backupContentsResponse, bool) {
	backupContentsCacheMu.Lock()
	defer backupContentsCacheMu.Unlock()
	entry, ok := backupContentsCache[key]
	if !ok || time.Since(entry.at) > backupContentsCacheTTL {
		delete(backupContentsCache, key)
		return backupContentsResponse{}, false
	}
	return entry.data, true
}

func storeBackupContents(key string, data backupContentsResponse) {
	backupContentsCacheMu.Lock()
	defer backupContentsCacheMu.Unlock()
	backupContentsCache[key] = backupContentsCacheEntry{at: time.Now(), data: data}
}

// HandleBackupContents serves GET /api/clusters/{id}/backups/{name}/contents:
// streams the stored backup through a Velero DownloadRequest and returns
// a per-kind resource table plus the log's error/warning lines. The
// namespace query is optional (defaults to Velero's namespace).
func (s *Server) HandleBackupContents(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "Backup name is required")
		return
	}
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to connect to cluster: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupContentsTimeout)
	defer cancel()

	namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if namespace == "" {
		namespace, err = client.VeleroNamespace(ctx)
		if err != nil {
			writeError(w, http.StatusBadGateway, "Failed to resolve the Velero namespace: "+err.Error())
			return
		}
	}
	key := rec.ID + "/" + namespace + "/" + name
	if cached, ok := loadBackupContents(key); ok {
		writeJSON(w, http.StatusOK, cached)
		return
	}

	res := backupContentsResponse{
		Resources: []k8s.VeleroBackupResource{},
		Errors:    []string{},
		Warnings:  []string{},
	}
	resources, err := client.VeleroBackupContents(ctx, namespace, name)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to read the backup contents: "+err.Error())
		return
	}
	res.Resources = resources
	// The log is best effort: the inventory is still useful without it.
	if errs, warnings, err := client.VeleroBackupLogIssues(ctx, namespace, name); err != nil {
		res.LogError = err.Error()
	} else {
		res.Errors, res.Warnings = errs, warnings
	}
	storeBackupContents(key, res)
	writeJSON(w, http.StatusOK, res)
}

// createRestoreRequest is POST /api/clusters/{id}/restores: restore an
// existing Velero Backup into this cluster.
type createRestoreRequest struct {
	BackupName         string   `json:"backupName"`
	IncludedNamespaces []string `json:"includedNamespaces,omitempty"`
	RestorePVs         bool     `json:"restorePVs,omitempty"`
}

// HandleCreateRestore serves POST /api/clusters/{id}/restores: creates
// a Velero Restore CR for an existing backup and tracks it as a
// per-cluster job until the CR reaches a terminal phase.
func (s *Server) HandleCreateRestore(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req createRestoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	req.BackupName = strings.TrimSpace(req.BackupName)
	if req.BackupName == "" {
		writeError(w, http.StatusBadRequest, "backupName is required")
		return
	}
	namespaces := make([]string, 0, len(req.IncludedNamespaces))
	for _, ns := range req.IncludedNamespaces {
		if ns = strings.TrimSpace(ns); ns != "" {
			namespaces = append(namespaces, ns)
		}
	}
	req.IncludedNamespaces = namespaces

	if job := s.launchRestoreJob(r.Context(), rec, req); job != nil {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "restore-started", "jobId": job.Snapshot().ID})
		return
	}
	writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
}

func (s *Server) launchRestoreJob(ctx context.Context, rec model.ClusterRecord, req createRestoreRequest) *jobs.Job {
	job, jobCtx, cancel, started := s.tryBeginClusterJob(ctx, rec,
		"restore", 0, "Starting Velero restore...",
		fmt.Sprintf("=== Starting Velero restore of %q into cluster %q ===", req.BackupName, rec.Name), 0)
	if !started {
		return nil
	}
	go s.runRestoreJob(jobCtx, cancel, job, rec, req)
	return job
}

// runRestoreJob creates the Restore CR and mirrors its phase/progress
// into the job until the CR is terminal or the job is cancelled.
func (s *Server) runRestoreJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, req createRestoreRequest) {
	defer cancel()

	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
	if err != nil {
		job.Fail("Failed to connect to cluster: " + err.Error())
		return
	}
	nsCtx, nsCancel := context.WithTimeout(ctx, backupsListTimeout)
	namespace, err := client.VeleroNamespace(nsCtx)
	nsCancel()
	if errors.Is(err, k8s.ErrVeleroNotInstalled) {
		job.Fail("Velero is not installed on this cluster - install it from the Apps tab first.")
		return
	}
	if err != nil {
		job.Fail("Failed to resolve the Velero namespace: " + err.Error())
		return
	}

	name := restoreCRName(req.BackupName, time.Now())
	job.SetStage(5, fmt.Sprintf("Creating Velero restore %s...", name))
	if _, err := client.CreateVeleroRestore(ctx, k8s.VeleroRestoreSpec{
		Name:      name,
		Namespace: namespace,
		Backup:    req.BackupName,
		IncludeNS: req.IncludedNamespaces,
		RestorePV: req.RestorePVs,
	}); err != nil {
		job.Fail("Failed to create the Velero restore: " + err.Error())
		return
	}
	job.Log(fmt.Sprintf("Velero restore %q created in namespace %q from backup %q", name, namespace, req.BackupName))

	ticker := time.NewTicker(backupPollInterval)
	defer ticker.Stop()
	lastPhase, lastErrors := "", -1
	for {
		select {
		case <-ctx.Done():
			job.Log("Job cancelled - Velero keeps running the restore in the cluster.")
			return
		case <-ticker.C:
		}

		pollCtx, pollCancel := context.WithTimeout(ctx, backupPollTimeout)
		rs, err := client.GetVeleroRestore(pollCtx, namespace, name)
		pollCancel()
		if err != nil {
			job.Log("Failed to read restore status: " + err.Error())
			continue
		}
		if rs.TotalItems > 0 {
			job.SetStage(rs.ItemsRestored*100/rs.TotalItems,
				fmt.Sprintf("Restoring %d/%d items...", rs.ItemsRestored, rs.TotalItems))
		}
		if rs.Phase != lastPhase {
			job.Log("Velero restore phase: " + rs.Phase)
			lastPhase = rs.Phase
		}
		if rs.Errors != lastErrors && rs.Errors > 0 {
			job.Log(fmt.Sprintf("Velero reported %d errors so far", rs.Errors))
			lastErrors = rs.Errors
		}

		switch rs.Phase {
		case "Completed":
			job.Complete(nil, "")
			return
		case "PartiallyFailed", "Failed", "Invalid", "FinalizingPartiallyFailed":
			reason := rs.FailureReason
			if reason == "" {
				reason = rs.Phase
			}
			job.Fail(fmt.Sprintf("Velero restore %s: %s", rs.Phase, reason))
			return
		}
	}
}

// backupCRName builds a DNS-1123 Backup name: hm-<cluster slug>-<UTC
// timestamp>. The per-cluster job lock keeps names unique.
func backupCRName(clusterName string, now time.Time) string {
	return fmt.Sprintf("hm-%s-%s", dnsSlug(clusterName, 40, "cluster"), now.UTC().Format("20060102-150405"))
}

// restoreCRName builds a DNS-1123 Restore name from the backup name.
func restoreCRName(backupName string, now time.Time) string {
	return fmt.Sprintf("hm-restore-%s-%s", dnsSlug(backupName, 40, "backup"), now.UTC().Format("20060102-150405"))
}

// dnsSlug lowercases and keeps [a-z0-9-], trimming to max chars.
func dnsSlug(v string, max int, fallback string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(v) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = fallback
	}
	if len(slug) > max {
		slug = strings.Trim(slug[:max], "-")
	}
	return slug
}

// runBackupJob creates the Backup CR and mirrors its phase/progress into
// the job until the CR is terminal or the job is cancelled.
func (s *Server) runBackupJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, req createBackupRequest) {
	defer cancel()

	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
	if err != nil {
		job.Fail("Failed to connect to cluster: " + err.Error())
		return
	}
	nsCtx, nsCancel := context.WithTimeout(ctx, backupsListTimeout)
	namespace, err := client.VeleroNamespace(nsCtx)
	nsCancel()
	if errors.Is(err, k8s.ErrVeleroNotInstalled) {
		job.Fail("Velero is not installed on this cluster - install it from the Apps tab first.")
		return
	}
	if err != nil {
		job.Fail("Failed to resolve the Velero namespace: " + err.Error())
		return
	}

	name := backupCRName(rec.Name, time.Now())
	ttl := req.TTL
	if ttl == "" {
		ttl = defaultBackupTTL
	}
	job.SetStage(5, fmt.Sprintf("Creating Velero backup %s...", name))
	if _, err := client.CreateVeleroBackup(ctx, k8s.VeleroBackupSpec{
		Name:            name,
		Namespace:       namespace,
		ClusterID:       rec.ID,
		TTL:             ttl,
		StorageLocation: req.StorageLocation,
		IncludeNS:       req.IncludedNamespaces,
	}); err != nil {
		job.Fail("Failed to create the Velero backup: " + err.Error())
		return
	}
	job.Log(fmt.Sprintf("Velero backup %q created in namespace %q (ttl %s)", name, namespace, ttl))

	ticker := time.NewTicker(backupPollInterval)
	defer ticker.Stop()
	lastPhase, lastErrors := "", -1
	for {
		select {
		case <-ctx.Done():
			job.Log("Job cancelled - Velero keeps running the backup in the cluster.")
			return
		case <-ticker.C:
		}

		pollCtx, pollCancel := context.WithTimeout(ctx, backupPollTimeout)
		b, err := client.GetVeleroBackup(pollCtx, namespace, name)
		pollCancel()
		if err != nil {
			job.Log("Failed to read backup status: " + err.Error())
			continue
		}
		if b.TotalItems > 0 {
			job.SetStage(b.ItemsBackedUp*100/b.TotalItems,
				fmt.Sprintf("Backing up %d/%d items...", b.ItemsBackedUp, b.TotalItems))
		}
		if b.Phase != lastPhase {
			job.Log("Velero backup phase: " + b.Phase)
			lastPhase = b.Phase
		}
		if b.Errors != lastErrors && b.Errors > 0 {
			job.Log(fmt.Sprintf("Velero reported %d errors so far", b.Errors))
			lastErrors = b.Errors
		}

		switch b.Phase {
		case "Completed":
			job.Complete(nil, "")
			return
		case "PartiallyFailed", "Failed", "Invalid", "FinalizingPartiallyFailed":
			reason := b.FailureReason
			if reason == "" {
				reason = b.Phase
			}
			job.Fail(fmt.Sprintf("Velero backup %s: %s", b.Phase, reason))
			return
		}
	}
}
