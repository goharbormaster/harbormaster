package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

const (
	listReleasesTimeout     = 20 * time.Second
	uninstallReleaseTimeout = 2 * time.Minute
	appTreeTimeout          = 30 * time.Second
)

// HandleGetClusterAppTree returns every object belonging to one installed
// release (Helm release labels plus transitive ownerReferences) for the
// Structure tab's in-app scope: the tree is assembled by the frontend from
// ownerReferences in the raw objects.
func (s *Server) HandleGetClusterAppTree(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}
	namespace := strings.TrimSpace(r.PathValue("namespace"))
	release := strings.TrimSpace(r.PathValue("release"))
	if namespace == "" || release == "" {
		writeError(w, http.StatusBadRequest, "namespace and release are required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), appTreeTimeout)
	defer cancel()

	objects, err := client.ReleaseObjects(ctx, namespace, release)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"namespace": namespace,
		"release":   release,
		"objects":   objects,
	})
}

func (s *Server) HandleListClusterApps(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), listReleasesTimeout)
	defer cancel()

	releases, err := s.appsMgr.ListInstalledHelmReleases(ctx, rec, rec.Kubeconfig)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, releases)
}

// clusterJobKey resolves a path reference to the job-manager key
// (cluster ID when resolvable, the raw reference otherwise so legacy
// name-keyed jobs and idle reporting keep working).
func (s *Server) clusterJobKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	ref := strings.TrimSpace(r.PathValue("id"))
	if ref == "" {
		writeError(w, http.StatusBadRequest, "Cluster id or name is required")
		return "", false
	}
	if rec, err := s.resolveCluster(r.Context(), ref); err == nil {
		return rec.ID, true
	} else if errors.Is(err, storage.ErrAmbiguousCluster) {
		writeClusterResolveError(w, err)
		return "", false
	}
	return ref, true
}

