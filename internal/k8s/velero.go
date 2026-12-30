package k8s

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// ErrVeleroNotInstalled is returned when the velero.io/v1 CRDs are
// absent from the cluster (Velero not installed from the app catalog).
var ErrVeleroNotInstalled = errors.New("velero is not installed")

var (
	veleroBackupsGVR   = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backups"}
	veleroLocationsGVR = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backupstoragelocations"}
	veleroRestoresGVR  = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "restores"}
)

// VeleroBackup is a flattened velero.io/v1 Backup. Backups are
// namespaced but listed across all namespaces so Velero's install
// namespace does not need to be known.
type VeleroBackup struct {
	Name                     string   `json:"name"`
	Namespace                string   `json:"namespace"`
	Phase                    string   `json:"phase"`
	StorageLocation          string   `json:"storageLocation,omitempty"`
	IncludedNamespaces       []string `json:"includedNamespaces,omitempty"`
	ExcludedNamespaces       []string `json:"excludedNamespaces,omitempty"`
	IncludedResources        []string `json:"includedResources,omitempty"`
	ExcludedResources        []string `json:"excludedResources,omitempty"`
	TotalItems               int      `json:"totalItems"`
	ItemsBackedUp            int      `json:"itemsBackedUp"`
	Errors                   int      `json:"errors"`
	Warnings                 int      `json:"warnings"`
	ValidationErrors         []string `json:"validationErrors,omitempty"`
	VolumeSnapshotsAttempted int      `json:"volumeSnapshotsAttempted,omitempty"`
	VolumeSnapshotsCompleted int      `json:"volumeSnapshotsCompleted,omitempty"`
	FailureReason            string   `json:"failureReason,omitempty"`
	StartTimestamp           string   `json:"startTimestamp,omitempty"`
	CompletionTimestamp      string   `json:"completionTimestamp,omitempty"`
	Expiration               string   `json:"expiration,omitempty"`

	// startSort orders the list: start time, else creation time.
	startSort time.Time
}

// VeleroBackupLocation is a flattened velero.io/v1 BackupStorageLocation.
type VeleroBackupLocation struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Provider  string `json:"provider"`
	Phase     string `json:"phase"`
	Message   string `json:"message,omitempty"`
}

// ListVeleroBackups lists every Backup in the cluster, newest first.
func (c *Client) ListVeleroBackups(ctx context.Context) ([]VeleroBackup, error) {
	list, err := c.DynamicClient.Resource(veleroBackupsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, veleroListErr(err)
	}
	out := make([]VeleroBackup, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, flattenVeleroBackup(&list.Items[i]))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].startSort.After(out[j].startSort) })
	return out, nil
}

func flattenVeleroBackup(obj *unstructured.Unstructured) VeleroBackup {
	b := VeleroBackup{
		Name:                     obj.GetName(),
		Namespace:                obj.GetNamespace(),
		Phase:                    nestedString(obj, "status", "phase"),
		StorageLocation:          nestedString(obj, "spec", "storageLocation"),
		IncludedNamespaces:       nestedStrings(obj, "spec", "includedNamespaces"),
		ExcludedNamespaces:       nestedStrings(obj, "spec", "excludedNamespaces"),
		IncludedResources:        nestedStrings(obj, "spec", "includedResources"),
		ExcludedResources:        nestedStrings(obj, "spec", "excludedResources"),
		TotalItems:               nestedInt(obj, "status", "progress", "totalItems"),
		ItemsBackedUp:            nestedInt(obj, "status", "progress", "itemsBackedUp"),
		Errors:                   nestedInt(obj, "status", "errors"),
		Warnings:                 nestedInt(obj, "status", "warnings"),
		ValidationErrors:         nestedStrings(obj, "status", "validationErrors"),
		VolumeSnapshotsAttempted: nestedInt(obj, "status", "volumeSnapshotsAttempted"),
		VolumeSnapshotsCompleted: nestedInt(obj, "status", "volumeSnapshotsCompleted"),
		FailureReason:            nestedString(obj, "status", "failureReason"),
		StartTimestamp:           nestedString(obj, "status", "startTimestamp"),
		CompletionTimestamp:      nestedString(obj, "status", "completionTimestamp"),
		Expiration:               nestedString(obj, "spec", "expiration"),
	}
	b.startSort = obj.GetCreationTimestamp().Time
	if t, err := time.Parse(time.RFC3339, b.StartTimestamp); err == nil {
		b.startSort = t
	}
	return b
}

