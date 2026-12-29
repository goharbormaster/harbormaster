package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	nodeAutoscaleTickInterval = time.Minute
	// Utilization samples are kept for this window; the sustained-load
	// trigger averages CPU/memory over it.
	nodeAutoscaleUtilWindow = 10 * time.Minute
	// Minimum samples in the window before sustained load can trigger
	// a scale-up (one spike is not a trend).
	nodeAutoscaleMinUtilSamples = 3
)

type scaleSample struct {
	at       time.Time
	cpu, mem float64
}

// scaleDecision is the pure outcome of decideNodeScale: "up", "down",
// or "" (no action) plus a machine-readable reason.
type scaleDecision struct {
	action string
	reason string
}

type scaleInputs struct {
	cfg         model.NodeAutoscalerConfig
	workers     int
	sig         k8s.ScaleSignals
	gpu         bool    // the worker pool provisions GPU nodes
	gpuTainted  bool    // ... and they are tainted (GPU workloads only)
	avgCPU      float64 // average over the utilization window (current sample included)
	avgMem      float64
	utilSamples int
	lastAction  time.Time
	now         time.Time
}

// decideNodeScale applies the autoscaler policy to one tick's inputs.
// Order matters: cooldown first, then the worker floor, then demand
// signals (unschedulable Pods, node pressure, sustained utilization,
// Pod-capacity fill), then idle scale-down above the floor.
func decideNodeScale(in scaleInputs) scaleDecision {
	cfg := in.cfg
	if !cfg.Enabled {
		return scaleDecision{reason: "disabled"}
	}
	if !in.lastAction.IsZero() && in.now.Sub(in.lastAction) < cfg.Cooldown() {
		return scaleDecision{reason: "cooldown"}
	}
	atMax := cfg.MaxWorkers > 0 && in.workers >= cfg.MaxWorkers

	if in.workers < cfg.MinWorkers && !atMax {
		return scaleDecision{action: "up", reason: "below-min-workers"}
	}

	upUtil := cfg.ScaleUpUtilization()
	// GPU demand is special: a tainted GPU pool only takes GPU
	// workloads, so only GPU demand justifies another GPU node, and a
	// non-GPU pool can never satisfy GPU demand - adding a node would
	// not help.
	nonGPUUnsat := in.sig.PendingDemand - in.sig.GPUInsufficient
	if in.gpu && in.gpuTainted && !atMax {
		switch {
		case in.sig.GPUInsufficient > 0:
			return scaleDecision{action: "up", reason: "gpu-demand"}
		}
	} else if !atMax {
		switch {
		case nonGPUUnsat > 0:
			return scaleDecision{action: "up", reason: "unschedulable-pods"}
		case in.sig.PressureNodes > 0:
			return scaleDecision{action: "up", reason: "node-pressure"}
		case in.utilSamples >= nodeAutoscaleMinUtilSamples &&
			(in.avgCPU >= upUtil || in.avgMem >= upUtil):
			return scaleDecision{action: "up", reason: "sustained-utilization"}
		case in.sig.PodCapacityPercent > 0 && in.sig.PodCapacityPercent >= upUtil:
			return scaleDecision{action: "up", reason: "pod-capacity"}
		}
	}
	if !in.gpu && in.sig.GPUInsufficient > 0 && nonGPUUnsat <= 0 {
		return scaleDecision{reason: "gpu-demand-without-gpu-pool"}
	}

	if cfg.ScaleDownEnabled && in.workers > cfg.MinWorkers &&
		in.sig.PendingDemand == 0 && in.sig.PressureNodes == 0 {
		// A node holding a GPU job is busy even when the job is idle
		// on CPU: never scale it away.
		if in.gpu && in.sig.GPUAllocated > 0 {
			return scaleDecision{reason: "gpu-allocated"}
		}
		downUtil := cfg.ScaleDownUtilization()
		podCapIdle := in.sig.PodCapacityPercent == 0 || in.sig.PodCapacityPercent < downUtil
		if in.avgCPU < downUtil && in.avgMem < downUtil && podCapIdle {
			return scaleDecision{action: "down", reason: "idle"}
		}
	}
	return scaleDecision{reason: "no-demand"}
}

// --- Background loop (mirrors the vuln auto-scan ticker) ---

func (s *Server) nodeAutoscaleLoop() {
	defer s.loopsWG.Done()
	ticker := time.NewTicker(nodeAutoscaleTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.scaleDone:
			return
		case <-ticker.C:
			s.runNodeAutoscaleTick()
		}
	}
}

