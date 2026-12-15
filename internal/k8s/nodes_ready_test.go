package k8s

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func nodeWithReady(name string, ready corev1.ConditionStatus) corev1.Node {
	return corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
			{Type: corev1.NodeReady, Status: ready},
		}},
	}
}

func TestNodesAllReady(t *testing.T) {
	if NodesAllReady(nil) {
		t.Error("empty node list must not be ready")
	}
	if !NodesAllReady([]corev1.Node{nodeWithReady("cp", corev1.ConditionTrue), nodeWithReady("w", corev1.ConditionTrue)}) {
		t.Error("all ready must be true")
	}
	if NodesAllReady([]corev1.Node{nodeWithReady("cp", corev1.ConditionTrue), nodeWithReady("w", corev1.ConditionUnknown)}) {
		t.Error("unknown worker must not be ready")
	}
	if NodesAllReady([]corev1.Node{nodeWithReady("cp", corev1.ConditionTrue), nodeWithReady("w", corev1.ConditionFalse)}) {
		t.Error("false worker must not be ready")
	}
	// No Ready condition at all.
	bare := corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "bare"}}
	if NodesAllReady([]corev1.Node{bare}) {
		t.Error("node without Ready condition must not be ready")
	}
}
