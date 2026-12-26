package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/trivy"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const vulnScanTimeout = 30 * time.Minute

// vulnStoreFileName keeps the last scan result of every cluster next to
// the apps directory (same data dir as the Trivy cache), so a server
// restart does not lose the Vulnerabilities tab.
const vulnStoreFileName = "vuln-results.json"

// VulnUsage is one pod/container using an image.
type VulnUsage struct {
	Namespace string `json:"namespace"`
	Workload  string `json:"workload"`
	Pod       string `json:"pod"`
	Container string `json:"container"`
}

// VulnImageResult is the scan outcome for one unique image
// reference, with every pod/container using it.
type VulnImageResult struct {
	Image           string                `json:"image"`
	ImageID         string                `json:"imageId,omitempty"`
	Ref             string                `json:"ref"`
	Usages          []VulnUsage           `json:"usages"`
	Vulnerabilities []trivy.Vulnerability `json:"vulnerabilities"`
	Counts          trivy.Counts          `json:"counts"`
	Error           string                `json:"error,omitempty"`
}

// VulnScanResult is the last completed Trivy scan of a cluster.
type VulnScanResult struct {
	Scanned   bool   `json:"scanned"`
	ScannedAt string `json:"scannedAt,omitempty"`
	// AutoScanIntervalMinutes is the cluster's configured auto-scan
	// cadence (0 = off), echoed for the Vulnerabilities tab combobox.
	AutoScanIntervalMinutes int               `json:"autoScanIntervalMinutes"`
	BinaryAvailable         bool              `json:"binaryAvailable"`
	BinaryVersion           string            `json:"binaryVersion,omitempty"`
	BinarySource            string            `json:"binarySource,omitempty"`
	ImagesScanned           int               `json:"imagesScanned"`
	ImagesWithVulns         int               `json:"imagesWithVulns"`
	Totals                  trivy.Counts      `json:"totals"`
	Items                   []VulnImageResult `json:"items"`
	Error                   string            `json:"error,omitempty"`
}

// trivyCacheDir is where the downloaded Trivy binary + DB cache
// live (<data-dir>/tools/trivy).
func (m *Manager) trivyCacheDir() string {
	return filepath.Join(filepath.Dir(m.AppsDir), "tools", "trivy")
}

// SetTrivySettings applies the Settings → Trivy values live:
// explicit binary path ("" = auto-detect) and the auto-download
// toggle.
func (m *Manager) SetTrivySettings(binPath string, allowDownload bool) {
	m.trivyMu.Lock()
	defer m.trivyMu.Unlock()
	m.trivyBinPath = strings.TrimSpace(binPath)
	m.trivyAllowDownload = allowDownload
}

// trivyOptions merges the live settings with the environment: the
// persisted explicit path wins over HARBORMASTER_TRIVY_BIN, and the
// HARBORMASTER_TRIVY_NO_DOWNLOAD kill-switch always wins over the
// settings toggle.
func (m *Manager) trivyOptions() trivy.Options {
	m.trivyMu.RLock()
	binPath := m.trivyBinPath
	allow := m.trivyAllowDownload
	m.trivyMu.RUnlock()
	if binPath == "" {
		binPath = trivy.EnvExplicitPath()
	}
	if trivy.EnvDownloadDisabled() {
		allow = false
	}
	return trivy.Options{
		CacheDir:      m.trivyCacheDir(),
		ExplicitPath:  binPath,
		AllowDownload: allow,
	}
}

// TrivyBinaryStatus describes the currently resolved Trivy binary
// (Settings → Trivy tab).
type TrivyBinaryStatus struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Source    string `json:"source,omitempty"` // explicit | path | cache | download
	Path      string `json:"path,omitempty"`
}

// TrivyStatus resolves the binary WITHOUT downloading anything.
func (m *Manager) TrivyStatus() TrivyBinaryStatus {
	if r, ok := trivy.Lookup(m.trivyOptions()); ok {
		return TrivyBinaryStatus{Available: true, Version: r.Version, Source: r.Source, Path: r.Path}
	}
	return TrivyBinaryStatus{}
}

// TrivyDownloadProgress reports the live progress of a Trivy binary
// download (Settings → Trivy button), for the UI's progress ring.
func (m *Manager) TrivyDownloadProgress() trivy.Progress {
	return trivy.DownloadProgress()
}

