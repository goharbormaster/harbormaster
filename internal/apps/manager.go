package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"go.yaml.in/yaml/v2"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const (
	builtinDirName      = "builtin"
	helmInspectTimeout  = 15 * time.Second
	asyncInstallTimeout = 10 * time.Minute
	catalogCacheTTL     = 5 * time.Second
)

// --- Initialization & Catalog ---

func NewManager(appsDir string) *Manager {
	return NewManagerWithJobs(appsDir, nil)
}

// NewManagerWithJobs creates a Manager whose background installs are
// tracked in the shared job manager (pass nil for a private one, e.g. the
// provisioner's CNI lookup which never runs installs).
func NewManagerWithJobs(appsDir string, jobMgr *jobs.Manager) *Manager {
	appsDir = resolveAppsDirectory(appsDir)
	_ = os.MkdirAll(appsDir, 0755)
	_ = os.MkdirAll(filepath.Join(appsDir, builtinDirName), 0755)

	if jobMgr == nil {
		jobMgr = jobs.NewManager()
	}
	return &Manager{
		AppsDir:            appsDir,
		jobMgr:             jobMgr,
		plutoAllowDownload: true,
		trivyAllowDownload: true,
	}
}

func (m *Manager) ListApps() ([]AppPackage, error) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()

	if m.cachedApps != nil && time.Now().Before(m.cacheExpiry) {
		return slices.Clone(m.cachedApps), nil
	}

	builtinDir := filepath.Join(m.AppsDir, builtinDirName)
	result := scanAppsDirectory(builtinDir, true, nil)
	result = append(result, scanAppsDirectory(m.AppsDir, false, map[string]bool{builtinDirName: true})...)

	// Repository apps (synced clones / local dirs): appended after
	// builtin+custom, de-duplicated by ID (earlier sources win).
	seen := make(map[string]bool, len(result))
	for _, p := range result {
		seen[p.ID] = true
	}
	for _, repo := range m.catalogRepositories() {
		root, ok := m.repoAppsRoot(repo)
		if !ok {
			continue
		}
		for _, pkg := range scanAppsDirectory(root, false, nil) {
			if seen[pkg.ID] {
				continue
			}
			seen[pkg.ID] = true
			pkg.Source = "repo:" + repo.EffectiveName()
			if pkg.Category == "" || pkg.Category == "Custom App" {
				pkg.Category = repo.EffectiveName()
			}
			result = append(result, pkg)
		}
	}

	slices.SortFunc(result, func(a, b AppPackage) int {
		if a.BuiltIn != b.BuiltIn {
			if a.BuiltIn {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})

	if result == nil {
		result = []AppPackage{}
	}
	m.cachedApps = result
	m.cacheExpiry = time.Now().Add(catalogCacheTTL)
	return slices.Clone(result), nil
}

// invalidateCatalogCache drops the cached catalog (upload/delete paths).
func (m *Manager) invalidateCatalogCache() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.cachedApps = nil
	m.cacheExpiry = time.Time{}
}

// --- Package Upload & Deletion ---

func (m *Manager) SaveUploadedTgz(filename string, data []byte) (AppPackage, error) {
	safeName := filepath.Base(strings.TrimSpace(filename))
	if !isArchiveFilename(safeName) {
		return AppPackage{}, fmt.Errorf("app package must be a .tgz or .tar.gz archive")
	}

	baseName := trimArchiveExt(safeName)
	if !isValidCustomAppName(baseName) {
		return AppPackage{}, fmt.Errorf("invalid app package name %q", baseName)
	}

	dstPath := filepath.Join(m.AppsDir, safeName)
	if err := os.WriteFile(dstPath, data, 0644); err != nil {
		return AppPackage{}, fmt.Errorf("writing package file: %w", err)
	}

	pkg, err := inspectTgzPackage(dstPath)
	if err != nil {
		_ = os.Remove(dstPath)
		m.invalidateCatalogCache()
		return AppPackage{}, err
	}
	m.invalidateCatalogCache()
	return pkg, nil
}