// VeleroBackupSpec is the subset of a Backup spec HarborMaster sets.
// Empty fields keep Velero's own defaults (all namespaces, 720h TTL,
// the default storage location).
type VeleroBackupSpec struct {
	Name            string
	Namespace       string
	ClusterID       string
	TTL             string
	StorageLocation string
	IncludeNS       []string
}

// VeleroNamespace resolves the namespace Velero's CRs live in: the
// namespace of the existing BackupStorageLocation (else of any Backup),
// falling back to the catalog default "velero".
func (c *Client) VeleroNamespace(ctx context.Context) (string, error) {
	locs, err := c.DynamicClient.Resource(veleroLocationsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", veleroListErr(err)
	}
	if len(locs.Items) > 0 {
		return locs.Items[0].GetNamespace(), nil
	}
	backups, err := c.DynamicClient.Resource(veleroBackupsGVR).List(ctx, metav1.ListOptions{Limit: 1})
	if err != nil {
		return "", veleroListErr(err)
	}
	if len(backups.Items) > 0 {
		return backups.Items[0].GetNamespace(), nil
	}
	return "velero", nil
}

// CreateVeleroBackup creates a labeled Backup CR and returns it
// flattened (the created object's status is empty until Velero
// reconciles it).
func (c *Client) CreateVeleroBackup(ctx context.Context, spec VeleroBackupSpec) (VeleroBackup, error) {
	backupSpec := map[string]any{}
	if spec.TTL != "" {
		backupSpec["ttl"] = spec.TTL
	}
	if spec.StorageLocation != "" {
		backupSpec["storageLocation"] = spec.StorageLocation
	}
	if len(spec.IncludeNS) > 0 {
		ns := make([]any, 0, len(spec.IncludeNS))
		for _, n := range spec.IncludeNS {
			ns = append(ns, n)
		}
		backupSpec["includedNamespaces"] = ns
	}
	labels := map[string]any{"harbormaster.io/managed": "true"}
	if id := labelValue(spec.ClusterID); id != "" {
		labels["harbormaster.io/cluster"] = id
	}
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "velero.io/v1",
		"kind":       "Backup",
		"metadata": map[string]any{
			"name":      spec.Name,
			"namespace": spec.Namespace,
			"labels":    labels,
		},
		"spec": backupSpec,
	}}
	created, err := c.DynamicClient.Resource(veleroBackupsGVR).Namespace(spec.Namespace).Create(ctx, obj, metav1.CreateOptions{})
	if err != nil {
		return VeleroBackup{}, err
	}
	return flattenVeleroBackup(created), nil
}

// GetVeleroBackup reads one Backup (polled while a backup job runs).
func (c *Client) GetVeleroBackup(ctx context.Context, namespace, name string) (VeleroBackup, error) {
	obj, err := c.DynamicClient.Resource(veleroBackupsGVR).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return VeleroBackup{}, err
	}
	return flattenVeleroBackup(obj), nil
}

// DeleteVeleroBackup deletes one Backup CR. Velero removes the stored
// backup data when the CR goes away, so the bucket space is freed too.
func (c *Client) DeleteVeleroBackup(ctx context.Context, namespace, name string) error {
	return c.DynamicClient.Resource(veleroBackupsGVR).Namespace(namespace).Delete(ctx, name, metav1.DeleteOptions{})
}

// VeleroRestore is a flattened velero.io/v1 Restore.
type VeleroRestore struct {
	Name                string `json:"name"`
	Namespace           string `json:"namespace"`
	BackupName          string `json:"backupName"`
	Phase               string `json:"phase"`
	TotalItems          int    `json:"totalItems"`
	ItemsRestored       int    `json:"itemsRestored"`
	Errors              int    `json:"errors"`
	Warnings            int    `json:"warnings"`
	FailureReason       string `json:"failureReason,omitempty"`
	StartTimestamp      string `json:"startTimestamp,omitempty"`
	CompletionTimestamp string `json:"completionTimestamp,omitempty"`
}

