package apps

import (
	"context"
	"net"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// IngressAddress detects the external address of a cluster's ingress
// entry point: the LoadBalancer ingress IP of a service. Ingress-controller
// looking services (nginx, traefik, ingress) win over other balancers;
// ok=false when nothing is exposed yet (e.g. a bare kind cluster, whose
// LoadBalancer stays pending).
func (m *Manager) IngressAddress(ctx context.Context, rec model.ClusterRecord, kubeconfigPath string) (string, bool, error) {
	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if err != nil {
		return "", false, err
	}
	svcs, err := client.ClusterClient.CoreV1().Services("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", false, err
	}
	best := ""
	bestScore := -1
	for _, svc := range svcs.Items {
		if svc.Spec.Type != corev1.ServiceTypeLoadBalancer {
			continue
		}
		addr := ""
		for _, ing := range svc.Status.LoadBalancer.Ingress {
			if ip := strings.TrimSpace(ing.IP); ip != "" && net.ParseIP(ip) != nil {
				addr = ip
				break
			}
			// A hostname is only usable when it is itself an address.
			if host := strings.TrimSpace(ing.Hostname); host != "" && net.ParseIP(host) != nil {
				addr = host
				break
			}
		}
		if addr == "" {
			continue
		}
		name := strings.ToLower(svc.Name)
		score := 0
		switch {
		case strings.Contains(name, "ingress") || strings.Contains(name, "nginx") || strings.Contains(name, "traefik"):
			score = 2
		case svc.Namespace == "kube-system":
			score = 1
		}
		if score > bestScore {
			best, bestScore = addr, score
		}
	}
	return best, best != "", nil
}