func (s *Server) HandleClusterAppStatus(w http.ResponseWriter, r *http.Request) {
	key, ok := s.clusterJobKey(w, r)
	if !ok {
		return
	}

	job := s.appsMgr.GetClusterJob(key)
	if !jobSnapshotVisible(r.Context(), job) {
		job = idleJobStatus(job.Cluster)
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) HandleCancelClusterAppJob(w http.ResponseWriter, r *http.Request) {
	key, ok := s.clusterJobKey(w, r)
	if !ok {
		return
	}

	if !s.appsMgr.CancelClusterJob(key) {
		writeError(w, http.StatusBadRequest, "No active app installation running for this cluster")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

// appInfoForRelease resolves the catalog identity of an installed release
// so job records show the same app id/name for installs and uninstalls
// (falls back to the release name when the app is not in the catalog).
func (s *Server) appInfoForRelease(appID, release string) (string, string) {
	id := strings.TrimSpace(appID)
	if id == "" {
		id = strings.TrimSpace(release)
	}
	if id != "" && s.appsMgr != nil {
		if pkg, err := s.appsMgr.FindAppByID(id); err == nil {
			name := strings.TrimSpace(pkg.Name)
			if name == "" {
				name = pkg.ID
			}
			return pkg.ID, name
		}
	}
	return id, id
}

func (s *Server) HandleUninstallClusterApp(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}

	namespace := strings.TrimSpace(r.PathValue("namespace"))
	release := strings.TrimSpace(r.PathValue("release"))
	if namespace == "" || release == "" {
		writeError(w, http.StatusBadRequest, "Namespace and release name are required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), uninstallReleaseTimeout)
	defer cancel()

	// Recorded like installs so the Jobs view shows the uninstall too.
	job, _, cancelJob, started := s.jobMgr.TryBeginForCluster(r.Context(), rec.ID, rec.Name,
		"uninstall", 0, fmt.Sprintf("Uninstalling %s", release), "", uninstallReleaseTimeout)
	if !started {
		writeError(w, http.StatusConflict, "A job is already running for this cluster")
		return
	}
	defer cancelJob()
	jobAppID, jobAppName := s.appInfoForRelease("", release)
	job.SetAppInfo(jobAppID, jobAppName)

	out, err := s.appsMgr.UninstallRelease(ctx, rec, rec.Kubeconfig, namespace, release)
	if out != "" {
		job.Log(out)
	}
	if err == nil {
		// Reconcile the cluster's DNS app hosts (prunes the removed app).
		s.onAppChanged(rec)
	}
	if err != nil {
		job.Fail(err.Error())
		writeJSON(w, http.StatusBadGateway, map[string]string{
			"error":  err.Error(),
			"output": out,
		})
		return
	}
	job.Complete(nil, "")

	s.dispatchEvent("app.uninstalled", "info",
		fmt.Sprintf("App %q uninstalled from cluster %q", release, rec.Name), "",
		"uninstall", &rec,
		map[string]string{"release": release, "namespace": namespace})
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "uninstalled",
		"output": out,
	})
}

// HandleListClusterAppLinks returns the cluster's URL-exposing
// installed apps (for the domain modal on the cluster list).
// HandleInstallClusterBundle serves POST /api/clusters/{id}/bundles/install:
// installs the collected bundle apps in order as one job (each app waits for
// its workloads before the next starts).
func (s *Server) HandleInstallClusterBundle(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req struct {
		BundleID string                   `json:"bundleId"`
		Name     string                   `json:"name"`
		Steps    []apps.BundleInstallStep `json:"steps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if len(req.Steps) == 0 {
		writeError(w, http.StatusBadRequest, "steps are required")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = req.BundleID
	}
	timeout := 2 * time.Hour
	job, ctx, cancel, started := s.jobMgr.TryBeginForCluster(r.Context(), rec.ID, rec.Name,
		"bundle-install", 0, fmt.Sprintf("Installing bundle %s", name), "", timeout)
	if !started {
		writeError(w, http.StatusConflict, "A job is already running for this cluster")
		return
	}
	job.SetAppInfo(req.BundleID, name)
	go func() {
		defer cancel()
		err := s.appsMgr.InstallBundleStream(ctx, rec.Kubeconfig, req.Steps, rec, job.Log,
			func(done, total int) {
				if total > 0 {
					job.SetStage(done*100/total, fmt.Sprintf("Bundle: %d/%d apps installed", done, total))
				}
			})
		if err != nil {
			job.Fail(err.Error())
			return
		}
		job.Complete(nil, "")
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "installing", "bundle": req.BundleID})
}

// HandleGetClusterAppValues serves
// GET /api/clusters/{id}/apps/{namespace}/{release}/values - the release's
// user-supplied Helm values (YAML) for the values editor.
func (s *Server) HandleGetClusterAppValues(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	namespace := strings.TrimSpace(r.PathValue("namespace"))
	release := strings.TrimSpace(r.PathValue("release"))
	if namespace == "" || release == "" {
		writeError(w, http.StatusBadRequest, "Namespace and release name are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), listReleasesTimeout)
	defer cancel()
	values, err := s.appsMgr.GetReleaseValues(ctx, rec.Kubeconfig, namespace, release)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"values": values})
}

// HandleUpdateClusterAppValues serves
// POST /api/clusters/{id}/apps/{namespace}/{release}/values - upgrades the
// release with edited values through the shared app job (the chart comes
// from the catalog app named by appId).
func (s *Server) HandleUpdateClusterAppValues(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	namespace := strings.TrimSpace(r.PathValue("namespace"))
	release := strings.TrimSpace(r.PathValue("release"))
	if namespace == "" || release == "" {
		writeError(w, http.StatusBadRequest, "Namespace and release name are required")
		return
	}
	var req struct {
		AppID      string `json:"appId"`
		ValuesYAML string `json:"valuesYaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	appID := strings.TrimSpace(req.AppID)
	if appID == "" {
		writeError(w, http.StatusBadRequest, "appId is required (the catalog app behind the release)")
		return
	}
	installReq := apps.InstallRequest{
		AppID: appID, Cluster: rec.Name, Namespace: namespace, Release: release,
		ValuesYAML: req.ValuesYAML,
	}
	if err := s.appsMgr.StartAsyncUpdate(r.Context(), rec.Kubeconfig, installReq, rec); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "updating"})
}

func (s *Server) HandleListClusterAppLinks(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), listReleasesTimeout)
	defer cancel()

	links, err := s.appsMgr.ListAppLinks(ctx, rec, rec.Kubeconfig)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, links)
}

