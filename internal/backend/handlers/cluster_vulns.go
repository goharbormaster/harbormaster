package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// allowedVulnScanIntervals are the per-cluster Trivy auto-scan
// cadences (minutes) offered by the Vulnerabilities tab combobox;
// 0 disables auto-scanning.
var allowedVulnScanIntervals = map[int]bool{0: true, 30: true, 60: true, 360: true, 1440: true}

const vulnAutoScanTickInterval = time.Minute

// HandleGetClusterVulnerabilities returns the last Trivy scan
// result for the cluster (or an unscanned placeholder carrying the
// current Trivy binary status).
func (s *Server) HandleGetClusterVulnerabilities(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	res := s.appsMgr.LastVulnScan(rec.ID)
	res.AutoScanIntervalMinutes = rec.VulnScanIntervalMinutes
	writeJSON(w, http.StatusOK, res)
}

type vulnAutoScanRequest struct {
	IntervalMinutes int `json:"intervalMinutes"`
}

// HandleSetVulnAutoScan persists the cluster's Trivy auto-scan
// cadence (0 = off). The background ticker starts scans when due.
func (s *Server) HandleSetVulnAutoScan(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	var req vulnAutoScanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if !allowedVulnScanIntervals[req.IntervalMinutes] {
		writeError(w, http.StatusBadRequest, "intervalMinutes must be one of 0 (off), 30, 60, 360, 1440")
		return
	}
	rec.VulnScanIntervalMinutes = req.IntervalMinutes
	if err := s.store.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save auto-scan interval: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"intervalMinutes": req.IntervalMinutes})
}

// vulnAutoScanDue reports whether an auto-scan is due: never
// scanned (or unparseable timestamp), or the last scan is at least
// intervalMin old.
func vulnAutoScanDue(intervalMin int, last apps.VulnScanResult, now time.Time) bool {
	if intervalMin <= 0 {
		return false
	}
	if !last.Scanned || last.ScannedAt == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, last.ScannedAt)
	if err != nil {
		return true
	}
	return now.Sub(t) >= time.Duration(intervalMin)*time.Minute
}

// vulnAutoScanLoop periodically starts due auto-scans for clusters
// with a configured interval. Manual scans remain available anytime.
func (s *Server) vulnAutoScanLoop() {
	defer s.loopsWG.Done()
	ticker := time.NewTicker(vulnAutoScanTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.vulnDone:
			return
		case <-ticker.C:
			s.runVulnAutoScanTick()
		}
	}
}

func (s *Server) runVulnAutoScanTick() {
	if s.store == nil || s.appsMgr == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	clusters, err := s.store.List(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, rec := range clusters {
		if rec.VulnScanIntervalMinutes <= 0 || rec.Kubeconfig == "" {
			continue
		}
		if !model.IsInspectable(rec.Status) {
			continue
		}
		last := s.appsMgr.LastVulnScan(rec.ID)
		if !vulnAutoScanDue(rec.VulnScanIntervalMinutes, last, now) {
			continue
		}
		// Busy clusters error here and are retried next tick.
		if err := s.appsMgr.StartVulnScan(ctx, rec.Kubeconfig, rec); err != nil {
			continue
		}
	}
}

// HandleGetClusterVulnStatus returns the cluster's vulnerability scan job
// (idle when no Trivy scan is running). Other cluster jobs are hidden so
// the Vulnerabilities tab never adopts their logs, and the status is keyed
// by the selected cluster only: scans on other clusters run in parallel.
func (s *Server) HandleGetClusterVulnStatus(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	snap := s.jobMgr.Snapshot(rec.ID)
	if snap.Action != "vuln-scan" {
		snap = idleJobStatus(rec.Name)
	}
	writeJSON(w, http.StatusOK, snap)
}

// HandleStartClusterVulnScan starts a background Trivy scan of all
// unique container images used by the cluster's pods.
func (s *Server) HandleStartClusterVulnScan(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	if err := s.appsMgr.StartVulnScan(r.Context(), rec.Kubeconfig, rec); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "scan-started"})
}