func (s *Server) runNodeAutoscaleTick() {
	if s.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	clusters, err := s.store.List(ctx)
	if err != nil {
		slog.Debug("node autoscaler: list clusters failed", "error", err)
		return
	}
	for _, rec := range clusters {
		if !rec.Config.NodeAutoscaler.Enabled || rec.Platform == "external" || rec.Platform == "existing" ||
			rec.Kubeconfig == "" || !model.IsInspectable(rec.Status) {
			continue
		}
		if s.jobMgr != nil && s.jobMgr.IsRunning(rec.ID) {
			continue // busy clusters are retried next tick
		}
		// Per-cluster budget so one slow cluster cannot starve the
		// rest of the tick (previously one shared 5-minute ctx).
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		s.reconcileNodeAutoscaler(cctx, rec)
		cancel()
	}
}

// reconcileNodeAutoscaler runs one tick for one cluster: sync node
// placeholders, collect scale signals, record the utilization sample,
// decide, and launch at most one scale action.
func (s *Server) reconcileNodeAutoscaler(ctx context.Context, rec model.ClusterRecord) {
	// Per-cluster values win; zero thresholds inherit the global
	// defaults (see effectiveAutoscalerConfig).
	cfg := s.effectiveAutoscalerConfig(rec)
	client, err := s.ConnectCluster(ctx, rec.ID)
	if err != nil {
		slog.Debug("node autoscaler: cannot connect to cluster; skipping tick",
			"cluster", rec.Name, "error", err)
		return
	}

	if err := syncNodePlaceholdersWithClient(ctx, client, rec); err != nil {
		slog.Warn("node autoscaler: placeholder sync failed (retrying next tick)",
			"cluster", rec.Name, "error", err)
	}

	sig, err := client.CollectScaleSignals(ctx, rec, cfg.PendingThreshold())
	if err != nil {
		slog.Warn("node autoscaler: collect scale signals failed",
			"cluster", rec.Name, "error", err)
		return
	}
	now := time.Now()
	avgCPU, avgMem, samples := s.recordUtilSample(rec.ID, sig.CPUPercent, sig.MemPercent, now)

	// Only VM workers are scalable: bare-metal nodes are fixed
	// physical capacity and do not count toward min/max bounds.
	workers := countVMWorkers(rec)
	gpuPool := rec.Config.Worker.VMConfig.GPU
	decision := decideNodeScale(scaleInputs{
		cfg: cfg, workers: workers, sig: sig,
		gpu: gpuPool != nil && gpuPool.Count > 0, gpuTainted: gpuPool.Tainted(),
		avgCPU: avgCPU, avgMem: avgMem, utilSamples: samples,
		lastAction: s.lastScaleAction(rec.ID), now: now,
	})
	if decision.reason == "gpu-demand-without-gpu-pool" {
		slog.Warn("node autoscaler: GPU demand but the worker pool has no GPU; not scaling",
			"cluster", rec.Name, "gpuInsufficient", sig.GPUInsufficient)
	}

	switch decision.action {
	case "up":
		s.autoscaleUp(ctx, client, rec, decision.reason)
	case "down":
		s.autoscaleDown(ctx, rec, decision.reason)
	}
}

func (s *Server) autoscaleUp(ctx context.Context, client *k8s.Client, rec model.ClusterRecord, reason string) {
	// The autoscaler scales drydock-provisioned worker VMs only.
	// Bare-metal nodes are fixed physical capacity and are never
	// added or removed here (see handlers/baremetal.go).
	nodeName := nextNodeName(rec, model.NodeRoleWorker)
	// The placeholder Pod for the future node goes in first: it is
	// the visible demand signal and pins the name the VM will get.
	node := model.Node{Name: nodeName, Role: model.NodeRoleWorker}
	if err := client.EnsureNodePlaceholder(ctx, rec, node); err != nil {
		s.noteScaleFailure(rec, "up", nodeName, "placeholder", err.Error())
		slog.Warn("node autoscaler: cannot create placeholder pod; will retry",
			"cluster", rec.Name, "node", nodeName, "error", err)
		return
	}
	cpu, ram, disks, networks, template, err := resolveAddNodeConfig(rec, AddNodeRequest{Role: string(model.NodeRoleWorker)})
	if err != nil {
		s.noteScaleFailure(rec, "up", nodeName, "config", err.Error())
		slog.Warn("node autoscaler: cannot resolve worker pool defaults",
			"cluster", rec.Name, "error", err)
		return
	}
	req := AddNodeRequest{
		Role: string(model.NodeRoleWorker), CPU: cpu, RAM: ram,
		Disks: disks, Networks: networks, Template: template,
	}
	if !s.launchAddNodeJob(ctx, rec, nodeName, req) {
		slog.Debug("node autoscaler: cluster busy, scale-up deferred to next tick",
			"cluster", rec.Name)
		return
	}
	s.markScaleAction(rec.ID)
	s.noteScaleSuccess(rec)
	slog.Info("node autoscaler: scaling up worker pool",
		"cluster", rec.Name, "node", nodeName, "reason", reason)
	s.dispatchAutoscalerAlert(rec, "autoscaler.scale-up", nodeName, reason)
}