// DownloadTrivy downloads the latest Trivy release into the cache
// (Settings → Trivy button). An explicitly configured binary path
// short-circuits to that binary; the env kill-switch still blocks
// downloading.
func (m *Manager) DownloadTrivy(ctx context.Context) (TrivyBinaryStatus, error) {
	opts := m.trivyOptions()
	if strings.TrimSpace(opts.ExplicitPath) != "" {
		if r, ok := trivy.Lookup(opts); ok {
			return TrivyBinaryStatus{Available: true, Version: r.Version, Source: r.Source, Path: r.Path}, nil
		}
		return TrivyBinaryStatus{}, fmt.Errorf("configured Trivy binary path %q does not exist", opts.ExplicitPath)
	}
	if trivy.EnvDownloadDisabled() {
		return TrivyBinaryStatus{}, fmt.Errorf("auto-download is disabled by %s", trivy.EnvNoDownloadVar)
	}
	r, err := trivy.DownloadLatest(ctx, opts.CacheDir)
	if err != nil {
		return TrivyBinaryStatus{}, err
	}
	return TrivyBinaryStatus{Available: true, Version: r.Version, Source: r.Source, Path: r.Path}, nil
}

// LastVulnScan returns the stored scan result for a cluster (or an
// unscanned placeholder carrying the current binary status).
func (m *Manager) LastVulnScan(clusterID string) VulnScanResult {
	m.vulnMu.Lock()
	m.loadVulnResultsLocked()
	stored := m.vulnResults[clusterID]
	m.vulnMu.Unlock()

	if stored != nil {
		out := *stored
		if out.Items == nil {
			out.Items = []VulnImageResult{}
		}
		return out
	}
	out := VulnScanResult{Items: []VulnImageResult{}}
	if r, ok := trivy.Lookup(m.trivyOptions()); ok {
		out.BinaryAvailable = true
		out.BinaryVersion = r.Version
		out.BinarySource = r.Source
	}
	return out
}

// SetOnVulnScanComplete registers the successful-scan completion
// hook (see onVulnScanComplete).
func (m *Manager) SetOnVulnScanComplete(fn func(rec model.ClusterRecord, res VulnScanResult)) {
	m.vulnMu.Lock()
	defer m.vulnMu.Unlock()
	m.onVulnScanComplete = fn
}

func (m *Manager) notifyVulnScanComplete(rec model.ClusterRecord, res *VulnScanResult) {
	m.vulnMu.RLock()
	fn := m.onVulnScanComplete
	m.vulnMu.RUnlock()
	if fn != nil && res != nil {
		fn(rec, *res)
	}
}

// ForgetClusterVulnResult drops a deleted cluster's stored scan
// result so vulnResults doesn't grow monotonically per cluster ever seen.
func (m *Manager) ForgetClusterVulnResult(clusterID string) {
	m.vulnMu.Lock()
	defer m.vulnMu.Unlock()
	m.loadVulnResultsLocked()
	delete(m.vulnResults, clusterID)
	m.persistVulnResultsLocked()
}

func (m *Manager) storeVulnScan(clusterID string, res *VulnScanResult) {
	m.vulnMu.Lock()
	defer m.vulnMu.Unlock()
	m.loadVulnResultsLocked()
	if m.vulnResults == nil {
		m.vulnResults = make(map[string]*VulnScanResult)
	}
	m.vulnResults[clusterID] = res
	m.persistVulnResultsLocked()
}

// vulnStorePath is the JSON file holding every cluster's last scan
// result (<data-dir>/vuln-results.json, next to the apps directory like
// the Trivy cache).
func (m *Manager) vulnStorePath() string {
	return filepath.Join(filepath.Dir(m.AppsDir), vulnStoreFileName)
}

// loadVulnResultsLocked reads the persisted results once per Manager.
// A missing or corrupt file leaves the in-memory map untouched.
func (m *Manager) loadVulnResultsLocked() {
	if m.vulnLoaded {
		return
	}
	m.vulnLoaded = true
	raw, err := os.ReadFile(m.vulnStorePath())
	if err != nil {
		return
	}
	var stored map[string]*VulnScanResult
	if err := json.Unmarshal(raw, &stored); err != nil {
		return
	}
	if m.vulnResults == nil {
		m.vulnResults = make(map[string]*VulnScanResult, len(stored))
	}
	for id, res := range stored {
		if res != nil {
			m.vulnResults[id] = res
		}
	}
}

