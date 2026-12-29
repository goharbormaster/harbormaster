package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/drydocks"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/proc"
	"github.com/goharbormaster/harbormaster/internal/provisioner"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

const defaultWorkflowTimeout = 20 * time.Minute

func (s *Server) runPowerJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, powerOn bool) {
	defer cancel()

	if rec.Platform == "existing" {
		job.Fail("Power operations need a drydock; existing VMs are user-managed and cannot be started/stopped by HarborMaster")
		return
	}

	connCfg := s.resolvePluginConn(&rec)
	d, err := s.newDrydock(ctx, rec.Platform, connCfg)
	if err != nil {
		job.Fail(fmt.Sprintf("Failed to initialize drydock: %v", err))
		return
	}
	job.SetCloser(d.Close)
	defer func() {
		job.SetCloser(nil)
		d.Close()
	}()

	if err := s.toggleClusterVMs(ctx, job, d, rec, powerOn); err != nil {
		job.Fail(err.Error())
		return
	}

	if powerOn {
		rec.Status = model.ClusterStatusRunning
		if rec.Kubeconfig != "" {
			rec.Status = model.ClusterStatusReady
		}
		job.Log("=== All cluster VMs powered on ===")
	} else {
		rec.Status = model.ClusterStatusStopped
		job.Log("=== All cluster VMs powered off ===")
	}

	_ = s.store.Upsert(ctx, rec)
	if powerOn {
		s.dispatchEvent("cluster.power-on", "info",
			fmt.Sprintf("Cluster %q powered on", rec.Name), "", "start", &rec, nil)
	} else {
		s.dispatchEvent("cluster.power-off", "warning",
			fmt.Sprintf("Cluster %q powered off", rec.Name), "", "stop", &rec, nil)
	}
	job.Complete(rec.Nodes, rec.Kubeconfig)
}

func (s *Server) toggleClusterVMs(ctx context.Context, job *jobs.Job, d *drydocks.Drydock, rec model.ClusterRecord, powerOn bool) error {
	targetState, skipLabel, stageVerb, logVerb, errVerb := model.PowerStateOff, "powered off", "Powering off", "Stopping", "stop"
	if powerOn {
		targetState, skipLabel, stageVerb, logVerb, errVerb = model.PowerStateOn, "powered on", "Powering on", "Starting", "start"
	}

	total := len(rec.Nodes)
	for i, node := range rec.Nodes {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("power operation canceled")
		}

		args := model.VMArgs{ClusterName: rec.Name, Name: node.Name}
		if state, _ := d.GetVMPowerState(args); state == targetState {
			job.Log(fmt.Sprintf("VM %s is already %s, skipping", node.Name, skipLabel))
			continue
		}

		pct := 15 + int(float64(i)/float64(total)*75)
		job.SetStage(pct, fmt.Sprintf("%s %s [%d/%d]...", stageVerb, node.Name, i+1, total))
		job.Log(fmt.Sprintf("%s VM %s...", logVerb, node.Name))

		var opErr error
		if powerOn {
			opErr = d.StartVM(args)
		} else {
			opErr = d.StopVM(args)
		}
		if opErr != nil {
			return fmt.Errorf("failed to %s VM %s: %w", errVerb, node.Name, opErr)
		}
	}
	return nil
}