func (s *Server) autoscaleDown(ctx context.Context, rec model.ClusterRecord, reason string) {
	var target string
	for i := len(rec.Nodes) - 1; i >= 0; i-- {
		// Never scale down a bare-metal node: physical hosts are
		// released manually from the cluster page.
		if rec.Nodes[i].Role == model.NodeRoleWorker && rec.Nodes[i].Origin != model.NodeOriginBareMetal {
			target = rec.Nodes[i].Name
			break
		}
	}
	if target == "" {
		return
	}
	if _, _, msg := validateDeleteTargets(rec, []string{target}); msg != "" {
		s.noteScaleFailure(rec, "down", target, "refused", msg)
		slog.Debug("node autoscaler: scale-down target refused", "cluster", rec.Name, "node", target, "error", msg)
		return
	}
	if !s.beginDeleteNodesJob(ctx, rec, []string{target}) {
		return
	}
	s.markScaleAction(rec.ID)
	s.noteScaleSuccess(rec)
	slog.Info("node autoscaler: scaling down worker pool",
		"cluster", rec.Name, "node", target, "reason", reason)
	s.dispatchAutoscalerAlert(rec, "autoscaler.scale-down", target, reason)
}

// dispatchAutoscalerAlert raises a barrelman alert for a launched
// scale action (the add/remove-node jobs themselves still report
// their own job.* events with their actions).
func (s *Server) dispatchAutoscalerAlert(rec model.ClusterRecord, event, nodeName, reason string) {
	verb := "scaled up"
	if event == "autoscaler.scale-down" {
		verb = "scaled down"
	}
	title := fmt.Sprintf("Autoscaler %s worker pool on %s", verb, rec.Name)
	go s.DispatchAlert(model.Alert{
		Event: event, Severity: "info", Title: title, Body: reason,
		ClusterID: rec.ID, ClusterName: rec.Name, Action: "autoscaler",
		Timestamp: time.Now().UTC(),
		Labels:    map[string]string{"action": "autoscaler", "node": nodeName, "reason": reason},
	})
}

// noteScaleFailure raises autoscaler.scale-failed once per failure
// streak: key identifies the failure and the next successful action
// clears it, so a persistent error alerts once instead of every tick.
func (s *Server) noteScaleFailure(rec model.ClusterRecord, action, nodeName, key, detail string) {
	s.scaleMu.Lock()
	if s.scaleFailAlerted == nil {
		s.scaleFailAlerted = map[string]string{}
	}
	prev := s.scaleFailAlerted[rec.ID]
	s.scaleFailAlerted[rec.ID] = key
	s.scaleMu.Unlock()
	if prev == key {
		return
	}
	go s.DispatchAlert(model.Alert{
		Event: "autoscaler.scale-failed", Severity: "warning",
		Title:     fmt.Sprintf("Autoscaler could not scale %s on %s", action, rec.Name),
		Body:      detail,
		ClusterID: rec.ID, ClusterName: rec.Name, Action: "autoscaler",
		Timestamp: time.Now().UTC(),
		Labels:    map[string]string{"action": "autoscaler", "node": nodeName, "reason": key},
	})
}

// noteScaleSuccess clears the failure dedup so a later failure alerts again.
func (s *Server) noteScaleSuccess(rec model.ClusterRecord) {
	s.scaleMu.Lock()
	delete(s.scaleFailAlerted, rec.ID)
	s.scaleMu.Unlock()
}

// --- Utilization samples & cooldown state (in-memory per process) ---

