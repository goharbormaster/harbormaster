package k8s

import (
	"context"
	"fmt"
	"sort"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

// ListDynamicResources fetches objects of any built-in or CRD resource kind.
func (c *Client) ListDynamicResources(ctx context.Context, gvr schema.GroupVersionResource, namespace string, namespaced bool) ([]ObjectItem, error) {
	ctx = c.resolveContext(ctx)

	list, err := c.dynamicResource(gvr, namespace, namespaced).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", gvr.Resource, err)
	}

	items := make([]ObjectItem, 0, len(list.Items))
	for _, obj := range list.Items {
		items = append(items, ObjectItem{
			Name:      obj.GetName(),
			Namespace: obj.GetNamespace(),
			Kind:      obj.GetKind(),
			Group:     gvr.Group,
			Version:   gvr.Version,
			Resource:  gvr.Resource,
			Age:       formatAge(obj.GetCreationTimestamp().Time),
			Status:    extractObjectStatus(obj.Object),
			Raw:       obj.Object,
		})
	}
	return items, nil
}

// maxAllKindsItems caps the aggregate all-kinds listing so a huge
// cluster cannot produce an unbounded response.
const maxAllKindsItems = 2000

// ListAllKindsResources lists objects across every discovered
// listable kind (built-in + CRDs): within one namespace when
// namespace is a concrete name, or cluster-wide for ""/"_all"
// (which also includes cluster-scoped kinds). Per-kind failures
// (RBAC, broken aggregated APIs) skip that kind instead of
// failing the whole listing. Results are sorted by
// kind/namespace/name and capped at maxAllKindsItems.
func (c *Client) ListAllKindsResources(ctx context.Context, namespace string) ([]ObjectItem, error) {
	ctx = c.resolveContext(ctx)

	resources, discErr := discoverListableResources(c.ClusterClient.Discovery())
	if len(resources) == 0 && discErr != nil {
		// Discovery itself failed (unreachable apiserver, bad CA):
		// a real cluster always exposes built-in kinds, so zero
		// discoveries means broken discovery, not an empty cluster.
		// (Partial aggregated-discovery failures still yield the
		// healthy groups' lists and proceed below.)
		return nil, fmt.Errorf("discover resources: %w", discErr)
	}
	clusterWide := namespace == "" || namespace == "_all"

	items := make([]ObjectItem, 0, 256)
	attempted, succeeded := 0, 0
	var firstErr error
	for _, res := range resources {
		if !res.Namespaced && !clusterWide {
			continue
		}
		attempted++
		gvr := schema.GroupVersionResource{Group: res.Group, Version: res.Version, Resource: res.Name}
		got, err := c.ListDynamicResources(ctx, gvr, namespace, res.Namespaced)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		succeeded++
		items = append(items, got...)
		if len(items) >= maxAllKindsItems {
			items = items[:maxAllKindsItems]
			break
		}
	}
	if attempted > 0 && succeeded == 0 {
		// Every kind failed (unreachable apiserver, bad CA/RBAC):
		// surface the error instead of masquerading as an empty
		// cluster, mirroring the single-kind endpoint's behavior.
		return nil, fmt.Errorf("list all kinds: %w", firstErr)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		if items[i].Namespace != items[j].Namespace {
			return items[i].Namespace < items[j].Namespace
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

// UpdateDynamicResource updates an existing built-in or CRD object from a JSON/map payload.
func (c *Client) UpdateDynamicResource(ctx context.Context, gvr schema.GroupVersionResource, namespace string, namespaced bool, rawObj map[string]any) error {
	ctx = c.resolveContext(ctx)

	u := &unstructured.Unstructured{Object: rawObj}
	if _, err := c.dynamicResource(gvr, namespace, namespaced).Update(ctx, u, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("update %s %q: %w", gvr.Resource, u.GetName(), err)
	}
	return nil
}

// DeleteDynamicResource deletes a built-in or CRD object by GroupVersionResource, namespace, and name.
func (c *Client) DeleteDynamicResource(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string, namespaced bool) error {
	ctx = c.resolveContext(ctx)

	if err := c.dynamicResource(gvr, namespace, namespaced).Delete(ctx, name, metav1.DeleteOptions{}); err != nil {
		return fmt.Errorf("delete %s %q: %w", gvr.Resource, name, err)
	}
	return nil
}

// --- Private Helpers ---

func (c *Client) resolveContext(ctx context.Context) context.Context {
	if ctx != nil {
		return ctx
	}
	if c.Context != nil {
		return c.Context
	}
	return context.Background()
}

func (c *Client) dynamicResource(gvr schema.GroupVersionResource, namespace string, namespaced bool) dynamic.ResourceInterface {
	if namespaced && namespace != "" && namespace != "_all" {
		return c.DynamicClient.Resource(gvr).Namespace(namespace)
	}
	return c.DynamicClient.Resource(gvr)
}

// extractObjectStatus summarizes an object's status for the UI badge:
// phase, workload readiness, the last condition, or a load-balancer
// address. It never dumps raw status JSON - an empty badge is better than
// an unreadable one.
func extractObjectStatus(raw map[string]any) string {
	statusMap, ok := raw["status"].(map[string]any)
	if !ok {
		return ""
	}
	if phase, ok := statusMap["phase"].(string); ok && phase != "" {
		return phase
	}
	// Workload rollups (Deployment/ReplicaSet/StatefulSet/DaemonSet).
	desired := statusMap["replicas"]
	if desired == nil {
		desired = statusMap["desiredNumberScheduled"]
	}
	if desired != nil {
		ready := statusMap["readyReplicas"]
		if ready == nil {
			ready = statusMap["numberReady"]
		}
		if ready == nil {
			ready = 0
		}
		return fmt.Sprintf("Ready: %v/%v", ready, desired)
	}
	if conds, ok := statusMap["conditions"].([]any); ok && len(conds) > 0 {
		if last, ok := conds[len(conds)-1].(map[string]any); ok {
			if t, ok := last["type"].(string); ok {
				return fmt.Sprintf("%s=%v", t, last["status"])
			}
		}
	}
	if lb, ok := statusMap["loadBalancer"].(map[string]any); ok {
		spec, _ := raw["spec"].(map[string]any)
		if spec == nil || spec["type"] != "LoadBalancer" {
			return ""
		}
		if ing, ok := lb["ingress"].([]any); ok && len(ing) > 0 {
			if m, ok := ing[0].(map[string]any); ok {
				if ip, ok := m["ip"].(string); ok && ip != "" {
					return "LB: " + ip
				}
				if hn, ok := m["hostname"].(string); ok && hn != "" {
					return "LB: " + hn
				}
			}
		}
		return "LB: pending"
	}
	if succ, ok := statusMap["succeeded"]; ok {
		return fmt.Sprintf("Succeeded: %v", succ)
	}
	return ""
}

func formatAge(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// ReleaseObjects lists the objects belonging to one Helm release:
// objects carrying Helm's release labels (meta.helm.sh/release-name and
// -namespace) plus everything owned transitively through ownerReferences
// (ReplicaSets, Pods, Jobs, custom resources, ...). Cluster-wide listing
// filtered in memory - bounded like ListAllKindsResources.
func (c *Client) ReleaseObjects(ctx context.Context, namespace, release string) ([]ObjectItem, error) {
	all, err := c.ListAllKindsResources(ctx, "_all")
	if err != nil {
		return nil, err
	}
	return FilterReleaseObjects(all, namespace, release), nil
}

// FilterReleaseObjects keeps one release's objects from an all-kinds
// listing: Helm release labels mark the roots, ownerReferences pull in
// their transitive children. A release with no labelled objects yields an
// empty slice.
func FilterReleaseObjects(all []ObjectItem, namespace, release string) []ObjectItem {
	meta := make([]objectMetaInfo, len(all))
	owned := make(map[string]bool)
	for i, it := range all {
		meta[i] = objectMetaOf(it.Raw)
		// Helm records its release on annotations (older Helm also set
		// labels), so accept either.
		helmName := meta[i].annotations["meta.helm.sh/release-name"]
		if helmName == "" {
			helmName = meta[i].labels["meta.helm.sh/release-name"]
		}
		helmNS := meta[i].annotations["meta.helm.sh/release-namespace"]
		if helmNS == "" {
			helmNS = meta[i].labels["meta.helm.sh/release-namespace"]
		}
		if helmName == release && helmNS == namespace {
			owned[meta[i].uid] = true
		}
		// Manifest/kustomize apps are tracked by HarborMaster's own
		// labels instead of Helm's (internal/apps LabelRelease).
		if meta[i].labels["harbormaster.io/release"] == release {
			owned[meta[i].uid] = true
		}
	}
	// Monotone owner walk (only adds), so cycles terminate.
	for changed := true; changed; {
		changed = false
		for i := range all {
			if owned[meta[i].uid] {
				continue
			}
			for _, ref := range meta[i].owners {
				if owned[ref] {
					owned[meta[i].uid] = true
					changed = true
					break
				}
			}
		}
	}
	out := make([]ObjectItem, 0, len(owned))
	for i, it := range all {
		if owned[meta[i].uid] {
			out = append(out, it)
		}
	}
	return out
}

// stringMap converts a decoded metadata map (map[string]any) to strings.
func stringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out
}

// objectMetaInfo is the metadata the release filter needs from a raw object.
type objectMetaInfo struct {
	uid         string
	labels      map[string]string
	annotations map[string]string
	owners      []string // owner uids
}

func objectMetaOf(raw map[string]any) objectMetaInfo {
	var out objectMetaInfo
	meta, _ := raw["metadata"].(map[string]any)
	if meta == nil {
		return out
	}
	out.uid, _ = meta["uid"].(string)
	out.labels = stringMap(meta["labels"])
	out.annotations = stringMap(meta["annotations"])
	if refs, ok := meta["ownerReferences"].([]any); ok {
		for _, r := range refs {
			if m, ok := r.(map[string]any); ok {
				if uid, ok := m["uid"].(string); ok && uid != "" {
					out.owners = append(out.owners, uid)
				}
			}
		}
	}
	return out
}
