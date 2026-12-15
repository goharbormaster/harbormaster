package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.0.1", "1.0.0", 1},
		{"1.0.0", "v1.0.0", 0},
		{"v2.0.0", "1.9.9", 1},
		{"1.0.0", "v2.0.0", -1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0", "1.0.0", 0},
		{"v1.0.1+build", "1.0.0", 1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-alpha.beta", "1.0.0-beta", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1},
	}
	for _, tc := range cases {
		got, err := compareVersions(tc.a, tc.b)
		if err != nil {
			t.Errorf("compareVersions(%q,%q) error: %v", tc.a, tc.b, err)
			continue
		}
		if got != tc.want {
			t.Errorf("compareVersions(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	for _, bad := range []string{"", "dev", "v1.x.0", "latest"} {
		if _, err := compareVersions(bad, "1.0.0"); err == nil {
			t.Errorf("compareVersions(%q, 1.0.0) must error", bad)
		}
	}
}

func fakeGitHub(t *testing.T, rel githubRelease, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/repos/goharbormaster/harbormaster/releases/latest" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rel)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func updateTestServer(baseURL, version string, interval int) *Server {
	return &Server{
		cfg:           config.Config{Version: version, UpdateCheckIntervalMinutes: interval},
		updateChecker: &updateChecker{baseURL: baseURL, repo: githubReleaseRepo, client: &http.Client{Timeout: 5 * time.Second}},
	}
}

func decodeUpdateCheck(t *testing.T, srv *Server) updateCheckResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.handleUpdateCheck(rec, httptest.NewRequest(http.MethodGet, "/api/update-check", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/update-check: status %d body %s", rec.Code, rec.Body.String())
	}
	var resp updateCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode update-check response: %v", err)
	}
	return resp
}

func TestHandleUpdateCheckAvailableAndCached(t *testing.T) {
	var hits atomic.Int32
	gh := fakeGitHub(t, githubRelease{
		TagName:     "v1.1.0",
		Name:        "HarborMaster 1.1.0",
		Body:        "## What's new\n- stuff",
		HTMLURL:     "https://github.com/goharbormaster/harbormaster/releases/tag/v1.1.0",
		PublishedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}, &hits)
	srv := updateTestServer(gh.URL, "1.0.0", 30)

	resp := decodeUpdateCheck(t, srv)
	if !resp.Enabled || !resp.UpdateAvailable {
		t.Fatalf("resp = %+v, want enabled + update available", resp)
	}
	if resp.CurrentVersion != "1.0.0" || resp.LatestVersion != "v1.1.0" || resp.ReleaseName != "HarborMaster 1.1.0" {
		t.Errorf("version fields wrong: %+v", resp)
	}
	if resp.Changelog == "" || resp.ReleaseURL == "" || resp.PublishedAt == "" || resp.Error != "" {
		t.Errorf("release details missing: %+v", resp)
	}

	// Second poll is served from cache (no extra GitHub request).
	_ = decodeUpdateCheck(t, srv)
	if got := hits.Load(); got != 1 {
		t.Errorf("github hits = %d, want 1 (cached)", got)
	}
}

func TestHandleUpdateCheckUpToDateAndDisabledAndError(t *testing.T) {
	// Up to date: latest == current.
	var hits atomic.Int32
	gh := fakeGitHub(t, githubRelease{TagName: "v1.0.0", Name: "HarborMaster 1.0.0"}, &hits)
	resp := decodeUpdateCheck(t, updateTestServer(gh.URL, "1.0.0", 60))
	if resp.UpdateAvailable {
		t.Errorf("up-to-date build reported update available: %+v", resp)
	}

	// Disabled: no fetch at all (bogus base URL would error if used).
	resp = decodeUpdateCheck(t, updateTestServer("http://127.0.0.1:1", "1.0.0", 0))
	if resp.Enabled || resp.UpdateAvailable || resp.Error != "" {
		t.Errorf("disabled check = %+v, want enabled=false with no error/fetch", resp)
	}

	// Dev builds never claim an update.
	resp = decodeUpdateCheck(t, updateTestServer(gh.URL, "dev", 30))
	if resp.UpdateAvailable {
		t.Errorf("dev build reported update available: %+v", resp)
	}

	// GitHub failure: graceful 200 with error field, no update.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer bad.Close()
	resp = decodeUpdateCheck(t, updateTestServer(bad.URL, "1.0.0", 30))
	if resp.UpdateAvailable || resp.Error == "" {
		t.Errorf("fetch failure = %+v, want error surfaced without update", resp)
	}

	// No published releases yet: GitHub 404 is a normal state — no
	// error, no update, and the negative result is cached.
	var hits404 atomic.Int32
	noRel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits404.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer noRel.Close()
	srv404 := updateTestServer(noRel.URL, "1.0.0", 30)
	resp = decodeUpdateCheck(t, srv404)
	if resp.UpdateAvailable || resp.Error != "" || resp.LatestVersion != "" {
		t.Errorf("no-releases check = %+v, want clean no-update response", resp)
	}
	_ = decodeUpdateCheck(t, srv404)
	if got := hits404.Load(); got != 1 {
		t.Errorf("404 result not cached: github hits = %d, want 1", got)
	}
}