func flattenVeleroRestore(obj *unstructured.Unstructured) VeleroRestore {
	return VeleroRestore{
		Name:                obj.GetName(),
		Namespace:           obj.GetNamespace(),
		BackupName:          nestedString(obj, "spec", "backupName"),
		Phase:               nestedString(obj, "status", "phase"),
		TotalItems:          nestedInt(obj, "status", "progress", "totalItems"),
		ItemsRestored:       nestedInt(obj, "status", "progress", "itemsRestored"),
		Errors:              nestedInt(obj, "status", "errors"),
		Warnings:            nestedInt(obj, "status", "warnings"),
		FailureReason:       nestedString(obj, "status", "failureReason"),
		StartTimestamp:      nestedString(obj, "status", "startTimestamp"),
		CompletionTimestamp: nestedString(obj, "status", "completionTimestamp"),
	}
}

// VeleroRestoreSpec is the subset of a Restore spec HarborMaster sets.
// Restoring into the same cluster keeps Velero's defaults unless the
// operator narrows namespaces or asks for volumes.
type VeleroRestoreSpec struct {
	Name      string
	Namespace string
	Backup    string
	IncludeNS []string
	RestorePV bool
}

// CreateVeleroRestore creates a Restore CR for an existing Backup.
func (c *Client) CreateVeleroRestore(ctx context.Context, spec VeleroRestoreSpec) (VeleroRestore, error) {
	restoreSpec := map[string]any{"backupName": spec.Backup}
	if len(spec.IncludeNS) > 0 {
		ns := make([]any, 0, len(spec.IncludeNS))
		for _, n := range spec.IncludeNS {
			ns = append(ns, n)
		}
		restoreSpec["includedNamespaces"] = ns
	}
	if spec.RestorePV {
		restoreSpec["restorePVs"] = true
	}
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "velero.io/v1",
		"kind":       "Restore",
		"metadata": map[string]any{
			"name":      spec.Name,
			"namespace": spec.Namespace,
		},
		"spec": restoreSpec,
	}}
	created, err := c.DynamicClient.Resource(veleroRestoresGVR).Namespace(spec.Namespace).Create(ctx, obj, metav1.CreateOptions{})
	if err != nil {
		return VeleroRestore{}, err
	}
	return flattenVeleroRestore(created), nil
}

// GetVeleroRestore reads one Restore (polled while a restore job runs).
func (c *Client) GetVeleroRestore(ctx context.Context, namespace, name string) (VeleroRestore, error) {
	obj, err := c.DynamicClient.Resource(veleroRestoresGVR).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return VeleroRestore{}, err
	}
	return flattenVeleroRestore(obj), nil
}

// labelValue trims a value to the Kubernetes label-value limits
// (63 chars, alphanumeric/-/_/. at the edges).
func labelValue(v string) string {
	v = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '-'
	}, v)
	if len(v) > 63 {
		v = v[:63]
	}
	return strings.Trim(v, "-_.")
}

// ListVeleroBackupLocations lists every BackupStorageLocation (the
// backup target health shown in the Backups tab).
func (c *Client) ListVeleroBackupLocations(ctx context.Context) ([]VeleroBackupLocation, error) {
	list, err := c.DynamicClient.Resource(veleroLocationsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, veleroListErr(err)
	}
	out := make([]VeleroBackupLocation, 0, len(list.Items))
	for i := range list.Items {
		obj := &list.Items[i]
		out = append(out, VeleroBackupLocation{
			Name:      obj.GetName(),
			Namespace: obj.GetNamespace(),
			Provider:  nestedString(obj, "spec", "provider"),
			Phase:     nestedString(obj, "status", "phase"),
			Message:   nestedString(obj, "status", "message"),
		})
	}
	return out, nil
}

// veleroListErr maps a list over a missing velero.io resource type to
// ErrVeleroNotInstalled; RBAC and connectivity errors pass through.
func veleroListErr(err error) error {
	if apierrors.IsNotFound(err) {
		return ErrVeleroNotInstalled
	}
	return err
}

func nestedString(obj *unstructured.Unstructured, fields ...string) string {
	v, _, _ := unstructured.NestedString(obj.Object, fields...)
	return v
}

func nestedStrings(obj *unstructured.Unstructured, fields ...string) []string {
	v, _, _ := unstructured.NestedStringSlice(obj.Object, fields...)
	return v
}

func nestedInt(obj *unstructured.Unstructured, fields ...string) int {
	v, _, _ := unstructured.NestedInt64(obj.Object, fields...)
	return int(v)
}