func (s *Server) HandleListManifestApps(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), listReleasesTimeout)
	defer cancel()

	objects, err := s.appsMgr.ListInstalledManifestApps(ctx, rec, rec.Kubeconfig)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, objects)
}

// HandleUninstallApp uninstalls by catalog app: Helm apps via their
// release, manifest/kustomize apps by deleting their labeled objects.
func (s *Server) HandleUninstallApp(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}

	var req apps.UninstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	req.AppID = strings.TrimSpace(req.AppID)
	req.Release = strings.TrimSpace(req.Release)
	req.Namespace = strings.TrimSpace(req.Namespace)
	if req.AppID == "" || req.Release == "" || req.Namespace == "" {
		writeError(w, http.StatusBadRequest, "appId, release and namespace are required")
		return
	}

	target, err := s.appsMgr.FindAppByID(req.AppID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), uninstallReleaseTimeout)
	defer cancel()

	// Recorded like installs so the Jobs view shows the uninstall too.
	job, _, cancelJob, started := s.jobMgr.TryBeginForCluster(r.Context(), rec.ID, rec.Name,
		"uninstall", 0, fmt.Sprintf("Uninstalling %s", req.Release), "", uninstallReleaseTimeout)
	if !started {
		writeError(w, http.StatusConflict, "A job is already running for this cluster")
		return
	}
	defer cancelJob()
	jobAppID, jobAppName := s.appInfoForRelease(req.AppID, req.Release)
	job.SetAppInfo(jobAppID, jobAppName)

	switch target.Type {
	case "helm":
		out, err := s.appsMgr.UninstallRelease(ctx, rec, rec.Kubeconfig, req.Namespace, req.Release)
		if out != "" {
			job.Log(out)
		}
		if err != nil {
			job.Fail(err.Error())
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error(), "output": out})
			return
		}
		job.Complete(nil, "")
		// Reconcile the cluster's DNS app hosts (prunes the removed app).
		s.onAppChanged(rec)
		s.dispatchEvent("app.uninstalled", "info",
			fmt.Sprintf("App %q uninstalled from cluster %q", req.Release, rec.Name), "",
			"uninstall", &rec,
			map[string]string{"appId": req.AppID, "release": req.Release, "namespace": req.Namespace})
		writeJSON(w, http.StatusOK, map[string]string{"status": "uninstalled", "output": out})
	case "manifest", "kustomize":
		deleted, err := s.appsMgr.UninstallManifestApp(ctx, rec, rec.Kubeconfig, req.AppID, req.Release)
		if err != nil {
			job.Fail(err.Error())
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "deleted": deleted})
			return
		}
		job.Complete(nil, "")
		// Reconcile the cluster's DNS app hosts (prunes the removed app).
		s.onAppChanged(rec)
		s.dispatchEvent("app.uninstalled", "info",
			fmt.Sprintf("App %q uninstalled from cluster %q", req.Release, rec.Name), "",
			"uninstall", &rec,
			map[string]string{"appId": req.AppID, "release": req.Release, "namespace": req.Namespace})
		writeJSON(w, http.StatusOK, map[string]any{"status": "uninstalled", "deleted": deleted})
	default:
		job.Fail("built-in component is managed during cluster provisioning")
		writeError(w, http.StatusBadRequest, fmt.Sprintf("built-in component %q is managed during cluster provisioning", target.Name))
	}
}
