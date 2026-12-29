package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/provisioner"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var errLastControlPlane = errors.New("cannot delete the last control-plane node")

// AddNodeRequest is the payload for POST /api/clusters/{name}/nodes.
// Zero fields fall back to the cluster's configured pool defaults.
type AddNodeRequest struct {
	Role     string          `json:"role"` // worker | control-plane | lb
	CPU      int             `json:"cpu"`
	RAM      int             `json:"ram"` // MB
	Disks    []model.Disk    `json:"disks"`
	Networks []model.Network `json:"networks"`
	Template string          `json:"template"`
	Force    bool            `json:"force"`
}

type bulkDeleteNodesRequest struct {
	Nodes []string `json:"nodes"`
}

func poolForRole(rec model.ClusterRecord, role model.NodeRole) model.NodePoolConfig {
	switch role {
	case model.NodeRoleControlPlane:
		return rec.Config.ControlPlane
	case model.NodeRoleLB:
		return rec.Config.LB
	default:
		return rec.Config.Worker
	}
}

// nextNodeName returns the first free generated name for the role
// (e.g. demo-worker-03.k8s.local), honoring names already in the store.
func nextNodeName(rec model.ClusterRecord, role model.NodeRole) string {
	existing := make(map[string]bool, len(rec.Nodes))
	for _, n := range rec.Nodes {
		existing[n.Name] = true
	}
	for idx := 1; ; idx++ {
		names := k8s.GenerateNodeNames(rec.Name, string(role), rec.Config.ClusterDomain, idx)
		candidate := names[idx-1]
		if !existing[candidate] {
			return candidate
		}
	}
}

func resolveAddNodeConfig(rec model.ClusterRecord, req AddNodeRequest) (cpu, ram int, disks []model.Disk, networks []model.Network, template string, err error) {
	pool := poolForRole(rec, model.NodeRole(req.Role))
	cpu = req.CPU
	if cpu == 0 {
		cpu = pool.VMConfig.CPU
	}
	if cpu == 0 {
		cpu = 2
	}
	if cpu < 1 {
		return 0, 0, nil, nil, "", fmt.Errorf("cpu must be at least 1")
	}
	ram = req.RAM
	if ram == 0 {
		ram = pool.VMConfig.RAM
	}
	if ram == 0 {
		ram = 2048
	}
	if ram < 256 {
		return 0, 0, nil, nil, "", fmt.Errorf("ram must be at least 256 MB")
	}
	// nil Disks means "use pool defaults"; an explicit empty list
	// (all disk fields removed in the UI) means no extra disks.
	disks = req.Disks
	if disks == nil {
		disks = pool.VMConfig.Disks
	}
	networks = req.Networks
	if len(networks) == 0 {
		networks = pool.VMConfig.Networks
	}
	template = strings.TrimSpace(req.Template)
	if template == "" {
		template = pool.VMConfig.Template
	}
	return cpu, ram, disks, networks, template, nil
}

// countVMWorkers counts scalable worker nodes: bare-metal workers
// are fixed physical capacity and excluded from autoscaler bounds.
func countVMWorkers(rec model.ClusterRecord) int {
	n := 0
	for _, node := range rec.Nodes {
		if node.Role == model.NodeRoleWorker && node.Origin != model.NodeOriginBareMetal {
			n++
		}
	}
	return n
}

func countRole(rec model.ClusterRecord, role model.NodeRole) int {
	n := 0
	for _, node := range rec.Nodes {
		if node.Role == role {
			n++
		}
	}
	return n
}

// --- Add node ---

func (s *Server) HandleAddNode(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	if rec.Platform == "external" {
		writeError(w, http.StatusBadRequest, "Cannot add nodes to an imported external cluster")
		return
	}
	if rec.Platform == "existing" {
		writeError(w, http.StatusBadRequest, "Cannot add VMs to a cluster on existing nodes (no drydock); add the machine manually, then join it from a shell, or add a bare-metal host")
		return
	}

	var req AddNodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	role := model.NodeRole(strings.TrimSpace(req.Role))
	switch role {
	case model.NodeRoleWorker, model.NodeRoleControlPlane, model.NodeRoleLB:
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid role %q: expected worker, control-plane, or lb", req.Role))
		return
	}
	cpu, ram, disks, networks, template, err := resolveAddNodeConfig(rec, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	nodeName := nextNodeName(rec, role)

	addReq := AddNodeRequest{Role: string(role), CPU: cpu, RAM: ram, Disks: disks, Networks: networks, Template: template, Force: req.Force}
	if !s.launchAddNodeJob(r.Context(), rec, nodeName, addReq) {
		writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "adding-node", "node": nodeName})
}

