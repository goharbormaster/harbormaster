package backend

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/backend/handlers"
)

// Prometheus exporter (GET /metrics), enabled via Settings → Metrics
// (settings.MetricsSettings, env HARBORMASTER_PROMETHEUS_ENABLED).
// The route is authenticated like the rest of the API (session cookie
// or HARBORMASTER_TOKEN bearer — Prometheus scrape configs can use
// either); when disabled the handler answers 404. Series are rendered
// by hand in Prometheus text exposition format (version 0.0.4) from a
// cheap store snapshot plus in-process counters — no client library
// dependency and no apiserver probes per scrape. Layout:
//
//   - metrics.go: exposition writer + scrape renderer (this file)
//   - metrics_http.go: HTTP request counter/histogram collector
//   - metrics_runtime.go: process/Go runtime series
//   - handlers.MetricsSnapshot: cluster/job/plugin/barrelman state

// exposition is a minimal Prometheus text writer: families emit
// HELP/TYPE once, series labels are rendered in sorted key order.
type exposition struct {
	b       strings.Builder
	written map[string]bool
}

func newExposition() *exposition {
	return &exposition{written: make(map[string]bool)}
}

func (e *exposition) family(name, help, typ string) {
	if e.written[name] {
		return
	}
	e.written[name] = true
	fmt.Fprintf(&e.b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
}

func promLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "%s=%q", k, promLabelEscape(labels[k]))
	}
	b.WriteString("}")
	return b.String()
}

func promLabelEscape(v string) string {
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n")
	return r.Replace(v)
}

// series emits one sample under its family (HELP/TYPE on first use).
func (e *exposition) series(name, help, typ string, labels map[string]string, v float64) {
	e.family(name, help, typ)
	fmt.Fprintf(&e.b, "%s%s %s\n", name, promLabels(labels), strconv.FormatFloat(v, 'g', -1, 64))
}

