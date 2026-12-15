package k8s

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// NodesAllReady reports whether every node has Ready=True. An
// empty node list is not ready.
func NodesAllReady(nodes []corev1.Node) bool {
	if len(nodes) == 0 {
		return false
	}
	for i := range nodes {
		ready := false
		for _, cond := range nodes[i].Status.Conditions {
			if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
				ready = true
				break
			}
		}
		if !ready {
			return false
		}
	}
	return true
}

// AllNodesReady lists nodes and reports whether all are Ready.
// The second result is false when the check itself failed
// (connect/list error), so callers can distinguish "unknown" from
// "known not-ready".
func (c *Client) AllNodesReady(ctx context.Context) (bool, bool) {
	ctx = c.resolveContext(ctx)
	list, err := c.ClusterClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, false
	}
	return NodesAllReady(list.Items), true
}
