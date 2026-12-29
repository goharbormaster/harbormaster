package apps

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"go.yaml.in/yaml/v2"
)

const (
	helmIndexFetchTimeout = 15 * time.Second
	indexCacheTTL         = 5 * time.Minute
	maxHelmIndexBytes     = 32 << 20
)

// AppUpdate describes one installed app instance and whether a newer
// version is available. For Helm releases the comparison is between
// the installed chart version and the latest version published in
// the chart repository (or the catalog version for local packages);
// for manifest/kustomize instances it is between the
// harbormaster.io/app-version label stamped at install time and the
// current catalog version.
type AppUpdate struct {
	AppID            string `json:"appId"`
	AppName          string `json:"appName"`
	Kind             string `json:"kind"` // catalog type: helm | manifest | kustomize ("" when not in catalog)
	Release          string `json:"release"`
	Namespace        string `json:"namespace"`
	InstalledVersion string `json:"installedVersion"`
	InstalledAppVer  string `json:"installedAppVersion,omitempty"`
	LatestVersion    string `json:"latestVersion,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable"`
	VersionKnown     bool   `json:"versionKnown"`
	InCatalog        bool   `json:"inCatalog"`
	Note             string `json:"note,omitempty"`
}

// --- Version comparison helpers ---

var versionSuffixRe = regexp.MustCompile(`^[0-9A-Za-z-.]+$`)

