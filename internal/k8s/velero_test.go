package k8s

import (
	"context"
	"errors"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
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