// persistVulnResultsLocked atomically rewrites the store (tmp + rename)
// so a crash mid-write cannot truncate the previous results.
func (m *Manager) persistVulnResultsLocked() {
	raw, err := json.Marshal(m.vulnResults)
	if err != nil {
		return
	}
	path := m.vulnStorePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// StartVulnScan starts a background Trivy scan of every unique
// container image used by the cluster's pods.
func (m *Manager) StartVulnScan(ctx context.Context, kubeconfigPath string, rec model.ClusterRecord) error {
	job, jobCtx, cancel, started := m.jobMgr.TryBeginForCluster(ctx,
		rec.ID,
		rec.Name,
		"vuln-scan",
		5,
		"Scanning images for vulnerabilities...",
		"Starting Trivy vulnerability scan...",
		vulnScanTimeout,
	)
	if !started {
		cur := m.jobMgr.Snapshot(rec.ID)
		name := cur.AppName
		if name == "" {
			name = cur.Action
		}
		return fmt.Errorf("another operation (%s) is already running on cluster %q", name, rec.Name)
	}
	go m.runVulnScanJob(jobCtx, cancel, job, kubeconfigPath, rec)
	return nil
}

func (m *Manager) runVulnScanJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, kubeconfigPath string, rec model.ClusterRecord) {
	defer cancel()
	startedAt := time.Now().Format(time.RFC3339)
	result := &VulnScanResult{Scanned: true, ScannedAt: startedAt, Items: []VulnImageResult{}}

	bin, err := trivy.Ensure(ctx, m.trivyOptions())
	if err != nil {
		result.Error = err.Error()
		m.storeVulnScan(rec.ID, result)
		job.Fail(err.Error())
		return
	}
	result.BinaryAvailable = true
	result.BinaryVersion = bin.Version
	result.BinarySource = bin.Source

	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if err != nil {
		result.Error = err.Error()
		m.storeVulnScan(rec.ID, result)
		job.Fail(fmt.Sprintf("connecting to cluster: %v", err))
		return
	}
	pods, err := client.ClusterClient.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		result.Error = err.Error()
		m.storeVulnScan(rec.ID, result)
		job.Fail(fmt.Sprintf("listing pods: %v", err))
		return
	}

	targets := collectImageTargets(pods.Items)
	job.Log(fmt.Sprintf("Found %d unique container image(s) across %d pod(s); scanning with Trivy...", len(targets), len(pods.Items)))
	if len(targets) == 0 {
		m.storeVulnScan(rec.ID, result)
		m.notifyVulnScanComplete(rec, result)
		job.Log("No container images to scan.")
		job.Complete(nil, "")
		return
	}

	items := make([]VulnImageResult, 0, len(targets))
	for i, t := range targets {
		pct := 10 + (i*80)/len(targets)
		job.SetStage(pct, fmt.Sprintf("Scanning image %s [%d/%d]...", t.Ref, i+1, len(targets)))
		job.Log(fmt.Sprintf("Scanning %s [%d/%d]...", t.Ref, i+1, len(targets)))

		item := VulnImageResult{
			Image:           t.Image,
			ImageID:         t.ImageID,
			Ref:             t.Ref,
			Usages:          t.Usages,
			Vulnerabilities: []trivy.Vulnerability{},
		}
		vulns, scanErr := trivy.ScanImage(ctx, bin.Path, m.trivyCacheDir(), t.Ref)
		// A runtime digest can name an image that only exists on the node
		// (locally built/imported): retry with the pod's registry reference
		// when it differs, since that one may be pullable.
		if scanErr != nil && t.Image != "" && t.Image != t.Ref && ctx.Err() == nil {
			job.Log(fmt.Sprintf("Retrying %s with its image reference %s", t.Ref, t.Image))
			vulns, scanErr = trivy.ScanImage(ctx, bin.Path, m.trivyCacheDir(), t.Image)
		}
		if scanErr != nil {
			item.Error = scanErr.Error()
			job.Log(fmt.Sprintf("Scan failed for %s: %v (continuing)", t.Ref, scanErr))
		} else {
			item.Vulnerabilities = vulns
			for _, v := range vulns {
				item.Counts.Add(v.Severity)
			}
			job.Log(fmt.Sprintf("%s: %d vulnerability(ies) (critical %d, high %d, medium %d, low %d)",
				t.Ref, item.Counts.Total, item.Counts.Critical, item.Counts.High, item.Counts.Medium, item.Counts.Low))
		}
		items = append(items, item)
	}

	result.Items = items
	result.ImagesScanned = len(items)
	for _, item := range items {
		if item.Counts.Total > 0 {
			result.ImagesWithVulns++
		}
		result.Totals.Critical += item.Counts.Critical
		result.Totals.High += item.Counts.High
		result.Totals.Medium += item.Counts.Medium
		result.Totals.Low += item.Counts.Low
		result.Totals.Unknown += item.Counts.Unknown
		result.Totals.Total += item.Counts.Total
	}
	m.storeVulnScan(rec.ID, result)
	m.notifyVulnScanComplete(rec, result)

	job.SetStage(95, "Finishing vulnerability scan...")
	job.Log(fmt.Sprintf("Scan complete: %d image(s) scanned, %d with vulnerabilities (%d total: critical %d, high %d, medium %d, low %d).",
		result.ImagesScanned, result.ImagesWithVulns, result.Totals.Total,
		result.Totals.Critical, result.Totals.High, result.Totals.Medium, result.Totals.Low))
	job.Complete(nil, "")
}

