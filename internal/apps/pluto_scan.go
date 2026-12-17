package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/pluto"
)

// PlutoScanFinding is one deprecated/removed apiVersion usage found
// by a Pluto scan, enriched (when the object belongs to a catalog
// app instance) with the data needed to apply the correction by
// re-installing/updating that catalog app.
type PlutoScanFinding struct {
	Name           string `json:"name"`
	Namespace      string `json:"namespace"`
	Kind           string `json:"kind"`
	APIVersion     string `json:"apiVersion"`
	DeprecatedIn   string `json:"deprecatedIn"`
	RemovedIn      string `json:"removedIn"`
	ReplacementAPI string `json:"replacementApi"`
	Deprecated     bool   `json:"deprecated"`
	Removed        bool   `json:"removed"`
	// Source is "helm" (live Helm release), "api-resources" (live
	// cluster object), or "catalog-files" (a catalog app's manifests).
	Source string `json:"source"`
	// CatalogAppID/AppName/Release/AppNamespace identify the catalog
	// app instance the finding belongs to (empty when none matches);
	// when set, the UI offers "apply" = update that app instance.
	CatalogAppID   string `json:"catalogAppId,omitempty"`
	CatalogAppName string `json:"catalogAppName,omitempty"`
	Release        string `json:"release,omitempty"`
	AppNamespace   string `json:"appNamespace,omitempty"`
	FilePath       string `json:"filePath,omitempty"`
}

// PlutoScanResult is the outcome of scanning a cluster (and the
// installed catalog apps' manifests) against a target Kubernetes
// version with Pluto.
type PlutoScanResult struct {
	Available     bool               `json:"available"`
	Version       string             `json:"version,omitempty"`
	Source        string             `json:"source,omitempty"` // binary source: explicit|path|cache|download
	TargetVersion string             `json:"targetVersion"`
	Items         []PlutoScanFinding `json:"items"`
	Error         string             `json:"error,omitempty"`
}

// plutoCacheDir is where downloaded Pluto binaries are cached
// (<dataDir>/tools/pluto, alongside the apps directory).
func (m *Manager) plutoCacheDir() string {
	return filepath.Join(filepath.Dir(m.AppsDir), "tools", "pluto")
}

// SetPlutoSettings applies the Settings → Pluto values live:
// explicit binary path ("" = auto-detect) and the auto-download
// toggle.
func (m *Manager) SetPlutoSettings(binPath string, allowDownload bool) {
	m.plutoMu.Lock()
	defer m.plutoMu.Unlock()
	m.plutoBinPath = strings.TrimSpace(binPath)
	m.plutoAllowDownload = allowDownload
}

// plutoOptions merges the live settings with the environment: the
// persisted explicit path wins over HARBORMASTER_PLUTO_BIN, and the
// HARBORMASTER_PLUTO_NO_DOWNLOAD kill-switch always wins over the
// settings toggle.
func (m *Manager) plutoOptions() pluto.Options {
	m.plutoMu.RLock()
	binPath := m.plutoBinPath
	allow := m.plutoAllowDownload
	m.plutoMu.RUnlock()
	if binPath == "" {
		binPath = pluto.EnvExplicitPath()
	}
	if pluto.EnvDownloadDisabled() {
		allow = false
	}
	return pluto.Options{
		CacheDir:      m.plutoCacheDir(),
		ExplicitPath:  binPath,
		AllowDownload: allow,
	}
}

// PlutoBinaryStatus describes the currently resolved Pluto binary
// (Settings → Pluto tab and the Update tab status line).
type PlutoBinaryStatus struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Source    string `json:"source,omitempty"` // explicit | path | cache | download
	Path      string `json:"path,omitempty"`
}

// PlutoStatus resolves the binary WITHOUT downloading anything.
func (m *Manager) PlutoStatus() PlutoBinaryStatus {
	if r, ok := pluto.Lookup(m.plutoOptions()); ok {
		return PlutoBinaryStatus{Available: true, Version: r.Version, Source: r.Source, Path: r.Path}
	}
	return PlutoBinaryStatus{}
}

// PlutoBinaryInfo reports whether a Pluto binary is already
// available locally without downloading anything.
func (m *Manager) PlutoBinaryInfo() (available bool, version, source string) {
	st := m.PlutoStatus()
	return st.Available, st.Version, st.Source
}

// PlutoDownloadProgress reports the live progress of a Pluto binary
// download (Settings → Pluto button), for the UI's progress ring.
func (m *Manager) PlutoDownloadProgress() pluto.Progress {
	return pluto.DownloadProgress()
}

