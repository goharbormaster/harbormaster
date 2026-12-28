package k8s

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// Node placeholders ("nodes as Pods")
//
// For every node of a cluster with the node autoscaler enabled, the
// target cluster holds one placeholder Pod in a per-cluster namespace
// (harbormaster-<shortClusterID>). The Pod is pinned via spec.nodeName
// to the node it represents and runs a tiny pause container:
//
//   - node not (yet) provisioned/joined: the Pod stays Pending — it
//     *is* the demand signal for a future VM;
//   - node joined: kubelet schedules the Pod and it runs on that
//     node, a visible "this node is one slot in the pool" marker.
//
// Resource requests are deliberately negligible (1m CPU / 1Mi): the
// Pod's job is representation, not reservation. The VM sizing a
// future node will get lives in annotations for visibility.
const (
	NodePlaceholderManagedByLabel = "harbormaster.io/managed-by"
	NodePlaceholderClusterIDLabel = "harbormaster.io/cluster-id"
	NodePlaceholderRoleLabel      = "harbormaster.io/node-role"
	nodePlaceholderNodeAnnotation = "harbormaster.io/node-name"
	nodePlaceholderCPUAnnotation  = "harbormaster.io/target-cpu"
	nodePlaceholderMemAnnotation  = "harbormaster.io/target-memory-mb"
	nodePlaceholderContainer      = "node-slot"
	nodePlaceholderImage          = "registry.k8s.io/pause:3.9"
)

// NodePlaceholderNamespace returns the per-cluster placeholder
// namespace. The short cluster ID keeps same-name clusters apart
// (node names intentionally do NOT carry the ID, Pod namespaces may).
func NodePlaceholderNamespace(rec model.ClusterRecord) string {
	if strings.TrimSpace(rec.ID) == "" {
		return "harbormaster-system"
	}
	return "harbormaster-" + model.ShortClusterID(rec.ID)
}

// Legacy (pre-rename, kubemanager-era) placeholder naming. Servers
// from before the HarborMaster rename created
// kubemanager-<shortClusterID> with kubemanager.io/* labels; the
// rename changed the prefix, leaving the old namespace orphaned
// next to the new one. cleanupLegacyPlaceholderNamespace removes
// it again (guarded, see below).
const (
	legacyManagedByLabel       = "kubemanager.io/managed-by"
	legacyClusterIDLabel       = "kubemanager.io/cluster-id"
	legacyPlaceholderNamespace = "kubemanager-"
)

// LegacyPlaceholderNamespace returns the pre-rename placeholder
// namespace for a cluster record.
func LegacyPlaceholderNamespace(rec model.ClusterRecord) string {
	if strings.TrimSpace(rec.ID) == "" {
		return legacyPlaceholderNamespace + "system"
	}
	return legacyPlaceholderNamespace + model.ShortClusterID(rec.ID)
}

// NodePlaceholderPodName derives the placeholder Pod name for a node:
// "node-" + sanitized node name (lowercase, non [a-z0-9-] → '-'),
// capped at the 63-char DNS label limit.
func NodePlaceholderPodName(nodeName string) string {
	var b strings.Builder
	prevDash := true // also trims leading separators
	for _, r := range strings.ToLower(nodeName) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		default: // any other byte becomes a single separator dash
			if !prevDash {
				b.WriteRune('-')
				prevDash = true
			}
		}
	}
	name := "node-" + strings.Trim(b.String(), "-")
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	return name
}

// IsNodePlaceholderPod reports whether a Pod is a HarborMaster node
// placeholder (label-based; namespace-independent). Legacy
// kubemanager-era placeholders count too, so stale Pods in the old
// namespace never inflate autoscaler demand signals.
func IsNodePlaceholderPod(pod *corev1.Pod) bool {
	if pod == nil {
		return false
	}
	return pod.Labels[NodePlaceholderManagedByLabel] == "harbormaster-node" ||
		pod.Labels[legacyManagedByLabel] == "kubemanager-node"
}

