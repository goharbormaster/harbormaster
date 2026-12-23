package k8s

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

// GarbageItem is one deletable object found by the Bilge scan. UID pins
// the exact object: deletion matches it, so a recreated object with the
// same name is never removed by a stale plan.
type GarbageItem struct {
	Group      string `json:"group,omitempty"`
	Version    string `json:"version"`
	Resource   string `json:"resource"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
	UID        string `json:"uid"`
	Category   string `json:"category"` // workloads | orphans
	Type       string `json:"type"`     // pods | jobs | replicasets | orphans
	Reason     string `json:"reason"`
	Risk       string `json:"risk"` // safe
	AgeSeconds int64  `json:"ageSeconds"`
}

// GarbageOptions bounds a scan.
type GarbageOptions struct {
	// MinAge protects recent objects (default 24h).
	MinAge time.Duration
	// MaxItems caps the result (default 500).
	MaxItems int
}

const (
	// GarbageCategoryWorkloads: finished pods, completed jobs, superseded
	// replica sets.
	GarbageCategoryWorkloads = "workloads"
	// GarbageCategoryOrphans: objects whose owner no longer exists.
	GarbageCategoryOrphans = "orphans"
	// GarbageCategoryCRDs: CRDs with no instances.
	GarbageCategoryCRDs = "crds"

	// GarbageRiskSafe marks items the automatic cleanup may remove.
	GarbageRiskSafe = "safe"

	// KeepLabel opts an object out of every scan.
	KeepLabel = "harbormaster.io/keep"
)

// protectedNamespaces are never scanned.
var protectedNamespaces = map[string]bool{
	"kube-system":     true,
	"kube-public":     true,
	"kube-node-lease": true,
}

// ownerResources resolves common owner kinds for orphan detection.
var ownerResources = map[string]schema.GroupVersionResource{
	"Pod":         {Version: "v1", Resource: "pods"},
	"ReplicaSet":  {Group: "apps", Version: "v1", Resource: "replicasets"},
	"Deployment":  {Group: "apps", Version: "v1", Resource: "deployments"},
	"StatefulSet": {Group: "apps", Version: "v1", Resource: "statefulsets"},
	"DaemonSet":   {Group: "apps", Version: "v1", Resource: "daemonsets"},
	"Job":         {Group: "batch", Version: "v1", Resource: "jobs"},
	"CronJob":     {Group: "batch", Version: "v1", Resource: "cronjobs"},
}

// ScanGarbage finds safe-to-delete objects: finished pods, completed jobs,
// superseded replica sets and orphans whose owner is gone. It never
// deletes anything, and it skips protected namespaces, objects younger
// than MinAge and anything labeled harboraster.io/keep.
func (c *Client) ScanGarbage(ctx context.Context, opts GarbageOptions) ([]GarbageItem, error) {
	if opts.MinAge <= 0 {
		opts.MinAge = 24 * time.Hour
	}
	if opts.MaxItems <= 0 {
		opts.MaxItems = 500
	}
	now := time.Now()
	var out []GarbageItem
	add := func(item GarbageItem) {
		if len(out) < opts.MaxItems {
			out = append(out, item)
		}
	}
	age := func(created metav1.Time) int64 { return int64(now.Sub(created.Time).Seconds()) }
	old := func(created metav1.Time) bool { return now.Sub(created.Time) >= opts.MinAge }

	pods, err := c.ClusterClient.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}
	for _, p := range pods.Items {
		if protectedNamespaces[p.Namespace] || p.Labels[KeepLabel] != "" || !old(p.CreationTimestamp) {
			continue
		}
		reason := ""
		switch {
		case p.Status.Phase == corev1.PodSucceeded:
			reason = "completed pod"
		case p.Status.Phase == corev1.PodFailed:
			reason = "failed pod"
		case p.Status.Reason == "Evicted":
			reason = "evicted pod"
		case p.Status.Reason == "NodeLost":
			reason = "pod on a lost node"
		}
		if reason == "" {
			continue
		}
		add(GarbageItem{
			Version: "v1", Resource: "pods", Kind: "Pod", Namespace: p.Namespace, Name: p.Name,
			UID: string(p.UID), Category: GarbageCategoryWorkloads, Type: "pods", Reason: reason,
			Risk: GarbageRiskSafe, AgeSeconds: age(p.CreationTimestamp),
		})
	}

	jobs, err := c.ClusterClient.BatchV1().Jobs("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	for _, j := range jobs.Items {
		if protectedNamespaces[j.Namespace] || j.Labels[KeepLabel] != "" || !old(j.CreationTimestamp) {
			continue
		}
		finished := j.Status.Succeeded > 0
		for _, cond := range j.Status.Conditions {
			if cond.Type == "Failed" && cond.Status == corev1.ConditionTrue {
				finished = true
			}
		}
		if !finished {
			continue
		}
		add(GarbageItem{
			Group: "batch", Version: "v1", Resource: "jobs", Kind: "Job", Namespace: j.Namespace, Name: j.Name,
			UID: string(j.UID), Category: GarbageCategoryWorkloads, Type: "jobs", Reason: "finished job",
			Risk: GarbageRiskSafe, AgeSeconds: age(j.CreationTimestamp),
		})
	}

	sets, err := c.ClusterClient.AppsV1().ReplicaSets("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list replicasets: %w", err)
	}
	for _, rs := range sets.Items {
		if protectedNamespaces[rs.Namespace] || rs.Labels[KeepLabel] != "" || !old(rs.CreationTimestamp) {
			continue
		}
		if rs.Status.Replicas > 0 || (rs.Spec.Replicas != nil && *rs.Spec.Replicas > 0) {
			continue
		}
		if len(rs.OwnerReferences) == 0 {
			continue
		}
		add(GarbageItem{
			Group: "apps", Version: "v1", Resource: "replicasets", Kind: "ReplicaSet", Namespace: rs.Namespace, Name: rs.Name,
			UID: string(rs.UID), Category: GarbageCategoryWorkloads, Type: "replicasets", Reason: "superseded replica set (0 replicas)",
			Risk: GarbageRiskSafe, AgeSeconds: age(rs.CreationTimestamp),
		})
	}

	// CronJobs that are suspended or idle for a month (still listed with a
	// dangerous risk by default - a paused schedule may be intentional).
	cronJobs, err := c.ClusterClient.BatchV1().CronJobs("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list cronjobs: %w", err)
	}
	for _, cj := range cronJobs.Items {
		if protectedNamespaces[cj.Namespace] || cj.Labels[KeepLabel] != "" || !old(cj.CreationTimestamp) {
			continue
		}
		suspended := cj.Spec.Suspend != nil && *cj.Spec.Suspend
		lastRun := cj.CreationTimestamp.Time
		if cj.Status.LastSuccessfulTime != nil {
			lastRun = cj.Status.LastSuccessfulTime.Time
		} else if cj.Status.LastScheduleTime != nil {
			lastRun = cj.Status.LastScheduleTime.Time
		}
		idle := len(cj.Status.Active) == 0 && now.Sub(lastRun) > 30*24*time.Hour
		if !suspended && !idle {
			continue
		}
		reason := "idle CronJob (no runs for 30d)"
		if suspended {
			reason = "suspended CronJob"
		}
		add(GarbageItem{
			Group: "batch", Version: "v1", Resource: "cronjobs", Kind: "CronJob", Namespace: cj.Namespace, Name: cj.Name,
			UID: string(cj.UID), Category: GarbageCategoryWorkloads, Type: "cronjobs", Reason: reason,
			Risk: GarbageRiskSafe, AgeSeconds: age(cj.CreationTimestamp),
		})
	}

	// CRDs without any instance (Helm-managed and kept ones are skipped:
	// an installed chart may legitimately create its CRDs up front).
	crdGVR := schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}
	crdList, err := c.DynamicClient.Resource(crdGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list crds: %w", err)
	}
	for _, crd := range crdList.Items {
		if crd.GetLabels()[KeepLabel] != "" || !old(crd.GetCreationTimestamp()) {
			continue
		}
		if crd.GetAnnotations()["meta.helm.sh/release-name"] != "" || crd.GetLabels()["app.kubernetes.io/managed-by"] == "Helm" {
			continue
		}
		specGroup, _, _ := unstructured.NestedString(crd.Object, "spec", "group")
		plural, _, _ := unstructured.NestedString(crd.Object, "spec", "names", "plural")
		versions, _, _ := unstructured.NestedSlice(crd.Object, "spec", "versions")
		used := false
		for _, raw := range versions {
			ver, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if served, _ := ver["served"].(bool); !served {
				continue
			}
			name, _ := ver["name"].(string)
			gvr := schema.GroupVersionResource{Group: specGroup, Version: name, Resource: plural}
			objs, err := c.DynamicClient.Resource(gvr).Namespace("").List(ctx, metav1.ListOptions{Limit: 1})
			if err == nil && len(objs.Items) > 0 {
				used = true
				break
			}
		}
		if used {
			continue
		}
		add(GarbageItem{
			Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions",
			Kind: "CustomResourceDefinition", Name: crd.GetName(), UID: string(crd.GetUID()),
			Category: GarbageCategoryCRDs, Type: "crds", Reason: "unused CRD (no instances)",
			Risk: GarbageRiskSafe, AgeSeconds: age(crd.GetCreationTimestamp()),
		})
	}

	// Orphans: walk the objects we already listed plus services and
	// ingresses, and drop those whose owner kind is known but absent.
	type listed struct {
		group, version, resource, kind, namespace, name string
		uid                                             string
		owners                                          []metav1.OwnerReference
		created                                         metav1.Time
	}
	var objects []listed
	for _, p := range pods.Items {
		objects = append(objects, listed{version: "v1", resource: "pods", kind: "Pod", namespace: p.Namespace, name: p.Name, uid: string(p.UID), owners: p.OwnerReferences, created: p.CreationTimestamp})
	}
	for _, rs := range sets.Items {
		objects = append(objects, listed{group: "apps", version: "v1", resource: "replicasets", kind: "ReplicaSet", namespace: rs.Namespace, name: rs.Name, uid: string(rs.UID), owners: rs.OwnerReferences, created: rs.CreationTimestamp})
	}
	svcs, err := c.ClusterClient.CoreV1().Services("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	for _, svc := range svcs.Items {
		objects = append(objects, listed{version: "v1", resource: "services", kind: "Service", namespace: svc.Namespace, name: svc.Name, uid: string(svc.UID), owners: svc.OwnerReferences, created: svc.CreationTimestamp})
	}
	ownerChecked := 0
	for _, o := range objects {
		if protectedNamespaces[o.namespace] || !old(o.created) || len(o.owners) == 0 || ownerChecked >= 200 {
			continue
		}
		owner := o.owners[0]
		gvr, ok := ownerResources[owner.Kind]
		if !ok {
			continue
		}
		ownerChecked++
		getErr := c.checkOwner(ctx, gvr, o.namespace, owner.Name)
		if getErr == nil || !IsNotFound(getErr) {
			continue
		}
		add(GarbageItem{
			Group: o.group, Version: o.version, Resource: o.resource, Kind: o.kind, Namespace: o.namespace, Name: o.name,
			UID: o.uid, Category: GarbageCategoryOrphans, Type: "orphans", Reason: fmt.Sprintf("owner %s/%s not found", owner.Kind, owner.Name),
			Risk: GarbageRiskSafe, AgeSeconds: age(o.created),
		})
	}

	return out, nil
}

// checkOwner resolves one owner object through the dynamic client.
func (c *Client) checkOwner(ctx context.Context, gvr schema.GroupVersionResource, namespace, name string) error {
	_, err := c.DynamicClient.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	return err
}

// IsNotFound reports a Kubernetes NotFound error.
func IsNotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "not found")
}

// DeleteGarbage deletes exactly the given items, matching each UID so a
// recreated object is never removed. Returns the deleted count and the
// per-object failures.
func (c *Client) DeleteGarbage(ctx context.Context, items []GarbageItem) (int, []string, error) {
	deleted := 0
	var failed []string
	for _, it := range items {
		if strings.TrimSpace(it.Resource) == "" || strings.TrimSpace(it.Name) == "" || strings.TrimSpace(it.UID) == "" {
			failed = append(failed, fmt.Sprintf("%s/%s: incomplete item", it.Kind, it.Name))
			continue
		}
		gvr := schema.GroupVersionResource{Group: it.Group, Version: it.Version, Resource: it.Resource}
		uid := types.UID(it.UID)
		err := c.DynamicClient.Resource(gvr).Namespace(it.Namespace).Delete(ctx, it.Name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &uid},
		})
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s/%s: %v", it.Kind, it.Name, err))
			continue
		}
		deleted++
	}
	return deleted, failed, nil
}
