package k8s

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

// ErrVeleroNotInstalled is returned when the velero.io/v1 CRDs are
// absent from the cluster (Velero not installed from the app catalog).
var ErrVeleroNotInstalled = errors.New("velero is not installed")

var (
	veleroBackupsGVR   = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backups"}
	veleroLocationsGVR = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "backupstoragelocations"}
	veleroRestoresGVR  = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "restores"}
	// DownloadRequests ask the Velero server for a pre-signed URL to a
	// backup artifact, so HarborMaster never needs the bucket credentials.
	veleroDownloadRequestsGVR = schema.GroupVersionResource{Group: "velero.io", Version: "v1", Resource: "downloadrequests"}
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

// VeleroBackupResource aggregates the items of one Kubernetes type
// found inside a stored backup.
type VeleroBackupResource struct {
	Kind       string         `json:"kind"`
	APIVersion string         `json:"apiVersion"`
	Count      int            `json:"count"`
	Namespaces map[string]int `json:"namespaces"`
}

const (
	// veleroDownloadWait bounds how long a DownloadRequest may take to
	// produce its pre-signed URL (Velero has to reach the bucket first).
	veleroDownloadWait = 60 * time.Second
	veleroDownloadPoll = 2 * time.Second
	// veleroLogLimit caps how much of the backup log is read.
	veleroLogLimit = 8 << 20
)

// VeleroBackupContents lists what a stored backup contains: the
// Kubernetes objects are aggregated per kind, with a per-namespace
// count. The archive is streamed through Velero's DownloadRequest, so
// no bucket credentials are needed.
func (c *Client) VeleroBackupContents(ctx context.Context, namespace, name string) ([]VeleroBackupResource, error) {
	body, err := c.downloadVeleroArtifact(ctx, namespace, name, "BackupContents")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return parseVeleroBackupContents(body)
}

// VeleroBackupLogIssues returns the error and warning lines of a stored
// backup's log (the per-item failures the Backup CR only counts).
func (c *Client) VeleroBackupLogIssues(ctx context.Context, namespace, name string) (errs, warnings []string, err error) {
	body, err := c.downloadVeleroArtifact(ctx, namespace, name, "BackupLog")
	if err != nil {
		return nil, nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, veleroLogLimit))
	if err != nil {
		return nil, nil, fmt.Errorf("read backup log: %w", err)
	}
	errs, warnings = extractVeleroLogIssues(string(data))
	return errs, warnings, nil
}

// downloadVeleroArtifact creates a DownloadRequest for one backup
// artifact type, waits for Velero to fill in the pre-signed URL and
// returns the downloaded body. The request is deleted afterwards.
func (c *Client) downloadVeleroArtifact(ctx context.Context, namespace, backupName, artifact string) (io.ReadCloser, error) {
	req := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "velero.io/v1",
		"kind":       "DownloadRequest",
		"metadata": map[string]any{
			"generateName": "hm-download-",
			"namespace":    namespace,
		},
		"spec": map[string]any{
			"target": map[string]any{"kind": artifact, "name": backupName},
		},
	}}
	created, err := c.DynamicClient.Resource(veleroDownloadRequestsGVR).Namespace(namespace).Create(ctx, req, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("create download request: %w", err)
	}
	dr := c.DynamicClient.Resource(veleroDownloadRequestsGVR).Namespace(namespace)
	defer func() {
		// Best effort - Velero expires download requests on its own.
		delCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = dr.Delete(delCtx, created.GetName(), metav1.DeleteOptions{})
	}()

	deadline := time.Now().Add(veleroDownloadWait)
	for {
		obj, err := dr.Get(ctx, created.GetName(), metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read download request: %w", err)
		}
		if rawURL := nestedString(obj, "status", "downloadURL"); rawURL != "" {
			return c.downloadVeleroURL(ctx, artifact, rawURL)
		}
		if phase := nestedString(obj, "status", "phase"); phase == "Processed" {
			msg := nestedString(obj, "status", "message")
			if msg == "" {
				msg = "no download URL"
			}
			return nil, fmt.Errorf("velero could not prepare %s: %s", artifact, msg)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for Velero to prepare %s", artifact)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(veleroDownloadPoll):
		}
	}
}

