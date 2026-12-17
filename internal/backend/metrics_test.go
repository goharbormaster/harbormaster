package backend

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/settings"
)

func putMetricsEnabled(t *testing.T, handler http.Handler, cookies []*http.Cookie, enabled bool) {
	t.Helper()
	payload := settings.Settings{
		Version: 1,
		Server:  settings.ServerSettings{Addr: "127.0.0.1:19090", LogLevel: "info"},
		Auth:    settings.AuthSettings{TokenGroup: "admin"},
		Metrics: settings.MetricsSettings{Enabled: enabled},
	}
	body, _ := json.Marshal(payload)
	rec := doReq(handler, http.MethodPut, "/api/settings", string(body),
		map[string]string{"Content-Type": "application/json"}, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT metrics enabled=%v = %d %s", enabled, rec.Code, rec.Body.String())
	}
}

func TestMetricsEndpointToggle(t *testing.T) {
	_, handler, _ := newSettingsServer(t)
	cookies := adminCookies(t, handler)

	if rec := doReq(handler, http.MethodGet, "/metrics", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /metrics = %d, want 401", rec.Code)
	}
	if rec := doReq(handler, http.MethodGet, "/metrics", "", nil, cookies); rec.Code != http.StatusNotFound {
		t.Fatalf("disabled GET /metrics = %d, want 404", rec.Code)
	}

	putMetricsEnabled(t, handler, cookies, true)
	rec := doReq(handler, http.MethodGet, "/metrics", "", nil, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("enabled GET /metrics = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"harbormaster_build_info",
		"harbormaster_uptime_seconds",
		"harbormaster_clusters_total",
		"harbormaster_clusters_by_domain_total",
		"harbormaster_cluster_info",
		"harbormaster_cluster_nodes_by_role",
		"harbormaster_cluster_nodes_by_origin",
		"harbormaster_cluster_cpu_total",
		"harbormaster_nodes_total",
		"harbormaster_domains_total",
		"harbormaster_jobs_running",
		"harbormaster_drydock_info",
		"harbormaster_barrelman_info",
		"harbormaster_barrelmen_global_enabled",
		"harbormaster_barrelman_deliveries_total",
		"go_goroutines",
		"go_memstats_heap_inuse_bytes",
		"go_gc_cycles_total",
		"harbormaster_http_requests_total",
		"harbormaster_http_request_duration_seconds_bucket",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics body missing %q", want)
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("metrics Content-Type = %q, want text/plain exposition", ct)
	}

	putMetricsEnabled(t, handler, cookies, false)
	if rec := doReq(handler, http.MethodGet, "/metrics", "", nil, cookies); rec.Code != http.StatusNotFound {
		t.Fatalf("re-disabled GET /metrics = %d, want 404", rec.Code)
	}
}
