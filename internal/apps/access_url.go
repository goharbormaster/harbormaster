package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Web-UI access URLs for installed apps. When an installed app exposes
// a reachable endpoint (Ingress host, LoadBalancer service, or NodePort
// service), the installed-apps inventory carries a ready-to-open URL so
// operators can jump straight from HarborMaster to the app's UI.

var (
	ingressGVR = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}
	serviceGVR = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}
)

// firstNodeIP picks the node IP used to build NodePort URLs: prefer a
// control-plane node, else the first node with an IP.
func firstNodeIP(rec model.ClusterRecord) string {
	for _, n := range rec.Nodes {
		if n.Role == model.NodeRoleControlPlane && n.IP != "" {
			return n.IP
		}
	}
	for _, n := range rec.Nodes {
		if n.IP != "" {
			return n.IP
		}
	}
	return ""
}

// ownedByRelease reports whether a (namespaced) object belongs to the
// given release: Helm's app.kubernetes.io/instance label, HarborMaster's
// release tracking label, or — only when neither label is present — a
// name equal/prefixed by the release name.
func ownedByRelease(obj unstructured.Unstructured, release string) bool {
	labels := obj.GetLabels()
	if v, ok := labels["app.kubernetes.io/instance"]; ok {
		return v == release
	}
	if v, ok := labels[LabelRelease]; ok {
		return v == release
	}
	name := obj.GetName()
	return name == release || strings.HasPrefix(name, release+"-")
}

// accessURLForRelease resolves the best external URL for a release from
// candidate Ingress/Service objects: Ingress host first, then
// LoadBalancer, then NodePort (via nodeIP). Deterministic: candidates
// are considered in name order.
func accessURLForRelease(release string, ingresses, services []unstructured.Unstructured, nodeIP string) string {
	ownedIng := filterOwned(ingresses, release)
	slices.SortFunc(ownedIng, func(a, b unstructured.Unstructured) int {
		return strings.Compare(a.GetName(), b.GetName())
	})
	for _, ing := range ownedIng {
		if url := ingressAccessURL(ing, release); url != "" {
			return url
		}
	}

	ownedSvc := filterOwned(services, release)
	slices.SortFunc(ownedSvc, func(a, b unstructured.Unstructured) int {
		return strings.Compare(a.GetName(), b.GetName())
	})
	for _, svc := range ownedSvc {
		if url := serviceAccessURL(svc, nodeIP, "LoadBalancer"); url != "" {
			return url
		}
	}
	for _, svc := range ownedSvc {
		if url := serviceAccessURL(svc, nodeIP, "NodePort"); url != "" {
			return url
		}
	}
	return ""
}

func filterOwned(objs []unstructured.Unstructured, release string) []unstructured.Unstructured {
	out := make([]unstructured.Unstructured, 0, len(objs))
	for _, o := range objs {
		if ownedByRelease(o, release) {
			out = append(out, o)
		}
	}
	return out
}