// DownloadPluto downloads the latest Pluto release into the cache
// (Settings → Pluto button). An explicitly configured binary path
// short-circuits to that binary; the env kill-switch still blocks
// downloading.
func (m *Manager) DownloadPluto(ctx context.Context) (PlutoBinaryStatus, error) {
	opts := m.plutoOptions()
	if strings.TrimSpace(opts.ExplicitPath) != "" {
		if r, ok := pluto.Lookup(opts); ok {
			return PlutoBinaryStatus{Available: true, Version: r.Version, Source: r.Source, Path: r.Path}, nil
		}
		return PlutoBinaryStatus{}, fmt.Errorf("configured Pluto binary path %q does not exist", opts.ExplicitPath)
	}
	if pluto.EnvDownloadDisabled() {
		return PlutoBinaryStatus{}, fmt.Errorf("auto-download is disabled by %s", pluto.EnvNoDownloadVar)
	}
	r, err := pluto.DownloadLatest(ctx, opts.CacheDir)
	if err != nil {
		return PlutoBinaryStatus{}, err
	}
	return PlutoBinaryStatus{Available: true, Version: r.Version, Source: r.Source, Path: r.Path}, nil
}

// PlutoScan ensures the Pluto binary (downloading it on first use)
// and reviews the cluster for apiVersions deprecated/removed in the
// target Kubernetes version: live Helm releases, live API resources,
// and the manifests of installed catalog manifest/kustomize apps.
// Findings belonging to a catalog app instance carry its identity so
// the correction can be applied by updating that app.
func (m *Manager) PlutoScan(ctx context.Context, rec model.ClusterRecord, kubeconfigPath, targetVersion string) (PlutoScanResult, error) {
	target, err := pluto.NormalizeTargetVersion(targetVersion)
	if err != nil {
		return PlutoScanResult{}, err
	}
	key := rec.ID
	if key == "" {
		key = rec.Name
	}
	v, err, _ := m.plutoGroup.Do(key+"|"+target, func() (any, error) {
		return m.plutoScan(ctx, rec, kubeconfigPath, target)
	})
	if err != nil {
		return PlutoScanResult{}, err
	}
	res, _ := v.(PlutoScanResult)
	return res, nil
}

func (m *Manager) plutoScan(ctx context.Context, rec model.ClusterRecord, kubeconfigPath, targetVersion string) (PlutoScanResult, error) {
	target, err := pluto.NormalizeTargetVersion(targetVersion)
	if err != nil {
		return PlutoScanResult{}, err
	}
	res := PlutoScanResult{TargetVersion: target, Items: []PlutoScanFinding{}}

	bin, err := pluto.Ensure(ctx, m.plutoOptions())
	if err != nil {
		// Unavailable binary is an expected state (offline host,
		// downloads disabled): report it, don't fail the request.
		res.Error = err.Error()
		return res, nil
	}
	res.Available = true
	res.Version = bin.Version
	res.Source = bin.Source

	var scanErrs []string

	// Catalog + installed inventory for enrichment/apply mapping.
	catalog, _ := m.ListApps()
	byID := make(map[string]*AppPackage, len(catalog))
	for i := range catalog {
		byID[catalog[i].ID] = &catalog[i]
	}
	releases, _ := m.ListInstalledHelmReleases(ctx, rec, kubeconfigPath)
	manifestObjs, _ := m.ListInstalledManifestApps(ctx, rec, kubeconfigPath)

	var all []PlutoScanFinding

	if findings, err := pluto.ScanHelm(ctx, bin.Path, kubeconfigPath, target); err != nil {
		scanErrs = append(scanErrs, err.Error())
	} else {
		for _, f := range findings {
			pf := toScanFinding(f, "helm")
			enrichHelmFinding(&pf, releases, catalog)
			all = append(all, pf)
		}
	}

	if findings, err := pluto.ScanAPIResources(ctx, bin.Path, kubeconfigPath, target); err != nil {
		scanErrs = append(scanErrs, err.Error())
	} else {
		for _, f := range findings {
			pf := toScanFinding(f, "api-resources")
			enrichAPIResourceFinding(&pf, releases, catalog)
			all = append(all, pf)
		}
	}

	for _, inst := range groupManifestInstances(manifestObjs) {
		target, ok := byID[inst.AppID]
		if !ok || (target.Type != AppTypeManifest && target.Type != AppTypeKustomize) {
			continue
		}
		workDir, cleanup, err := catalogAppScanDir(*target)
		if err != nil {
			continue
		}
		findings, scanErr := pluto.ScanFiles(ctx, bin.Path, workDir, targetVersion)
		cleanup()
		if scanErr != nil {
			scanErrs = append(scanErrs, scanErr.Error())
			continue
		}
		for _, f := range findings {
			pf := toScanFinding(f, "catalog-files")
			pf.CatalogAppID = inst.AppID
			pf.CatalogAppName = target.Name
			pf.Release = inst.Release
			pf.AppNamespace = inst.Namespace
			all = append(all, pf)
		}
	}

	res.Items = dedupePlutoFindings(all)
	if len(scanErrs) > 0 {
		res.Error = strings.Join(scanErrs, "; ")
	}
	return res, nil
}

