package k8s

import (
	"context"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestNodePlaceholderPodName(t *testing.T) {
	cases := map[string]string{
		"demo-worker-01.k8s.local":    "node-demo-worker-01-k8s-local",
		"Prod_CP-2.example.local":     "node-prod-cp-2-example-local",
		"a":                           "node-a",
		"..weird..name..":             "node-weird-name",
		strings.Repeat("x", 100):      "node-" + strings.Repeat("x", 58),
		strings.Repeat("x", 57) + "-": "node-" + strings.Repeat("x", 57),
	}
	for in, want := range cases {
		if got := NodePlaceholderPodName(in); got != want {
			t.Errorf("NodePlaceholderPodName(%q) = %q, want %q", in, got, want)
		}
		if n := len(NodePlaceholderPodName(in)); n > 63 {
			t.Errorf("NodePlaceholderPodName(%q) length %d exceeds 63", in, n)
		}
	}
}

func TestNodePlaceholderPodShape(t *testing.T) {
	rec := model.ClusterRecord{
		ID:   "0123456789abcdef0123456789abcdef",
		Name: "demo",
		Config: model.ClusterConfig{
			Worker: model.NodePoolConfig{
				Role:     model.NodeRoleWorker,
				VMConfig: model.CreateVMArgs{CPU: 4, RAM: 8192},
			},
		},
	}
	node := model.Node{Name: "demo-worker-03.k8s.local", Role: model.NodeRoleWorker}
	pod := NodePlaceholderPod(rec, node)

	if pod.Namespace != "harbormaster-01234567" {
		t.Errorf("namespace = %q, want harbormaster-01234567", pod.Namespace)
	}
	if pod.Spec.NodeName != node.Name {
		t.Errorf("spec.nodeName = %q, want pinned %q", pod.Spec.NodeName, node.Name)
	}
	if !IsNodePlaceholderPod(pod) {
		t.Error("placeholder pod not recognized by IsNodePlaceholderPod")
	}
	if got := pod.Labels[NodePlaceholderClusterIDLabel]; got != rec.ID {
		t.Errorf("cluster-id label = %q, want %q", got, rec.ID)
	}
	if got := pod.Annotations["harbormaster.io/node-name"]; got != node.Name {
		t.Errorf("node-name annotation = %q, want %q", got, node.Name)
	}
	if got := pod.Annotations["harbormaster.io/target-cpu"]; got != "4" {
		t.Errorf("target-cpu annotation = %q, want 4", got)
	}
	if got := pod.Annotations["harbormaster.io/target-memory-mb"]; got != "8192" {
		t.Errorf("target-memory-mb annotation = %q, want 8192", got)
	}
	if len(pod.Spec.Containers) != 1 {
		t.Fatalf("containers = %d, want 1", len(pod.Spec.Containers))
	}
	req := pod.Spec.Containers[0].Resources.Requests
	cpuQ := req[corev1.ResourceCPU]
	memQ := req[corev1.ResourceMemory]
	if cpuQ.String() != "1m" || memQ.String() != "1Mi" {
		t.Errorf("requests = %v, want token 1m/1Mi (representation, not reservation)", req)
	}
}

func TestNodePlaceholderNamespaceFallback(t *testing.T) {
	if got := NodePlaceholderNamespace(model.ClusterRecord{}); got != "harbormaster-system" {
		t.Errorf("empty ID namespace = %q, want harbormaster-system", got)
	}
}

func TestLegacyPlaceholderPodRecognized(t *testing.T) {
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name:      "node-demo-worker-01",
		Namespace: "kubemanager-01234567",
		Labels: map[string]string{
			legacyManagedByLabel:     "kubemanager-node",
			legacyClusterIDLabel:     "0123456789abcdef0123456789abcdef",
			"app.kubernetes.io/name": "kubemanager-node-placeholder",
		},
	}}
	if !IsNodePlaceholderPod(pod) {
		t.Fatal("legacy kubemanager placeholder pod must be recognized")
	}
	if got := LegacyPlaceholderNamespace(model.ClusterRecord{ID: "0123456789abcdef0123456789abcdef"}); got != "kubemanager-01234567" {
		t.Errorf("legacy namespace = %q, want kubemanager-01234567", got)
	}
}

func TestCleanupLegacyPlaceholderNamespace(t *testing.T) {
	rec := model.ClusterRecord{ID: "0123456789abcdef0123456789abcdef"}
	legacyNS := func(labels map[string]string) *corev1.Namespace {
		return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kubemanager-01234567", Labels: labels}}
	}
	placeholderPod := func(ns string) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
			Name: "node-demo-worker-01", Namespace: ns,
			Labels: map[string]string{legacyManagedByLabel: "kubemanager-node"},
		}}
	}
	ctx := context.Background()

	// Managed legacy namespace holding only placeholder Pods: deleted.
	client := fake.NewSimpleClientset(
		legacyNS(map[string]string{legacyManagedByLabel: "kubemanager-node"}),
		placeholderPod("kubemanager-01234567"),
	)
	cleanupLegacyPlaceholderNamespace(ctx, client, rec)
	if _, err := client.CoreV1().Namespaces().Get(ctx, "kubemanager-01234567", metav1.GetOptions{}); err == nil {
		t.Fatal("managed legacy namespace with only placeholder pods should be deleted")
	}

	// Legacy namespace containing a foreign Pod: kept.
	client = fake.NewSimpleClientset(
		legacyNS(map[string]string{legacyManagedByLabel: "kubemanager-node"}),
		placeholderPod("kubemanager-01234567"),
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "real-app", Namespace: "kubemanager-01234567"}},
	)
	cleanupLegacyPlaceholderNamespace(ctx, client, rec)
	if _, err := client.CoreV1().Namespaces().Get(ctx, "kubemanager-01234567", metav1.GetOptions{}); err != nil {
		t.Fatalf("legacy namespace with foreign pods must be kept: %v", err)
	}

	// Unlabeled namespace that merely shares the prefix: kept.
	client = fake.NewSimpleClientset(legacyNS(nil), placeholderPod("kubemanager-01234567"))
	cleanupLegacyPlaceholderNamespace(ctx, client, rec)
	if _, err := client.CoreV1().Namespaces().Get(ctx, "kubemanager-01234567", metav1.GetOptions{}); err != nil {
		t.Fatalf("unlabeled legacy-prefixed namespace must be kept: %v", err)
	}
}