// launchAddNodeJob starts the add-node job for an already-resolved
// request (shared by the HTTP handler and the node autoscaler).
// It reports false when the cluster already has a running job.
func (s *Server) launchAddNodeJob(ctx context.Context, rec model.ClusterRecord, nodeName string, req AddNodeRequest) bool {
	job, jobCtx, cancel, started := s.tryBeginClusterJob(ctx,
		rec,
		"add-node",
		5,
		fmt.Sprintf("Adding %s node %s...", req.Role, nodeName),
		fmt.Sprintf("=== Adding %s node %q to cluster %q ===", req.Role, nodeName, rec.Name),
		defaultWorkflowTimeout,
	)
	if !started {
		return false
	}
	go s.runAddNodeJob(jobCtx, cancel, job, rec, nodeName, req)
	return true
}

func (s *Server) runAddNodeJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, nodeName string, req AddNodeRequest) {
	defer cancel()

	connCfg := s.resolvePluginConn(&rec)
	d, err := s.newDrydock(ctx, rec.Platform, connCfg)
	if err != nil {
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("Failed to initialize drydock: %v", err))
		return
	}
	job.SetCloser(d.Close)
	defer func() {
		job.SetCloser(nil)
		d.Close()
	}()

	role := model.NodeRole(req.Role)
	job.SetStage(25, fmt.Sprintf("Creating VM %s...", nodeName))
	job.Log(fmt.Sprintf("Creating VM %s (%s, %d CPU, %d MB RAM)...", nodeName, role, req.CPU, req.RAM))
	args := model.CreateVMArgs{
		VMArgs:   model.VMArgs{ClusterName: rec.Name, Name: nodeName},
		CPU:      req.CPU,
		RAM:      req.RAM,
		Disks:    req.Disks,
		Networks: req.Networks,
		Template: req.Template,
		Force:    req.Force,
	}
	// A worker added to a GPU pool gets the pool's GPU request, so the VM
	// actually has the accelerators its join labels/taints advertise.
	// Clone: secret resolution below must not rewrite the stored config.
	if role == model.NodeRoleWorker {
		if g := poolForRole(rec, role).VMConfig.GPU; g != nil {
			gpu := *g
			args.GPU = &gpu
		}
	}
	if err := s.resolveNodeConfigSecrets(ctx, args.Networks, args.Disks); err != nil {
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("Failed to resolve plugin credentials: %v", err))
		return
	}
	if args.GPU != nil && s.quartermaster != nil {
		resolved, err := s.quartermaster.ResolveMap(ctx, args.GPU.Device)
		if err != nil {
			s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("Failed to resolve plugin credentials: %v", err))
			return
		}
		args.GPU.Device = resolved
	}
	if err := d.CreateVM(args); err != nil {
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("VM creation failed for %s: %v", nodeName, err))
		return
	}

	job.SetStage(55, fmt.Sprintf("Resolving IP for %s...", nodeName))
	ip, err := d.GetVMIP(model.VMArgs{ClusterName: rec.Name, Name: nodeName})
	if err != nil {
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("IP resolution failed for %s: %v", nodeName, err))
		return
	}
	newNode := model.Node{Name: nodeName, IP: strings.TrimSpace(ip), Role: role}
	allNodes := append(append([]model.Node(nil), rec.Nodes...), newNode)
	resolved, err := d.EnsureUniqueNodeIPs(ctx, rec.Name, allNodes, rec.Config.Provision)
	if err != nil {
		s.markClusterFailed(ctx, job, rec, allNodes, fmt.Sprintf("Node IP deconfliction failed for %s: %v", nodeName, err))
		return
	}
	for _, n := range resolved {
		if n.Name == nodeName {
			newNode = n
		}
	}

	if role != model.NodeRoleLB {
		job.SetStage(75, fmt.Sprintf("Joining %s to cluster...", nodeName))
		job.Log(fmt.Sprintf("Joining node %s (%s) via kubeadm...", newNode.Name, newNode.IP))
		resolvedNodeList, resolveErr := s.resolveNodes(ctx, []model.Node{newNode})
		if resolveErr != nil {
			failedRec := rec
			failedRec.Nodes = resolved
			s.markClusterFailed(ctx, job, failedRec, resolved, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
			return
		}
		resolvedCfg, resolveErr := s.resolveConfig(ctx, rec.Config)
		if resolveErr != nil {
			failedRec := rec
			failedRec.Nodes = resolved
			s.markClusterFailed(ctx, job, failedRec, resolved, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
			return
		}
		if err := provisioner.JoinNodeToCluster(ctx, rec.Nodes, resolvedNodeList[0], resolvedCfg, s.cfg.AppsDir); err != nil {
			failedRec := rec
			failedRec.Nodes = resolved
			s.markClusterFailed(ctx, job, failedRec, resolved, fmt.Sprintf("Joining node %s failed: %v", nodeName, err))
			return
		}
	} else {
		job.Log(fmt.Sprintf("LB node %s (%s) created (no Kubernetes join for load-balancer nodes)", newNode.Name, newNode.IP))
	}

	rec.Nodes = resolved
	if rec.Kubeconfig != "" {
		rec.Status = model.ClusterStatusReady
	}
	if err := s.store.Upsert(ctx, rec); err != nil {
		job.Fail(fmt.Sprintf("Node %s was created and joined but saving cluster state failed: %v", nodeName, err))
		return
	}
	// Node-as-Pod representation: make sure this node has its
	// placeholder Pod (the autoscaler may have created it already).
	if rec.Config.NodeAutoscaler.Enabled {
		s.ensureNodePlaceholderBestEffort(ctx, rec, newNode)
	}
	s.dispatchEvent("node.added", "info",
		fmt.Sprintf("Node %q added to cluster %q", newNode.Name, rec.Name), newNode.IP,
		"create", &rec, map[string]string{"node": newNode.Name, "role": string(role)})
	job.Log(fmt.Sprintf("=== Node %s (%s) added successfully ===", newNode.Name, newNode.IP))
	job.Complete(rec.Nodes, rec.Kubeconfig)
}

// --- Delete node(s) (VM deletion via drydock) ---

func (s *Server) HandleDeleteNode(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	nodeName := strings.TrimSpace(r.PathValue("node"))
	s.startDeleteNodesJob(r.Context(), w, rec, []string{nodeName})
}

func (s *Server) HandleBulkDeleteNodes(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	var req bulkDeleteNodesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	s.startDeleteNodesJob(r.Context(), w, rec, req.Nodes)
}

// startDeleteNodesJob validates targets and launches the deletion job.
func (s *Server) startDeleteNodesJob(ctx context.Context, w http.ResponseWriter, rec model.ClusterRecord, rawNames []string) {
	if rec.Platform == "external" {
		writeError(w, http.StatusBadRequest, "Cannot delete VMs of an imported external cluster")
		return
	}
	names, status, errMsg := validateDeleteTargets(rec, rawNames)
	if errMsg != "" {
		writeError(w, status, errMsg)
		return
	}

	if !s.beginDeleteNodesJob(ctx, rec, names) {
		writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "removing-nodes", "nodes": strings.Join(names, ",")})
}

