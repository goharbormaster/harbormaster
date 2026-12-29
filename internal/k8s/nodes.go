package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
)

const (
	defaultDrainTimeout = 2 * time.Minute
	defaultPollInterval = 2 * time.Second
)

func GenerateNodeNames(clusterName, name, domain string, count int) []string {
	nodes := make([]string, count)
	domain = strings.Trim(strings.TrimSpace(domain), ".")
	for i := range count {
		if domain == "" {
			nodes[i] = fmt.Sprintf("%s-%s-%02d", clusterName, name, i+1)
		} else {
			nodes[i] = fmt.Sprintf("%s-%s-%02d.%s", clusterName, name, i+1, domain)
		}
	}
	return nodes
}

func (c Client) CordonNode(ctx context.Context, nodeName string) error {
	return c.setNodeUnschedulable(ctx, nodeName, true)
}

func (c Client) UncordonNode(ctx context.Context, nodeName string) error {
	return c.setNodeUnschedulable(ctx, nodeName, false)
}

func (c Client) DrainNode(ctx context.Context, nodeName string) error {
	if err := c.CordonNode(ctx, nodeName); err != nil {
		return err
	}

	pods, err := c.ClusterClient.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("spec.nodeName=%s", nodeName),
	})
	if err != nil {
		return fmt.Errorf("list pods on node %s: %w", nodeName, err)
	}

	evictedPods, err := c.evictPods(ctx, pods.Items)
	if err != nil {
		return err
	}

	return c.waitForPodsDeletion(ctx, evictedPods, defaultDrainTimeout)
}

func (c Client) setNodeUnschedulable(ctx context.Context, nodeName string, unschedulable bool) error {
	patch := struct {
		Spec struct {
			Unschedulable bool `json:"unschedulable"`
		} `json:"spec"`
	}{}
	patch.Spec.Unschedulable = unschedulable

	patchData, err := json.Marshal(patch)
	if err != nil {
		return fmt.Errorf("marshal cordon patch: %w", err)
	}

	_, err = c.ClusterClient.CoreV1().Nodes().Patch(
		ctx,
		nodeName,
		types.StrategicMergePatchType,
		patchData,
		metav1.PatchOptions{},
	)
	if err != nil {
		return fmt.Errorf("set unschedulable=%v for node %s: %w", unschedulable, nodeName, err)
	}

	return nil
}

func (c Client) evictPods(ctx context.Context, pods []corev1.Pod) ([]corev1.Pod, error) {
	var evictedPods []corev1.Pod

	for _, pod := range pods {
		if shouldSkipPod(&pod) {
			continue
		}

		eviction := &policyv1.Eviction{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pod.Name,
				Namespace: pod.Namespace,
			},
		}

		err := c.ClusterClient.PolicyV1().Evictions(pod.Namespace).Evict(ctx, eviction)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("evict pod %s/%s: %w", pod.Namespace, pod.Name, err)
		}

		evictedPods = append(evictedPods, pod)
	}

	return evictedPods, nil
}

func (c Client) waitForPodsDeletion(ctx context.Context, pods []corev1.Pod, timeout time.Duration) error {
	if len(pods) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return wait.PollUntilContextCancel(ctx, defaultPollInterval, true, func(ctx context.Context) (bool, error) {
		for _, pod := range pods {
			_, err := c.ClusterClient.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
			if err == nil {
				return false, nil
			}
			if !apierrors.IsNotFound(err) {
				return false, err
			}
		}
		return true, nil
	})
}

func shouldSkipPod(pod *corev1.Pod) bool {
	if pod.DeletionTimestamp != nil {
		return true
	}

	if _, isMirror := pod.Annotations[corev1.MirrorPodAnnotationKey]; isMirror {
		return true
	}

	for _, owner := range pod.OwnerReferences {
		if owner.Kind == "DaemonSet" {
			return true
		}
	}
	return false
}

// NodeCapacityTotals sums the allocatable CPU cores, memory bytes and
// accelerator count over every node - one cheap nodes list for capacity
// displays (the monitoring overview), without a full Inspect.
func (c *Client) NodeCapacityTotals(ctx context.Context) (cpuCores float64, memoryBytes int64, gpus int, err error) {
	ctx = c.resolveContext(ctx)
	nodes, err := c.ClusterClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return 0, 0, 0, fmt.Errorf("list nodes: %w", err)
	}
	for i := range nodes.Items {
		n := &nodes.Items[i]
		cpuCores += n.Status.Allocatable.Cpu().AsApproximateFloat64()
		memoryBytes += n.Status.Allocatable.Memory().Value()
		for name, qty := range n.Status.Allocatable {
			if isGPUCountResourceName(string(name)) {
				gpus += int(qty.Value())
			}
		}
	}
	return cpuCores, memoryBytes, gpus, nil
}