// LooksLikeVersion reports whether s parses as a dotted numeric
// version (with optional v prefix / prerelease suffix):
// "1.35", "v1.35.2", "2.0.0-alpha.1" are versions; "v1.x", "latest"
// and "Official Helm Chart" are not.
func LooksLikeVersion(s string) bool {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if s == "" {
		return false
	}
	core := s
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		core = s[:i]
		if !versionSuffixRe.MatchString(s[i+1:]) {
			return false
		}
	}
	if core == "" {
		return false
	}
	for _, part := range strings.Split(core, ".") {
		if part == "" {
			return false
		}
		for _, c := range part {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// CompareVersions compares two dotted versions ("1.2.10" > "1.2.9",
// "v1.35" == "1.35.0"). Non-numeric segments compare lexically;
// a bare prefix sorts before its extensions ("1.2" < "1.2.1" <
// "1.2.1-alpha"? no: prerelease suffixes sort after the release in
// this simple comparison — good enough for chart/catalog versions).
// Returns -1, 0, or 1.
func CompareVersions(a, b string) int {
	as := splitVersion(a)
	bs := splitVersion(b)
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv string
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		if c := compareVersionSegment(av, bv); c != 0 {
			return c
		}
	}
	return 0
}

func splitVersion(v string) []string {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if v == "" {
		return nil
	}
	// Split prerelease/build suffixes into their own segments so
	// "1.2.3-beta.1" compares segment-wise.
	v = strings.ReplaceAll(v, "-", ".")
	v = strings.ReplaceAll(v, "+", ".")
	return strings.Split(v, ".")
}

func compareVersionSegment(a, b string) int {
	an, aErr := strconv.Atoi(a)
	bn, bErr := strconv.Atoi(b)
	if aErr == nil && bErr == nil {
		switch {
		case an < bn:
			return -1
		case an > bn:
			return 1
		default:
			return 0
		}
	}
	// Missing segment equals a numeric zero ("1.35" == "1.35.0")
	// and sorts before any positive numeric segment ("1.2" < "1.2.1").
	if a == "" && b != "" {
		if bn, err := strconv.Atoi(b); err == nil && bn == 0 {
			return 0
		}
		return -1
	}
	if b == "" && a != "" {
		if an, err := strconv.Atoi(a); err == nil && an == 0 {
			return 0
		}
		return 1
	}
	return strings.Compare(a, b)
}

// --- Catalog matching ---

// matchCatalogAppForRelease finds the catalog app a Helm release
// belongs to, using the same release-name / chart-name rules as
// requirementSatisfiedBy. Returns nil when no catalog entry matches.
func matchCatalogAppForRelease(rel InstalledHelmRelease, catalog []AppPackage) *AppPackage {
	for i := range catalog {
		alt := &catalog[i]
		if rel.Name == alt.ID {
			return alt
		}
		chartName := chartNameOf(*alt)
		if chartName != "" && rel.Chart != "" && (rel.Chart == chartName || strings.HasPrefix(rel.Chart, chartName+"-")) {
			return alt
		}
	}
	return nil
}

// manifestInstance is one installed manifest/kustomize app instance
// (a labeled-object group).
type manifestInstance struct {
	AppID      string
	Release    string
	Namespace  string
	AppVersion string // stamped catalog version; "" when untagged
	Objects    int
}

func groupManifestInstances(objs []InstalledManifestObject) []manifestInstance {
	type key struct{ appID, release, ns string }
	groups := make(map[key]*manifestInstance)
	var order []key
	for _, o := range objs {
		k := key{o.AppID, o.Release, o.Namespace}
		g, ok := groups[k]
		if !ok {
			g = &manifestInstance{AppID: o.AppID, Release: o.Release, Namespace: o.Namespace}
			groups[k] = g
			order = append(order, k)
		}
		g.Objects++
		if g.AppVersion == "" && o.AppVersion != "" {
			g.AppVersion = o.AppVersion
		}
	}
	out := make([]manifestInstance, 0, len(order))
	for _, k := range order {
		out = append(out, *groups[k])
	}
	slices.SortFunc(out, func(a, b manifestInstance) int {
		for _, pair := range [][2]string{{a.AppID, b.AppID}, {a.Release, b.Release}, {a.Namespace, b.Namespace}} {
			if pair[0] != pair[1] {
				return strings.Compare(pair[0], pair[1])
			}
		}
		return 0
	})
	return out
}

// --- Helm repo index (chart versions) ---

type repoIndexCacheEntry struct {
	versionsByChart map[string][]string
	expiresAt       time.Time
}

type helmRepoIndex struct {
	Entries map[string][]struct {
		Version string `yaml:"version"`
	} `yaml:"entries"`
}

// latestChartVersion returns the newest version of chartName
// published in the repository at repoURL (its index.yaml).
func (m *Manager) latestChartVersion(ctx context.Context, repoURL, chartName string) (string, error) {
	versions, err := m.chartVersions(ctx, repoURL, chartName)
	if err != nil {
		return "", err
	}
	return versions[0], nil
}

// chartVersions returns every version of chartName published in the
// repository at repoURL, newest first (index 0 is the latest), using a
// short-lived per-repo cache shared with the update checks.
func (m *Manager) chartVersions(ctx context.Context, repoURL, chartName string) ([]string, error) {
	repoURL = strings.TrimSpace(repoURL)
	chartName = strings.TrimSpace(chartName)
	if repoURL == "" || chartName == "" {
		return nil, fmt.Errorf("missing chart repository or chart name")
	}

	m.indexMu.Lock()
	if entry, ok := m.indexCache[repoURL]; ok && time.Now().Before(entry.expiresAt) {
		m.indexMu.Unlock()
		if v, found := entry.versionsByChart[chartName]; found {
			return slices.Clone(v), nil
		}
		return nil, fmt.Errorf("chart %q not found in repository index at %s", chartName, repoURL)
	}
	m.indexMu.Unlock()

	all, err := fetchChartVersions(ctx, repoURL)
	if err != nil {
		return nil, err
	}

	m.indexMu.Lock()
	if m.indexCache == nil {
		m.indexCache = make(map[string]repoIndexCacheEntry)
	}
	m.indexCache[repoURL] = repoIndexCacheEntry{versionsByChart: all, expiresAt: time.Now().Add(indexCacheTTL)}
	m.indexMu.Unlock()

	if v, found := all[chartName]; found {
		return slices.Clone(v), nil
	}
	return nil, fmt.Errorf("chart %q not found in repository index at %s", chartName, repoURL)
}

// fetchChartVersions downloads a repository's index.yaml and returns
// each chart's versions, newest first and de-duplicated. The index's own
// entry order is not trusted (it is whatever the publisher wrote).
func fetchChartVersions(ctx context.Context, repoURL string) (map[string][]string, error) {
	ctx, cancel := context.WithTimeout(ctx, helmIndexFetchTimeout)
	defer cancel()
	url := strings.TrimSuffix(repoURL, "/") + "/index.yaml"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "HarborMaster")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxHelmIndexBytes))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", url, err)
	}
	var idx helmRepoIndex
	if err := yaml.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("parsing Helm repo index %s: %w", url, err)
	}
	all := make(map[string][]string, len(idx.Entries))
	for chart, entries := range idx.Entries {
		seen := make(map[string]bool, len(entries))
		versions := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.Version == "" || seen[e.Version] {
				continue
			}
			seen[e.Version] = true
			versions = append(versions, e.Version)
		}
		if len(versions) == 0 {
			continue
		}
		slices.SortFunc(versions, func(a, b string) int { return CompareVersions(b, a) })
		all[chart] = versions
	}
	return all, nil
}

// ListChartVersions returns the published versions of a catalog app's
// Helm chart, newest first (Versions[0] is the latest). It never fails on
// an unreachable repository index: the result then carries an empty list
// and Error, so the install dialog can fall back to "latest".
func (m *Manager) ListChartVersions(ctx context.Context, appID string) (AppChartVersions, error) {
	pkg, err := m.findAppByID(appID)
	if err != nil {
		return AppChartVersions{}, err
	}
	if pkg.Type != AppTypeHelm || strings.TrimSpace(pkg.HelmRepoURL) == "" {
		return AppChartVersions{}, fmt.Errorf("app %q has no remote Helm chart", appID)
	}
	chart := pkg.HelmChart
	if i := strings.LastIndex(chart, "/"); i >= 0 {
		chart = chart[i+1:]
	}
	repoURL := m.resolvedHelmRepoURL(pkg)
	out := AppChartVersions{AppID: pkg.ID, Chart: chart, RepoURL: repoURL, Versions: []string{}}
	if isOCIChartRef(pkg.HelmChart) {
		// OCI registries expose tags, not a Helm repository index.
		out.Error = "OCI chart: version list unavailable, Helm pulls the latest tag"
		return out, nil
	}
	versions, err := m.chartVersions(ctx, repoURL, chart)
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	out.Versions = versions
	out.Latest = versions[0]
	return out, nil
}