// NodePlaceholderPod builds the placeholder Pod object for one node
// of one cluster. rec.Config worker pool sizing is recorded in
// annotations (the container itself requests only a token amount).
func NodePlaceholderPod(rec model.ClusterRecord, node model.Node) *corev1.Pod {
	pool := rec.Config.Worker
	switch node.Role {
	case model.NodeRoleControlPlane:
		pool = rec.Config.ControlPlane
	case model.NodeRoleLB:
		pool = rec.Config.LB
	}
	cpu := pool.VMConfig.CPU
	if cpu <= 0 {
		cpu = 1
	}
	ramMB := pool.VMConfig.RAM
	if ramMB <= 0 {
		ramMB = 512
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      NodePlaceholderPodName(node.Name),
			Namespace: NodePlaceholderNamespace(rec),
			Labels: map[string]string{
				NodePlaceholderManagedByLabel: "harbormaster-node",
				NodePlaceholderClusterIDLabel: rec.ID,
				NodePlaceholderRoleLabel:      string(node.Role),
				"app.kubernetes.io/name":      "harbormaster-node-placeholder",
			},
			Annotations: map[string]string{
				nodePlaceholderNodeAnnotation: node.Name,
				nodePlaceholderCPUAnnotation:  fmt.Sprintf("%d", cpu),
				nodePlaceholderMemAnnotation:  fmt.Sprintf("%d", ramMB),
			},
		},
		Spec: corev1.PodSpec{
			NodeName:           node.Name,
			RestartPolicy:      corev1.RestartPolicyNever,
			HostNetwork:        false,
			PriorityClassName:  "system-node-critical",
			ServiceAccountName: "default",
			Containers: []corev1.Container{{
				Name:  nodePlaceholderContainer,
				Image: nodePlaceholderImage,
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:              resource.MustParse("1m"),
						corev1.ResourceMemory:           resource.MustParse("1Mi"),
						corev1.ResourceEphemeralStorage: resource.MustParse("1Mi"),
					},
				},
			}},
		},
	}
}

// EnsureNodePlaceholderNamespace creates the placeholder namespace
// when missing (409/AlreadyExists races are treated as success).
func (c *Client) EnsureNodePlaceholderNamespace(ctx context.Context, rec model.ClusterRecord) error {
	ctx = c.resolveContext(ctx)
	ns := NodePlaceholderNamespace(rec)
	_, err := c.ClusterClient.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: ns,
			Labels: map[string]string{
				"app.kubernetes.io/name":             "harbormaster-node-placeholders",
				NodePlaceholderManagedByLabel:        "harbormaster-node",
				NodePlaceholderClusterIDLabel:        rec.ID,
				"pod-security.kubernetes.io/enforce": "baseline",
			},
		},
	}, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create placeholder namespace %q: %w", ns, err)
	}
	cleanupLegacyPlaceholderNamespace(ctx, c.ClusterClient, rec)
	return nil
}

// cleanupLegacyPlaceholderNamespace deletes the pre-rename
// kubemanager-<shortID> placeholder namespace when it is provably
// ours and holds nothing but placeholder Pods. Best-effort by
// design: any doubt (missing labels, foreign pods, API errors)
// leaves the namespace untouched — placeholder sync must never
// fail because of legacy cleanup.
func cleanupLegacyPlaceholderNamespace(ctx context.Context, client kubernetes.Interface, rec model.ClusterRecord) {
	if client == nil || strings.TrimSpace(rec.ID) == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	legacy := LegacyPlaceholderNamespace(rec)
	if legacy == NodePlaceholderNamespace(rec) {
		return
	}
	ns, err := client.CoreV1().Namespaces().Get(ctx, legacy, metav1.GetOptions{})
	if err != nil {
		return // NotFound or transient API error: nothing safe to do
	}
	if ns.Labels[legacyManagedByLabel] != "kubemanager-node" &&
		ns.Labels["app.kubernetes.io/name"] != "kubemanager-node-placeholders" {
		return // not a HarborMaster-managed namespace
	}
	pods, err := client.CoreV1().Pods(legacy).List(ctx, metav1.ListOptions{})
	if err != nil {
		return
	}
	for i := range pods.Items {
		if !IsNodePlaceholderPod(&pods.Items[i]) {
			return // contains foreign workloads: leave it alone
		}
	}
	_ = client.CoreV1().Namespaces().Delete(ctx, legacy, metav1.DeleteOptions{})
}

