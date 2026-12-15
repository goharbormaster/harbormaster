package apps

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestCollectImageTargets(t *testing.T) {
	imgID := "ghcr.io/argoproj/argo-cd@v2.11.0@sha256:abc123"
	pods := []corev1.Pod{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "argocd-server-58c9f4d9c7-x1",
				Namespace: "argocd",
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "ReplicaSet", Name: "argocd-server-58c9f4d9c7"},
				},
			},
			Spec: corev1.PodSpec{
				InitContainers: []corev1.Container{{Name: "init-permissions", Image: "docker.io/library/busybox:1.36"}},
				Containers:     []corev1.Container{{Name: "argocd-server", Image: "ghcr.io/argoproj/argo-cd:v2.11.0"}},
			},
			Status: corev1.PodStatus{
				ContainerStatuses: []corev1.ContainerStatus{{Name: "argocd-server", ImageID: imgID}},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "argocd-server-58c9f4d9c7-x2",
				Namespace: "argocd",
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "ReplicaSet", Name: "argocd-server-58c9f4d9c7"},
				},
			},
			Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "argocd-server", Image: "ghcr.io/argoproj/argo-cd:v2.11.0"}}},
			Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "argocd-server", ImageID: imgID}}},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "web-0", Namespace: "default"},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Image: "docker.io/library/nginx:latest"}}},
		},
	}

	targets := collectImageTargets(pods)
	if len(targets) != 3 {
		t.Fatalf("targets = %d, want 3 (argo-cd digest, busybox, nginx): %+v", len(targets), targets)
	}
	byRef := map[string]imageTarget{}
	for _, tg := range targets {
		byRef[tg.Ref] = tg
	}
	argo, ok := byRef[imgID]
	if !ok {
		t.Fatalf("no target for imageID ref; refs: %v", byRef)
	}
	if len(argo.Usages) != 2 {
		t.Errorf("argo usages = %d, want 2: %+v", len(argo.Usages), argo.Usages)
	}
	if argo.Image != "ghcr.io/argoproj/argo-cd:v2.11.0" || argo.ImageID != imgID {
		t.Errorf("argo image fields wrong: %+v", argo)
	}
	// ReplicaSet hash trimmed to the Deployment name.
	if argo.Usages[0].Workload != "argocd-server" {
		t.Errorf("workload = %q, want argocd-server", argo.Usages[0].Workload)
	}
	// No status imageID: ref falls back to the spec image, workload
	// falls back to the pod name.
	ng, ok := byRef["docker.io/library/nginx:latest"]
	if !ok {
		t.Fatalf("no nginx target by spec image ref: %v", byRef)
	}
	if ng.Usages[0].Workload != "web-0" {
		t.Errorf("nginx workload = %q, want web-0 (pod name fallback)", ng.Usages[0].Workload)
	}
	if _, ok := byRef["docker.io/library/busybox:1.36"]; !ok {
		t.Errorf("init container image missing from targets: %v", byRef)
	}
}

func TestTrimReplicaSetHash(t *testing.T) {
	cases := map[string]string{
		"argocd-server-58c9f4d9c7": "argocd-server",
		"web-7d9f8c5b6":            "web",
		"myapp":                    "myapp",
		"stateful-0":               "stateful-0", // suffix too short
		"job-runner-abc":           "job-runner-abc",
	}
	for in, want := range cases {
		if got := trimReplicaSetHash(in); got != want {
			t.Errorf("trimReplicaSetHash(%q) = %q, want %q", in, got, want)
		}
	}
}
