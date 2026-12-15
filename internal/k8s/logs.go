package k8s

import (
	"context"
	"fmt"
	"io"
	"sort"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const defaultPodLogTailLines int64 = 200

// maxPodLogBytes bounds a single log stream response in memory.
const maxPodLogBytes = 16 << 20

// GetWorkloadLogs resolves pods for a Pod, Deployment, StatefulSet, DaemonSet, ReplicaSet, or Job
// and returns logs for the selected pod and container.
func (c *Client) GetWorkloadLogs(ctx context.Context, gvr schema.GroupVersionResource, namespace, name, selectedPod, container string, tailLines int64) (*WorkloadLogsResult, error) {
	ctx = c.resolveContext(ctx)
	if namespace == "" {
		namespace = "default"
	}

	podNames, podContainers, err := c.resolveWorkloadPods(ctx, gvr, namespace, name)
	if err != nil {
		return nil, err
	}
	if len(podNames) == 0 {
		return &WorkloadLogsResult{Logs: "(No running pods found for this workload)"}, nil
	}

	targetPod := selectedPod
	if targetPod == "" || podContainers[targetPod] == nil {
		targetPod = podNames[0]
	}

	containers := podContainers[targetPod]
	targetContainer := container
	if targetContainer == "" && len(containers) > 0 {
		targetContainer = containers[0]
	}

	logs, err := c.GetPodLogs(ctx, namespace, targetPod, targetContainer, tailLines)
	if err != nil {
		return nil, err
	}

	return &WorkloadLogsResult{
		Pods:       podNames,
		Selected:   targetPod,
		Containers: containers,
		Logs:       logs,
	}, nil
}

// GetPodLogs retrieves recent container logs from a pod in the specified namespace.
func (c *Client) GetPodLogs(ctx context.Context, namespace, podName, container string, tailLines int64) (string, error) {
	ctx = c.resolveContext(ctx)
	if tailLines <= 0 {
		tailLines = defaultPodLogTailLines
	}

	opts := &corev1.PodLogOptions{
		TailLines: &tailLines,
	}
	if container != "" {
		opts.Container = container
	}

	stream, err := c.ClusterClient.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("stream logs for pod %s/%s: %w", namespace, podName, err)
	}
	defer stream.Close()

	data, err := io.ReadAll(io.LimitReader(stream, maxPodLogBytes))
	if err != nil {
		return "", fmt.Errorf("read log stream: %w", err)
	}
	return string(data), nil
}

// --- Private Helpers ---

func (c *Client) resolveWorkloadPods(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) ([]string, map[string][]string, error) {
	// Case 1: Direct Pod
	if gvr.Group == "" && gvr.Resource == "pods" {
		pod, err := c.ClusterClient.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, nil, fmt.Errorf("get pod %s/%s: %w", namespace, name, err)
		}
		return []string{pod.Name}, map[string][]string{pod.Name: extractContainerNames(pod)}, nil
	}

	// Case 2: Workload controller (Deployment, StatefulSet, DaemonSet, ReplicaSet, Job)
	obj, err := c.DynamicClient.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("get %s %s/%s: %w", gvr.Resource, namespace, name, err)
	}

	matchLabels, found, _ := unstructured.NestedStringMap(obj.Object, "spec", "selector", "matchLabels")
	if !found || len(matchLabels) == 0 {
		return nil, nil, fmt.Errorf("resource %s/%s does not expose spec.selector.matchLabels", gvr.Resource, name)
	}

	selector := labels.Set(matchLabels).AsSelector().String()
	podList, err := c.ClusterClient.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, nil, fmt.Errorf("list pods for %s/%s: %w", gvr.Resource, name, err)
	}
	if len(podList.Items) == 0 {
		return nil, nil, nil
	}

	podNames := make([]string, 0, len(podList.Items))
	podContainers := make(map[string][]string, len(podList.Items))
	for i := range podList.Items {
		p := &podList.Items[i]
		podNames = append(podNames, p.Name)
		podContainers[p.Name] = extractContainerNames(p)
	}
	sort.Strings(podNames)

	return podNames, podContainers, nil
}

func extractContainerNames(pod *corev1.Pod) []string {
	names := make([]string, 0, len(pod.Spec.Containers)+len(pod.Spec.InitContainers))
	for _, c := range pod.Spec.Containers {
		names = append(names, c.Name)
	}
	for _, c := range pod.Spec.InitContainers {
		names = append(names, c.Name)
	}
	return names
}
