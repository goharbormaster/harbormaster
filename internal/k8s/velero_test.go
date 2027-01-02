package k8s

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func veleroObj(kind, namespace, name string, spec, status map[string]any) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "velero.io/v1",
		"kind":       kind,
		"metadata":   map[string]any{"name": name, "namespace": namespace},
	}}
	if spec != nil {
		obj.Object["spec"] = spec
	}
	if status != nil {
		obj.Object["status"] = status
	}
	return obj
}

func TestVeleroListing(t *testing.T) {
	backupsGVR := schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backups"}
	locationsGVR := schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backupstoragelocations"}
	// The fake tracker deep-copies JSON, so numbers must be int64.
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{backupsGVR: "BackupList", locationsGVR: "BackupStorageLocationList"},
		veleroObj("Backup", "velero", "older", map[string]any{"expiration": "720h0m0s"}, map[string]any{
			"phase": "Completed", "startTimestamp": "2026-12-29T10:00:00Z",
			"completionTimestamp": "2026-12-29T10:05:00Z",
			"progress":            map[string]any{"totalItems": int64(120), "itemsBackedUp": int64(120)},
		}),
		veleroObj("Backup", "velero", "newer",
			map[string]any{"storageLocation": "default", "includedNamespaces": []any{"demo"},
				"excludedNamespaces": []any{"kube-system"},
				"includedResources":  []any{"pods", "deployments"},
				"excludedResources":  []any{"secrets"},
				"expiration":         "720h0m0s"},
			map[string]any{
				"phase": "PartiallyFailed", "startTimestamp": "2026-12-30T09:00:00Z",
				"progress": map[string]any{"totalItems": int64(10), "itemsBackedUp": int64(9)},
				"errors":   int64(1), "warnings": int64(2), "failureReason": "some item failed",
				"validationErrors":         []any{"invalid hook"},
				"volumeSnapshotsAttempted": int64(2), "volumeSnapshotsCompleted": int64(1),
			}),
		veleroObj("Backup", "velero", "never-started", nil, nil),
		veleroObj("BackupStorageLocation", "velero", "default", map[string]any{"provider": "aws"},
			map[string]any{"phase": "Unavailable", "message": "bucket missing"}),
	)
	c := &Client{DynamicClient: dyn}

	backups, err := c.ListVeleroBackups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 3 {
		t.Fatalf("got %d backups, want 3", len(backups))
	}
	// Newest first; never-started sorts by creation time (zero) last.
	if backups[0].Name != "newer" || backups[1].Name != "older" || backups[2].Name != "never-started" {
		t.Errorf("order = %s, %s, %s", backups[0].Name, backups[1].Name, backups[2].Name)
	}
	n := backups[0]
	if n.Phase != "PartiallyFailed" || n.TotalItems != 10 || n.ItemsBackedUp != 9 || n.Errors != 1 || n.Warnings != 2 {
		t.Errorf("newer flattened wrong: %+v", n)
	}
	if n.FailureReason != "some item failed" || n.StorageLocation != "default" || n.Expiration != "720h0m0s" {
		t.Errorf("newer fields wrong: %+v", n)
	}
	if len(n.IncludedNamespaces) != 1 || n.IncludedNamespaces[0] != "demo" {
		t.Errorf("includedNamespaces = %v", n.IncludedNamespaces)
	}
	if len(n.ExcludedNamespaces) != 1 || n.ExcludedNamespaces[0] != "kube-system" {
		t.Errorf("excludedNamespaces = %v", n.ExcludedNamespaces)
	}
	if len(n.IncludedResources) != 2 || n.IncludedResources[0] != "pods" {
		t.Errorf("includedResources = %v", n.IncludedResources)
	}
	if len(n.ExcludedResources) != 1 || n.ExcludedResources[0] != "secrets" {
		t.Errorf("excludedResources = %v", n.ExcludedResources)
	}
	if len(n.ValidationErrors) != 1 || n.ValidationErrors[0] != "invalid hook" {
		t.Errorf("validationErrors = %v", n.ValidationErrors)
	}
	if n.VolumeSnapshotsAttempted != 2 || n.VolumeSnapshotsCompleted != 1 {
		t.Errorf("volume snapshots = %d/%d", n.VolumeSnapshotsCompleted, n.VolumeSnapshotsAttempted)
	}
	if backups[2].Phase != "" || backups[2].TotalItems != 0 {
		t.Errorf("empty status must flatten to zero values: %+v", backups[2])
	}

	locs, err := c.ListVeleroBackupLocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].Phase != "Unavailable" || locs[0].Provider != "aws" || locs[0].Message != "bucket missing" {
		t.Errorf("locations = %+v", locs)
	}
}

