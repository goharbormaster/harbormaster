package apps

import (
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
	"golang.org/x/sync/singleflight"
)

const (
	AppTypeHelm      = "helm"
	AppTypeKustomize = "kustomize"
	AppTypeManifest  = "manifest"
	AppTypeCNI       = "cni"
	AppTypeLB        = "lb"
	// AppTypeOIDC marks identity-provider definitions (Dex,
	// Keycloak, …): not installable onto clusters like cni/lb, but
	// selectable when provisioning a managed cluster so its fields
	// drive the apiserver OIDC configuration.
	AppTypeOIDC = "oidc"
	// AppTypeCRI marks container-runtime definitions (containerd,
	// CRI-O): selectable when provisioning a managed cluster; the
	// provisioner installs the selected runtime on every node during
	// preparation (containerd is built in, others run installScript).
	AppTypeCRI = "cri"
	// AppTypeCSI marks storage-driver definitions (Longhorn, OpenEBS,
	// …): selectable when provisioning a managed cluster; the
	// provisioner installs the selected driver once every node has
	// joined (empty selection = None, no storage driver).
	AppTypeCSI = "csi"
	// AppTypeGPU marks GPU device-plugin definitions (NVIDIA, AMD and
	// Intel operators): selectable when provisioning a managed
	// cluster; the selected plugin is installed through the app
	// manager once the cluster is up (empty selection = None).
	AppTypeGPU = "gpu"
)

// isProvisioningManagedType reports whether apps of this type are
// managed outside the per-cluster install flow (provisioning-time
// components and OIDC provider definitions). CSI apps are both:
// installable from the Apps tab (helm/manifests) and selectable at
// provisioning time, so they are deliberately not listed here.
func isProvisioningManagedType(t string) bool {
	return t == AppTypeCNI || t == AppTypeLB || t == AppTypeOIDC || t == AppTypeCRI
}