// downloadVeleroURL fetches a pre-signed artifact URL. The URL points at
// the in-cluster object store (e.g. minio.minio.svc.cluster.local), which
// HarborMaster cannot route to, so a cluster-service host is reached
// through a port-forward to a backing pod. The Host header keeps the
// original host because it is part of the S3 signature.
func (c *Client) downloadVeleroURL(ctx context.Context, artifact, rawURL string) (io.ReadCloser, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	cleanup := func() {}
	if target, ok := c.serviceHostTarget(httpReq.URL); ok {
		localPort, closeTunnel, err := c.forwardServicePort(ctx, target.namespace, target.service, target.port)
		if err != nil {
			return nil, fmt.Errorf("reach the backup storage for %s: %w", artifact, err)
		}
		cleanup = closeTunnel
		httpReq.Host = httpReq.URL.Host
		httpReq.URL.Host = fmt.Sprintf("127.0.0.1:%d", localPort)
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("download %s: %w", artifact, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cleanup()
		return nil, fmt.Errorf("download %s: %s", artifact, resp.Status)
	}
	return &tunneledBody{ReadCloser: resp.Body, cleanup: cleanup}, nil
}

// tunneledBody closes the port-forward when the download body closes.
type tunneledBody struct {
	io.ReadCloser
	cleanup func()
}

func (b *tunneledBody) Close() error {
	err := b.ReadCloser.Close()
	b.cleanup()
	return err
}

type serviceHost struct {
	service   string
	namespace string
	port      string
}

// serviceHostTarget recognizes in-cluster service hosts
// (<service>.<namespace>.svc[.cluster.local]) so they can be tunneled.
// Anything else (an externally reachable endpoint) is fetched directly.
func (c *Client) serviceHostTarget(u *url.URL) (serviceHost, bool) {
	if c.ClusterClient == nil || c.RestConfig == nil || u == nil {
		return serviceHost{}, false
	}
	parts := strings.Split(u.Hostname(), ".")
	if len(parts) < 3 || parts[2] != "svc" {
		return serviceHost{}, false
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return serviceHost{service: parts[0], namespace: parts[1], port: port}, true
}

// forwardServicePort opens a local port tunneled to the service's target
// port on a running backing pod and returns the local port plus a close
// function.
func (c *Client) forwardServicePort(ctx context.Context, namespace, service, port string) (int, func(), error) {
	svc, err := c.ClusterClient.CoreV1().Services(namespace).Get(ctx, service, metav1.GetOptions{})
	if err != nil {
		return 0, nil, fmt.Errorf("get service %s/%s: %w", namespace, service, err)
	}
	if len(svc.Spec.Selector) == 0 {
		return 0, nil, fmt.Errorf("service %s/%s has no selector", namespace, service)
	}
	target := intstr.FromInt32(0)
	for _, p := range svc.Spec.Ports {
		if strconv.Itoa(int(p.Port)) == port || p.Name == port {
			target = p.TargetPort
			break
		}
	}
	if target.IntValue() == 0 && target.StrVal == "" {
		if len(svc.Spec.Ports) != 1 {
			return 0, nil, fmt.Errorf("service %s/%s has no port %s", namespace, service, port)
		}
		target = svc.Spec.Ports[0].TargetPort
		if target.IntValue() == 0 && target.StrVal == "" {
			target = intstr.FromInt32(svc.Spec.Ports[0].Port)
		}
	}

	pods, err := c.ClusterClient.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelsFromMap(svc.Spec.Selector),
	})
	if err != nil {
		return 0, nil, fmt.Errorf("list pods for service %s/%s: %w", namespace, service, err)
	}
	var pod *corev1.Pod
	for i := range pods.Items {
		if pods.Items[i].Status.Phase == corev1.PodRunning {
			pod = &pods.Items[i]
			break
		}
	}
	if pod == nil {
		return 0, nil, fmt.Errorf("no running pod backs service %s/%s", namespace, service)
	}
	podPort := target.IntValue()
	if target.StrVal != "" {
		podPort = namedContainerPort(pod, target.StrVal)
		if podPort == 0 {
			return 0, nil, fmt.Errorf("pod %s has no port named %q", pod.Name, target.StrVal)
		}
	}

	req := c.ClusterClient.CoreV1().RESTClient().Post().
		Resource("pods").Namespace(namespace).Name(pod.Name).SubResource("portforward")
	transport, upgrader, err := spdy.RoundTripperFor(c.RestConfig)
	if err != nil {
		return 0, nil, fmt.Errorf("port-forward transport: %w", err)
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL())
	stopChan := make(chan struct{})
	readyChan := make(chan struct{})
	fw, err := portforward.NewOnAddresses(dialer, []string{"127.0.0.1"},
		[]string{fmt.Sprintf("0:%d", podPort)}, stopChan, readyChan, io.Discard, io.Discard)
	if err != nil {
		return 0, nil, fmt.Errorf("port-forward: %w", err)
	}
	go func() { _ = fw.ForwardPorts() }()
	select {
	case <-readyChan:
	case <-ctx.Done():
		close(stopChan)
		return 0, nil, ctx.Err()
	case <-time.After(30 * time.Second):
		close(stopChan)
		return 0, nil, errors.New("timed out opening the port-forward")
	}
	ports, err := fw.GetPorts()
	if err != nil || len(ports) == 0 {
		close(stopChan)
		if err == nil {
			err = errors.New("no forwarded port")
		}
		return 0, nil, err
	}
	return int(ports[0].Local), func() { close(stopChan) }, nil
}

