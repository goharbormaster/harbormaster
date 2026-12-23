package apps

import (
	"encoding/json"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func mustObj(t *testing.T, s string) unstructured.Unstructured {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return unstructured.Unstructured{Object: m}
}

func TestIngressAccessURL(t *testing.T) {
	https := mustObj(t, `{
		"metadata": {"name": "argocd-ingress", "labels": {"app.kubernetes.io/instance": "argocd"}},
		"spec": {
			"tls": [{"hosts": ["argocd.example.com"]}],
			"rules": [{"host": "argocd.example.com", "http": {"paths": [{"path": "/", "pathType": "Prefix"}]}}]
		}}`)
	if got := accessURLForRelease("argocd", []unstructured.Unstructured{https}, nil, ""); got != "https://argocd.example.com" {
		t.Errorf("https ingress = %q", got)
	}

	withPath := mustObj(t, `{
		"metadata": {"name": "grafana", "labels": {"app.kubernetes.io/instance": "grafana"}},
		"spec": {"rules": [{"host": "grafana.example.com", "http": {"paths": [{"path": "/grafana/", "pathType": "Prefix"}]}}]}}`)
	if got := accessURLForRelease("grafana", []unstructured.Unstructured{withPath}, nil, ""); got != "http://grafana.example.com/grafana/" {
		t.Errorf("path ingress = %q", got)
	}

	wildcard := mustObj(t, `{
		"metadata": {"name": "myapp-ing", "labels": {"app.kubernetes.io/instance": "myapp"}},
		"spec": {"rules": [{"host": "*.apps.example.com"}]}}`)
	if got := accessURLForRelease("myapp", []unstructured.Unstructured{wildcard}, nil, ""); got != "http://myapp.apps.example.com" {
		t.Errorf("wildcard ingress = %q", got)
	}

	noHost := mustObj(t, `{
		"metadata": {"name": "argocd-ingress", "labels": {"app.kubernetes.io/instance": "argocd"}},
		"spec": {"defaultBackend": {"service": {"name": "argocd-server", "port": {"number": 80}}}}}`)
	if got := accessURLForRelease("argocd", []unstructured.Unstructured{noHost}, nil, ""); got != "" {
		t.Errorf("hostless ingress = %q, want empty", got)
	}

	// Multi-path ingress (Harbor): the root path wins over /api/.
	multiPath := mustObj(t, `{
		"metadata": {"name": "harbor", "labels": {"app.kubernetes.io/instance": "harbor"}},
		"spec": {
			"tls": [{"hosts": ["harbor.example.com"]}],
			"rules": [{"host": "harbor.example.com", "http": {"paths": [
				{"path": "/api/", "pathType": "Prefix"},
				{"path": "/service/", "pathType": "Prefix"},
				{"path": "/", "pathType": "Prefix"}
			]}}]
		}}`)
	if got := accessURLForRelease("harbor", []unstructured.Unstructured{multiPath}, nil, ""); got != "https://harbor.example.com" {
		t.Errorf("multi-path ingress = %q, want the root URL", got)
	}
}

func TestServiceAccessURL(t *testing.T) {
	lb := mustObj(t, `{
		"metadata": {"name": "prometheus-server", "labels": {"app.kubernetes.io/instance": "prometheus"}},
		"spec": {"type": "LoadBalancer", "ports": [{"port": 8080}]},
		"status": {"loadBalancer": {"ingress": [{"hostname": "lb.example.com"}]}}}`)
	if got := accessURLForRelease("prometheus", nil, []unstructured.Unstructured{lb}, ""); got != "http://lb.example.com:8080" {
		t.Errorf("LB hostname = %q", got)
	}

	lbIP := mustObj(t, `{
		"metadata": {"name": "prometheus-server", "labels": {"app.kubernetes.io/instance": "prometheus"}},
		"spec": {"type": "LoadBalancer", "ports": [{"port": 443}]},
		"status": {"loadBalancer": {"ingress": [{"ip": "203.0.113.7"}]}}}`)
	if got := accessURLForRelease("prometheus", nil, []unstructured.Unstructured{lbIP}, ""); got != "https://203.0.113.7" {
		t.Errorf("LB ip:443 = %q", got)
	}

	lbPending := mustObj(t, `{
		"metadata": {"name": "prometheus-server", "labels": {"app.kubernetes.io/instance": "prometheus"}},
		"spec": {"type": "LoadBalancer", "ports": [{"port": 80}]}, "status": {}}`)
	if got := accessURLForRelease("prometheus", nil, []unstructured.Unstructured{lbPending}, ""); got != "" {
		t.Errorf("pending LB = %q, want empty", got)
	}

	nodePort := mustObj(t, `{
		"metadata": {"name": "longhorn-frontend", "labels": {"app.kubernetes.io/instance": "longhorn"}},
		"spec": {"type": "NodePort", "ports": [{"port": 80, "nodePort": 30080}]}}`)
	if got := accessURLForRelease("longhorn", nil, []unstructured.Unstructured{nodePort}, "192.168.1.10"); got != "http://192.168.1.10:30080" {
		t.Errorf("NodePort with node IP = %q", got)
	}
	if got := accessURLForRelease("longhorn", nil, []unstructured.Unstructured{nodePort}, ""); got != "" {
		t.Errorf("NodePort without node IP = %q, want empty", got)
	}

	clusterIP := mustObj(t, `{
		"metadata": {"name": "redis-master", "labels": {"app.kubernetes.io/instance": "redis"}},
		"spec": {"type": "ClusterIP", "ports": [{"port": 6379}]}}`)
	if got := accessURLForRelease("redis", nil, []unstructured.Unstructured{clusterIP}, "192.168.1.10"); got != "" {
		t.Errorf("ClusterIP = %q, want empty", got)
	}
}

func TestAccessURLPriorityAndOwnership(t *testing.T) {
	ing := mustObj(t, `{
		"metadata": {"name": "app-ing", "labels": {"app.kubernetes.io/instance": "app"}},
		"spec": {"rules": [{"host": "app.example.com"}]}}`)
	lb := mustObj(t, `{
		"metadata": {"name": "app-svc", "labels": {"app.kubernetes.io/instance": "app"}},
		"spec": {"type": "LoadBalancer", "ports": [{"port": 80}]},
		"status": {"loadBalancer": {"ingress": [{"ip": "203.0.113.9"}]}}}`)
	if got := accessURLForRelease("app", []unstructured.Unstructured{ing}, []unstructured.Unstructured{lb}, ""); got != "http://app.example.com" {
		t.Errorf("ingress should beat LB, got %q", got)
	}

	// Another release's ingress must not leak into this app's link.
	other := mustObj(t, `{
		"metadata": {"name": "other-ing", "labels": {"app.kubernetes.io/instance": "other"}},
		"spec": {"rules": [{"host": "other.example.com"}]}}`)
	if got := accessURLForRelease("app", []unstructured.Unstructured{other}, nil, ""); got != "" {
		t.Errorf("foreign ingress = %q, want empty", got)
	}

	// HarborMaster-managed manifest label also establishes ownership.
	managed := mustObj(t, `{
		"metadata": {"name": "web", "labels": {"harbormaster.io/app": "webui", "harbormaster.io/release": "webui"}},
		"spec": {"rules": [{"host": "web.example.com"}]}}`)
	if got := accessURLForRelease("webui", []unstructured.Unstructured{managed}, nil, ""); got != "http://web.example.com" {
		t.Errorf("managed-label ingress = %q", got)
	}

	// Name-prefix fallback applies only when no ownership labels exist.
	unlabeled := mustObj(t, `{
		"metadata": {"name": "grafana-ingress"},
		"spec": {"rules": [{"host": "grafana.example.com"}]}}`)
	if got := accessURLForRelease("grafana", []unstructured.Unstructured{unlabeled}, nil, ""); got != "http://grafana.example.com" {
		t.Errorf("name-fallback ingress = %q", got)
	}
	labeledOther := mustObj(t, `{
		"metadata": {"name": "grafana-ingress", "labels": {"app.kubernetes.io/instance": "something-else"}},
		"spec": {"rules": [{"host": "grafana.example.com"}]}}`)
	if got := accessURLForRelease("grafana", []unstructured.Unstructured{labeledOther}, nil, ""); got != "" {
		t.Errorf("labeled-foreign ingress = %q, want empty", got)
	}
}

func TestFirstNodeIPPrefersControlPlane(t *testing.T) {
	rec := model.ClusterRecord{Nodes: []model.Node{
		{Name: "worker-01", IP: "192.168.1.11", Role: model.NodeRoleWorker},
		{Name: "cp-01", IP: "192.168.1.10", Role: model.NodeRoleControlPlane},
	}}
	if got := firstNodeIP(rec); got != "192.168.1.10" {
		t.Errorf("firstNodeIP = %q, want control-plane IP", got)
	}
	if got := firstNodeIP(model.ClusterRecord{}); got != "" {
		t.Errorf("firstNodeIP empty record = %q, want empty", got)
	}
}

func TestWorkloadNotReady(t *testing.T) {
	workloads := []workloadReadiness{
		{release: "vault", ready: 0, desired: 1},
		{release: "ok", ready: 2, desired: 2},
	}
	if !workloadNotReady(workloads, "vault") {
		t.Error("a release with unready workloads must be pending")
	}
	if workloadNotReady(workloads, "ok") {
		t.Error("a ready release must stay deployed")
	}
	if workloadNotReady(workloads, "other") {
		t.Error("unknown releases keep the Helm status")
	}
}

func TestReleaseOwner(t *testing.T) {
	if got := releaseOwner(map[string]string{"app.kubernetes.io/instance": "a"}, nil); got != "a" {
		t.Errorf("label owner = %q", got)
	}
	if got := releaseOwner(nil, map[string]string{"meta.helm.sh/release-name": "b"}); got != "b" {
		t.Errorf("annotation owner = %q", got)
	}
}