func (s *Server) recordUtilSample(clusterID string, cpu, mem float64, now time.Time) (avgCPU, avgMem float64, samples int) {
	s.scaleMu.Lock()
	defer s.scaleMu.Unlock()
	if s.scaleSamples == nil {
		s.scaleSamples = make(map[string][]scaleSample)
	}
	list := append(s.scaleSamples[clusterID], scaleSample{at: now, cpu: cpu, mem: mem})
	cutoff := now.Add(-nodeAutoscaleUtilWindow)
	kept := list[:0]
	for _, smp := range list {
		if !smp.at.Before(cutoff) {
			kept = append(kept, smp)
		}
	}
	s.scaleSamples[clusterID] = kept
	for _, smp := range kept {
		avgCPU += smp.cpu
		avgMem += smp.mem
	}
	if len(kept) > 0 {
		avgCPU /= float64(len(kept))
		avgMem /= float64(len(kept))
	}
	return avgCPU, avgMem, len(kept)
}

func (s *Server) lastScaleAction(clusterID string) time.Time {
	s.scaleMu.Lock()
	defer s.scaleMu.Unlock()
	return s.scaleLastAt[clusterID]
}

func (s *Server) markScaleAction(clusterID string) {
	s.scaleMu.Lock()
	defer s.scaleMu.Unlock()
	if s.scaleLastAt == nil {
		s.scaleLastAt = make(map[string]time.Time)
	}
	s.scaleLastAt[clusterID] = time.Now()
}

// --- Placeholder sync helpers (best-effort from job paths) ---

// syncNodePlaceholdersWithClient ensures one placeholder Pod per
// stored node exists.
func syncNodePlaceholdersWithClient(ctx context.Context, client *k8s.Client, rec model.ClusterRecord) error {
	for _, node := range rec.Nodes {
		if err := client.EnsureNodePlaceholder(ctx, rec, node); err != nil {
			return err
		}
	}
	return nil
}

// syncNodePlaceholders connects and ensures placeholders for all
// stored nodes (best-effort: failures are logged, never fatal).
func (s *Server) syncNodePlaceholders(ctx context.Context, rec model.ClusterRecord) {
	client, err := s.ConnectCluster(ctx, rec.ID)
	if err != nil {
		slog.Warn("node placeholders: cannot connect to cluster; skipping sync",
			"cluster", rec.Name, "error", err)
		return
	}
	if err := syncNodePlaceholdersWithClient(ctx, client, rec); err != nil {
		slog.Warn("node placeholders: sync failed", "cluster", rec.Name, "error", err)
	}
}

func (s *Server) ensureNodePlaceholderBestEffort(ctx context.Context, rec model.ClusterRecord, node model.Node) {
	client, err := s.ConnectCluster(ctx, rec.ID)
	if err != nil {
		slog.Warn("node placeholder: cannot connect; skipping create",
			"cluster", rec.Name, "node", node.Name, "error", err)
		return
	}
	if err := client.EnsureNodePlaceholder(ctx, rec, node); err != nil {
		slog.Warn("node placeholder: create failed", "cluster", rec.Name, "node", node.Name, "error", err)
	}
}

func (s *Server) deleteNodePlaceholderBestEffort(ctx context.Context, rec model.ClusterRecord, nodeName string) {
	client, err := s.ConnectCluster(ctx, rec.ID)
	if err != nil {
		slog.Warn("node placeholder: cannot connect; skipping delete",
			"cluster", rec.Name, "node", nodeName, "error", err)
		return
	}
	if err := client.DeleteNodePlaceholder(ctx, rec, nodeName); err != nil {
		slog.Warn("node placeholder: delete failed", "cluster", rec.Name, "node", nodeName, "error", err)
	}
}

// deleteAllNodePlaceholders removes every placeholder Pod of the
// cluster (used when the autoscaler is toggled off). Best-effort.
func (s *Server) deleteAllNodePlaceholders(ctx context.Context, rec model.ClusterRecord) {
	client, err := s.ConnectCluster(ctx, rec.ID)
	if err != nil {
		slog.Warn("node placeholders: cannot connect; skipping cleanup on disable",
			"cluster", rec.Name, "error", err)
		return
	}
	pods, err := client.ListNodePlaceholders(ctx, rec)
	if err != nil {
		slog.Warn("node placeholders: list for cleanup failed", "cluster", rec.Name, "error", err)
		return
	}
	for i := range pods {
		if err := client.ClusterClient.CoreV1().Pods(pods[i].Namespace).
			Delete(ctx, pods[i].Name, metav1.DeleteOptions{}); err != nil {
			slog.Warn("node placeholders: delete failed", "cluster", rec.Name, "pod", pods[i].Name, "error", err)
		}
	}
}
