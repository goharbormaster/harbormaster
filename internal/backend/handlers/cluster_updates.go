package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/pluto"
	"github.com/goharbormaster/harbormaster/internal/provisioner"
)

const (
	updatesOverviewTimeout = 60 * time.Second
	plutoScanTimeout       = 6 * time.Minute
	k8sUpgradeTimeout      = 45 * time.Minute
	liveVersionTimeout     = 10 * time.Second
)

// clusterUpdatesOverview is the Update-tab payload: current
// Kubernetes version, per-app update availability, and Pluto
// binary status.
type clusterUpdatesOverview struct {
	ClusterID string `json:"clusterId"`
	Platform  string `json:"platform"`
	External  bool   `json:"external"`
	K8s       struct {
		CurrentVersion   string `json:"currentVersion"`
		StoredVersion    string `json:"storedVersion"`
		UpgradeSupported bool   `json:"upgradeSupported"`
		NodeCount        int    `json:"nodeCount"`
	} `json:"k8s"`
	Apps  []apps.AppUpdate `json:"apps"`
	Pluto struct {
		Available bool   `json:"available"`
		Version   string `json:"version,omitempty"`
		Source    string `json:"source,omitempty"`
	} `json:"pluto"`
}

func (s *Server) HandleClusterUpdatesOverview(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), updatesOverviewTimeout)
	defer cancel()

	updates, err := s.appsMgr.ListAppUpdates(ctx, rec, rec.Kubeconfig)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	stored := rec.Config.Provision.KubernetesVersion
	current := s.liveK8sVersion(ctx, rec)
	if current == "" {
		current = stored
	}
	external := rec.Platform == "external"

	var out clusterUpdatesOverview
	out.ClusterID = rec.ID
	out.Platform = rec.Platform
	out.External = external
	out.K8s.CurrentVersion = current
	out.K8s.StoredVersion = stored
	out.K8s.UpgradeSupported = !external && len(rec.Nodes) > 0
	out.K8s.NodeCount = len(rec.Nodes)
	out.Apps = updates
	if out.Apps == nil {
		out.Apps = []apps.AppUpdate{}
	}
	out.Pluto.Available, out.Pluto.Version, out.Pluto.Source = s.appsMgr.PlutoBinaryInfo()

	writeJSON(w, http.StatusOK, out)
}

// liveK8sVersion returns the apiserver's version for an inspectable
// cluster, or "" when it cannot be determined quickly.
func (s *Server) liveK8sVersion(ctx context.Context, rec model.ClusterRecord) string {
	if !model.IsInspectable(rec.Status) || rec.Kubeconfig == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, liveVersionTimeout)
	defer cancel()
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, liveVersionTimeout)
	if err != nil {
		return ""
	}
	version, err := client.ClusterClient.Discovery().ServerVersion()
	if err != nil {
		return ""
	}
	return version.GitVersion
}

type plutoScanRequest struct {
	TargetVersion string `json:"targetVersion"`
}

func (s *Server) HandlePlutoScan(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req plutoScanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	target, err := pluto.NormalizeTargetVersion(req.TargetVersion)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), plutoScanTimeout)
	defer cancel()
	res, err := s.appsMgr.PlutoScan(ctx, rec, rec.Kubeconfig, target)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	plutoSeverity := "info"
	if len(res.Items) > 0 {
		plutoSeverity = "warning"
	}
	s.dispatchEvent("pluto.scan-completed", plutoSeverity,
		fmt.Sprintf("Pluto scan completed for cluster %q", rec.Name),
		fmt.Sprintf("%d deprecated resource(s) for Kubernetes %s.", len(res.Items), target),
		"pluto-scan", &rec,
		map[string]string{"targetVersion": target, "findings": fmt.Sprintf("%d", len(res.Items))})
	writeJSON(w, http.StatusOK, res)
}

type updateAppRequest struct {
	AppID     string `json:"appId"`
	Release   string `json:"release"`
	Namespace string `json:"namespace"`
}