func TestParseVeleroBackupContents(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	items := []struct{ name, body string }{
		{"resources/pods/default/a.json", `{"apiVersion":"v1","kind":"Pod","metadata":{"namespace":"default"}}`},
		{"resources/pods/default/b.json", `{"apiVersion":"v1","kind":"Pod","metadata":{"namespace":"default"}}`},
		{"resources/pods/kube-system/c.json", `{"apiVersion":"v1","kind":"Pod","metadata":{"namespace":"kube-system"}}`},
		{"resources/deployments.apps/default/d.json", `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"namespace":"default"}}`},
		{"resources/nodes/n1.json", `{"apiVersion":"v1","kind":"Node","metadata":{}}`},
		{"resources/pods/default/broken.json", `not json`},
		{"metadata/version", "v1"},
	}
	for _, it := range items {
		if err := tw.WriteHeader(&tar.Header{Name: it.name, Mode: 0o644, Size: int64(len(it.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(it.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := parseVeleroBackupContents(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d resource types, want 3: %+v", len(got), got)
	}
	// Sorted by kind: Deployment, Node, Pod.
	if got[0].Kind != "Deployment" || got[0].APIVersion != "apps/v1" || got[0].Count != 1 {
		t.Errorf("deployment row = %+v", got[0])
	}
	if got[1].Kind != "Node" || got[1].Namespaces[""] != 1 {
		t.Errorf("node row = %+v", got[1])
	}
	if got[2].Kind != "Pod" || got[2].Count != 3 || got[2].Namespaces["default"] != 2 || got[2].Namespaces["kube-system"] != 1 {
		t.Errorf("pod row = %+v", got[2])
	}
}

func TestExtractVeleroLogIssues(t *testing.T) {
	log := `time="2026-12-30T10:00:00Z" level=info msg="Starting backup"
time="2026-12-30T10:00:01Z" level=error msg="Error backing up item" backup=velero/b error="pod not found"
time="2026-12-30T10:00:02Z" level=warning msg="Skipping item" item=pods/x
`
	errs, warnings := extractVeleroLogIssues(log)
	if len(errs) != 1 || !strings.HasPrefix(errs[0], "level=error") || !strings.Contains(errs[0], "pod not found") {
		t.Errorf("errors = %v", errs)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Skipping item") {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestServiceHostTarget(t *testing.T) {
	c := &Client{RestConfig: &rest.Config{}}
	if cs, err := kubernetes.NewForConfig(&rest.Config{Host: "https://127.0.0.1:6443"}); err == nil {
		c.ClusterClient = cs
	} else {
		t.Fatal(err)
	}
	cases := map[string]struct {
		ok   bool
		want serviceHost
	}{
		"http://minio.minio.svc.cluster.local:9000/velero/b.tar.gz": {true, serviceHost{service: "minio", namespace: "minio", port: "9000"}},
		"http://minio.minio.svc:9000/x":                             {true, serviceHost{service: "minio", namespace: "minio", port: "9000"}},
		"https://s3.example.com:443/x":                              {false, serviceHost{}},
		"http://minio.minio.svc.cluster.local/x":                    {true, serviceHost{service: "minio", namespace: "minio", port: "80"}},
	}
	for raw, tc := range cases {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		got, ok := c.serviceHostTarget(u)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s => %+v, %v; want %+v, %v", raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestVeleroListErr(t *testing.T) {
	gr := schema.GroupResource{Group: "velero.io", Resource: "backups"}
	if !errors.Is(veleroListErr(apierrors.NewNotFound(gr, "")), ErrVeleroNotInstalled) {
		t.Error("missing velero.io resource type must map to ErrVeleroNotInstalled")
	}
	forbidden := apierrors.NewForbidden(gr, "", errors.New("rbac"))
	if !errors.Is(veleroListErr(forbidden), forbidden) {
		t.Error("RBAC errors must pass through unchanged")
	}
}

func TestVeleroCreateAndGet(t *testing.T) {
	backupsGVR := schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backups"}
	locationsGVR := schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backupstoragelocations"}
	restoresGVR := schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "restores"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{backupsGVR: "BackupList", locationsGVR: "BackupStorageLocationList", restoresGVR: "RestoreList"},
		veleroObj("BackupStorageLocation", "velero-system", "default", map[string]any{"provider": "aws"}, nil),
	)
	c := &Client{DynamicClient: dyn}

	ns, err := c.VeleroNamespace(context.Background())
	if err != nil || ns != "velero-system" {
		t.Fatalf("VeleroNamespace = %q, %v; want the storage location's namespace", ns, err)
	}

	created, err := c.CreateVeleroBackup(context.Background(), VeleroBackupSpec{
		Name: "hm-demo-1", Namespace: ns, ClusterID: "clu_1", TTL: "720h0m0s", IncludeNS: []string{"demo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "hm-demo-1" || created.Namespace != ns {
		t.Errorf("created = %+v", created)
	}

	obj, err := dyn.Resource(backupsGVR).Namespace(ns).Get(context.Background(), "hm-demo-1", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := nestedString(obj, "metadata", "labels", "harbormaster.io/managed"); got != "true" {
		t.Errorf("managed label = %q", got)
	}
	if got := nestedStrings(obj, "spec", "includedNamespaces"); len(got) != 1 || got[0] != "demo" {
		t.Errorf("includedNamespaces = %v", got)
	}
	if _, err := c.GetVeleroBackup(context.Background(), ns, "hm-demo-1"); err != nil {
		t.Errorf("GetVeleroBackup: %v", err)
	}

	restore, err := c.CreateVeleroRestore(context.Background(), VeleroRestoreSpec{
		Name: "hm-restore-1", Namespace: ns, Backup: "hm-demo-1", IncludeNS: []string{"demo"}, RestorePV: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if restore.Name != "hm-restore-1" || restore.BackupName != "hm-demo-1" {
		t.Errorf("restore = %+v", restore)
	}
	robj, err := dyn.Resource(restoresGVR).Namespace(ns).Get(context.Background(), "hm-restore-1", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got, _, _ := unstructured.NestedBool(robj.Object, "spec", "restorePVs"); !got {
		t.Error("restorePVs must be set")
	}
	if _, err := c.GetVeleroRestore(context.Background(), ns, "hm-restore-1"); err != nil {
		t.Errorf("GetVeleroRestore: %v", err)
	}

	if err := c.DeleteVeleroBackup(context.Background(), ns, "hm-demo-1"); err != nil {
		t.Fatalf("DeleteVeleroBackup: %v", err)
	}
	if _, err := c.GetVeleroBackup(context.Background(), ns, "hm-demo-1"); !apierrors.IsNotFound(err) {
		t.Errorf("backup must be gone after delete, got %v", err)
	}
}