// imageTarget is one unique scanned reference with all its usages.
type imageTarget struct {
	Ref     string
	Image   string
	ImageID string
	Usages  []VulnUsage
}

// collectImageTargets inventory every pod container's image,
// grouping by scan reference (the runtime imageID digest when
// available, else the spec image) so identical images scan once.
func collectImageTargets(pods []corev1.Pod) []imageTarget {
	byRef := make(map[string]*imageTarget)
	get := func(ref string) *imageTarget {
		t, ok := byRef[ref]
		if !ok {
			t = &imageTarget{Ref: ref}
			byRef[ref] = t
		}
		return t
	}

	for _, pod := range pods {
		workload := workloadOfPod(&pod)
		imageIDByContainer := make(map[string]string)
		for _, cs := range pod.Status.ContainerStatuses {
			imageIDByContainer[cs.Name] = cs.ImageID
		}
		for _, cs := range pod.Status.InitContainerStatuses {
			imageIDByContainer[cs.Name] = cs.ImageID
		}

		containers := append([]corev1.Container{}, pod.Spec.InitContainers...)
		containers = append(containers, pod.Spec.Containers...)
		for _, c := range containers {
			imageID := imageIDByContainer[c.Name]
			ref := imageID
			if ref == "" {
				ref = c.Image
			}
			if ref == "" {
				continue
			}
			t := get(ref)
			if t.Image == "" {
				t.Image = c.Image
			}
			if t.ImageID == "" {
				t.ImageID = imageID
			}
			usage := VulnUsage{Namespace: pod.Namespace, Workload: workload, Pod: pod.Name, Container: c.Name}
			if !slices.Contains(t.Usages, usage) {
				t.Usages = append(t.Usages, usage)
			}
		}
	}

	out := make([]imageTarget, 0, len(byRef))
	for _, t := range byRef {
		slices.SortFunc(t.Usages, func(a, b VulnUsage) int {
			for _, pair := range [][2]string{{a.Namespace, b.Namespace}, {a.Workload, b.Workload}, {a.Pod, b.Pod}, {a.Container, b.Container}} {
				if pair[0] != pair[1] {
					return strings.Compare(pair[0], pair[1])
				}
			}
			return 0
		})
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b imageTarget) int {
		if c := strings.Compare(a.Image, b.Image); c != 0 {
			return c
		}
		return strings.Compare(a.Ref, b.Ref)
	})
	return out
}

// workloadOfPod names the owning workload for display: the owner
// reference name (ReplicaSets resolve to their Deployment by
// trimming the hash suffix), falling back to the pod name.
func workloadOfPod(pod *corev1.Pod) string {
	for _, ref := range pod.OwnerReferences {
		name := ref.Name
		if ref.Kind == "ReplicaSet" {
			name = trimReplicaSetHash(name)
		}
		if name != "" {
			return name
		}
	}
	return pod.Name
}

func trimReplicaSetHash(name string) string {
	idx := strings.LastIndex(name, "-")
	if idx <= 0 || idx == len(name)-1 {
		return name
	}
	suffix := name[idx+1:]
	if len(suffix) < 5 || len(suffix) > 12 {
		return name
	}
	for _, c := range suffix {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return name
		}
	}
	return name[:idx]
}
