package k8s

import "testing"

type objMeta struct {
	labels      map[string]any
	annotations map[string]any
	owners      []map[string]any
}

func releaseObj(kind, name, uid string, m objMeta) ObjectItem {
	meta := map[string]any{"name": name, "uid": uid}
	if m.labels != nil {
		meta["labels"] = m.labels
	}
	if m.annotations != nil {
		meta["annotations"] = m.annotations
	}
	if len(m.owners) > 0 {
		refs := make([]any, 0, len(m.owners))
		for _, o := range m.owners {
			refs = append(refs, o)
		}
		meta["ownerReferences"] = refs
	}
	return ObjectItem{Kind: kind, Name: name, Raw: map[string]any{"metadata": meta}}
}

// helmAnnotations mirrors what Helm actually records on release objects.
func helmAnnotations(release, ns string) map[string]any {
	return map[string]any{
		"meta.helm.sh/release-name":      release,
		"meta.helm.sh/release-namespace": ns,
	}
}

func TestFilterReleaseObjects(t *testing.T) {
	ownerRef := func(uid string) map[string]any {
		return map[string]any{"kind": "Deployment", "name": "x", "uid": uid}
	}
	all := []ObjectItem{
		releaseObj("Deployment", "ingress", "uid-dep", objMeta{annotations: helmAnnotations("ingress-nginx", "ingress-nginx")}),
		releaseObj("ReplicaSet", "ingress-6f8c", "uid-rs", objMeta{owners: []map[string]any{ownerRef("uid-dep")}}),
		releaseObj("Pod", "ingress-6f8c-abc", "uid-pod", objMeta{owners: []map[string]any{ownerRef("uid-rs")}}),
		// Same release name in another namespace: not ours.
		releaseObj("Secret", "other", "uid-other", objMeta{annotations: helmAnnotations("ingress-nginx", "other-ns")}),
		// Unrelated object with no owner chain into the release.
		releaseObj("Pod", "unrelated", "uid-unrelated", objMeta{owners: []map[string]any{ownerRef("uid-nobody")}}),
		// Cluster-scoped root of the release.
		releaseObj("ClusterRole", "ingress", "uid-cr", objMeta{annotations: helmAnnotations("ingress-nginx", "ingress-nginx")}),
		// Manifest/kustomize app tracked by HarborMaster labels.
		releaseObj("ConfigMap", "manifest-config", "uid-manifest", objMeta{labels: map[string]any{"harbormaster.io/release": "ingress-nginx"}}),
		// Older Helm recorded the release on labels.
		releaseObj("ServiceAccount", "legacy", "uid-legacy", objMeta{labels: helmAnnotations("ingress-nginx", "ingress-nginx")}),
	}

	got := FilterReleaseObjects(all, "ingress-nginx", "ingress-nginx")
	names := make(map[string]bool, len(got))
	for _, it := range got {
		names[it.Name] = true
	}
	for _, want := range []string{"ingress", "ingress-6f8c", "ingress-6f8c-abc", "manifest-config", "legacy"} {
		if !names[want] {
			t.Errorf("missing %q in %v", want, names)
		}
	}
	if names["other"] || names["unrelated"] {
		t.Errorf("filter leaked unrelated objects: %v", names)
	}
	if len(got) != 6 {
		t.Errorf("kept %d objects, want 6 (deployment, rs, pod, clusterrole, manifest config, legacy)", len(got))
	}

	if out := FilterReleaseObjects(all, "ingress-nginx", "nope"); len(out) != 0 {
		t.Errorf("unknown release = %d objects, want 0", len(out))
	}
}