// EnsureNodePlaceholder creates the placeholder Pod for node when it
// does not exist yet (idempotent; existing Pods are left untouched).
func (c *Client) EnsureNodePlaceholder(ctx context.Context, rec model.ClusterRecord, node model.Node) error {
	ctx = c.resolveContext(ctx)
	if err := c.EnsureNodePlaceholderNamespace(ctx, rec); err != nil {
		return err
	}
	pod := NodePlaceholderPod(rec, node)
	// Keep the placeholder out of its own node's taints (control-plane
	// taints for CP placeholders): the pin is explicit, tolerations
	// just stop the scheduler from rejecting the binding.
	pod.Spec.Tolerations = []corev1.Toleration{
		{Key: "node-role.kubernetes.io/control-plane", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule},
		{Key: "node-role.kubernetes.io/master", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule},
		{Key: "harbormaster.io/gpu", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule},
	}
	_, err := c.ClusterClient.CoreV1().Pods(pod.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create node placeholder for %q: %w", node.Name, err)
	}
	return nil
}

// DeleteNodePlaceholder removes the placeholder Pod representing
// nodeName (missing Pod is success).
func (c *Client) DeleteNodePlaceholder(ctx context.Context, rec model.ClusterRecord, nodeName string) error {
	ctx = c.resolveContext(ctx)
	err := c.ClusterClient.CoreV1().Pods(NodePlaceholderNamespace(rec)).
		Delete(ctx, NodePlaceholderPodName(nodeName), metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete node placeholder for %q: %w", nodeName, err)
	}
	return nil
}

// ListNodePlaceholders returns all placeholder Pods of this cluster.
func (c *Client) ListNodePlaceholders(ctx context.Context, rec model.ClusterRecord) ([]corev1.Pod, error) {
	ctx = c.resolveContext(ctx)
	list, err := c.ClusterClient.CoreV1().Pods(NodePlaceholderNamespace(rec)).
		List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list node placeholders: %w", err)
	}
	return list.Items, nil
}

// --- Scale signals ----------------------------------------------------

// ScaleSignals is the per-tick demand/load picture the autoscaler
// decision is made from.
type ScaleSignals struct {
	CPUPercent float64
	MemPercent float64
	// PendingDemand counts workload Pods (never placeholders) that
	// cannot schedule: PodScheduled=False with an "Insufficient …"
	// message at any age, plus any other Pending Pod older than the
	// configured threshold.
	PendingDemand int
	// PodCapacityPercent is running workload Pods as a percentage
	// of total Pod capacity of non-control-plane nodes (0 when the
	// capacity is unknown).
	PodCapacityPercent float64
	// PressureNodes counts nodes reporting MemoryPressure or
	// DiskPressure.
	PressureNodes int
	// GPUInsufficient counts Pending workload Pods the scheduler
	// rejected for lack of a GPU resource ("Insufficient nvidia.com/gpu"
	// and vendor equivalents).
	GPUInsufficient int
	// GPUAllocated is the number of GPU units requested by running
	// workload Pods across the cluster (0 when none).
	GPUAllocated  int64
	MetricsSource string
}