func (s *Server) HandleUpdateClusterApp(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req updateAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	req.AppID = strings.TrimSpace(req.AppID)
	req.Release = strings.TrimSpace(req.Release)
	req.Namespace = strings.TrimSpace(req.Namespace)
	if req.AppID == "" || req.Release == "" {
		writeError(w, http.StatusBadRequest, "appId and release are required")
		return
	}

	target, err := s.appsMgr.FindAppByID(req.AppID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	switch target.Type {
	case apps.AppTypeHelm, apps.AppTypeManifest, apps.AppTypeKustomize:
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("built-in component %q cannot be updated like an app", target.Name))
		return
	}

	installReq := apps.InstallRequest{
		AppID:     req.AppID,
		Cluster:   rec.ID,
		Namespace: req.Namespace,
		Release:   req.Release,
		// An update re-applies exactly this app; dependency
		// auto-install is an install-time concern.
		Force: true,
	}
	if err := s.appsMgr.StartAsyncUpdate(r.Context(), rec.Kubeconfig, installReq, rec); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "update-started"})
}

type k8sUpgradeRequest struct {
	TargetVersion string `json:"targetVersion"`
}

func (s *Server) HandleUpgradeClusterK8s(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	var req k8sUpgradeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	target := strings.TrimSpace(req.TargetVersion)
	if target == "" {
		writeError(w, http.StatusBadRequest, "targetVersion is required")
		return
	}
	if rec.Platform == "external" {
		writeError(w, http.StatusBadRequest, "External clusters cannot be upgraded in place (no SSH-managed nodes); upgrade the external control plane and re-import if needed")
		return
	}
	if len(rec.Nodes) == 0 {
		writeError(w, http.StatusBadRequest, "Cluster has no nodes to upgrade")
		return
	}

	current := s.liveK8sVersion(r.Context(), rec)
	if current == "" {
		current = rec.Config.Provision.KubernetesVersion
	}
	if err := provisioner.ValidateK8sUpgradeTarget(current, target); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maj, min, _, _ := model.ParseKubernetesVersion(target)
	targetMinor := fmt.Sprintf("v%d.%d", maj, min)

	job, jobCtx, cancel, started := s.jobMgr.TryBeginForCluster(r.Context(),
		rec.ID,
		rec.Name,
		"k8s-upgrade",
		5,
		fmt.Sprintf("Upgrading Kubernetes to %s...", targetMinor),
		fmt.Sprintf("Starting Kubernetes upgrade of cluster %q from %s to %s...", rec.Name, current, targetMinor),
		k8sUpgradeTimeout,
	)
	if !started {
		cur := s.jobMgr.Snapshot(rec.ID)
		name := cur.AppName
		if name == "" {
			name = cur.Action
		}
		writeError(w, http.StatusConflict, fmt.Sprintf("another operation (%s) is already running on this cluster", name))
		return
	}
	go s.runK8sUpgradeJob(jobCtx, cancel, job, rec, targetMinor)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "upgrade-started", "targetVersion": targetMinor})
}

func (s *Server) runK8sUpgradeJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, targetMinor string) {
	defer cancel()
	job.SetStage(15, fmt.Sprintf("Upgrading kubeadm packages to %s...", targetMinor))
	resolvedRec, resolveErr := s.resolveRecord(ctx, rec)
	if resolveErr != nil {
		job.Fail(fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	if err := provisioner.UpgradeCluster(ctx, resolvedRec.Nodes, resolvedRec.Config.Provision, targetMinor, job.Log); err != nil {
		job.Fail(fmt.Sprintf("Kubernetes upgrade failed: %v", err))
		return
	}

	rec.Config.Provision.KubernetesVersion = targetMinor
	rec.Status = model.ClusterStatusReady
	_ = s.store.Upsert(ctx, rec)
	job.SetStage(95, "Upgrade complete — saving cluster config...")
	job.Complete(rec.Nodes, rec.Kubeconfig)
}