// chartVersionRe is the accepted shape of an operator-selected chart
// version: it must never start with "-" (that would read as a flag).
var chartVersionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]*$`)

// validateChartVersion rejects empty-or-malformed explicit versions;
// "" (latest) is always allowed.
func validateChartVersion(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if !chartVersionRe.MatchString(v) {
		return fmt.Errorf("invalid chart version %q", v)
	}
	return nil
}

// --- Update overview ---

// ListAppUpdates inventories installed apps (Helm releases and
// labeled manifest/kustomize instances) and reports, per instance,
// whether a newer version is available.
func (m *Manager) ListAppUpdates(ctx context.Context, rec model.ClusterRecord, kubeconfigPath string) ([]AppUpdate, error) {
	catalog, err := m.ListApps()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*AppPackage, len(catalog))
	for i := range catalog {
		byID[catalog[i].ID] = &catalog[i]
	}

	releases, err := m.ListInstalledHelmReleases(ctx, rec, kubeconfigPath)
	if err != nil {
		return nil, err
	}
	objects, err := m.ListInstalledManifestApps(ctx, rec, kubeconfigPath)
	if err != nil {
		return nil, err
	}

	out := make([]AppUpdate, 0, len(releases))
	for _, rel := range releases {
		out = append(out, m.helmReleaseUpdate(ctx, rel, catalog))
	}
	for _, inst := range groupManifestInstances(objects) {
		out = append(out, manifestInstanceUpdate(inst, byID))
	}
	return out, nil
}

func (m *Manager) helmReleaseUpdate(ctx context.Context, rel InstalledHelmRelease, catalog []AppPackage) AppUpdate {
	u := AppUpdate{
		Release:          rel.Name,
		Namespace:        rel.Namespace,
		InstalledVersion: rel.ChartVersion,
		InstalledAppVer:  rel.AppVersion,
		VersionKnown:     rel.ChartVersion != "",
		Kind:             AppTypeHelm,
	}
	target := matchCatalogAppForRelease(rel, catalog)
	if target == nil {
		u.AppID = rel.Name
		u.AppName = rel.Name
		u.Note = "not found in the app catalog — update manually with Helm"
		return u
	}
	u.AppID = target.ID
	u.AppName = target.Name
	u.Kind = target.Type
	u.InCatalog = true

	repoURL := m.resolvedHelmRepoURL(*target)
	if isOCIChartRef(target.HelmChart) {
		// No repository index to compare against; the registry tag is
		// authoritative and is checked in the Apps tab on demand.
		u.Note = "OCI chart - check the registry for newer tags"
	} else if repoURL != "" && target.HelmChart != "" {
		// Remote chart: the repository index is the source of truth.
		latest, err := m.latestChartVersion(ctx, repoURL, chartNameOf(*target))
		if err != nil {
			u.Note = fmt.Sprintf("could not check %s for updates: %v", repoURL, err)
			return u
		}
		u.LatestVersion = latest
	} else {
		// Local package: the catalog version is the newest available.
		u.LatestVersion = strings.TrimSpace(target.Version)
	}
	if u.LatestVersion == "" {
		if u.Note == "" {
			u.Note = "no version information in the catalog for this app"
		}
		return u
	}
	u.UpdateAvailable = !u.VersionKnown || CompareVersions(u.LatestVersion, u.InstalledVersion) > 0
	return u
}

func manifestInstanceUpdate(inst manifestInstance, byID map[string]*AppPackage) AppUpdate {
	u := AppUpdate{
		AppID:            inst.AppID,
		Release:          inst.Release,
		Namespace:        inst.Namespace,
		InstalledVersion: inst.AppVersion,
		VersionKnown:     inst.AppVersion != "",
		Kind:             AppTypeManifest,
	}
	target, found := byID[inst.AppID]
	if !found {
		u.AppName = inst.AppID
		u.Note = "not found in the app catalog — update manually"
		return u
	}
	u.AppName = target.Name
	u.Kind = target.Type
	u.InCatalog = true
	u.LatestVersion = strings.TrimSpace(target.Version)
	if u.LatestVersion == "" {
		u.Note = "no version information in the catalog for this app"
		return u
	}
	if !u.VersionKnown {
		// Installed before version tagging: re-applying the current
		// catalog manifests both updates and starts tagging.
		u.UpdateAvailable = true
		u.Note = "installed before version tagging — updating re-applies the catalog version and tags it"
		return u
	}
	u.UpdateAvailable = CompareVersions(u.LatestVersion, u.InstalledVersion) > 0 ||
		(!LooksLikeVersion(u.LatestVersion) && u.LatestVersion != u.InstalledVersion)
	return u
}
