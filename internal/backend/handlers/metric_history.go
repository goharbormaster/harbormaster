package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

const metricHistoryTick = time.Minute

// maxMetricHistoryWindow bounds the API range (the retention cap is lower).
const maxMetricHistoryWindow = 90 * 24 * time.Hour

// SetMetricsHistoryDays updates the Monitoring history retention
// (settings saves call it live; 0 disables sampling).
func (s *Server) SetMetricsHistoryDays(days int) {
	s.metricsHistoryDays.Store(int64(days))
}

func (s *Server) metricsHistoryRetention() int {
	return int(s.metricsHistoryDays.Load())
}

// metricHistoryLoop samples every cluster's live usage into the shared
// metric history once a minute (and prunes expired rows).
func (s *Server) metricHistoryLoop() {
	defer s.loopsWG.Done()
	ticker := time.NewTicker(metricHistoryTick)
	defer ticker.Stop()
	for {
		select {
		case <-s.metricsHistoryDone:
			return
		case <-ticker.C:
			s.runMetricHistoryTick()
		}
	}
}

// runMetricHistoryTick appends one sample per cluster and prunes rows older
// than the retention window. Samples are keyed by (cluster, minute), so
// concurrent HA replicas upsert idempotently.
func (s *Server) runMetricHistoryTick() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if s.store == nil {
		return
	}
	clusters, err := s.store.List(ctx)
	if err != nil {
		return
	}
	// The stall watchdog shares this once-a-minute sweep, so it keeps
	// working even when metric history retention is disabled.
	s.checkStalledJobs(clusters, time.Now())
	days := s.metricsHistoryRetention()
	if s.metricSamples == nil || days <= 0 {
		return
	}
	bucket := time.Now().UTC().Truncate(time.Minute)
	samples := make([]model.MetricSample, 0, len(clusters))
	for _, rec := range clusters {
		if strings.TrimSpace(rec.Kubeconfig) == "" {
			continue
		}
		cctx, ccancel := context.WithTimeout(ctx, 20*time.Second)
		summary := buildQuickClusterSummary(rec)
		s.enrichSummaryWithLiveStats(cctx, rec, &summary)
		ccancel()
		m := summary.Metrics
		if m.Source == "" {
			continue // no live data - nothing to record
		}
		sample := model.MetricSample{
			ClusterID:     rec.ID,
			Timestamp:     bucket,
			CPUPercent:    m.CPUPercent,
			MemPercent:    m.MemPercent,
			Pods:          m.RunningPods,
			CPUTotalCores: m.CPUTotalCores,
			MemTotalBytes: m.MemTotalBytes,
			GPUTotal:      m.GPUTotal,
			GPUUsed:       m.GPUUsed,
		}
		// Device telemetry from the vendor metrics exporter, so the GPU
		// graphs survive a refresh like CPU/memory do.
		if g := m.GPUDevice; g != nil {
			sample.GPUUtilPercent = g.UtilPercent
			sample.GPUMemUsedMB = g.MemUsedMB
			sample.GPUMemTotalMB = g.MemTotalMB
			sample.GPUTempC = g.TempC
			sample.GPUPowerW = g.PowerW
			sample.GPUSMActivePercent = g.SMActivePercent
			sample.GPUTensorActivePercent = g.TensorActivePercent
		}
		s.noteGPUHealth(rec, m.GPUDevice)
		samples = append(samples, sample)
	}
	if len(samples) > 0 {
		if err := s.metricSamples.Append(ctx, samples); err != nil {
			slog.Warn("metric history: append failed", "error", err)
		}
	}
	if err := s.metricSamples.Prune(ctx, time.Now().AddDate(0, 0, -days)); err != nil {
		slog.Warn("metric history: prune failed", "error", err)
	}
}

// noteGPUHealth dispatches gpu.health-degraded / gpu.health-recovered on
// health transitions of the GPU telemetry snapshot (NVIDIA XID, AMD
// gpu_health, Intel hw_status). In-memory state only, like
// noteClusterHealth: a restart re-reports a still-failing GPU once.
func (s *Server) noteGPUHealth(rec model.ClusterRecord, g *k8s.GPUDeviceMetrics) {
	if g == nil {
		return
	}
	key := ""
	switch {
	case g.XIDErrorCode > 0:
		key = "xid:" + strconv.Itoa(g.XIDErrorCode)
	case g.HealthIssue != "":
		key = "health:" + g.HealthIssue
	}
	s.gpuHealthMu.Lock()
	if s.gpuHealthAlerted == nil {
		s.gpuHealthAlerted = map[string]string{}
	}
	prev := s.gpuHealthAlerted[rec.ID]
	s.gpuHealthAlerted[rec.ID] = key
	s.gpuHealthMu.Unlock()
	switch {
	case key != "" && key != prev:
		if g.XIDErrorCode > 0 {
			s.dispatchEvent("gpu.health-degraded", "critical",
				fmt.Sprintf("GPU unhealthy on cluster %q (XID %d)", rec.Name, g.XIDErrorCode),
				"An NVIDIA XID error was reported by the GPU metrics exporter.",
				"health", &rec, map[string]string{"reason": "xid", "code": strconv.Itoa(g.XIDErrorCode)})
			return
		}
		s.dispatchEvent("gpu.health-degraded", "critical",
			fmt.Sprintf("GPU unhealthy on cluster %q (%s)", rec.Name, g.HealthIssue),
			"A GPU health problem was reported by the GPU metrics exporter.",
			"health", &rec, map[string]string{"reason": "health", "issue": g.HealthIssue})
	case key == "" && prev != "":
		reason := "health"
		if strings.HasPrefix(prev, "xid:") {
			reason = "xid"
		}
		s.dispatchEvent("gpu.health-recovered", "info",
			fmt.Sprintf("GPU healthy again on cluster %q", rec.Name),
			"", "health", &rec, map[string]string{"reason": reason})
	}
}

