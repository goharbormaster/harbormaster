package k8s

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"

	"golang.org/x/sync/errgroup"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	metricsServerNodesPath    = "/apis/metrics.k8s.io/v1beta1/nodes"
	maxConcurrentStatsQueries = 8
)

// collectClusterMetrics gathers cluster CPU/memory usage and pod counts using a 3-tier fallback:
// 1. metrics-server API
// 2. Kubelet /stats/summary proxy across nodes (in parallel)
// 3. Static pod resource requests
func (c *Client) collectClusterMetrics(ctx context.Context, nodes []corev1.Node) ClusterMetrics {
	totalCores, totalMemBytes, totalPodCapacity, totalGPUs := calculateClusterCapacity(nodes)
	totalPods, runningPods, reqCores, reqMemBytes, usedGPUs := c.collectPodSummaryAndRequests(ctx)

	metrics := ClusterMetrics{
		Source:        "pod-requests",
		CPUTotalCores: totalCores,
		MemTotalBytes: totalMemBytes,
		CPUUsedCores:  reqCores,
		MemUsedBytes:  reqMemBytes,
		TotalPods:     totalPods,
		RunningPods:   runningPods,
		PodCapacity:   totalPodCapacity,
		GPUTotal:      totalGPUs,
		GPUUsed:       usedGPUs,
	}

	if usedCores, usedMem, ok := c.queryMetricsServer(ctx); ok {
		metrics.Source = "metrics-server"
		metrics.CPUUsedCores = usedCores
		metrics.MemUsedBytes = usedMem
	} else if usedCores, usedMem, ok := c.queryKubeletStatsParallel(ctx, nodes); ok {
		metrics.Source = "kubelet-live"
		metrics.CPUUsedCores = usedCores
		metrics.MemUsedBytes = usedMem
	}

	if totalCores > 0 {
		metrics.CPUPercent = (metrics.CPUUsedCores / totalCores) * 100.0
	}
	if totalMemBytes > 0 {
		metrics.MemPercent = (float64(metrics.MemUsedBytes) / float64(totalMemBytes)) * 100.0
	}
	if totalGPUs > 0 {
		metrics.GPUPercent = (float64(metrics.GPUUsed) / float64(totalGPUs)) * 100.0
		// GPU device telemetry is only meaningful when the cluster has
		// GPUs; skip the exporter pod lookup everywhere else.
		metrics.GPUDevice = c.collectGPUTelemetry(ctx)
	}

	return metrics
}

func calculateClusterCapacity(nodes []corev1.Node) (totalCores float64, totalMemBytes int64, totalPodCapacity int, totalGPUs int) {
	var totalCPU, totalMem, totalPods, totalGPU resource.Quantity
	for _, n := range nodes {
		if cpu, ok := n.Status.Capacity[corev1.ResourceCPU]; ok {
			totalCPU.Add(cpu)
		}
		if mem, ok := n.Status.Capacity[corev1.ResourceMemory]; ok {
			totalMem.Add(mem)
		}
		// Kubelet's maxPods per node (110 by default) - the real
		// schedulable pod capacity, not a hardcoded guess.
		if pods, ok := n.Status.Capacity[corev1.ResourcePods]; ok {
			totalPods.Add(pods)
		}
		// Accelerator counts advertised by device plugins. Vendor
		// memory/core resources (nvidia.com/gpumem, ...) are not GPUs.
		for name, qty := range n.Status.Capacity {
			if isGPUCountResourceName(string(name)) {
				totalGPU.Add(qty)
			}
		}
	}
	return float64(totalCPU.MilliValue()) / 1000.0, totalMem.Value(), int(totalPods.Value()), int(totalGPU.Value())
}

func (c *Client) collectPodSummaryAndRequests(ctx context.Context) (totalPods, runningPods int, reqCores float64, reqMemBytes int64, usedGPUs int) {
	podList, err := c.ClusterClient.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return 0, 0, 0, 0, 0
	}

	var reqCPU, reqMem resource.Quantity
	totalPods = len(podList.Items)

	for _, p := range podList.Items {
		if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		if p.Status.Phase == corev1.PodRunning {
			runningPods++
			usedGPUs += podGPUCount(&p)
		}
		for _, container := range p.Spec.Containers {
			if cpu, ok := container.Resources.Requests[corev1.ResourceCPU]; ok {
				reqCPU.Add(cpu)
			}
			if mem, ok := container.Resources.Requests[corev1.ResourceMemory]; ok {
				reqMem.Add(mem)
			}
		}
	}

	return totalPods, runningPods, float64(reqCPU.MilliValue()) / 1000.0, reqMem.Value(), usedGPUs
}