// labelsFromMap renders a selector map as a label selector string.
func labelsFromMap(sel map[string]string) string {
	keys := make([]string, 0, len(sel))
	for k := range sel {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+sel[k])
	}
	return strings.Join(parts, ",")
}

// namedContainerPort resolves a named port against a pod's containers.
func namedContainerPort(pod *corev1.Pod, name string) int {
	for _, cs := range [][]corev1.Container{pod.Spec.Containers, pod.Spec.InitContainers} {
		for _, ct := range cs {
			for _, p := range ct.Ports {
				if p.Name == name {
					return int(p.ContainerPort)
				}
			}
		}
	}
	return 0
}

// parseVeleroBackupContents walks the backup tarball and aggregates each
// item's kind/apiVersion/namespace. One unreadable item is skipped so a
// single bad object cannot hide the rest of the inventory.
func parseVeleroBackupContents(r io.Reader) ([]VeleroBackupResource, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("open backup archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	byType := map[string]*VeleroBackupResource{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read backup archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || !strings.HasPrefix(hdr.Name, "resources/") || !strings.HasSuffix(hdr.Name, ".json") {
			continue
		}
		var obj struct {
			Kind       string `json:"kind"`
			APIVersion string `json:"apiVersion"`
			Metadata   struct {
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := json.NewDecoder(tr).Decode(&obj); err != nil || obj.Kind == "" {
			continue
		}
		key := obj.APIVersion + "/" + obj.Kind
		row := byType[key]
		if row == nil {
			row = &VeleroBackupResource{Kind: obj.Kind, APIVersion: obj.APIVersion, Namespaces: map[string]int{}}
			byType[key] = row
		}
		row.Count++
		row.Namespaces[obj.Metadata.Namespace]++
	}
	out := make([]VeleroBackupResource, 0, len(byType))
	for _, row := range byType {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].APIVersion < out[j].APIVersion
	})
	return out, nil
}

// extractVeleroLogIssues pulls the error/warning lines out of a Velero
// backup log. Velero logs with logrus, so the level is a plain field.
func extractVeleroLogIssues(log string) (errs, warnings []string) {
	for _, line := range strings.Split(log, "\n") {
		switch {
		case strings.Contains(line, "level=error"):
			errs = append(errs, trimVeleroLogLine(line))
		case strings.Contains(line, "level=warning"):
			warnings = append(warnings, trimVeleroLogLine(line))
		}
	}
	return capIssues(errs), capIssues(warnings)
}

// trimVeleroLogLine drops the leading timestamp field so the message
// starts with the level and the useful key/value context.
func trimVeleroLogLine(line string) string {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "time=") {
		if i := strings.Index(line, " level="); i > 0 {
			return line[i+1:]
		}
	}
	return line
}

// capIssues keeps a response bounded: at most 100 lines plus a note.
func capIssues(lines []string) []string {
	const max = 100
	if len(lines) <= max {
		return lines
	}
	out := append([]string{}, lines[:max]...)
	return append(out, fmt.Sprintf("... %d more", len(lines)-max))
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