// CollectScaleSignals gathers cluster metrics, pending-pod demand,
// Pod-capacity fill, and node pressure conditions in one pass.
func (c *Client) CollectScaleSignals(ctx context.Context, rec model.ClusterRecord, pendingThreshold time.Duration) (ScaleSignals, error) {
	ctx = c.resolveContext(ctx)

	nodeList, err := c.ClusterClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return ScaleSignals{}, fmt.Errorf("list nodes: %w", err)
	}
	podList, err := c.ClusterClient.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return ScaleSignals{}, fmt.Errorf("list pods: %w", err)
	}

	metrics := c.collectClusterMetrics(ctx, nodeList.Items)
	sig := ScaleSignals{
		CPUPercent:    metrics.CPUPercent,
		MemPercent:    metrics.MemPercent,
		MetricsSource: metrics.Source,
	}

	workerRoles := make(map[string]model.NodeRole, len(rec.Nodes))
	for _, n := range rec.Nodes {
		workerRoles[n.Name] = n.Role
	}

	var podCapacity int64
	for i := range nodeList.Items {
		n := &nodeList.Items[i]
		for _, cond := range n.Status.Conditions {
			if cond.Status == corev1.ConditionTrue &&
				(cond.Type == corev1.NodeMemoryPressure || cond.Type == corev1.NodeDiskPressure) {
				sig.PressureNodes++
				break
			}
		}
		// Pod capacity counts non-control-plane nodes only.
		role, known := workerRoles[n.Name]
		isCP := known && role == model.NodeRoleControlPlane
		if _, cp := n.Labels["node-role.kubernetes.io/control-plane"]; cp {
			isCP = true
		}
		if !isCP {
			if capPods := n.Status.Capacity[corev1.ResourcePods]; capPods.Format != "" || capPods.Value() > 0 {
				podCapacity += capPods.Value()
			}
		}
	}

	now := time.Now()
	var running int
	for i := range podList.Items {
		p := &podList.Items[i]
		if IsNodePlaceholderPod(p) {
			continue
		}
		switch p.Status.Phase {
		case corev1.PodRunning:
			running++
			sig.GPUAllocated += podGPURequests(p)
		case corev1.PodPending:
			if podSchedulingInsufficient(p) || now.Sub(p.CreationTimestamp.Time) >= pendingThreshold {
				sig.PendingDemand++
			}
			if podSchedulingInsufficientGPU(p) {
				sig.GPUInsufficient++
			}
		}
	}
	if podCapacity > 0 {
		sig.PodCapacityPercent = float64(running) / float64(podCapacity) * 100.0
	}
	return sig, nil
}

// podSchedulingInsufficient reports the scheduler already said "not
// enough cpu/memory" for this Pod (PodScheduled=False with an
// Insufficient message) — demand at any age counts.
func podSchedulingInsufficient(p *corev1.Pod) bool {
	for _, cond := range p.Status.Conditions {
		if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse &&
			strings.Contains(strings.ToLower(cond.Message+cond.Reason), "insufficient") {
			return true
		}
	}
	return false
}

// podSchedulingInsufficientGPU reports the scheduler rejected this
// Pod specifically for a GPU resource (vendor resource names all
// contain "gpu": nvidia.com/gpu, amd.com/gpu, gpu.intel.com/i915).
func podSchedulingInsufficientGPU(p *corev1.Pod) bool {
	for _, cond := range p.Status.Conditions {
		if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse {
			msg := strings.ToLower(cond.Message + cond.Reason)
			return strings.Contains(msg, "insufficient") && strings.Contains(msg, "gpu")
		}
	}
	return false
}

// podGPURequests sums a Pod's GPU requests (any vendor resource name
// containing "gpu"), counting a limit-only request as well.
func podGPURequests(p *corev1.Pod) int64 {
	var total int64
	for _, c := range p.Spec.Containers {
		for name, qty := range c.Resources.Requests {
			if isGPUResourceName(string(name)) {
				total += qty.Value()
			}
		}
		for name, qty := range c.Resources.Limits {
			if !isGPUResourceName(string(name)) {
				continue
			}
			if _, requested := c.Resources.Requests[name]; !requested {
				total += qty.Value()
			}
		}
	}
	return total
}

func isGPUResourceName(name string) bool {
	return strings.Contains(strings.ToLower(name), "gpu")
}
