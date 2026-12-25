package k8s

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func namespaceTestObj(kind, name string, fields map[string]any) unstructured.Unstructured {
	u := unstructured.Unstructured{Object: map[string]any{
		"kind":     kind,
		"metadata": map[string]any{"name": name},
	}}
	for k, v := range fields {
		u.Object[k] = v
	}
	return u
}

func TestIgnoreNamespaceObject(t *testing.T) {
	sa := schema.GroupVersionResource{Version: "v1", Resource: "serviceaccounts"}
	cm := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	sec := schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	pods := schema.GroupVersionResource{Version: "v1", Resource: "pods"}

	cases := []struct {
		gvr  schema.GroupVersionResource
		obj  unstructured.Unstructured
		want bool
	}{
		{sa, namespaceTestObj("ServiceAccount", "default", nil), true},
		{sa, namespaceTestObj("ServiceAccount", "builder", nil), false},
		{cm, namespaceTestObj("ConfigMap", "kube-root-ca.crt", nil), true},
		{cm, namespaceTestObj("ConfigMap", "app-config", nil), false},
		{sec, namespaceTestObj("Secret", "token", map[string]any{"type": "kubernetes.io/service-account-token"}), true},
		{sec, namespaceTestObj("Secret", "db", map[string]any{"type": "Opaque"}), false},
		{pods, namespaceTestObj("Pod", "running", nil), false},
	}
	for _, tc := range cases {
		if got := ignoreNamespaceObject(tc.gvr, tc.obj); got != tc.want {
			t.Errorf("ignoreNamespaceObject(%s/%s) = %v, want %v", tc.gvr.Resource, tc.obj.GetName(), got, tc.want)
		}
	}
}

func TestIgnorableNamespaceResourceAndVerbs(t *testing.T) {
	if !ignorableNamespaceResource(schema.GroupVersionResource{Version: "v1", Resource: "events"}) {
		t.Error("events must be ignorable")
	}
	if !ignorableNamespaceResource(schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "pods"}) {
		t.Error("metrics resources must be ignorable")
	}
	if ignorableNamespaceResource(schema.GroupVersionResource{Version: "v1", Resource: "pods"}) {
		t.Error("pods must count as objects")
	}
	if !hasVerb([]string{"get", "list", "watch"}, "list") {
		t.Error("hasVerb must find list")
	}
	if hasVerb([]string{"get"}, "list") {
		t.Error("hasVerb must not invent list")
	}
}