// resolveDeployTarget determines which existing record a
// deploy/destroy request targets and stamps identity onto req:
//
//   - req.ClusterID set: that record (ErrNotFound when missing).
//   - else a unique cluster with the requested name: that record
//     (legacy redeploy-by-name behavior).
//   - else several with that name: ErrAmbiguousCluster.
//   - else no match: a new cluster — a fresh ID is generated onto
//     req now, before any VM creation, so job keying and the stored
//     record share one identity. (Node/VM names stay plain
//     "<cluster>-<role>-NN" — the ID is not embedded in them.)
//
// For existing targets the stored kubeconfig output is preserved
// when the request carries only defaults/the frontend default, so
// redeploys keep addressing the same files.
func (s *Server) resolveDeployTarget(ctx context.Context, req *api.DeployRequest) (model.ClusterRecord, bool, error) {
	preserveExistingNaming := func(rec model.ClusterRecord) {
		out := strings.TrimSpace(req.Cluster.Provision.KubeconfigOut)
		if (out == "" || out == rec.Name+".kubeconfig" || out == rec.Name+".yaml") && rec.Config.Provision.KubeconfigOut != "" {
			req.Cluster.Provision.KubeconfigOut = rec.Config.Provision.KubeconfigOut
		}
		// Bare names land in <dataDir>/kubeconfigs, never the
		// server working directory.
		req.Cluster.Provision.KubeconfigOut = s.kubeconfigWritePath(req.Cluster.Provision.KubeconfigOut)
	}

	if req.ClusterID != "" {
		rec, err := s.store.Get(ctx, req.ClusterID)
		if err != nil {
			return model.ClusterRecord{}, false, err
		}
		preserveExistingNaming(rec)
		return rec, true, nil
	}

	matches, err := s.store.GetByName(ctx, req.Cluster.ClusterName)
	if err != nil {
		return model.ClusterRecord{}, false, err
	}
	switch len(matches) {
	case 1:
		rec := matches[0]
		req.ClusterID = rec.ID
		preserveExistingNaming(rec)
		return rec, true, nil
	case 0:
		// new cluster: identity first, before VM creation
		id, err := model.GenerateClusterID()
		if err != nil {
			return model.ClusterRecord{}, false, err
		}
		req.ClusterID = id
		if out := strings.TrimSpace(req.Cluster.Provision.KubeconfigOut); out == "" || out == req.Cluster.ClusterName+".kubeconfig" || out == req.Cluster.ClusterName+".yaml" {
			// Per-record kubeconfig file name (internal storage, not
			// a node/VM name): the short ID keeps same-name clusters'
			// kubeconfigs from overwriting each other.
			req.Cluster.Provision.KubeconfigOut = req.Cluster.ClusterName + "-" + model.ShortClusterID(id) + ".yaml"
		}
		req.Cluster.Provision.KubeconfigOut = s.kubeconfigWritePath(req.Cluster.Provision.KubeconfigOut)
		return model.ClusterRecord{}, false, nil
	default:
		ids := make([]string, len(matches))
		for i, m := range matches {
			ids[i] = m.ID
		}
		return model.ClusterRecord{}, false, fmt.Errorf("%w: %q matches %d clusters (ids: %s); set clusterId to target one",
			storage.ErrAmbiguousCluster, req.Cluster.ClusterName, len(matches), strings.Join(ids, ", "))
	}
}

func (s *Server) startJob(ctx context.Context, action string, req api.DeployRequest, existing model.ClusterRecord, hasExisting bool) bool {
	clusterName := strings.TrimSpace(req.Cluster.ClusterName)
	initialLog := fmt.Sprintf("Starting %s for cluster %q...", action, clusterName)

	stage := "Initializing drydock plugin..."
	if len(req.ExistingNodes) > 0 || req.Platform == "existing" {
		stage = "Preparing existing nodes..."
	}
	job, ctx, cancel, ok := s.jobMgr.TryBeginForCluster(ctx,
		req.ClusterID,
		clusterName,
		action,
		5,
		stage,
		initialLog,
		defaultWorkflowTimeout,
	)
	if !ok {
		return false
	}

	go s.runWorkflow(ctx, cancel, job, action, req, existing, hasExisting)
	return true
}