// isGPUCountResourceName reports a device-plugin accelerator COUNT
// resource (nvidia.com/gpu, amd.com/gpu, gpu.intel.com/i915) while
// excluding vendor memory/core/priority companions (nvidia.com/gpumem,
// nvidia.com/gpucores, nvidia.com/gpumem-percentage, ...).
func isGPUCountResourceName(name string) bool {
	lower := strings.ToLower(name)
	if !strings.Contains(lower, "gpu") {
		return false
	}
	for _, skip := range []string{"mem", "core", "percent", "priority", "share"} {
		if strings.Contains(lower, skip) {
			return false
		}
	}
	return true
}

// podGPUCount sums a Pod's accelerator count (requests, or limits when
// no request is set - the usual way GPUs are extended resources).
func podGPUCount(p *corev1.Pod) int {
	var total int
	for _, c := range p.Spec.Containers {
		for name, qty := range c.Resources.Limits {
			if isGPUCountResourceName(string(name)) {
				total += int(qty.Value())
			}
		}
		for name, qty := range c.Resources.Requests {
			if !isGPUCountResourceName(string(name)) {
				continue
			}
			if _, limited := c.Resources.Limits[name]; !limited {
				total += int(qty.Value())
			}
		}
	}
	return total
}

func (c *Client) queryMetricsServer(ctx context.Context) (usedCores float64, usedMemBytes int64, ok bool) {
	rawMetrics, err := c.ClusterClient.RESTClient().
		Get().
		AbsPath(metricsServerNodesPath).
		DoRaw(ctx)
	if err != nil {
		return 0, 0, false
	}

	var parsed struct {
		Items []struct {
			Usage struct {
				CPU    string `json:"cpu"`
				Memory string `json:"memory"`
			} `json:"usage"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rawMetrics, &parsed); err != nil || len(parsed.Items) == 0 {
		return 0, 0, false
	}

	var liveCPU, liveMem resource.Quantity
	for _, item := range parsed.Items {
		if q, parseErr := resource.ParseQuantity(item.Usage.CPU); parseErr == nil {
			liveCPU.Add(q)
		}
		if q, parseErr := resource.ParseQuantity(item.Usage.Memory); parseErr == nil {
			liveMem.Add(q)
		}
	}

	return float64(liveCPU.MilliValue()) / 1000.0, liveMem.Value(), true
}

func (c *Client) queryKubeletStatsParallel(ctx context.Context, nodes []corev1.Node) (usedCores float64, usedMemBytes int64, ok bool) {
	if len(nodes) == 0 {
		return 0, 0, false
	}

	var (
		totalNanoCores  atomic.Uint64
		totalWorkingSet atomic.Uint64
		respondingNodes atomic.Int32
	)

	g, groupCtx := errgroup.WithContext(ctx)
	g.SetLimit(maxConcurrentStatsQueries)

	for _, n := range nodes {
		nodeName := n.Name
		g.Go(func() error {
			rawStats, err := c.ClusterClient.CoreV1().RESTClient().
				Get().
				Resource("nodes").
				Name(nodeName).
				SubResource("proxy", "stats", "summary").
				DoRaw(groupCtx)
			if err != nil {
				return nil // Best-effort per node; do not cancel remaining nodes
			}

			var stats kubeletNodeStats
			if json.Unmarshal(rawStats, &stats) == nil && (stats.Node.CPU.UsageNanoCores > 0 || stats.Node.Memory.WorkingSetBytes > 0) {
				totalNanoCores.Add(stats.Node.CPU.UsageNanoCores)
				totalWorkingSet.Add(stats.Node.Memory.WorkingSetBytes)
				respondingNodes.Add(1)
			}
			return nil
		})
	}

	_ = g.Wait()

	if respondingNodes.Load() == 0 {
		return 0, 0, false
	}

	return float64(totalNanoCores.Load()) / 1_000_000_000.0, int64(totalWorkingSet.Load()), true
}