// beginDeleteNodesJob starts the delete-nodes job (shared by the HTTP
// handlers and the node autoscaler). False when a job is running.
func (s *Server) beginDeleteNodesJob(ctx context.Context, rec model.ClusterRecord, names []string) bool {
	job, jobCtx, cancel, started := s.tryBeginClusterJob(ctx,
		rec,
		"remove-node",
		10,
		fmt.Sprintf("Deleting %d node VM(s)...", len(names)),
		fmt.Sprintf("=== Deleting %d node VM(s) from cluster %q: %s ===", len(names), rec.Name, strings.Join(names, ", ")),
		defaultWorkflowTimeout,
	)
	if !started {
		return false
	}
	go s.runDeleteNodesJob(jobCtx, cancel, job, rec, names)
	return true
}

func validateDeleteTargets(rec model.ClusterRecord, rawNames []string) ([]string, int, string) {
	seen := make(map[string]bool)
	var names []string
	for _, raw := range rawNames {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, http.StatusBadRequest, "no nodes specified"
	}
	byName := make(map[string]model.Node, len(rec.Nodes))
	for _, n := range rec.Nodes {
		byName[n.Name] = n
	}
	selectedCP := 0
	for _, name := range names {
		node, ok := byName[name]
		if !ok {
			return nil, http.StatusNotFound, fmt.Sprintf("node %q not found in cluster %q", name, rec.Name)
		}
		if node.Role == model.NodeRoleControlPlane {
			selectedCP++
		}
	}
	if selectedCP > 0 && countRole(rec, model.NodeRoleControlPlane)-selectedCP < 1 {
		return nil, http.StatusBadRequest, errLastControlPlane.Error()
	}
	return names, 0, ""
}