func (m *Manager) SaveUploadedYamlApp(appName string, appYAML, readmeBytes, iconBytes []byte, iconExt string) (AppPackage, error) {
	safeDirName := strings.TrimSpace(filepath.Base(appName))
	if !isValidCustomAppName(safeDirName) {
		return AppPackage{}, fmt.Errorf("invalid app name %q", appName)
	}

	targetDir := filepath.Join(m.AppsDir, safeDirName)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return AppPackage{}, fmt.Errorf("creating app directory: %w", err)
	}

	if err := os.WriteFile(filepath.Join(targetDir, "app.yaml"), appYAML, 0644); err != nil {
		_ = os.RemoveAll(targetDir)
		return AppPackage{}, fmt.Errorf("writing app.yaml: %w", err)
	}
	if len(readmeBytes) > 0 {
		_ = os.WriteFile(filepath.Join(targetDir, "README.md"), readmeBytes, 0644)
	}
	if len(iconBytes) > 0 {
		ext := sanitizeIconExt(iconExt)
		_ = os.WriteFile(filepath.Join(targetDir, "icon"+ext), iconBytes, 0644)
	}

	pkg, err := inspectAppDir(targetDir, false)
	if err != nil {
		_ = os.RemoveAll(targetDir)
		m.invalidateCatalogCache()
		return AppPackage{}, err
	}
	pkg.Category = "Custom App"
	m.invalidateCatalogCache()
	return pkg, nil
}

func (m *Manager) DeleteApp(appID string) error {
	target, err := m.findAppByID(appID)
	if err != nil {
		return err
	}
	if target.BuiltIn {
		return fmt.Errorf("cannot delete built-in app %q", target.Name)
	}
	if target.Source != "" {
		return fmt.Errorf("cannot delete app %q: managed by repository %q (remove the repository in Settings → Apps)", target.Name, strings.TrimPrefix(target.Source, "repo:"))
	}
	if target.ArchivePath == "" {
		return fmt.Errorf("app %q has no path on disk", target.Name)
	}

	cleanApps := filepath.Clean(m.AppsDir) + string(os.PathSeparator)
	cleanTarget := filepath.Clean(target.ArchivePath)
	if !strings.HasPrefix(cleanTarget, cleanApps) {
		return fmt.Errorf("invalid app path %q", target.ArchivePath)
	}

	if err := os.RemoveAll(cleanTarget); err != nil {
		return err
	}
	m.invalidateCatalogCache()
	return nil
}

// findProvisioningApp resolves a provisioning-time catalog app
// (CNI/CRI) by ID or name prefix, returning it with its install
// script (re-read from app.yaml when the catalog scan left it
// empty). kind is only used in error messages ("CNI"/"CRI").
func (m *Manager) findProvisioningApp(kind, id, requiredType string) (AppPackage, string, error) {
	all, err := m.ListApps()
	if err != nil {
		return AppPackage{}, "", fmt.Errorf("list apps from %q: %w", m.AppsDir, err)
	}
	target := strings.ToLower(strings.TrimSpace(id))
	foundNames := make([]string, 0, len(all))
	for _, app := range all {
		foundNames = append(foundNames, fmt.Sprintf("%s(path=%s,scriptLen=%d)", app.ID, app.ArchivePath, len(app.InstallScript)))
		if requiredType != "" && app.Type != requiredType {
			continue
		}
		idMatch := strings.EqualFold(strings.TrimSpace(app.ID), target)
		nameMatch := strings.HasPrefix(strings.ToLower(strings.TrimSpace(app.Name)), target)
		if !idMatch && !nameMatch {
			continue
		}
		return app, provisioningAppScript(app), nil
	}
	return AppPackage{}, "", fmt.Errorf("%s %q not found in %q (loaded apps: %v)", kind, id, m.AppsDir, foundNames)
}

// provisioningAppScript returns the app's install script, re-reading
// app.yaml when the catalog scan left it empty.
func provisioningAppScript(app AppPackage) string {
	if script := strings.TrimSpace(app.InstallScript); script != "" {
		return script
	}
	if app.ArchivePath == "" {
		return ""
	}
	rawContent, err := os.ReadFile(filepath.Join(app.ArchivePath, "app.yaml"))
	if err != nil {
		return ""
	}
	var meta appManifestMeta
	if yaml.Unmarshal(rawContent, &meta) != nil {
		return ""
	}
	return strings.TrimSpace(meta.InstallScript)
}

// GetCNIInstallScript returns the install script for a CNI catalog
// app (by ID or name prefix).
func (m *Manager) GetCNIInstallScript(cniID string) (string, error) {
	app, script, err := m.findProvisioningApp("CNI", cniID, AppTypeCNI)
	if err != nil {
		return "", err
	}
	if script == "" {
		return "", fmt.Errorf("CNI %q at %q has empty installScript", app.ID, app.ArchivePath)
	}
	return script, nil
}

