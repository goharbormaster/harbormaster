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
	job.SetAppInfo(release, release)

	out, err := s.appsMgr.UninstallRelease(ctx, rec, rec.Kubeconfig, namespace, release)
	if out != "" {
		job.Log(out)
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
	job.SetAppInfo(req.AppID, req.Release)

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