// jobStallThreshold is how long a running job may keep the same
// progress value before job.stalled fires (once per stall).
const jobStallThreshold = 30 * time.Minute

// jobStallMark tracks one running job's last observed progress.
type jobStallMark struct {
	progress int
	since    time.Time
	alerted  bool
}

// observe folds a progress snapshot into the mark and reports whether a
// new stall alert is due: same progress for at least threshold, once
// per stall (a progress change re-arms it).
func (m *jobStallMark) observe(progress int, now time.Time, threshold time.Duration) bool {
	if m.since.IsZero() || m.progress != progress {
		*m = jobStallMark{progress: progress, since: now}
		return false
	}
	if !m.alerted && now.Sub(m.since) >= threshold {
		m.alerted = true
		return true
	}
	return false
}

// checkStalledJobs dispatches job.stalled for running jobs whose
// progress has not moved for jobStallThreshold. In-memory state only:
// a restart simply re-arms every running job.
func (s *Server) checkStalledJobs(clusters []model.ClusterRecord, now time.Time) {
	if s.jobMgr == nil {
		return
	}
	for _, rec := range clusters {
		snap := s.jobMgr.Snapshot(rec.ID)
		s.jobStallMu.Lock()
		if s.jobStall == nil {
			s.jobStall = map[string]*jobStallMark{}
		}
		if snap.ID == "" || snap.State != jobs.StateRunning {
			delete(s.jobStall, rec.ID)
			s.jobStallMu.Unlock()
			continue
		}
		mark := s.jobStall[rec.ID]
		if mark == nil {
			mark = &jobStallMark{}
			s.jobStall[rec.ID] = mark
		}
		stalled := mark.observe(snap.Progress, now, jobStallThreshold)
		s.jobStallMu.Unlock()
		if stalled {
			s.dispatchEvent("job.stalled", "warning",
				fmt.Sprintf("Job %q stalled on cluster %q", snap.Action, rec.Name),
				fmt.Sprintf("No progress for %s (stuck at %d%%, stage %q).", jobStallThreshold, snap.Progress, snap.Stage),
				"job", &rec, map[string]string{"job": snap.ID, "progress": strconv.Itoa(snap.Progress)})
		}
	}
}

// metricWindow parses a range query value (default 6h, bounded).
func metricWindow(raw string) time.Duration {
	window := 6 * time.Hour
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return window
	}
	// Day suffixes ("7d", "30d") are not Go durations; the UI offers them.
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			window = time.Duration(n) * 24 * time.Hour
		}
	} else if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
		window = parsed
	}
	if window > maxMetricHistoryWindow {
		window = maxMetricHistoryWindow
	}
	return window
}

// HandleMetricHistory serves GET /api/clusters/{id}/metrics/history?range=6h
// (default 6h, bounded by maxMetricHistoryWindow).
func (s *Server) HandleMetricHistory(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	window := metricWindow(r.URL.Query().Get("range"))
	if s.metricSamples == nil {
		writeJSON(w, http.StatusOK, []model.MetricSample{})
		return
	}
	samples, err := s.metricSamples.List(r.Context(), rec.ID, time.Now().Add(-window))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load metric history: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, samples)
}

// monitoringHistoryPoint is the aggregated capacity at one stored minute.
type monitoringHistoryPoint struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	MemMB     float64   `json:"memMB"`
}

// HandleMonitoringHistory serves
// GET /api/monitoring/history?range=6h&domain=... - the capacity trend
// across the scoped clusters from the shared metric store.
func (s *Server) HandleMonitoringHistory(w http.ResponseWriter, r *http.Request) {
	since := time.Now().Add(-metricWindow(r.URL.Query().Get("range")))
	domain := model.NormalizeDNSDomain(r.URL.Query().Get("domain"))
	out := []monitoringHistoryPoint{}
	if s.metricSamples == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	byTS := map[int64]*monitoringHistoryPoint{}
	for _, rec := range clusters {
		if domain != "" && model.NormalizeDNSDomain(domainOf(rec)) != domain {
			continue
		}
		samples, err := s.metricSamples.List(r.Context(), rec.ID, since)
		if err != nil {
			continue
		}
		for _, sm := range samples {
			key := sm.Timestamp.Unix()
			p := byTS[key]
			if p == nil {
				p = &monitoringHistoryPoint{Timestamp: sm.Timestamp}
				byTS[key] = p
			}
			p.CPU += sm.CPUTotalCores
			p.MemMB += float64(sm.MemTotalBytes) / (1024 * 1024)
		}
	}
	for _, p := range byTS {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	writeJSON(w, http.StatusOK, out)
}