func nestedMapList(obj map[string]any, fields ...string) []map[string]any {
	raw, found, err := unstructured.NestedSlice(obj, fields...)
	if !found || err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// ingressAccessURL builds scheme://host[:port][/path] from an Ingress.
// Wildcard hosts (*.example.com) get the release name substituted.
func ingressAccessURL(ing unstructured.Unstructured, release string) string {
	scheme := "http"
	if tls := nestedMapList(ing.Object, "spec", "tls"); len(tls) > 0 {
		scheme = "https"
	}
	for _, rule := range nestedMapList(ing.Object, "spec", "rules") {
		host, _ := rule["host"].(string)
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		if strings.HasPrefix(host, "*.") {
			host = release + host[1:]
		}
		path := ""
		httpBlock, _ := rule["http"].(map[string]any)
		if httpBlock != nil {
			if paths, ok := httpBlock["paths"].([]any); ok {
				// A root path wins: multi-path ingresses (Harbor exposes /
				// plus /api, /service, ...) must link to the UI, not an API
				// prefix. Sub-path-only apps (e.g. Grafana at /grafana)
				// keep their path.
				first := ""
				hasRoot := false
				for _, p := range paths {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					pv, _ := pm["path"].(string)
					if pv == "/" {
						hasRoot = true
						break
					}
					if pv != "" && first == "" {
						first = pv
						if !strings.HasPrefix(first, "/") {
							first = "/" + first
						}
					}
				}
				if !hasRoot {
					path = first
				}
			}
		}
		return fmt.Sprintf("%s://%s%s", scheme, host, path)
	}
	return ""
}

// serviceAccessURL builds a URL for a LoadBalancer or NodePort service.
// Other types (ClusterIP, ExternalName) are not externally reachable.
func serviceAccessURL(svc unstructured.Unstructured, nodeIP, wantType string) string {
	typ, found, _ := unstructured.NestedString(svc.Object, "spec", "type")
	if !found || typ != wantType {
		return ""
	}
	ports := nestedMapList(svc.Object, "spec", "ports")
	if len(ports) == 0 {
		return ""
	}
	port := asInt64(ports[0]["port"])

	switch wantType {
	case "LoadBalancer":
		ingresses := nestedMapList(svc.Object, "status", "loadBalancer", "ingress")
		host := ""
		for _, e := range ingresses {
			if h, _ := e["hostname"].(string); h != "" {
				host = h
				break
			}
			if ip, _ := e["ip"].(string); ip != "" {
				host = ip
				break
			}
		}
		if host == "" {
			return ""
		}
		switch port {
		case 0, 80:
			return "http://" + host
		case 443:
			return "https://" + host
		default:
			return fmt.Sprintf("http://%s:%d", host, port)
		}
	case "NodePort":
		nodePort := asInt64(ports[0]["nodePort"])
		if nodeIP == "" || nodePort == 0 {
			return ""
		}
		return fmt.Sprintf("http://%s:%d", nodeIP, nodePort)
	}
	return ""
}

type nsAccess struct {
	ingresses []unstructured.Unstructured
	services  []unstructured.Unstructured
	workloads []workloadReadiness
}

// workloadReadiness is one controller's replica state, attributed to its
// Helm release.
type workloadReadiness struct {
	release string
	ready   int32
	desired int32
}

// releaseOwner resolves the Helm release that owns a workload.
func releaseOwner(labels, annotations map[string]string) string {
	if v := labels["app.kubernetes.io/instance"]; v != "" {
		return v
	}
	return annotations["meta.helm.sh/release-name"]
}

// workloadNotReady reports whether a release's workloads are still short
// of their desired replicas: Helm reports "deployed" as soon as the objects
// apply, not when pods actually run.
func workloadNotReady(workloads []workloadReadiness, release string) bool {
	for _, wl := range workloads {
		if wl.release == release && wl.ready < wl.desired {
			return true
		}
	}
	return false
}

// fetchNSAccess lists Ingresses and Services in a namespace via the
// dynamic client (best effort: failures yield partial/empty results so
// the inventory itself never breaks because link resolution failed).
func fetchNSAccess(ctx context.Context, client *k8s.Client, ns string) nsAccess {
	var acc nsAccess
	if client == nil || client.DynamicClient == nil {
		return acc
	}
	if list, err := client.DynamicClient.Resource(ingressGVR).Namespace(ns).List(ctx, metav1.ListOptions{}); err == nil {
		acc.ingresses = list.Items
	}
	if list, err := client.DynamicClient.Resource(serviceGVR).Namespace(ns).List(ctx, metav1.ListOptions{}); err == nil {
		acc.services = list.Items
	}
	// Workload readiness powers the release status (pending until ready).
	if client.ClusterClient != nil {
		if list, err := client.ClusterClient.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{}); err == nil {
			for _, d := range list.Items {
				desired := int32(1)
				if d.Spec.Replicas != nil {
					desired = *d.Spec.Replicas
				}
				acc.workloads = append(acc.workloads, workloadReadiness{
					release: releaseOwner(d.Labels, d.Annotations), ready: d.Status.ReadyReplicas, desired: desired,
				})
			}
		}
		if list, err := client.ClusterClient.AppsV1().StatefulSets(ns).List(ctx, metav1.ListOptions{}); err == nil {
			for _, st := range list.Items {
				desired := int32(1)
				if st.Spec.Replicas != nil {
					desired = *st.Spec.Replicas
				}
				acc.workloads = append(acc.workloads, workloadReadiness{
					release: releaseOwner(st.Labels, st.Annotations), ready: st.Status.ReadyReplicas, desired: desired,
				})
			}
		}
		if list, err := client.ClusterClient.AppsV1().DaemonSets(ns).List(ctx, metav1.ListOptions{}); err == nil {
			for _, ds := range list.Items {
				acc.workloads = append(acc.workloads, workloadReadiness{
					release: releaseOwner(ds.Labels, ds.Annotations), ready: ds.Status.NumberReady, desired: ds.Status.DesiredNumberScheduled,
				})
			}
		}
	}
	return acc
}