func (s *Server) runWorkflow(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, action string, req api.DeployRequest, existing model.ClusterRecord, hasExisting bool) {
	defer cancel()

	// A deploy can carry an app set (from a blueprint): keep it on the
	// record so every deploy path installs it once the cluster is up.
	if action == "deploy" && len(req.Apps) > 0 && hasExisting {
		existing.BlueprintApps = req.Apps
		_ = s.store.Upsert(ctx, existing)
	}

	if action == "deploy" && len(req.ExistingNodes) > 0 {
		s.executeExistingDeployWorkflow(ctx, job, req, existing, hasExisting)
		return
	}
	if action == "deploy" && hasExisting && len(existing.Nodes) > 0 && !req.Force &&
		(existing.Status == model.ClusterStatusCleaned || existing.Platform == "existing") {
		s.deployOntoExistingNodes(ctx, job, existing, req.Cluster)
		return
	}
	if action == "destroy" && (req.Platform == "existing" || (hasExisting && existing.Platform == "existing")) {
		s.executeExistingDestroyWorkflow(ctx, job, existing, hasExisting, req.CleanNodes)
		return
	}

	d, err := s.newDrydock(ctx, req.Platform, req.PluginConn)
	if err != nil {
		job.Fail(fmt.Sprintf("Plugin initialization failed: %v", err))
		return
	}
	job.SetCloser(d.Close)
	defer func() {
		job.SetCloser(nil)
		d.Close()
	}()

	if action == "destroy" {
		s.executeDestroyWorkflow(ctx, job, d, existing, hasExisting, req.Cluster, req.CleanNodes)
		return
	}

	s.executeFullDeployWorkflow(ctx, job, d, existing, hasExisting, req)
}