// GetCRIApp resolves a container-runtime catalog app by ID (or name
// prefix) and returns it with its install script. The containerd app
// may legitimately have an empty script — the provisioner's built-in
// installer handles it.
func (m *Manager) GetCRIApp(criID string) (AppPackage, string, error) {
	return m.findProvisioningApp("CRI", criID, AppTypeCRI)
}

// --- Application Installation (Sync & Stream, one shared path) ---

var dns1123Re = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func validateDNS1123(kind, value string, maxLen int) error {
	if value == "" || len(value) > maxLen || !dns1123Re.MatchString(value) {
		return fmt.Errorf("invalid %s %q: must be a DNS-1123 label (lowercase alphanumerics and '-', max %d chars)", kind, value, maxLen)
	}
	return nil
}

// resolveInstallTarget finds the app, rejects provisioning-managed
// components (cni/lb — for BOTH sync and stream paths), resolves the
// namespace/release defaults, and validates them before any exec.
func (m *Manager) resolveInstallTarget(req InstallRequest) (AppPackage, string, string, error) {
	target, err := m.findAppByID(req.AppID)
	if err != nil {
		return AppPackage{}, "", "", err
	}
	if isProvisioningManagedType(target.Type) {
		return AppPackage{}, "", "", fmt.Errorf("built-in component %q is managed during cluster provisioning", target.Name)
	}
	ns := firstNonEmpty(strings.TrimSpace(req.Namespace), target.DefaultNamespace, "default")
	release := firstNonEmpty(strings.TrimSpace(req.Release), target.ID)
	if err := validateDNS1123("namespace", ns, 63); err != nil {
		return AppPackage{}, "", "", err
	}
	if err := validateDNS1123("release name", release, 53); err != nil {
		return AppPackage{}, "", "", err
	}
	if err := validateChartVersion(req.Version); err != nil {
		return AppPackage{}, "", "", err
	}
	return target, ns, release, nil
}

// resolveAppFieldValues merges an app's declared field defaults
// with the install request's provided values (provided wins, even
// when empty) and validates the result: required fields must be
// non-empty, select fields must be one of their options, number
// fields must parse. The result is exposed to the values template
// as .Fields.<key>. Undeclared provided keys are ignored.
func resolveAppFieldValues(app AppPackage, provided map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(app.Fields))
	for _, f := range app.Fields {
		v := f.Default
		if pv, ok := provided[f.Key]; ok {
			v = pv
		}
		if f.Required && strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("app %q: field %q (%s) is required", app.ID, f.Key, f.Label)
		}
		if len(f.Options) > 0 && v != "" && !slices.Contains(f.Options, v) {
			return nil, fmt.Errorf("app %q: field %q value %q is not one of %v", app.ID, f.Key, v, f.Options)
		}
		if f.Type == "number" && strings.TrimSpace(v) != "" {
			if _, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err != nil {
				return nil, fmt.Errorf("app %q: field %q value %q is not a number", app.ID, f.Key, v)
			}
		}
		out[f.Key] = v
	}
	return out, nil
}

// SetRepositories applies repository settings (Helm repo URL overrides by
// repo name + container image registry mirror) at runtime.
func (m *Manager) SetRepositories(helmRepoOverrides map[string]string, imageRegistryMirror string) {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	m.helmRepoOverrides = helmRepoOverrides
	m.imageRegistryMirror = strings.TrimSpace(imageRegistryMirror)
}

func (m *Manager) repositorySettings() (map[string]string, string) {
	m.repoMu.RLock()
	defer m.repoMu.RUnlock()
	return m.helmRepoOverrides, m.imageRegistryMirror
}

// resolvedHelmRepoURL returns the effective repository URL for a remote
// chart app: settings override by repo name wins over the catalog URL.
func (m *Manager) resolvedHelmRepoURL(target AppPackage) string {
	overrides, _ := m.repositorySettings()
	if overrides != nil {
		if url := strings.TrimSpace(overrides[target.HelmRepoName]); url != "" {
			return url
		}
		if url := strings.TrimSpace(overrides[target.ID]); url != "" {
			return url
		}
	}
	return target.HelmRepoURL
}

func chartNameOf(target AppPackage) string {
	chart := target.HelmChart
	if idx := strings.LastIndex(chart, "/"); idx >= 0 {
		return chart[idx+1:]
	}
	if chart != "" {
		return chart
	}
	return target.ID
}