func (s *Server) runDeleteNodesJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, names []string) {
	defer cancel()

	remaining := append([]model.Node(nil), rec.Nodes...)
	for i, nodeName := range names {
		var node model.Node
		for _, n := range remaining {
			if n.Name == nodeName {
				node = n
				break
			}
		}
		job.SetStage(10+int(float64(i)/float64(len(names))*80), fmt.Sprintf("Deleting node %s [%d/%d]...", nodeName, i+1, len(names)))
		job.Log(fmt.Sprintf("Deleting node %s (%s, %s)...", nodeName, node.Role, node.IP))

		if node.Role != model.NodeRoleLB {
			s.drainAndDeleteK8sNode(ctx, rec, nodeName)
		}
		if node.Origin == model.NodeOriginBareMetal {
			// Physical host: clean Kubernetes over SSH and return it
			// to the free pool. Cleanup failures mark the host
			// "error" in the inventory but do not block removal.
			if err := s.releaseBaremetalNode(ctx, job, rec, node); err != nil {
				job.Log(fmt.Sprintf("WARNING: cleaning bare-metal host for %s failed: %v (host flagged in inventory)", nodeName, err))
			}
		} else if rec.Platform == "existing" {
			// User-managed VM: reset Kubernetes over SSH and keep the
			// machine itself. Cleanup failures warn but do not block
			// removing the node from the cluster record.
			job.Log(fmt.Sprintf("Existing VM: resetting Kubernetes on %s (%s); the machine itself is kept", node.Name, node.IP))
			if err := provisioner.CleanKubernetesNode(ctx, node, rec.Config.Provision); err != nil {
				job.Log(fmt.Sprintf("WARNING: kubeadm reset on %s failed: %v (node removed from cluster record anyway)", node.Name, err))
			}
		} else if err := s.deleteVMViaDrydock(ctx, rec, nodeName); err != nil {
			failedRec := rec
			failedRec.Nodes = remaining
			s.markClusterFailed(ctx, job, failedRec, remaining, fmt.Sprintf("Failed to delete VM %s: %v", nodeName, err))
			return
		}

		if rec.Config.NodeAutoscaler.Enabled {
			s.deleteNodePlaceholderBestEffort(ctx, rec, nodeName)
		}

		filtered := make([]model.Node, 0, len(remaining)-1)
		for _, n := range remaining {
			if n.Name != nodeName {
				filtered = append(filtered, n)
			}
		}
		remaining = filtered
		progress := rec
		progress.Nodes = remaining
		_ = s.store.Upsert(ctx, progress)
	}

	job.Log("=== Node VM(s) deleted successfully ===")
	job.Complete(remaining, rec.Kubeconfig)
}

// drainAndDeleteK8sNode best-effort drains pods and removes the Kubernetes
// Node object. Failures are logged (the VM deletion intent stands — the
// cluster may be down or the node already gone).
func (s *Server) drainAndDeleteK8sNode(ctx context.Context, rec model.ClusterRecord, nodeName string) {
	if rec.Kubeconfig == "" {
		return
	}
	client, err := s.ConnectCluster(ctx, rec.ID)
	if err != nil {
		slog.Warn("skipping drain: cannot connect to cluster", "cluster", rec.Name, "node", nodeName, "error", err)
		return
	}
	if err := client.DrainNode(ctx, nodeName); err != nil {
		slog.Warn("drain failed; continuing with VM deletion", "cluster", rec.Name, "node", nodeName, "error", err)
	}
	if err := client.ClusterClient.CoreV1().Nodes().Delete(ctx, nodeName, metav1.DeleteOptions{}); err != nil {
		slog.Warn("failed to delete Kubernetes node object; continuing", "cluster", rec.Name, "node", nodeName, "error", err)
	}
}

// deleteVMViaDrydock deletes one VM through the cluster's drydock plugin.
func (s *Server) deleteVMViaDrydock(ctx context.Context, rec model.ClusterRecord, nodeName string) error {
	connCfg := s.resolvePluginConn(&rec)
	d, err := s.newDrydock(ctx, rec.Platform, connCfg)
	if err != nil {
		return fmt.Errorf("initialize drydock: %w", err)
	}
	defer d.Close()
	return d.DeleteVM(model.DeleteVMArgs{VMArgs: model.VMArgs{ClusterName: rec.Name, Name: nodeName}})
}
