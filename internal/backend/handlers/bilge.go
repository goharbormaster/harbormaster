package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// Bilge (garbage collector): read-only scans of stale/unused cluster
// objects and UID-matched deletion of what the operator confirmed. The
// automatic mode is configured per cluster and runs as a job.

const (
	bilgeScanTimeout   = 2 * time.Minute
	bilgeDeleteTimeout = 5 * time.Minute
	bilgeMaxItems      = 500
)

// bilgeRuleTypes are the scannable object types.
var bilgeRuleTypes = []string{"pods", "jobs", "orphans", "crds", "pvcs", "pvs", "namespaces"}

// effectiveBilgeRules returns the configured per-type rules with defaults
// (every type scanned, safe) for missing or invalid entries.
func effectiveBilgeRules(cfg model.GarbageCollectorConfig) []model.GarbageRule {
	byType := make(map[string]model.GarbageRule, len(cfg.Rules))
	for _, rule := range cfg.Rules {
		byType[rule.Type] = rule
	}
	out := make([]model.GarbageRule, 0, len(bilgeRuleTypes))
	for _, typ := range bilgeRuleTypes {
		rule, ok := byType[typ]
		if !ok || (rule.Risk != k8s.GarbageRiskSafe && rule.Risk != "dangerous") {
			// Data-destroying types are never auto-deleted by default.
			risk := k8s.GarbageRiskSafe
			if typ == "crds" || typ == "pvcs" || typ == "pvs" || typ == "namespaces" {
				risk = "dangerous"
			}
			rule = model.GarbageRule{Type: typ, Enabled: true, Risk: risk}
		}
		out = append(out, rule)
	}
	return out
}

// applyBilgeRules keeps the enabled types and stamps each item's risk.
func applyBilgeRules(items []k8s.GarbageItem, rules []model.GarbageRule) []k8s.GarbageItem {
	enabled := make(map[string]bool, len(rules))
	risk := make(map[string]string, len(rules))
	for _, rule := range rules {
		enabled[rule.Type] = rule.Enabled
		risk[rule.Type] = rule.Risk
	}
	out := make([]k8s.GarbageItem, 0, len(items))
	for _, item := range items {
		if !enabled[item.Type] {
			continue
		}
		if r, ok := risk[item.Type]; ok {
			item.Risk = r
		}
		out = append(out, item)
	}
	return out
}

// HandleScanGarbage serves GET /api/clusters/{id}/garbage[?minAgeHours=].
func (s *Server) HandleScanGarbage(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to connect to cluster: "+err.Error())
		return
	}
	minAge := 15 * time.Minute
	if rec.Config.GarbageCollector.MinAgeMinutes > 0 {
		minAge = time.Duration(rec.Config.GarbageCollector.MinAgeMinutes) * time.Minute
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("minAgeHours")); raw != "" {
		if hours, err := strconv.Atoi(raw); err == nil && hours > 0 {
			minAge = time.Duration(hours) * time.Hour
		}
	}
	// Finer control (tests, aggressive cleanups): minutes win over hours.
	if raw := strings.TrimSpace(r.URL.Query().Get("minAgeMinutes")); raw != "" {
		if minutes, err := strconv.Atoi(raw); err == nil && minutes > 0 {
			minAge = time.Duration(minutes) * time.Minute
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), bilgeScanTimeout)
	defer cancel()
	items, err := client.ScanGarbage(ctx, k8s.GarbageOptions{MinAge: minAge, MaxItems: bilgeMaxItems})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Garbage scan failed: "+err.Error())
		return
	}
	rules := effectiveBilgeRules(rec.Config.GarbageCollector)
	items = applyBilgeRules(items, rules)
	if items == nil {
		items = []k8s.GarbageItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "scannedAt": time.Now().UTC(),
		"settings": rec.Config.GarbageCollector, "rules": rules,
	})
}

// HandleDeleteGarbage serves POST /api/clusters/{id}/garbage with the exact
// items the operator confirmed. Deletion matches each UID and keeps running
// after the request ends.
func (s *Server) HandleDeleteGarbage(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req struct {
		Items []k8s.GarbageItem `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "items are required")
		return
	}
	if len(req.Items) > bilgeMaxItems {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d items per request", bilgeMaxItems))
		return
	}
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to connect to cluster: "+err.Error())
		return
	}
	// Detached from the request: a slow delete must not be cancelled by the
	// browser closing the page.
	ctx, cancel := context.WithTimeout(context.Background(), bilgeDeleteTimeout)
	defer cancel()
	deleted, failed, err := client.DeleteGarbage(ctx, req.Items)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Garbage collection failed: "+err.Error())
		return
	}
	if failed == nil {
		failed = []string{}
	}
	if deleted > 0 {
		s.dispatchEvent("garbage.collected", "info",
			fmt.Sprintf("Bilge removed %d object(s) on cluster %q", deleted, rec.Name), "",
			"bilge", &rec, map[string]string{"deleted": strconv.Itoa(deleted)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "failed": failed})
}

// HandlePutGarbageSettings serves PUT /api/clusters/{id}/garbage/settings:
// the per-cluster Bilge automation (automatic cleanup of safe categories).
func (s *Server) HandlePutGarbageSettings(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	var req struct {
		Enabled         bool                `json:"enabled"`
		IntervalMinutes int                 `json:"intervalMinutes"`
		Rules           []model.GarbageRule `json:"rules"`
		MinAgeMinutes   int                 `json:"minAgeMinutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	switch req.IntervalMinutes {
	case 0, 15, 60, 360, 1440:
	default:
		writeError(w, http.StatusBadRequest, "intervalMinutes must be 15, 60, 360 or 1440")
		return
	}
	for _, rule := range req.Rules {
		if rule.Risk != k8s.GarbageRiskSafe && rule.Risk != "dangerous" {
			writeError(w, http.StatusBadRequest, "rule risk must be safe or dangerous")
			return
		}
	}
	rec.Config.GarbageCollector.Enabled = req.Enabled
	rec.Config.GarbageCollector.IntervalMinutes = req.IntervalMinutes
	rec.Config.GarbageCollector.Rules = req.Rules
	if req.MinAgeMinutes < 0 || req.MinAgeMinutes > 10080 {
		writeError(w, http.StatusBadRequest, "minAgeMinutes must be between 0 and 10080")
		return
	}
	rec.Config.GarbageCollector.MinAgeMinutes = req.MinAgeMinutes
	if err := s.store.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save Bilge settings: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec.Config.GarbageCollector)
}