func (s *Server) deployOntoExistingNodes(ctx context.Context, job *jobs.Job, existing model.ClusterRecord, cfg model.ClusterConfig) {
	nodes := existing.Nodes
	resolvedCfg, resolveErr := s.resolveConfig(ctx, cfg)
	if resolveErr != nil {
		job.Fail(fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	resolvedNodes, resolveErr := s.resolveNodes(ctx, nodes)
	if resolveErr != nil {
		job.Fail(fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	existing.Status = model.ClusterStatusProvisioning
	_ = s.store.Upsert(ctx, existing)

	job.SetStage(75, fmt.Sprintf("Reusing %d clean VMs, bootstrapping Kubernetes...", len(nodes)))
	job.Log(fmt.Sprintf("Skipping VM creation: reusing %d existing nodes for %q", len(nodes), existing.Name))

	if err := provisioner.DeployCluster(ctx, resolvedNodes, resolvedCfg, s.cfg.AppsDir); err != nil {
		existing.Status = model.ClusterStatusFailed
		_ = s.store.Upsert(ctx, existing)
		job.Fail(fmt.Sprintf("Kubernetes provisioning failed: %v", err))
		return
	}

	existing.Status = model.ClusterStatusReady
	existing.Kubeconfig = cfg.Provision.KubeconfigOut
	_ = s.store.Upsert(ctx, existing)

	s.installSelectedProvisionApps(ctx, job, existing)
	s.installBlueprintApps(ctx, job, &existing)
	job.Complete(nodes, existing.Kubeconfig)
}

// validateExistingNodes delegates to model.NormalizeExistingNodes
// (shared with HarborMaster-as-Code validation).
func validateExistingNodes(nodes []model.Node) ([]model.Node, error) {
	return model.NormalizeExistingNodes(nodes)
}

// existingNodeName generates "<cluster>-<cp|worker|lb>-NN" (+ domain)
// for an existing-VM node without a user-supplied name.
func existingNodeName(cfg model.ClusterConfig, role model.NodeRole, counters map[model.NodeRole]int) string {
	counters[role]++
	short := string(role)
	if role == model.NodeRoleControlPlane {
		short = "cp"
	}
	name := fmt.Sprintf("%s-%s-%02d", cfg.ClusterName, short, counters[role])
	if domain := strings.TrimSpace(cfg.ClusterDomain); domain != "" {
		name += "." + domain
	}
	return name
}

// executeExistingDeployWorkflow bootstraps Kubernetes on user-supplied
// existing VMs (no drydock involved). The record's platform is
// "existing"; failures keep the record (failed, nodes attached) so the
// cluster page can re-deploy onto the same nodes.
func (s *Server) executeExistingDeployWorkflow(ctx context.Context, job *jobs.Job, req api.DeployRequest, existing model.ClusterRecord, hasExisting bool) {
	cfg := req.Cluster
	counters := make(map[model.NodeRole]int)
	nodes := make([]model.Node, 0, len(req.ExistingNodes))
	for _, n := range req.ExistingNodes {
		node := n
		if strings.TrimSpace(node.Name) == "" {
			node.Name = existingNodeName(cfg, node.Role, counters)
		} else {
			// Keep per-role counters aligned for later generated names.
			counters[node.Role]++
		}
		nodes = append(nodes, node)
	}

	record := existing
	if !hasExisting {
		record = model.ClusterRecord{
			ID:         req.ClusterID,
			Name:       cfg.ClusterName,
			Domain:     cfg.ClusterDomain,
			CreatedAt:  time.Now(),
			Kubeconfig: cfg.Provision.KubeconfigOut,
			// Blueprint app set: installed after the deploy succeeds.
			BlueprintApps: req.Apps,
		}
	}
	record.Platform = "existing"
	record.Status = model.ClusterStatusProvisioning
	record.Config = cfg
	record.PluginConn = model.PluginConfig{}
	record.Nodes = nodes
	record.Kubeconfig = cfg.Provision.KubeconfigOut
	_ = s.store.Upsert(ctx, record)
	if !hasExisting {
		s.dispatchEvent("cluster.created", "info", fmt.Sprintf("Cluster %q created", record.Name), "", "deploy", &record, nil)
	}

	job.SetStage(25, "Preparing existing nodes...")
	for _, n := range nodes {
		job.Log(fmt.Sprintf("Using existing node %s (%s) -> %s", n.Name, n.Role, n.IP))
	}
	job.SetStage(60, "Bootstrapping Kubernetes cluster (kubeadm & CNI)...")
	job.Log("Bootstrapping Kubernetes cluster on existing VMs via SSH...")
	resolvedNodes, resolveErr := s.resolveNodes(ctx, nodes)
	if resolveErr != nil {
		s.markClusterFailed(ctx, job, record, nodes, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	resolvedCfg, resolveErr := s.resolveConfig(ctx, cfg)
	if resolveErr != nil {
		s.markClusterFailed(ctx, job, record, nodes, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	if err := provisioner.DeployCluster(ctx, resolvedNodes, resolvedCfg, s.cfg.AppsDir); err != nil {
		s.markClusterFailed(ctx, job, record, nodes, fmt.Sprintf("Kubernetes provisioning failed: %v", err))
		return
	}

	record.Status = model.ClusterStatusReady
	record.Nodes = nodes
	_ = s.store.Upsert(ctx, record)
	s.installSelectedProvisionApps(ctx, job, record)
	s.installBlueprintApps(ctx, job, &record)
	job.Complete(nodes, record.Kubeconfig)
}

// executeExistingDestroyWorkflow unregisters an existing-VM cluster:
// optionally kubeadm-reset its (user-managed, surviving) nodes first,
// then drop the record and kubeconfig. No drydock is involved.
func (s *Server) executeExistingDestroyWorkflow(ctx context.Context, job *jobs.Job, existing model.ClusterRecord, hasExisting bool, cleanNodes bool) {
	if !hasExisting {
		job.Fail("Cluster not found")
		return
	}
	existing.Status = model.ClusterStatusDestroying
	_ = s.store.Upsert(ctx, existing)

	if cleanNodes && len(existing.Nodes) > 0 {
		if err := s.cleanNodesKubernetes(ctx, job, existing, 5, 35, "Cleaning node"); err != nil {
			job.Fail(fmt.Sprintf("Node clean failed, destroy aborted (cluster still registered): %v", err))
			return
		}
		job.Log("All nodes cleaned; unregistering cluster...")
	} else {
		job.SetStage(40, "Unregistering cluster (nodes left as-is)...")
		job.Log(fmt.Sprintf("Unregistering existing-VM cluster %q (nodes are not cleaned)...", existing.Name))
	}

	if existing.Kubeconfig != "" {
		_ = os.Remove(existing.Kubeconfig)
	}
	_ = s.store.Delete(ctx, existing.ID)
	s.bumpClusterZoneSerial(ctx, existing)
	if s.barrelmen != nil {
		s.barrelmen.SetClusterScope(existing.ID, model.BarrelmanScopeConfig{})
	}
	s.forgetClusterHealth(existing.ID)
	s.dispatchEvent("cluster.deleted", "warning", fmt.Sprintf("Cluster %q deleted", existing.Name), "", "delete", &existing, nil)
	job.Complete(nil, "")
}

func (s *Server) executeDestroyWorkflow(ctx context.Context, job *jobs.Job, d *drydocks.Drydock, existing model.ClusterRecord, hasExisting bool, cfg model.ClusterConfig, cleanNodes bool) {
	job.SetStage(35, "Destroying virtual machines...")
	if hasExisting {
		existing.Status = model.ClusterStatusDestroying
		_ = s.store.Upsert(ctx, existing)
	}

	if cleanNodes && hasExisting && len(existing.Nodes) > 0 {
		if err := s.cleanNodesKubernetes(ctx, job, existing, 5, 25, "Cleaning node"); err != nil {
			job.Fail(fmt.Sprintf("Node clean failed, destroy aborted (VMs untouched): %v", err))
			return
		}
		job.SetStage(35, "Destroying virtual machines...")
	}

	job.Log(fmt.Sprintf("Destroying cluster VMs for %q...", cfg.ClusterName))
	if err := d.DeleteCluster(ctx, cfg); err != nil {
		job.Fail(fmt.Sprintf("Destroy failed: %v", err))
		return
	}

	if hasExisting {
		_ = s.store.Delete(ctx, existing.ID)
		s.bumpClusterZoneSerial(ctx, existing)
		if s.barrelmen != nil {
			s.barrelmen.SetClusterScope(existing.ID, model.BarrelmanScopeConfig{})
		}
		s.forgetClusterHealth(existing.ID)
		s.dispatchEvent("cluster.deleted", "warning", fmt.Sprintf("Cluster %q deleted", existing.Name), "", "delete", &existing, nil)
	}
	job.Complete(nil, "")
}

func (s *Server) executeFullDeployWorkflow(ctx context.Context, job *jobs.Job, d *drydocks.Drydock, existing model.ClusterRecord, hasExisting bool, req api.DeployRequest) {
	createdAt := time.Now()
	if hasExisting && !existing.CreatedAt.IsZero() {
		createdAt = existing.CreatedAt
	}

	// Identity is stamped by resolveDeployTarget before VM creation;
	// generate here only as a backstop for direct internal callers.
	if req.ClusterID == "" {
		if id, idErr := model.GenerateClusterID(); idErr == nil {
			req.ClusterID = id
		}
	}
	record := model.ClusterRecord{
		ID:         req.ClusterID,
		Name:       req.Cluster.ClusterName,
		Domain:     req.Cluster.ClusterDomain,
		Platform:   req.Platform,
		Status:     model.ClusterStatusProvisioning,
		CreatedAt:  createdAt,
		Config:     req.Cluster,
		PluginConn: req.PluginConn,
		// Blueprint app set: installed after the deploy succeeds.
		BlueprintApps: req.Apps,
	}
	_ = s.store.Upsert(ctx, record)
	if !hasExisting {
		s.dispatchEvent("cluster.created", "info", fmt.Sprintf("Cluster %q created", record.Name), "", "deploy", &record, nil)
	}

	job.SetStage(25, "Creating virtual machines...")
	job.Log("Provisioning virtual machines...")
	if err := s.resolveClusterConfigSecrets(ctx, &req.Cluster); err != nil {
		job.Fail(fmt.Sprintf("Failed to resolve plugin credentials: %v", err))
		return
	}
	if err := d.CreateCluster(ctx, req.Cluster, req.Force); err != nil {
		s.markClusterFailed(ctx, job, record, nil, fmt.Sprintf("VM creation failed: %v", err))
		return
	}

	job.SetStage(55, "Waiting for guest IPv4 addresses...")
	job.Log("Resolving guest IPv4 addresses...")
	nodes, err := CollectNodes(ctx, d, req.Cluster)
	if err != nil {
		s.markClusterFailed(ctx, job, record, nil, fmt.Sprintf("IP resolution failed: %v", err))
		return
	}
	for _, n := range nodes {
		job.Log(fmt.Sprintf("Resolved node %s (%s) -> %s", n.Name, n.Role, n.IP))
	}

	job.SetStage(75, "Bootstrapping Kubernetes cluster (kubeadm & CNI)...")
	job.Log("Bootstrapping Kubernetes cluster via SSH...")
	resolvedCfg, resolveErr := s.resolveConfig(ctx, req.Cluster)
	if resolveErr != nil {
		s.markClusterFailed(ctx, job, record, nodes, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	if err := provisioner.DeployCluster(ctx, nodes, resolvedCfg, s.cfg.AppsDir); err != nil {
		s.markClusterFailed(ctx, job, record, nodes, fmt.Sprintf("Kubernetes provisioning failed: %v", err))
		return
	}

	record.Status = model.ClusterStatusReady
	record.Nodes = nodes
	record.Kubeconfig = req.Cluster.Provision.KubeconfigOut
	_ = s.store.Upsert(ctx, record)

	s.installSelectedProvisionApps(ctx, job, record)
	s.installBlueprintApps(ctx, job, &record)

	// Node-as-Pod representation for autoscaler-enabled clusters
	// (best-effort: the reconciler re-syncs every tick regardless).
	if record.Config.NodeAutoscaler.Enabled {
		s.syncNodePlaceholders(ctx, record)
	}

	job.Complete(nodes, record.Kubeconfig)
}

func (s *Server) markClusterFailed(ctx context.Context, job *jobs.Job, rec model.ClusterRecord, nodes []model.Node, errMsg string) {
	rec.Status = model.ClusterStatusFailed
	if len(nodes) > 0 {
		rec.Nodes = nodes
	}
	_ = s.store.Upsert(ctx, rec)
	job.Fail(errMsg)
}

// provisionAppTarget resolves one provisioning-selected catalog app
// (GPU device plugin or CSI storage driver) to a kubeconfig path plus
// install request (ok=false when none is set).
func provisionAppTarget(rec model.ClusterRecord, id string, fields map[string]string, values string) (kubeconfig string, req apps.InstallRequest, ok bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", apps.InstallRequest{}, false
	}
	kubeconfig = rec.Kubeconfig
	if kubeconfig == "" {
		kubeconfig = rec.Config.Provision.KubeconfigOut
	}
	return kubeconfig, apps.InstallRequest{
		AppID:      id,
		Cluster:    rec.Name,
		Fields:     fields,
		ValuesYAML: values,
	}, true
}

// csiInstallTarget resolves the cluster's selected CSI storage driver to
// a kubeconfig path plus install request (ok=false when none is set).
func csiInstallTarget(rec model.ClusterRecord) (kubeconfig string, req apps.InstallRequest, ok bool) {
	cfg := rec.Config.Provision
	return provisionAppTarget(rec, cfg.CSI, cfg.CSIFields, cfg.CSIValues)
}

// gpuInstallTarget resolves the cluster's selected GPU device plugin to
// a kubeconfig path plus install request (ok=false when none is set).
func gpuInstallTarget(rec model.ClusterRecord) (kubeconfig string, req apps.InstallRequest, ok bool) {
	cfg := rec.Config.Provision
	return provisionAppTarget(rec, cfg.GPU, cfg.GPUFields, cfg.GPUValues)
}

// installSelectedProvisionApps installs the GPU device plugin and CSI
// storage driver chosen in the cluster's provisioning config through
// the app manager, once Kubernetes is up.
func (s *Server) installSelectedProvisionApps(ctx context.Context, job *jobs.Job, rec model.ClusterRecord) {
	s.installProvisionApp(ctx, job, rec, "GPU device plugin", gpuInstallTarget)
	s.installProvisionApp(ctx, job, rec, "CSI storage driver", csiInstallTarget)
}

// installProvisionApp installs one provisioning-selected app (Helm or a
// builtin installScript). A failure is logged as a warning: the cluster
// is usable and the app can be installed later from the Apps tab.
func (s *Server) installProvisionApp(ctx context.Context, job *jobs.Job, rec model.ClusterRecord, kind string, target func(model.ClusterRecord) (string, apps.InstallRequest, bool)) {
	kubeconfig, req, ok := target(rec)
	if !ok {
		return
	}
	if strings.TrimSpace(kubeconfig) == "" {
		job.Log(fmt.Sprintf("WARNING: %s %q selected but no kubeconfig is available; install it from the Apps tab", kind, req.AppID))
		return
	}
	if s.appsMgr == nil {
		job.Log(fmt.Sprintf("WARNING: app manager unavailable; install %s %q from the Apps tab", kind, req.AppID))
		return
	}
	job.Log(fmt.Sprintf("Installing %s %q...", kind, req.AppID))
	app, err := s.appsMgr.FindAppByID(req.AppID)
	if err != nil {
		job.Log(fmt.Sprintf("WARNING: %s %q is not in the catalog; skipping", kind, req.AppID))
		return
	}
	if app.BuiltIn && strings.TrimSpace(app.InstallScript) != "" {
		// Manifest-style builtin app: the catalog script runs on the
		// server with KUBECONFIG pointing at the new cluster (kubectl is
		// part of the runtime image). Only builtin apps may execute here;
		// repository-supplied apps are untrusted code.
		cmd := exec.CommandContext(ctx, "sh", "-c", app.InstallScript)
		proc.Hide(cmd)
		cmd.Env = append(os.Environ(), "KUBECONFIG="+kubeconfig)
		out, runErr := cmd.CombinedOutput()
		if trimmed := strings.TrimSpace(string(out)); trimmed != "" {
			job.Log(trimmed)
		}
		if runErr != nil {
			job.Log(fmt.Sprintf("WARNING: %s install failed (install it later from the Apps tab): %v", kind, runErr))
			return
		}
		job.Log(fmt.Sprintf("%s %q installed", kind, req.AppID))
		return
	}
	if err := s.appsMgr.InstallAppStream(ctx, kubeconfig, req, rec, job.Log); err != nil {
		job.Log(fmt.Sprintf("WARNING: %s install failed (install it later from the Apps tab): %v", kind, err))
		return
	}
	job.Log(fmt.Sprintf("%s %q installed", kind, req.AppID))
}

// installBlueprintApps installs the app set carried from a blueprint once
// the cluster is up, then clears the successful entries from the record.
// A failure is a warning (the app can be installed from the Apps tab) and
// stays on the record for the next deploy attempt.
func (s *Server) installBlueprintApps(ctx context.Context, job *jobs.Job, rec *model.ClusterRecord) {
	if rec == nil || len(rec.BlueprintApps) == 0 {
		return
	}
	kubeconfig := rec.Kubeconfig
	if kubeconfig == "" {
		kubeconfig = rec.Config.Provision.KubeconfigOut
	}
	if strings.TrimSpace(kubeconfig) == "" || s.appsMgr == nil {
		job.Log("WARNING: blueprint apps pending but the cluster kubeconfig or app manager is unavailable; install them from the Apps tab")
		return
	}
	job.Log(fmt.Sprintf("Installing %d app(s) from the blueprint...", len(rec.BlueprintApps)))
	var remaining []model.AppBlueprint
	for _, app := range rec.BlueprintApps {
		req := apps.InstallRequest{
			AppID:      app.AppID,
			Cluster:    rec.Name,
			Fields:     app.Fields,
			ValuesYAML: app.ValuesYAML,
		}
		if err := s.appsMgr.InstallAppStream(ctx, kubeconfig, req, *rec, job.Log); err != nil {
			job.Log(fmt.Sprintf("WARNING: blueprint app %q failed to install (install it from the Apps tab): %v", app.AppID, err))
			remaining = append(remaining, app)
			continue
		}
		job.Log(fmt.Sprintf("Installed blueprint app %q", app.AppID))
	}
	rec.BlueprintApps = remaining
	_ = s.store.Upsert(ctx, *rec)
}

func (s *Server) runCleanJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord) {
	defer cancel()

	if err := s.cleanNodesKubernetes(ctx, job, rec, 10, 80, "Cleaning node"); err != nil {
		job.Fail(err.Error())
		return
	}

	if rec.Kubeconfig != "" {
		_ = os.Remove(rec.Kubeconfig)
	}

	rec.Status = model.ClusterStatusCleaned
	rec.Kubeconfig = ""
	if err := s.store.Upsert(ctx, rec); err != nil {
		job.Fail(fmt.Sprintf("Failed to save cleaned cluster state: %v", err))
		return
	}

	job.Log("=== All cluster nodes cleaned successfully ===")
	job.Complete(rec.Nodes, "")
}

func (s *Server) runReconfigureJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord) {
	defer cancel()

	if len(rec.Nodes) == 0 {
		s.runWorkflow(ctx, cancel, job, "deploy", api.DeployRequest{
			Platform:   rec.Platform,
			PluginConn: rec.PluginConn,
			Cluster:    rec.Config,
			Force:      false,
			ClusterID:  rec.ID,
		}, rec, true)
		return
	}

	if err := s.cleanNodesKubernetes(ctx, job, rec, 10, 30, "Resetting old K8s state on"); err != nil {
		job.Fail(err.Error())
		return
	}

	rec.Config.Provision.KubeconfigOut = s.kubeconfigWritePath(rec.Config.Provision.KubeconfigOut)
	resolvedRec, resolveErr := s.resolveRecord(ctx, rec)
	if resolveErr != nil {
		job.Fail(fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	job.SetStage(45, fmt.Sprintf("Deploying Kubernetes %s with %s CNI...", rec.Config.Provision.KubernetesVersion, rec.Config.Provision.CNI))
	if err := provisioner.DeployCluster(ctx, resolvedRec.Nodes, resolvedRec.Config, s.cfg.AppsDir); err != nil {
		s.markClusterFailed(ctx, job, rec, nil, fmt.Sprintf("Re-deploy failed: %v", err))
		return
	}

	rec.Status = model.ClusterStatusReady
	rec.Kubeconfig = rec.Config.Provision.KubeconfigOut
	_ = s.store.Upsert(ctx, rec)
	s.installSelectedProvisionApps(ctx, job, rec)
	s.installBlueprintApps(ctx, job, &rec)
	job.Complete(rec.Nodes, rec.Kubeconfig)
}

func (s *Server) cleanNodesKubernetes(ctx context.Context, job *jobs.Job, rec model.ClusterRecord, startPct, spanPct int, stagePrefix string) error {
	resolvedRec, resolveErr := s.resolveRecord(ctx, rec)
	if resolveErr != nil {
		return fmt.Errorf("SSH credential resolution failed: %w", resolveErr)
	}
	rec = resolvedRec
	total := len(rec.Nodes)
	for i, node := range rec.Nodes {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("operation canceled")
		}
		pct := startPct + int(float64(i)/float64(total)*float64(spanPct))
		job.SetStage(pct, fmt.Sprintf("%s %s (%s) [%d/%d]...", stagePrefix, node.Name, node.IP, i+1, total))
		job.Log(fmt.Sprintf("Running kubeadm reset & cleanup on %s (%s)...", node.Name, node.IP))

		if err := provisioner.CleanKubernetesNode(ctx, node, rec.Config.Provision); err != nil {
			return fmt.Errorf("failed to clean node %s: %w", node.Name, err)
		}
	}
	return nil
}

// resolvePluginConn returns the connection config stored on the cluster
// record. (A previous version silently mutated and re-saved the record
// from read paths when Conn lacked baseURL; that hid configuration errors
// and raced with running jobs, so plugin Init now surfaces them.)
func (s *Server) resolvePluginConn(rec *model.ClusterRecord) model.PluginConfig {
	return rec.PluginConn
}

func (s *Server) WrapLogger(base slog.Handler) slog.Handler {
	return &multiHandler{
		base:   base,
		server: s,
	}
}
