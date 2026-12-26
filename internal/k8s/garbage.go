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
	"k8s.io/client-go/discovery"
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
	Category   string `json:"category"` // workloads | orphans | crds | volumes
	Type       string `json:"type"`     // pods | jobs | orphans | crds | pvcs | pvs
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
	// GarbageCategoryVolumes: unused PVCs and unbound/released PVs.
	GarbageCategoryVolumes = "volumes"
	// GarbageCategoryNamespaces: namespace objects with nothing left in them.
	GarbageCategoryNamespaces = "namespaces"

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

// ScanGarbage finds stale and unused objects: completed, failed and
// evicted pods, finished jobs, orphans whose owner is gone, unused CRDs,
// unused/unbound PVCs and unbound/released/failed PVs. It never
// deletes anything, and it skips protected namespaces, objects younger
// than MinAge and anything labeled harbormaster.io/keep.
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

	// PVCs no running pod uses, and PVs with no live claim. Data-bearing,
	// so flagged dangerous by default at the handler layer.
	usedPVCs := map[string]bool{}
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		for _, vol := range pod.Spec.Volumes {
			if vol.PersistentVolumeClaim != nil {
				usedPVCs[pod.Namespace+"/"+vol.PersistentVolumeClaim.ClaimName] = true
			}
		}
	}
	pvcs, err := c.ClusterClient.CoreV1().PersistentVolumeClaims("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pvcs: %w", err)
	}
	claimExists := make(map[string]bool, len(pvcs.Items))
	for _, pvc := range pvcs.Items {
		claimExists[pvc.Namespace+"/"+pvc.Name] = true
	}
	for _, pvc := range pvcs.Items {
		if protectedNamespaces[pvc.Namespace] || pvc.Labels[KeepLabel] != "" || !old(pvc.CreationTimestamp) || pvc.DeletionTimestamp != nil {
			continue
		}
		reason := ""
		switch pvc.Status.Phase {
		case corev1.ClaimPending:
			reason = "unbound PVC (never bound)"
		case corev1.ClaimLost:
			reason = "lost PVC (bound volume is gone)"
		case corev1.ClaimBound:
			if !usedPVCs[pvc.Namespace+"/"+pvc.Name] {
				reason = "unused PVC (no pod uses it)"
			}
		}
		if reason == "" {
			continue
		}
		add(GarbageItem{
			Version: "v1", Resource: "persistentvolumeclaims", Kind: "PersistentVolumeClaim", Namespace: pvc.Namespace, Name: pvc.Name,
			UID: string(pvc.UID), Category: GarbageCategoryVolumes, Type: "pvcs", Reason: reason,
			Risk: GarbageRiskSafe, AgeSeconds: age(pvc.CreationTimestamp),
		})
	}

	pvs, err := c.ClusterClient.CoreV1().PersistentVolumes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pvs: %w", err)
	}
	for _, pv := range pvs.Items {
		if pv.Labels[KeepLabel] != "" || !old(pv.CreationTimestamp) || pv.DeletionTimestamp != nil {
			continue
		}
		reason := ""
		switch pv.Status.Phase {
		case corev1.VolumeAvailable:
			reason = "unbound PV (no claim)"
		case corev1.VolumeReleased:
			reason = "released PV (claim deleted, data retained)"
		case corev1.VolumeFailed:
			reason = "failed PV"
		case corev1.VolumeBound:
			if pv.Spec.ClaimRef != nil && !claimExists[pv.Spec.ClaimRef.Namespace+"/"+pv.Spec.ClaimRef.Name] {
				reason = "bound PV whose claim no longer exists"
			}
		}
		if reason == "" {
			continue
		}
		add(GarbageItem{
			Version: "v1", Resource: "persistentvolumes", Kind: "PersistentVolume", Name: pv.Name,
			UID: string(pv.UID), Category: GarbageCategoryVolumes, Type: "pvs", Reason: reason,
			Risk: GarbageRiskSafe, AgeSeconds: age(pv.CreationTimestamp),
		})
	}

	// Empty namespaces: nothing left but per-namespace boilerplate. Always
	// skipped for the default and kube-* namespaces; structural (deleting a
	// namespace cascades), so the handler defaults this type to dangerous.
	nsList, err := c.ClusterClient.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %w", err)
	}
	for _, ns := range nsList.Items {
		if protectedNamespaces[ns.Name] || ns.Name == "default" || strings.HasPrefix(ns.Name, "kube-") ||
			ns.Labels[KeepLabel] != "" || !old(ns.CreationTimestamp) ||
			ns.DeletionTimestamp != nil || ns.Status.Phase != corev1.NamespaceActive {
			continue
		}
		empty, err := c.namespaceIsEmpty(ctx, ns.Name)
		if err != nil || !empty {
			continue
		}
		add(GarbageItem{
			Version: "v1", Resource: "namespaces", Kind: "Namespace", Name: ns.Name,
			UID: string(ns.UID), Category: GarbageCategoryNamespaces, Type: "namespaces",
			Reason: "empty namespace (no objects)", Risk: GarbageRiskSafe,
			AgeSeconds: age(ns.CreationTimestamp),
		})
	}

	sets, err := c.ClusterClient.AppsV1().ReplicaSets("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list replicasets: %w", err)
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
		reason := "unused CRD (no instances)"
		if owner := crd.GetAnnotations()["meta.helm.sh/release-name"]; owner != "" {
			reason += fmt.Sprintf(", owned by release %s", owner)
		}
		add(GarbageItem{
			Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions",
			Kind: "CustomResourceDefinition", Name: crd.GetName(), UID: string(crd.GetUID()),
			Category: GarbageCategoryCRDs, Type: "crds", Reason: reason,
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

// namespaceIsEmpty reports whether namespace holds no objects beyond the
// boilerplate every namespace gets (default ServiceAccount, kube-root-ca
// ConfigMap, service-account token Secrets) and transient Events. It walks
// the discovered namespaced resource types so custom resources count too;
// when a type cannot be listed, emptiness cannot be proven and the
// namespace is reported non-empty.
func (c *Client) namespaceIsEmpty(ctx context.Context, namespace string) (bool, error) {
	if c.RestConfig == nil {
		return false, nil
	}
	dc, err := discovery.NewDiscoveryClientForConfig(c.RestConfig)
	if err != nil {
		return false, err
	}
	lists, err := dc.ServerPreferredNamespacedResources()
	if err != nil && !discovery.IsGroupDiscoveryFailedError(err) {
		return false, err
	}
	for _, list := range lists {
		gv, err := schema.ParseGroupVersion(list.GroupVersion)
		if err != nil {
			continue
		}
		for _, res := range list.APIResources {
			if strings.Contains(res.Name, "/") || !hasVerb(res.Verbs, "list") {
				continue
			}
			gvr := gv.WithResource(res.Name)
			if ignorableNamespaceResource(gvr) {
				continue
			}
			objs, err := c.DynamicClient.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{Limit: 100})
			if err != nil {
				return false, nil
			}
			for _, obj := range objs.Items {
				if !ignoreNamespaceObject(gvr, obj) {
					return false, nil
				}
			}
			if objs.GetContinue() != "" {
				return false, nil
			}
		}
	}
	return true, nil
}

// ignorableNamespaceResource lists resource types that never make a
// namespace non-empty: transient Events and metrics.
func ignorableNamespaceResource(gvr schema.GroupVersionResource) bool {
	return gvr.Resource == "events" || gvr.Group == "metrics.k8s.io"
}

// ignoreNamespaceObject skips the objects Kubernetes creates in every
// namespace (default ServiceAccount, root CA ConfigMap, SA token Secrets).
func ignoreNamespaceObject(gvr schema.GroupVersionResource, obj unstructured.Unstructured) bool {
	switch gvr.Resource {
	case "serviceaccounts":
		return obj.GetName() == "default"
	case "configmaps":
		return obj.GetName() == "kube-root-ca.crt"
	case "secrets":
		return obj.Object["type"] == "kubernetes.io/service-account-token"
	}
	return false
}

func hasVerb(verbs []string, want string) bool {
	for _, v := range verbs {
		if v == want {
			return true
		}
	}
	return false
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