// parseRequirementEntry splits one requires entry into its alternatives:
// "ingress-nginx|traefik" means EITHER app satisfies the requirement.
// A plain entry without "|" is a single mandatory dependency.
func parseRequirementEntry(entry string) []string {
	parts := strings.Split(entry, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// alternativeIndex returns the position of choice in altIDs, or 0 when
// choice is empty or not one of the alternatives.
func alternativeIndex(altIDs []string, choice string) int {
	for i, id := range altIDs {
		if id == choice {
			return i
		}
	}
	return 0
}

// requirementSatisfiedBy reports whether any alternative app has a Helm
// release on the cluster (by release name or chart name+version prefix).
func requirementSatisfiedBy(releases []InstalledHelmRelease, alternatives []AppPackage) bool {
	for _, alt := range alternatives {
		chartName := chartNameOf(alt)
		for _, rel := range releases {
			if rel.Name == alt.ID {
				return true
			}
			if chartName != "" && rel.Chart != "" && (rel.Chart == chartName || strings.HasPrefix(rel.Chart, chartName+"-")) {
				return true
			}
		}
	}
	return false
}

// isAppInstalled reports whether a Helm release matching the target app
// exists on the cluster.
func (m *Manager) isAppInstalled(ctx context.Context, kubeconfigPath string, rec model.ClusterRecord, target AppPackage) (bool, error) {
	releases, err := m.ListInstalledHelmReleases(ctx, rec, kubeconfigPath)
	if err != nil {
		return false, err
	}
	return requirementSatisfiedBy(releases, []AppPackage{target}), nil
}

func (m *Manager) InstallApp(ctx context.Context, kubeconfigPath string, req InstallRequest, rec model.ClusterRecord) (string, error) {
	var lines []string
	err := m.InstallAppStream(ctx, kubeconfigPath, req, rec, func(line string) {
		lines = append(lines, line)
	})
	return strings.Join(lines, "\n"), err
}

func (m *Manager) InstallAppStream(ctx context.Context, kubeconfigPath string, req InstallRequest, rec model.ClusterRecord, logFn func(string)) error {
	target, ns, release, err := m.resolveInstallTarget(req)
	if err != nil {
		return err
	}
	env := append(os.Environ(), "KUBECONFIG="+kubeconfigPath)
	return m.installWithDependencies(ctx, kubeconfigPath, env, target, ns, release, req, rec, logFn, make(map[string]bool))
}

// installWithDependencies auto-installs hard requirements (recursively,
// cycle-safe) before the app itself, unless req.Force. Suggested apps
// are only logged as warnings.
func (m *Manager) installWithDependencies(ctx context.Context, kubeconfigPath string, env []string, target AppPackage, ns, release string, req InstallRequest, rec model.ClusterRecord, logFn func(string), visited map[string]bool) error {
	if visited[target.ID] {
		return fmt.Errorf("dependency cycle detected involving app %q", target.ID)
	}
	visited[target.ID] = true

	if !req.Force {
		for _, entry := range target.Requires {
			altIDs := parseRequirementEntry(entry)
			if len(altIDs) == 0 {
				continue
			}
			var altTargets []AppPackage
			for _, altID := range altIDs {
				dep, err := m.findAppByID(altID)
				if err != nil {
					return fmt.Errorf("required dependency %q for %q: %w", entry, target.ID, err)
				}
				altTargets = append(altTargets, dep)
			}

			satisfiedBy := ""
			for _, alt := range altTargets {
				if visited[alt.ID] {
					satisfiedBy = alt.ID
					break
				}
				installed, err := m.isAppInstalled(ctx, kubeconfigPath, rec, alt)
				if err != nil {
					return fmt.Errorf("checking required dependency %q: %w", entry, err)
				}
				if installed {
					satisfiedBy = alt.ID
					break
				}
			}
			if satisfiedBy != "" {
				emitLog(logFn, fmt.Sprintf("Requirement %s satisfied by %s, skipping", entry, satisfiedBy))
				visited[satisfiedBy] = true
				continue
			}

			// None installed: install the operator's pick when it names one
			// of the alternatives, else the FIRST alternative (list order =
			// preference).
			depIdx := alternativeIndex(altIDs, req.RequiresChoice[strings.Join(altIDs, "|")])
			depTarget, depNS, depRelease, err := m.resolveInstallTarget(InstallRequest{AppID: altTargets[depIdx].ID})
			if err != nil {
				return fmt.Errorf("required dependency %q for %q: %w", entry, target.ID, err)
			}
			if len(altTargets) > 1 {
				emitLog(logFn, fmt.Sprintf("Installing required dependency %s (for %s; alternatives: %s)...", depTarget.ID, target.ID, entry))
			} else {
				emitLog(logFn, fmt.Sprintf("Installing required dependency %s (for %s)...", depTarget.ID, target.ID))
			}
			if err := m.installWithDependencies(ctx, kubeconfigPath, env, depTarget, depNS, depRelease, InstallRequest{AppID: depTarget.ID, RequiresChoice: req.RequiresChoice}, rec, logFn, visited); err != nil {
				return fmt.Errorf("installing required dependency %q: %w", entry, err)
			}
		}
		for _, sugID := range target.Suggests {
			if visited[sugID] {
				continue
			}
			if sugTarget, err := m.findAppByID(sugID); err == nil {
				if installed, err := m.isAppInstalled(ctx, kubeconfigPath, rec, sugTarget); err == nil && !installed {
					emitLog(logFn, fmt.Sprintf("Suggested app %s is not installed (optional, skipping)", sugID))
				}
			}
		}
	}

	return m.installOne(ctx, env, target, ns, release, req, rec, logFn)
}

// installOne installs exactly one resolved app (no dependency handling).
func (m *Manager) installOne(ctx context.Context, env []string, target AppPackage, ns, release string, req InstallRequest, rec model.ClusterRecord, logFn func(string)) error {
	if err := m.resolveInstallFieldSecrets(ctx, &req); err != nil {
		return err
	}
	fieldValues, err := resolveAppFieldValues(target, req.Fields)
	if err != nil {
		return err
	}
	// An empty override means "use the catalog's values template" (the
	// install dialog normally sends it prefilled; API callers may not).
	valuesYAML := req.ValuesYAML
	if strings.TrimSpace(valuesYAML) == "" {
		valuesYAML = target.DefaultValues
	}
	// Resolve Quartermaster templates after the default fallback, so the
	// catalog's own values.yaml can reference credentials too.
	valuesYAML, err = renderSecretRefs(ctx, valuesYAML, m.secretResolver)
	if err != nil {
		return fmt.Errorf("values: %w", err)
	}
	repoURL := m.resolvedHelmRepoURL(target)
	_, imageMirror := m.repositorySettings()
	if repoURL != "" && target.HelmRepoURL != "" {
		return installRemoteHelmChartStream(ctx, env, target, repoURL, imageMirror, release, ns, valuesYAML, req.Version, rec, logFn, fieldValues)
	}
	if target.ArchivePath != "" {
		return installLocalPackageStream(ctx, env, target, release, ns, valuesYAML, rec, imageMirror, logFn, fieldValues, m.secretResolver)
	}
	return fmt.Errorf("app %q has no installable chart, repository, or manifests", target.Name)
}

// --- Helm Release Management ---

func (m *Manager) ListInstalledHelmReleases(ctx context.Context, rec model.ClusterRecord, kubeconfigPath string) ([]InstalledHelmRelease, error) {
	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if err != nil {
		return nil, err
	}

	secrets, err := client.ClusterClient.CoreV1().Secrets("").List(ctx, metav1.ListOptions{
		LabelSelector: "owner=helm",
	})
	if err != nil {
		return nil, fmt.Errorf("list helm release secrets: %w", err)
	}

	latest := make(map[string]InstalledHelmRelease)
	revNum := make(map[string]int)

	for _, sec := range secrets.Items {
		if sec.Type != "helm.sh/release.v1" {
			continue
		}

		relName := firstNonEmpty(sec.Labels["name"], sec.Name)
		revStr := sec.Labels["version"]
		rev, _ := strconv.Atoi(revStr)

		key := sec.Namespace + "/" + relName
		if prevRev, exists := revNum[key]; exists && rev < prevRev {
			continue
		}
		revNum[key] = rev

		chartFull, chartVersion, appVersion := decodeHelmReleaseMetadata(sec.Data["release"])
		chartFull = firstNonEmpty(chartFull, sec.Annotations["meta.helm.sh/release-name"], relName)
		appVersion = firstNonEmpty(appVersion, sec.Labels["app.kubernetes.io/version"])

		latest[key] = InstalledHelmRelease{
			Name:         relName,
			Namespace:    sec.Namespace,
			Revision:     revStr,
			Updated:      sec.CreationTimestamp.Format("2006-01-02 15:04:05"),
			Status:       sec.Labels["status"],
			Chart:        chartFull,
			ChartVersion: chartVersion,
			AppVersion:   appVersion,
		}
	}

	releases := make([]InstalledHelmRelease, 0, len(latest))
	for _, r := range latest {
		releases = append(releases, r)
	}
	slices.SortFunc(releases, func(a, b InstalledHelmRelease) int {
		return strings.Compare(a.Name, b.Name)
	})

	// Resolve a Web-UI access URL per release (Ingress > LoadBalancer >
	// NodePort), fetching each namespace's Ingresses/Services once.
	// Best effort: resolution failures leave URL empty.
	if len(releases) > 0 {
		nodeIP := firstNodeIP(rec)
		cache := make(map[string]nsAccess)
		for i := range releases {
			acc, ok := cache[releases[i].Namespace]
			if !ok {
				acc = fetchNSAccess(ctx, client, releases[i].Namespace)
				cache[releases[i].Namespace] = acc
			}
			releases[i].URLs = accessURLsForRelease(releases[i].Name, acc.ingresses, acc.services, nodeIP)
			if len(releases[i].URLs) > 0 {
				releases[i].URL = releases[i].URLs[0]
			}
			// Helm's "deployed" only means the objects applied: show the
			// release as pending while its workloads are not ready yet.
			if releases[i].Status == "deployed" && workloadNotReady(acc.workloads, releases[i].Name) {
				releases[i].Status = "pending"
			}
		}
	}

	return releases, nil
}

// GetReleaseValues returns the user-supplied values of an installed Helm
// release as YAML (helm get values).
func (m *Manager) GetReleaseValues(ctx context.Context, kubeconfigPath, namespace, releaseName string) (string, error) {
	env := append(os.Environ(), "KUBECONFIG="+kubeconfigPath)
	ns := firstNonEmpty(strings.TrimSpace(namespace), "default")
	out, err := runCmd(ctx, env, "helm", "get", "values", releaseName, "--namespace", ns, "--output", "yaml")
	if err != nil {
		return "", fmt.Errorf("helm get values %s/%s: %w", ns, releaseName, err)
	}
	return out, nil
}

func (m *Manager) UninstallRelease(ctx context.Context, rec model.ClusterRecord, kubeconfigPath, namespace, releaseName string) (string, error) {
	env := append(os.Environ(), "KUBECONFIG="+kubeconfigPath)
	ns := firstNonEmpty(strings.TrimSpace(namespace), "default")

	out, err := runCmd(ctx, env, "helm", "uninstall", releaseName, "--namespace", ns, "--wait=false")
	if err == nil {
		return out, nil
	}

	client, kErr := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if kErr != nil {
		return out, fmt.Errorf("helm uninstall failed: %w", err)
	}

	delErr := client.ClusterClient.CoreV1().Secrets(ns).DeleteCollection(
		ctx,
		metav1.DeleteOptions{},
		metav1.ListOptions{LabelSelector: fmt.Sprintf("owner=helm,name=%s", releaseName)},
	)
	if delErr != nil {
		return out, fmt.Errorf("helm uninstall failed (%w) and secret cleanup failed: %v", err, delErr)
	}

	return out + "\nForce-cleaned stuck Helm release secrets for " + releaseName, nil
}

// --- Async Cluster App Jobs (tracked in the shared jobs.Manager) ---

func (m *Manager) GetClusterJob(cluster string) jobs.Status {
	// App jobs only: a running/finished cluster lifecycle job (deploy,
	// destroy, ...) must report idle here so the Apps UI never adopts
	// its logs into the persistent app-log sink.
	return m.jobMgr.SnapshotAppJob(cluster)
}

func (m *Manager) StartAsyncInstall(ctx context.Context, kubeconfigPath string, req InstallRequest, rec model.ClusterRecord) error {
	return m.startAsyncAppJob(ctx, kubeconfigPath, req, rec, "install", "Installing", "installation")
}

// StartAsyncUpdate re-applies/upgrades an already-installed catalog
// app to its latest version (helm upgrade --install against the
// current chart, or kubectl apply of the current manifests). It
// shares the install job machinery under the "update" action.
func (m *Manager) StartAsyncUpdate(ctx context.Context, kubeconfigPath string, req InstallRequest, rec model.ClusterRecord) error {
	return m.startAsyncAppJob(ctx, kubeconfigPath, req, rec, "update", "Updating", "update")
}

func (m *Manager) startAsyncAppJob(ctx context.Context, kubeconfigPath string, req InstallRequest, rec model.ClusterRecord, action, verb, noun string) error {
	displayName := req.AppID
	if target, err := m.findAppByID(req.AppID); err == nil && target.Name != "" {
		displayName = target.Name
	}

	job, jobCtx, cancel, started := m.jobMgr.TryBeginForCluster(ctx,
		rec.ID,
		rec.Name,
		action,
		0,
		fmt.Sprintf("%s %s...", verb, displayName),
		"",
		asyncInstallTimeout,
	)
	if !started {
		cur := m.jobMgr.Snapshot(rec.ID)
		name := cur.AppName
		if name == "" {
			name = cur.Action
		}
		return fmt.Errorf("another app operation (%s) is already running on cluster %q", name, req.Cluster)
	}
	job.SetAppInfo(req.AppID, displayName)
	go m.runAsyncAppJob(jobCtx, cancel, job, kubeconfigPath, req, rec, verb, noun)
	return nil
}

// SetOnAppChanged registers a callback run after an app install or
// update job finishes (nil clears it).
func (m *Manager) SetOnAppChanged(fn func(model.ClusterRecord)) {
	m.onAppChanged = fn
}

func (m *Manager) CancelClusterJob(cluster string) bool {
	_, _, ok := m.jobMgr.Cancel(cluster)
	return ok
}

func (m *Manager) runAsyncAppJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, kubeconfigPath string, req InstallRequest, rec model.ClusterRecord, verb, noun string) {
	defer cancel()
	displayName := job.AppName()
	appendLog := func(line string) {
		job.Log(line)
	}
	if noun == "update" {
		appendLog(fmt.Sprintf("Updating %s to the latest version...", displayName))
	} else {
		appendLog(fmt.Sprintf("Starting installation of %s...", displayName))
	}
	job.SetStage(20, fmt.Sprintf("%s %s...", verb, displayName))
	if err := m.InstallAppStream(ctx, kubeconfigPath, req, rec, appendLog); err != nil {
		job.Fail(err.Error())
		return
	}
	job.SetStage(90, "Finishing...")
	if noun == "update" {
		appendLog(fmt.Sprintf("%s updated successfully.", displayName))
	} else {
		appendLog(fmt.Sprintf("%s installed successfully.", displayName))
	}
	job.Complete(nil, "")
	if m.onAppChanged != nil {
		m.onAppChanged(rec)
	}
}

// FindAppByID is the exported catalog lookup used by handlers.
func (m *Manager) FindAppByID(appID string) (AppPackage, error) {
	return m.findAppByID(appID)
}

type labeledObject struct {
	obj unstructured.Unstructured
	gvr schema.GroupVersionResource
}

// queryLabeledObjects lists every object bearing the label selector
// across all API resources (discovery-driven, so CRDs are included).
// Per-resource errors are skipped (partial RBAC views still inventory
// what they can see).
func queryLabeledObjects(ctx context.Context, client *k8s.Client, selector string) []labeledObject {
	lists, _ := client.ClusterClient.Discovery().ServerPreferredResources()
	var out []labeledObject
	for _, apiList := range lists {
		gv, err := schema.ParseGroupVersion(apiList.GroupVersion)
		if err != nil {
			continue
		}
		for _, res := range apiList.APIResources {
			if strings.Contains(res.Name, "/") {
				continue
			}
			gvr := schema.GroupVersionResource{Group: gv.Group, Version: gv.Version, Resource: res.Name}
			var lister dynamic.ResourceInterface
			if res.Namespaced {
				lister = client.DynamicClient.Resource(gvr).Namespace(metav1.NamespaceAll)
			} else {
				lister = client.DynamicClient.Resource(gvr)
			}
			items, err := lister.List(ctx, metav1.ListOptions{LabelSelector: selector})
			if err != nil {
				continue
			}
			for i := range items.Items {
				out = append(out, labeledObject{obj: items.Items[i], gvr: gvr})
			}
		}
	}
	return out
}

// ListInstalledManifestApps inventories harbormaster-managed manifest /
// kustomize objects by their tracking labels.
func (m *Manager) ListInstalledManifestApps(ctx context.Context, rec model.ClusterRecord, kubeconfigPath string) ([]InstalledManifestObject, error) {
	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if err != nil {
		return nil, err
	}
	selector := LabelManagedBy + "=" + ManagedByValue
	objs := queryLabeledObjects(ctx, client, selector)

	// Resolve a Web-UI access URL per app instance from its own
	// Ingress/Service objects (full objects are already inventoried).
	type groupKey struct{ appID, release, ns string }
	groups := make(map[groupKey]*nsAccess)
	for _, lo := range objs {
		labels := lo.obj.GetLabels()
		key := groupKey{labels[LabelApp], labels[LabelRelease], lo.obj.GetNamespace()}
		g := groups[key]
		if g == nil {
			g = &nsAccess{}
			groups[key] = g
		}
		switch lo.obj.GetKind() {
		case "Ingress":
			g.ingresses = append(g.ingresses, lo.obj)
		case "Service":
			g.services = append(g.services, lo.obj)
		}
	}
	nodeIP := firstNodeIP(rec)
	groupURLs := make(map[groupKey]string, len(groups))
	for key, g := range groups {
		if urls := accessURLsForRelease(key.release, g.ingresses, g.services, nodeIP); len(urls) > 0 {
			groupURLs[key] = urls[0]
		}
	}

	out := make([]InstalledManifestObject, 0, len(objs))
	for _, lo := range objs {
		labels := lo.obj.GetLabels()
		out = append(out, InstalledManifestObject{
			AppID:      labels[LabelApp],
			Release:    labels[LabelRelease],
			Namespace:  lo.obj.GetNamespace(),
			Kind:       lo.obj.GetKind(),
			Name:       lo.obj.GetName(),
			APIVersion: lo.obj.GetAPIVersion(),
			AppVersion: labels[LabelAppVersion],
			URL:        groupURLs[groupKey{labels[LabelApp], labels[LabelRelease], lo.obj.GetNamespace()}],
		})
	}
	slices.SortFunc(out, func(a, b InstalledManifestObject) int {
		for _, pair := range [][2]string{{a.AppID, b.AppID}, {a.Release, b.Release}, {a.Namespace, b.Namespace}, {a.Kind, b.Kind}, {a.Name, b.Name}} {
			if pair[0] != pair[1] {
				return strings.Compare(pair[0], pair[1])
			}
		}
		return 0
	})
	return out, nil
}

// UninstallManifestApp deletes every labeled object of one manifest /
// kustomize app instance (CRDs last so their CRs go first). It returns
// the number of objects deleted.
func (m *Manager) UninstallManifestApp(ctx context.Context, rec model.ClusterRecord, kubeconfigPath, appID, release string) (int, error) {
	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if err != nil {
		return 0, err
	}
	selector := fmt.Sprintf("%s=%s,%s=%s", LabelApp, appID, LabelRelease, release)
	objs := queryLabeledObjects(ctx, client, selector)

	ordered := append([]labeledObject(nil), objs...)
	slices.SortStableFunc(ordered, func(a, b labeledObject) int {
		aCRD := a.obj.GetKind() == "CustomResourceDefinition"
		bCRD := b.obj.GetKind() == "CustomResourceDefinition"
		switch {
		case aCRD && !bCRD:
			return 1
		case !aCRD && bCRD:
			return -1
		default:
			return 0
		}
	})

	deleted := 0
	var firstErr error
	for _, lo := range ordered {
		var deleter dynamic.ResourceInterface
		if ns := lo.obj.GetNamespace(); ns != "" {
			deleter = client.DynamicClient.Resource(lo.gvr).Namespace(ns)
		} else {
			deleter = client.DynamicClient.Resource(lo.gvr)
		}
		err := deleter.Delete(ctx, lo.obj.GetName(), metav1.DeleteOptions{})
		switch {
		case err == nil:
			deleted++
		case apierrors.IsNotFound(err):
			// Already gone — fine.
		case firstErr == nil:
			firstErr = fmt.Errorf("delete %s %s: %w", lo.obj.GetKind(), lo.obj.GetName(), err)
		}
	}
	return deleted, firstErr
}

func (m *Manager) findAppByID(appID string) (AppPackage, error) {
	all, err := m.ListApps()
	if err != nil {
		return AppPackage{}, err
	}
	for _, pkg := range all {
		if pkg.ID == appID {
			return pkg, nil
		}
	}
	return AppPackage{}, fmt.Errorf("app %q not found", appID)
}
