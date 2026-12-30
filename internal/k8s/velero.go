package k8s

import (
	"context"
	"errors"
	"sort"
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
)

// VeleroBackup is a flattened velero.io/v1 Backup. Backups are
// namespaced but listed across all namespaces so Velero's install
// namespace does not need to be known.
type VeleroBackup struct {
	Name                string   `json:"name"`
	Namespace           string   `json:"namespace"`
	Phase               string   `json:"phase"`
	StorageLocation     string   `json:"storageLocation,omitempty"`
	IncludedNamespaces  []string `json:"includedNamespaces,omitempty"`
	TotalItems          int      `json:"totalItems"`
	ItemsBackedUp       int      `json:"itemsBackedUp"`
	Errors              int      `json:"errors"`
	Warnings            int      `json:"warnings"`
	FailureReason       string   `json:"failureReason,omitempty"`
	StartTimestamp      string   `json:"startTimestamp,omitempty"`
	CompletionTimestamp string   `json:"completionTimestamp,omitempty"`
	Expiration          string   `json:"expiration,omitempty"`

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
		obj := &list.Items[i]
		b := VeleroBackup{
			Name:                obj.GetName(),
			Namespace:           obj.GetNamespace(),
			Phase:               nestedString(obj, "status", "phase"),
			StorageLocation:     nestedString(obj, "spec", "storageLocation"),
			IncludedNamespaces:  nestedStrings(obj, "spec", "includedNamespaces"),
			TotalItems:          nestedInt(obj, "status", "progress", "totalItems"),
			ItemsBackedUp:       nestedInt(obj, "status", "progress", "itemsBackedUp"),
			Errors:              nestedInt(obj, "status", "errors"),
			Warnings:            nestedInt(obj, "status", "warnings"),
			FailureReason:       nestedString(obj, "status", "failureReason"),
			StartTimestamp:      nestedString(obj, "status", "startTimestamp"),
			CompletionTimestamp: nestedString(obj, "status", "completionTimestamp"),
			Expiration:          nestedString(obj, "spec", "expiration"),
		}
		b.startSort = obj.GetCreationTimestamp().Time
		if t, err := time.Parse(time.RFC3339, b.StartTimestamp); err == nil {
			b.startSort = t
		}
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].startSort.After(out[j].startSort) })
	return out, nil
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