func toScanFinding(f pluto.Finding, source string) PlutoScanFinding {
	return PlutoScanFinding{
		Name:           f.Name,
		Namespace:      f.Namespace,
		Kind:           f.API.Kind,
		APIVersion:     f.API.Version,
		DeprecatedIn:   f.API.DeprecatedIn,
		RemovedIn:      f.API.RemovedIn,
		ReplacementAPI: f.API.ReplacementAPI,
		Deprecated:     f.Deprecated,
		Removed:        f.Removed,
		Source:         source,
		FilePath:       f.FilePath,
	}
}

// enrichHelmFinding maps a detect-helm finding (name =
// "release/object") to its catalog app instance when one matches.
func enrichHelmFinding(pf *PlutoScanFinding, releases []InstalledHelmRelease, catalog []AppPackage) {
	releaseName := pf.Name
	if prefix, _, found := strings.Cut(pf.Name, "/"); found {
		releaseName = prefix
	}
	for _, rel := range releases {
		if rel.Name != releaseName {
			continue
		}
		if target := matchCatalogAppForRelease(rel, catalog); target != nil {
			pf.CatalogAppID = target.ID
			pf.CatalogAppName = target.Name
			pf.Release = rel.Name
			pf.AppNamespace = rel.Namespace
		}
		return
	}
}

// enrichAPIResourceFinding maps a live object to a Helm release by
// namespace + "release/object" name shape (best effort; api-resources
// findings usually duplicate helm ones, which dedupe handles).
func enrichAPIResourceFinding(pf *PlutoScanFinding, releases []InstalledHelmRelease, catalog []AppPackage) {
	// Same enrichment as helm when the name carries a release prefix.
	enrichHelmFinding(pf, releases, catalog)
}

// dedupePlutoFindings drops duplicate objects reported by multiple
// sources, preferring helm > catalog-files > api-resources, and
// sorts removed findings first.
func dedupePlutoFindings(all []PlutoScanFinding) []PlutoScanFinding {
	priority := map[string]int{"helm": 0, "catalog-files": 1, "api-resources": 2}
	key := func(pf PlutoScanFinding) string {
		name := pf.Name
		if pf.Source == "helm" {
			if _, rest, found := strings.Cut(name, "/"); found {
				name = rest
			}
		}
		return strings.ToLower(strings.Join([]string{pf.Namespace, name, pf.Kind, pf.APIVersion}, "|"))
	}
	best := make(map[string]PlutoScanFinding)
	for _, pf := range all {
		k := key(pf)
		if cur, ok := best[k]; !ok || priority[pf.Source] < priority[cur.Source] {
			best[k] = pf
		}
	}
	out := make([]PlutoScanFinding, 0, len(best))
	for _, pf := range best {
		out = append(out, pf)
	}
	slices.SortFunc(out, func(a, b PlutoScanFinding) int {
		if a.Removed != b.Removed {
			if a.Removed {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.APIVersion, b.APIVersion); c != 0 {
			return c
		}
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// catalogAppScanDir materializes a manifest/kustomize catalog app's
// sources as a directory Pluto can scan with detect-files.
func catalogAppScanDir(target AppPackage) (string, func(), error) {
	if target.ArchivePath == "" {
		return "", nil, fmt.Errorf("app %q has no local sources", target.ID)
	}
	info, err := os.Stat(target.ArchivePath)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		return target.ArchivePath, func() {}, nil
	}
	if isArchiveFilename(target.ArchivePath) {
		tmpDir, err := os.MkdirTemp("", "km-pluto-scan-*")
		if err != nil {
			return "", nil, err
		}
		cleanup := func() { _ = os.RemoveAll(tmpDir) }
		if err := extractTgz(target.ArchivePath, tmpDir); err != nil {
			cleanup()
			return "", nil, err
		}
		return tmpDir, cleanup, nil
	}
	// Single YAML file app: copy into a temp dir for detect-files.
	tmpDir, err := os.MkdirTemp("", "km-pluto-scan-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	data, err := os.ReadFile(target.ArchivePath)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	if err := os.WriteFile(filepath.Join(tmpDir, filepath.Base(target.ArchivePath)), data, 0o644); err != nil {
		cleanup()
		return "", nil, err
	}
	return tmpDir, cleanup, nil
}