// histogram emits _bucket (per bound + +Inf), _sum, and _count.
// buckets are cumulative counts aligned with bounds.
func (e *exposition) histogram(name, help string, labels map[string]string, bounds []float64, cumulative []uint64, sum float64, count uint64) {
	e.family(name, help, "histogram")
	base := promLabels(labels)
	labelWith := func(extra map[string]string) string {
		merged := make(map[string]string, len(labels)+len(extra))
		for k, v := range labels {
			merged[k] = v
		}
		for k, v := range extra {
			merged[k] = v
		}
		return promLabels(merged)
	}
	for i, le := range bounds {
		fmt.Fprintf(&e.b, "%s_bucket%s %d\n", name, labelWith(map[string]string{"le": strconv.FormatFloat(le, 'g', -1, 64)}), cumulative[i])
	}
	fmt.Fprintf(&e.b, "%s_bucket%s %d\n", name, labelWith(map[string]string{"le": "+Inf"}), count)
	fmt.Fprintf(&e.b, "%s_sum%s %s\n", name, base, strconv.FormatFloat(sum, 'g', -1, 64))
	fmt.Fprintf(&e.b, "%s_count%s %d\n", name, base, count)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var jobDurationBuckets = []float64{1, 5, 10, 30, 60, 120, 300, 600, 1800}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if s.h == nil || !s.h.MetricsEnabled() {
		http.NotFound(w, r)
		return
	}
	snap, err := s.h.MetricsSnapshot(r.Context())
	if err != nil {
		http.Error(w, "metrics collection failed", http.StatusInternalServerError)
		return
	}
	version := s.configSnapshot().Version
	if version == "" {
		version = "unknown"
	}

	e := newExposition()
	e.series("harbormaster_build_info", "HarborMaster build information.", "gauge",
		map[string]string{"version": version}, 1)
	writeRuntimeMetrics(e)

	// Clusters & domains. Families are pre-emitted so HELP/TYPE is
	// present even with zero samples (stable series discovery).
	e.family("harbormaster_clusters_total", "Registered clusters by effective status (stored status with running jobs mirrored).", "gauge")
	e.family("harbormaster_clusters_by_platform_total", "Registered clusters by drydock platform.", "gauge")
	e.family("harbormaster_clusters_by_domain_total", "Registered clusters by domain.", "gauge")
	e.family("harbormaster_cluster_info", "Cluster inventory (one series per registered cluster).", "gauge")
	e.family("harbormaster_cluster_nodes", "Configured node count per cluster.", "gauge")
	e.family("harbormaster_cluster_nodes_by_role", "Configured nodes per cluster by node role.", "gauge")
	e.family("harbormaster_cluster_nodes_by_origin", "Configured nodes per cluster by origin (vm drydock or bare-metal host).", "gauge")
	e.family("harbormaster_cluster_cpu_total", "Summed VM pool CPU capacity per cluster.", "gauge")
	e.family("harbormaster_cluster_memory_mb_total", "Summed VM pool memory capacity per cluster, in MiB as configured.", "gauge")
	e.family("harbormaster_cluster_gpu_total", "Accelerator count per cluster (VM pool GPU config, or apiserver allocatable when the cluster has no VM pools).", "gauge")
	e.family("harbormaster_cluster_created_timestamp_seconds", "Cluster creation time (Unix epoch seconds).", "gauge")
	for _, status := range sortedKeys(snap.ByStatus) {
		e.series("harbormaster_clusters_total", "Registered clusters by effective status (stored status with running jobs mirrored).", "gauge",
			map[string]string{"status": status}, float64(snap.ByStatus[status]))
	}
	for _, platform := range sortedKeys(snap.ByPlatform) {
		e.series("harbormaster_clusters_by_platform_total", "Registered clusters by drydock platform.", "gauge",
			map[string]string{"platform": platform}, float64(snap.ByPlatform[platform]))
	}
	for _, domain := range sortedKeys(snap.ByDomain) {
		e.series("harbormaster_clusters_by_domain_total", "Registered clusters by domain.", "gauge",
			map[string]string{"domain": domain}, float64(snap.ByDomain[domain]))
	}
	e.series("harbormaster_domains_total", "Distinct domains (cluster-derived union managed records).", "gauge", nil, float64(snap.DomainsTotal))
	e.series("harbormaster_domains_managed_total", "Managed domain records.", "gauge", nil, float64(snap.ManagedDomains))
	for _, c := range snap.Clusters {
		e.series("harbormaster_cluster_info", "Cluster inventory (one series per registered cluster).", "gauge",
			map[string]string{
				"cluster_id": c.ID, "name": c.Name, "platform": c.Platform,
				"status": c.Status, "domain": c.Domain,
				"autoscaler_enabled": strconv.FormatBool(c.AutoscalerEnabled),
			}, 1)
		e.series("harbormaster_cluster_nodes", "Configured node count per cluster.", "gauge",
			map[string]string{"cluster_id": c.ID, "name": c.Name}, float64(c.Nodes))
		for _, role := range sortedKeys(c.NodesByRole) {
			e.series("harbormaster_cluster_nodes_by_role", "Configured nodes per cluster by node role.", "gauge",
				map[string]string{"cluster_id": c.ID, "name": c.Name, "role": role}, float64(c.NodesByRole[role]))
		}
		for _, origin := range sortedKeys(c.NodesByOrigin) {
			e.series("harbormaster_cluster_nodes_by_origin", "Configured nodes per cluster by origin (vm drydock or bare-metal host).", "gauge",
				map[string]string{"cluster_id": c.ID, "name": c.Name, "origin": origin}, float64(c.NodesByOrigin[origin]))
		}
		e.series("harbormaster_cluster_cpu_total", "Summed VM pool CPU capacity per cluster.", "gauge",
			map[string]string{"cluster_id": c.ID, "name": c.Name}, float64(c.CPU))
		e.series("harbormaster_cluster_memory_mb_total", "Summed VM pool memory capacity per cluster, in MiB as configured.", "gauge",
			map[string]string{"cluster_id": c.ID, "name": c.Name}, float64(c.MemoryMB))
		gpu := c.GPU
		if gpu == 0 {
			gpu = c.LiveGPU
		}
		e.series("harbormaster_cluster_gpu_total", "Accelerator count per cluster (VM pool GPU config, or apiserver allocatable when the cluster has no VM pools).", "gauge",
			map[string]string{"cluster_id": c.ID, "name": c.Name}, float64(gpu))
		if !c.CreatedAt.IsZero() {
			e.series("harbormaster_cluster_created_timestamp_seconds", "Cluster creation time (Unix epoch seconds).", "gauge",
				map[string]string{"cluster_id": c.ID, "name": c.Name}, float64(c.CreatedAt.Unix()))
		}
	}
	e.series("harbormaster_nodes_total", "Total configured nodes across all registered clusters.", "gauge", nil, float64(snap.TotalNodes))

	// Jobs.
	e.series("harbormaster_jobs_running", "Background jobs currently running (one per cluster at most).", "gauge", nil, float64(snap.RunningJobs))
	for _, action := range sortedKeys(snap.RunningByAction) {
		e.series("harbormaster_jobs_running_by_action", "Running jobs by action (Jobs view).", "gauge",
			map[string]string{"action": action}, float64(snap.RunningByAction[action]))
	}
	if snap.JobsByStatus != nil {
		e.family("harbormaster_jobs_by_action_total", "Persisted job history by action and state (newest 1000 records).", "gauge")
		e.family("harbormaster_job_duration_seconds", "Persisted job durations by action (finished records, newest 1000).", "histogram")
		for _, state := range sortedKeys(snap.JobsByStatus) {
			e.series("harbormaster_jobs_total", "Persisted job history by state (newest 1000 records).", "gauge",
				map[string]string{"state": state}, float64(snap.JobsByStatus[state]))
		}
		actionKeys := make([]handlers.JobActionStateKey, 0, len(snap.JobsByAction))
		for k := range snap.JobsByAction {
			actionKeys = append(actionKeys, k)
		}
		sort.Slice(actionKeys, func(i, j int) bool {
			if actionKeys[i].Action != actionKeys[j].Action {
				return actionKeys[i].Action < actionKeys[j].Action
			}
			return actionKeys[i].State < actionKeys[j].State
		})
		for _, k := range actionKeys {
			e.series("harbormaster_jobs_by_action_total", "Persisted job history by action and state (newest 1000 records).", "gauge",
				map[string]string{"action": k.Action, "state": k.State}, float64(snap.JobsByAction[k]))
		}
		// Duration histogram per action from finished history records.
		byAction := make(map[string][]float64)
		for _, d := range snap.JobDurations {
			byAction[d.Action] = append(byAction[d.Action], d.Seconds)
		}
		for _, action := range sortedKeys(byAction) {
			durs := byAction[action]
			cumulative := make([]uint64, len(jobDurationBuckets))
			var sum float64
			for _, secs := range durs {
				sum += secs
				for i, le := range jobDurationBuckets {
					if secs <= le {
						cumulative[i]++
					}
				}
			}
			e.histogram("harbormaster_job_duration_seconds", "Persisted job durations by action (finished records, newest 1000).",
				map[string]string{"action": action}, jobDurationBuckets, cumulative, sum, uint64(len(durs)))
		}
	}

	// Plugins (drydocks + barrelmen catalog).
	e.family("harbormaster_drydock_info", "Installed drydock plugin (one series per plugin binary).", "gauge")
	e.family("harbormaster_barrelman_info", "Installed barrelman plugin (one series per plugin; log is built-in).", "gauge")
	e.family("harbormaster_barrelman_deliveries_total", "Barrelman alert deliveries by delivering scope, target barrelman, and result.", "counter")
	for _, p := range snap.Drydocks {
		e.series("harbormaster_drydock_info", "Installed drydock plugin (one series per plugin binary).", "gauge",
			map[string]string{"name": p.Name, "os": p.OS, "arch": p.Arch}, 1)
	}
	e.series("harbormaster_drydocks_installed_total", "Installed drydock plugin binaries for the current platform.", "gauge", nil, float64(len(snap.Drydocks)))
	for _, p := range snap.Barrelmen {
		e.series("harbormaster_barrelman_info", "Installed barrelman plugin (one series per plugin; log is built-in).", "gauge",
			map[string]string{"name": p.Name, "os": p.OS, "arch": p.Arch, "builtin": strconv.FormatBool(p.Builtin)}, 1)
	}
	e.series("harbormaster_barrelmen_installed_total", "Installed barrelman plugins (including the built-in log sink).", "gauge", nil, float64(len(snap.Barrelmen)))

	// Barrelmen scopes + deliveries.
	scopes := snap.BarrelmanScopes
	e.series("harbormaster_barrelmen_global_enabled", "HarborMaster-global barrelmen toggle (1 = enabled).", "gauge", nil, boolFloat(scopes.GlobalEnabled))
	e.series("harbormaster_barrelmen_global_configs_total", "Barrelmen with a global-scope connection config.", "gauge", nil, float64(scopes.GlobalConfigured))
	e.series("harbormaster_barrelman_cluster_scopes_configured_total", "Clusters with a barrelman scope configured.", "gauge", nil, float64(scopes.ClusterConfigured))
	e.series("harbormaster_barrelman_cluster_scopes_enabled_total", "Clusters whose barrelman scope is enabled.", "gauge", nil, float64(scopes.ClusterEnabled))
	e.series("harbormaster_barrelman_domain_scopes_configured_total", "Domains with a barrelman scope configured.", "gauge", nil, float64(scopes.DomainConfigured))
	e.series("harbormaster_barrelman_domain_scopes_enabled_total", "Domains whose barrelman scope is enabled.", "gauge", nil, float64(scopes.DomainEnabled))
	for _, d := range snap.BarrelmanDeliveries {
		e.series("harbormaster_barrelman_deliveries_total", "Barrelman alert deliveries by delivering scope, target barrelman, and result.", "counter",
			map[string]string{"scope": d.Scope, "target": d.Target, "result": d.Result}, float64(d.Count))
	}

	// HTTP request metrics.
	if s.httpMetrics != nil {
		reqCopy, obsCopy := s.httpMetrics.snapshot()
		reqKeys := make([]httpMetricKey, 0, len(reqCopy))
		for k := range reqCopy {
			reqKeys = append(reqKeys, k)
		}
		sort.Slice(reqKeys, func(i, j int) bool {
			a, c := reqKeys[i], reqKeys[j]
			if a.method != c.method {
				return a.method < c.method
			}
			if a.handler != c.handler {
				return a.handler < c.handler
			}
			return a.code < c.code
		})
		for _, k := range reqKeys {
			e.series("harbormaster_http_requests_total", "HTTP requests by method, matched route pattern, and status code.", "counter",
				map[string]string{"method": k.method, "handler": k.handler, "code": k.code}, float64(reqCopy[k]))
		}
		for _, rk := range sortedKeys(obsCopy) {
			method, handler, _ := strings.Cut(rk, "\x00")
			obs := obsCopy[rk]
			e.histogram("harbormaster_http_request_duration_seconds", "HTTP request duration by method and matched route pattern.",
				map[string]string{"method": method, "handler": handler},
				httpDurationBuckets, obs.buckets, obs.sum, obs.count)
		}
	}

	// Embedded DNS listener counters (only when the listener runs).
	if s.dnsStats != nil {
		st := s.dnsStats()
		e.family("harbormaster_dns_queries_total", "DNS queries served by the embedded listener, by outcome.", "counter")
		for _, row := range []struct {
			outcome string
			value   uint64
		}{
			{"authoritative", st.Authoritative},
			{"forwarded", st.Forwarded},
			{"refused", st.Refused},
			{"transfer", st.Transfers},
			{"error", st.Errors},
		} {
			e.series("harbormaster_dns_queries_total", "DNS queries served by the embedded listener, by outcome.", "counter",
				map[string]string{"outcome": row.outcome}, float64(row.value))
		}
		e.series("harbormaster_dns_queries_received_total", "DNS queries received by the embedded listener.", "counter", nil, float64(st.Queries))
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, e.b.String())
}

func boolFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
