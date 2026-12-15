package k8s

import (
	"context"
	"encoding/json"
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

func extractObjectStatus(raw map[string]any) string {
	statusMap, ok := raw["status"].(map[string]any)
	if !ok {
		return ""
	}
	if phase, ok := statusMap["phase"].(string); ok && phase != "" {
		return phase
	}
	if ready, ok := statusMap["readyReplicas"]; ok {
		return fmt.Sprintf("Ready: %v/%v", ready, statusMap["replicas"])
	}
	if conds, ok := statusMap["conditions"].([]any); ok && len(conds) > 0 {
		if last, ok := conds[len(conds)-1].(map[string]any); ok {
			if t, ok := last["type"].(string); ok {
				return fmt.Sprintf("%s=%v", t, last["status"])
			}
		}
	}

	b, _ := json.Marshal(statusMap)
	if len(b) > 60 {
		return string(b[:57]) + "..."
	}
	return string(b)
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
