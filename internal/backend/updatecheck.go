package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Automatic update checks: the Web UI polls GET /api/update-check on
// the cadence configured in Settings → Updates (0 = off); the server
// queries the GitHub releases API for the latest published release
// of this repository, caches it briefly (so many tabs/polls share one
// request), and reports whether it is newer than the running build.
// Nothing is downloaded or applied — the UI only informs.

const (
	githubReleaseRepo      = "goharbormaster/harbormaster"
	githubAPIRepoBase      = "https://api.github.com"
	updateCheckCacheTTL    = 15 * time.Minute
	updateCheckHTTPTimeout = 10 * time.Second
)

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
}

type updateChecker struct {
	baseURL string
	repo    string
	client  *http.Client

	mu       sync.Mutex
	cached   *githubRelease
	cachedAt time.Time
}

func newUpdateChecker() *updateChecker {
	return &updateChecker{
		baseURL: githubAPIRepoBase,
		repo:    githubReleaseRepo,
		client:  &http.Client{Timeout: updateCheckHTTPTimeout},
	}
}

// latest returns the newest published release, from cache when
// fresh. A repository with no published releases yet (GitHub 404)
// yields (nil, nil) — a normal state, not an error — and is cached
// like a successful fetch. A failed refresh falls back to the stale
// cache when one exists (the error is returned only with no cache
// at all).
func (c *updateChecker) latest(ctx context.Context, userAgent string) (*githubRelease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.cachedAt.IsZero() && time.Since(c.cachedAt) < updateCheckCacheTTL {
		return c.cached, nil
	}

	rel, err := c.fetch(ctx, userAgent)
	if err != nil {
		if c.cached != nil {
			slog.Debug("update check refresh failed, serving cached release", "error", err)
			return c.cached, nil
		}
		return nil, err
	}
	// rel may be nil (no releases published yet) — still cache the
	// check time so polls don't re-hit GitHub every interval.
	c.cached = rel
	c.cachedAt = time.Now()
	return rel, nil
}

func (c *updateChecker) fetch(ctx context.Context, userAgent string) (*githubRelease, error) {
	url := c.baseURL + "/repos/" + c.repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github release check: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		// No published release yet (or repo not found): a normal
		// state, reported upstream as "no update available".
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github release check: unexpected status %s", resp.Status)
	}
	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("github release check: decode response: %w", err)
	}
	if rel.Draft || rel.Prerelease {
		// /releases/latest already excludes both; guard anyway.
		return nil, fmt.Errorf("github release check: latest release is draft/prerelease (%s)", rel.TagName)
	}
	return &rel, nil
}

// updateCheckResponse is the GET /api/update-check payload.
type updateCheckResponse struct {
	Enabled         bool      `json:"enabled"`
	CurrentVersion  string    `json:"currentVersion"`
	LatestVersion   string    `json:"latestVersion,omitempty"`
	ReleaseName     string    `json:"releaseName,omitempty"`
	UpdateAvailable bool      `json:"updateAvailable"`
	Changelog       string    `json:"changelog,omitempty"`
	ReleaseURL      string    `json:"releaseUrl,omitempty"`
	PublishedAt     string    `json:"publishedAt,omitempty"`
	CheckedAt       time.Time `json:"checkedAt"`
	Error           string    `json:"error,omitempty"`
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	cfg := s.configSnapshot()
	resp := updateCheckResponse{
		Enabled:        cfg.UpdateCheckIntervalMinutes > 0,
		CurrentVersion: cfg.Version,
		CheckedAt:      time.Now().UTC(),
	}
	if !resp.Enabled {
		writeSettingsJSON(w, http.StatusOK, resp)
		return
	}

	rel, err := s.updateChecker.latest(r.Context(), "HarborMaster/"+cfg.Version)
	if err != nil {
		// Debug, not Warn: update checking is best-effort background
		// telemetry, and Warn lines get mirrored into running job
		// logs in the Jobs view where they don't belong.
		slog.Debug("update check failed", "error", err)
		resp.Error = err.Error()
		writeSettingsJSON(w, http.StatusOK, resp)
		return
	}
	if rel == nil {
		// No published release yet.
		writeSettingsJSON(w, http.StatusOK, resp)
		return
	}

	resp.LatestVersion = rel.TagName
	resp.ReleaseName = rel.Name
	if resp.ReleaseName == "" {
		resp.ReleaseName = rel.TagName
	}
	resp.Changelog = rel.Body
	resp.ReleaseURL = rel.HTMLURL
	if !rel.PublishedAt.IsZero() {
		resp.PublishedAt = rel.PublishedAt.Format(time.RFC3339)
	}
	if cmp, cerr := compareVersions(rel.TagName, cfg.Version); cerr == nil && cmp > 0 {
		resp.UpdateAvailable = true
	}
	writeSettingsJSON(w, http.StatusOK, resp)
}

// compareVersions compares two version strings (optional leading
// "v", numeric core, optional "-prerelease" suffix) semver-style:
// -1 if a<b, 0 if equal, +1 if a>b. Build metadata ("+...") is
// ignored. Non-numeric cores are an error.
func compareVersions(a, b string) (int, error) {
	ac, apre, err := parseVersionParts(a)
	if err != nil {
		return 0, err
	}
	bc, bpre, err := parseVersionParts(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 3; i++ {
		if ac[i] != bc[i] {
			if ac[i] < bc[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	// Release beats prerelease of the same core version.
	switch {
	case apre == "" && bpre == "":
		return 0, nil
	case apre == "":
		return 1, nil
	case bpre == "":
		return -1, nil
	}
	ap := strings.Split(apre, ".")
	bp := strings.Split(bpre, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		if ap[i] == bp[i] {
			continue
		}
		an, aerr := strconv.Atoi(ap[i])
		bn, berr := strconv.Atoi(bp[i])
		switch {
		case aerr == nil && berr == nil:
			if an < bn {
				return -1, nil
			}
			return 1, nil
		case aerr == nil:
			return -1, nil // numeric < alphanumeric (semver rule)
		case berr == nil:
			return 1, nil
		default:
			if ap[i] < bp[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	switch {
	case len(ap) < len(bp):
		return -1, nil
	case len(ap) > len(bp):
		return 1, nil
	}
	return 0, nil
}

func parseVersionParts(v string) ([3]int, string, error) {
	var core [3]int
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if i := strings.Index(v, "+"); i >= 0 {
		v = v[:i]
	}
	coreStr, pre, _ := strings.Cut(v, "-")
	if coreStr == "" {
		return core, "", fmt.Errorf("empty version %q", v)
	}
	parts := strings.Split(coreStr, ".")
	if len(parts) > 3 {
		return core, "", fmt.Errorf("version %q has more than 3 core components", v)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return core, "", fmt.Errorf("version %q has non-numeric core component %q", v, p)
		}
		core[i] = n
	}
	return core, pre, nil
}