// AppFieldSchema is one typed configuration field declared by an
// app (ConnFieldSchema-shaped): key, label, input type, and the
// usual placeholder/default/required/options metadata. OIDC
// provider apps use fields to describe their connection/config
// values; the create-cluster form renders them per provider.
type AppFieldSchema struct {
	Key         string            `json:"key" yaml:"key"`
	Label       string            `json:"label" yaml:"label"`
	Labels      map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Type        string            `json:"type" yaml:"type"` // "text", "password", "number", "select", "credential"
	Placeholder string            `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	Default     string            `json:"default,omitempty" yaml:"default,omitempty"`
	Required    bool              `json:"required" yaml:"required"`
	Options     []string          `json:"options,omitempty" yaml:"options,omitempty"`
}

// Manager is the app catalog + installer. Background installs are tracked
// in the shared jobs.Manager (one running job per cluster across cluster
// workflows and app installs); job snapshots are jobs.Status values.
type Manager struct {
	AppsDir string
	jobMgr  *jobs.Manager

	// secretResolver resolves Quartermaster templates in install
	// payloads (nil disables templating; see secrets.go).
	secretResolver SecretResolver
	// onAppChanged runs after a successful app install/update job
	// (e.g. to re-sync the cluster DNS app hosts).
	onAppChanged func(model.ClusterRecord)

	// Catalog cache: ListApps rescans disk (incl. base64 icons) and is
	// called by findAppByID/GetCNIInstallScript/InstallApp on hot paths.
	// Entries expire after catalogCacheTTL or on upload/delete.
	cacheMu     sync.Mutex
	cachedApps  []AppPackage
	cacheExpiry time.Time

	// Repository settings (from internal/settings, applied live): Helm
	// repository URL overrides by repo name and a container image
	// registry mirror injected as global.imageRegistry.
	repoMu              sync.RWMutex
	helmRepoOverrides   map[string]string
	imageRegistryMirror string

	// Helm repo index cache (latest chart version per repo URL),
	// used by update detection; entries expire after indexCacheTTL.
	indexMu    sync.Mutex
	indexCache map[string]repoIndexCacheEntry

	// Pluto binary settings (Settings → Pluto, applied live):
	// explicit binary path ("" = auto-detect) and whether a missing
	// binary may be downloaded from GitHub releases.
	plutoMu            sync.RWMutex
	plutoBinPath       string
	plutoAllowDownload bool

	// Trivy binary settings (Settings → Trivy, applied live):
	// explicit binary path ("" = auto-detect) and whether a missing
	// binary may be downloaded from GitHub releases.
	trivyMu            sync.RWMutex
	trivyBinPath       string
	trivyAllowDownload bool

	// App repositories (Settings → Apps, applied live): external
	// catalog sources synced into app-repos/ and scanned alongside
	// builtin/custom apps. Guarded by repoMu (shared with the helm
	// repository settings above); syncs are serialized by repoSyncMu.
	appRepos   []model.AppRepositoryConfig
	repoStatus map[string]AppRepositoryStatus
	repoSyncMu sync.Mutex

	// plutoGroup singleflights concurrent Pluto scans per
	// cluster+target (the scan runs subprocesses for minutes; a
	// double-click must not run it twice).
	plutoGroup singleflight.Group

	// Last Trivy vulnerability scan result per cluster ID, persisted to
	// <data-dir>/vuln-results.json on every change (loaded lazily).
	vulnMu      sync.RWMutex
	vulnResults map[string]*VulnScanResult
	vulnLoaded  bool
	// onVulnScanComplete, when set, fires after a scan job finishes
	// successfully (guarded by vulnMu); used by the host to raise
	// barrelman alerts with the severity tallies.
	onVulnScanComplete func(rec model.ClusterRecord, res VulnScanResult)
}

type appManifestMeta struct {
	Name             string   `json:"name" yaml:"name"`
	Version          string   `json:"version" yaml:"version"`
	Category         string   `json:"category" yaml:"category"`
	Type             string   `json:"type" yaml:"type"` // "helm", "kustomize", "manifest", "cni", "lb", "oidc"
	Description      string   `json:"description" yaml:"description"`
	DefaultNamespace string   `json:"defaultNamespace" yaml:"defaultNamespace"`
	HelmRepoName     string   `json:"helmRepoName,omitempty" yaml:"helmRepoName,omitempty"`
	HelmRepoURL      string   `json:"helmRepoURL,omitempty" yaml:"helmRepoURL,omitempty"`
	HelmChart        string   `json:"helmChart,omitempty" yaml:"helmChart,omitempty"`
	InstallScript    string   `json:"installScript,omitempty" yaml:"installScript,omitempty"`
	Requires         []string `json:"requires,omitempty" yaml:"requires,omitempty"` // catalog IDs auto-installed first
	Suggests         []string `json:"suggests,omitempty" yaml:"suggests,omitempty"` // catalog IDs shown as warnings only
	// Fields declares typed configuration fields (used by oidc
	// provider apps; rendered by the create-cluster OIDC section).
	Fields []AppFieldSchema `json:"fields,omitempty" yaml:"fields,omitempty"`
}

type AppPackage struct {
	ID              string `json:"id" yaml:"id"`
	appManifestMeta `yaml:",inline"`
	BuiltIn         bool `json:"builtIn" yaml:"builtIn"`
	// Source is "repo:<effective-name>" for apps synced from a
	// configured app repository (read-only; cannot be deleted via
	// the API), "" for builtin/custom apps.
	Source        string `json:"source,omitempty" yaml:"source,omitempty"`
	ArchivePath   string `json:"archivePath,omitempty" yaml:"archivePath,omitempty"`
	IconDataURL   string `json:"iconDataURL,omitempty" yaml:"iconDataURL,omitempty"`
	Readme        string `json:"readme" yaml:"readme"`
	DefaultValues string `json:"defaultValues,omitempty" yaml:"defaultValues,omitempty"`
}

type InstallRequest struct {
	AppID      string `json:"appId"`
	Cluster    string `json:"cluster"`
	Namespace  string `json:"namespace"`
	Release    string `json:"release"`
	ValuesYAML string `json:"valuesYaml"`
	// Fields carries user-entered values for the app's declared
	// schema fields (AppFieldSchema), exposed to the values
	// template as .Fields.<key>. Missing keys fall back to field
	// defaults; see resolveAppFieldValues.
	Fields map[string]string `json:"fields,omitempty"`
	// Version pins the Helm chart version for remote repository charts
	// (empty = latest). Validated by validateChartVersion.
	Version string `json:"version,omitempty"`
	// Force skips auto-installing required dependencies.
	Force bool `json:"force,omitempty"`
	// RequiresChoice picks one app of a multi-alternative requires
	// entry, keyed by the entry's alternatives joined with "|"
	// (e.g. "longhorn|openebs"). Unknown keys or choices fall back to
	// the first alternative.
	RequiresChoice map[string]string `json:"requiresChoice,omitempty"`
}

// AppChartVersions is the published chart version list of one catalog
// app, newest first (Versions[0] is the latest). Error is set (with an
// empty list) when the repository index could not be read - the install
// dialog then falls back to "latest".
type AppChartVersions struct {
	AppID    string   `json:"appId"`
	Chart    string   `json:"chart,omitempty"`
	RepoURL  string   `json:"repoUrl,omitempty"`
	Versions []string `json:"versions"`
	Latest   string   `json:"latest,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// Tracking labels injected into every manifest/kustomize resource at
// install time so harbormaster-managed objects can be inventoried and
// deleted by selector (Helm apps are tracked by their releases instead).
const (
	LabelManagedBy = "app.kubernetes.io/managed-by"
	LabelApp       = "harbormaster.io/app"
	LabelRelease   = "harbormaster.io/release"
	// LabelAppVersion stamps the catalog version applied at install
	// time, so installed manifest/kustomize instances can be compared
	// against the catalog to detect available updates. Instances
	// installed before version tagging lack it (version unknown).
	LabelAppVersion = "harbormaster.io/app-version"
	ManagedByValue  = "harbormaster"
)

// InstalledManifestObject is one labeled object from a manifest/kustomize app.
type InstalledManifestObject struct {
	AppID      string `json:"appId"`
	Release    string `json:"release"`
	Namespace  string `json:"namespace"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	APIVersion string `json:"apiVersion"`
	// AppVersion is the catalog version stamped at install time
	// (LabelAppVersion); empty for instances installed before
	// version tagging.
	AppVersion string `json:"appVersion,omitempty"`
	// URL is the resolved web-UI access URL for this object group
	// (same value on every object of one app instance), when the
	// instance exposes an Ingress, LoadBalancer or NodePort service.
	URL string `json:"url,omitempty"`
}

// UninstallRequest targets one installed app instance (Helm release or
// labeled manifest bundle) for uninstall.
type UninstallRequest struct {
	AppID     string `json:"appId"`
	Release   string `json:"release"`
	Namespace string `json:"namespace"`
}

type InstalledHelmRelease struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Revision  string `json:"revision"`
	Updated   string `json:"updated"`
	Status    string `json:"status"`
	Chart     string `json:"chart"`
	// ChartVersion is the Helm chart version (the version part of
	// Chart's "name-version" form), used for update detection
	// against the latest version published in the chart repository.
	ChartVersion string `json:"chartVersion"`
	AppVersion   string `json:"appVersion"`
	// URL is the resolved web-UI access URL (Ingress host, then
	// LoadBalancer, then NodePort) when the release exposes one.
	URL string `json:"url,omitempty"`
	// URLs lists every access URL of the release (all ingress hosts, root
	// path only); URL is the first one for legacy consumers.
	URLs []string `json:"urls,omitempty"`
}

type helmReleasePayload struct {
	Chart struct {
		Metadata struct {
			Name       string `json:"name"`
			Version    string `json:"version"`
			AppVersion string `json:"appVersion"`
		} `json:"metadata"`
	} `json:"chart"`
}
