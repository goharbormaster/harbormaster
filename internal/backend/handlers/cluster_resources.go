package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/drydocks"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	defaultK8sTimeout   = 15 * time.Second
	listK8sTimeout      = 12 * time.Second
	nodeActionTimeout   = 3 * time.Minute
	defaultLogTailLines = int64(200)
)

var errUnsupportedNodeAction = errors.New("unsupported node action")

type dynamicResourceParams struct {
	gvr        schema.GroupVersionResource
	namespace  string
	objectName string
	namespaced bool
}

func (s *Server) HandleInspectCluster(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), defaultK8sTimeout)
	defer cancel()

	overview, err := client.Inspect(ctx, client.ClusterRecord)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) HandleListK8sResources(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	params, err := parseDynamicResourceQuery(r.URL.Query(), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), listK8sTimeout)
	defer cancel()

	items, err := client.ListDynamicResources(ctx, params.gvr, params.namespace, params.namespaced)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, items)
}

// HandleListAllK8sKindsResources lists objects across every
// discovered kind (built-in + CRDs) within one namespace
// (?namespace=<ns>) or cluster-wide (?namespace=_all, the default,
// which also includes cluster-scoped kinds).
func (s *Server) HandleListAllK8sKindsResources(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if namespace == "" {
		namespace = "_all"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	items, err := client.ListAllKindsResources(ctx, namespace)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, items)
}

func (s *Server) HandleDeleteK8sResource(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	params, err := parseDynamicResourceQuery(r.URL.Query(), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), defaultK8sTimeout)
	defer cancel()

	if err := client.DeleteDynamicResource(ctx, params.gvr, params.namespace, params.objectName, params.namespaced); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "deleted",
		"object": params.objectName,
	})
}

func (s *Server) HandleUpdateK8sResource(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	params, err := parseDynamicResourceQuery(r.URL.Query(), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var rawObj map[string]any
	if err := json.NewDecoder(r.Body).Decode(&rawObj); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON manifest: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), defaultK8sTimeout)
	defer cancel()

	if err := client.UpdateDynamicResource(ctx, params.gvr, params.namespace, params.namespaced, rawObj); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// HandleListResourceEvents returns the Kubernetes Events attached to one
// object (kind + name, namespace for namespaced objects).
func (s *Server) HandleListResourceEvents(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	q := r.URL.Query()
	kind := strings.TrimSpace(q.Get("kind"))
	name := strings.TrimSpace(q.Get("name"))
	namespace := strings.TrimSpace(q.Get("namespace"))
	if kind == "" || name == "" {
		writeError(w, http.StatusBadRequest, "kind and name are required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), defaultK8sTimeout)
	defer cancel()

	events, err := client.ListResourceEvents(ctx, namespace, kind, name)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, events)
}

// --- Logs ---

func (s *Server) HandleGetPodLogs(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	namespace := strings.TrimSpace(r.PathValue("namespace"))
	podName := strings.TrimSpace(r.PathValue("pod"))
	if namespace == "" || podName == "" {
		writeError(w, http.StatusBadRequest, "namespace and pod name are required")
		return
	}

	q := r.URL.Query()
	container := q.Get("container")
	tailLines := parseTailLines(q.Get("tail"), defaultLogTailLines)

	ctx, cancel := context.WithTimeout(r.Context(), defaultK8sTimeout)
	defer cancel()

	logs, err := client.GetPodLogs(ctx, namespace, podName, container, tailLines)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"pod":       podName,
		"namespace": namespace,
		"container": container,
		"logs":      logs,
	})
}

func (s *Server) HandleGetResourceLogs(w http.ResponseWriter, r *http.Request) {
	client, ok := s.connectClusterFromRequest(w, r)
	if !ok {
		return
	}

	q := r.URL.Query()
	params, err := parseDynamicResourceQuery(q, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	tailLines := parseTailLines(q.Get("tail"), defaultLogTailLines)

	ctx, cancel := context.WithTimeout(r.Context(), defaultK8sTimeout)
	defer cancel()

	res, err := client.GetWorkloadLogs(ctx, params.gvr, params.namespace, params.objectName, q.Get("pod"), q.Get("container"), tailLines)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}

// --- Node & Cluster Power Management ---

func (s *Server) HandleNodeAction(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	nodeName := strings.TrimSpace(r.PathValue("node"))
	action := strings.TrimSpace(r.PathValue("action"))

	if nodeName == "" || action == "" {
		writeError(w, http.StatusBadRequest, "node name and action are required")
		return
	}

	client, err := s.ConnectCluster(r.Context(), rec.ID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), nodeActionTimeout)
	defer cancel()

	if err := s.executeNodeAction(ctx, client, rec, nodeName, action); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errUnsupportedNodeAction) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}

	s.dispatchEvent("node."+action, "info",
		fmt.Sprintf("Node action %q on %q in cluster %q", action, nodeName, rec.Name), "",
		action, &rec, map[string]string{"node": nodeName})
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"node":   nodeName,
		"action": action,
	})
}

func (s *Server) HandleStartCluster(w http.ResponseWriter, r *http.Request) {
	s.handleClusterPowerAction(w, r, true)
}

func (s *Server) HandleStopCluster(w http.ResponseWriter, r *http.Request) {
	s.handleClusterPowerAction(w, r, false)
}

func (s *Server) HandleClusterPower(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	status := rec.Status

	if rec.Platform == "external" || len(rec.Nodes) == 0 {
		writeJSON(w, http.StatusOK, ClusterPowerResponse{
			Total:   len(rec.Nodes),
			Running: len(rec.Nodes),
			Status:  status,
			Nodes:   map[string]string{},
		})
		return
	}

	if s.isClusterJobRunning(rec.ID) {
		writeJSON(w, http.StatusOK, ClusterPowerResponse{
			Total:  len(rec.Nodes),
			Status: status,
			Nodes:  map[string]string{},
		})
		return
	}

	states, runningCount, stoppedCount, err := s.collectVMPowerStates(r.Context(), rec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	status = s.syncClusterPowerStatus(r.Context(), rec, runningCount, stoppedCount)

	writeJSON(w, http.StatusOK, ClusterPowerResponse{
		Total:   len(rec.Nodes),
		Running: runningCount,
		Stopped: stoppedCount,
		Status:  status,
		Nodes:   states,
	})
}

func parseDynamicResourceQuery(q url.Values, requireObject bool) (dynamicResourceParams, error) {
	version := strings.TrimSpace(q.Get("version"))
	resource := strings.TrimSpace(q.Get("resource"))
	objectName := strings.TrimSpace(q.Get("object"))

	if version == "" || resource == "" {
		return dynamicResourceParams{}, errors.New("missing 'version' or 'resource' query parameter")
	}
	if requireObject && objectName == "" {
		return dynamicResourceParams{}, errors.New("missing 'object' query parameter")
	}

	return dynamicResourceParams{
		gvr: schema.GroupVersionResource{
			Group:    strings.TrimSpace(q.Get("group")),
			Version:  version,
			Resource: resource,
		},
		namespace:  strings.TrimSpace(q.Get("namespace")),
		objectName: objectName,
		namespaced: q.Get("namespaced") == "true",
	}, nil
}

// maxTailLines bounds user-supplied log tail requests (memory guard).
const maxTailLines = 5000

func parseTailLines(raw string, fallback int64) int64 {
	if raw == "" {
		return fallback
	}
	if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
		if parsed > maxTailLines {
			return maxTailLines
		}
		return parsed
	}
	return fallback
}

func (s *Server) executeNodeAction(ctx context.Context, client *k8s.Client, rec model.ClusterRecord, nodeName, action string) error {
	switch action {
	case "cordon":
		return client.CordonNode(ctx, nodeName)
	case "uncordon":
		return client.UncordonNode(ctx, nodeName)
	case "drain":
		return client.DrainNode(ctx, nodeName)
	case "remove":
		_ = client.DrainNode(ctx, nodeName)
		if err := client.ClusterClient.CoreV1().Nodes().Delete(ctx, nodeName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("failed to delete node from Kubernetes: %w", err)
		}
		// Delete the VM itself via the drydock (previously this left the
		// VM orphaned while the store forgot about it).
		if rec.Platform != "external" {
			if err := s.deleteVMViaDrydock(ctx, rec, nodeName); err != nil {
				return fmt.Errorf("failed to delete VM %s via drydock: %w", nodeName, err)
			}
		}
		s.removeNodeFromStore(ctx, rec, nodeName)
		return nil
	default:
		return fmt.Errorf("%w: %s", errUnsupportedNodeAction, action)
	}
}

func (s *Server) removeNodeFromStore(ctx context.Context, rec model.ClusterRecord, nodeName string) {
	filtered := make([]model.Node, 0, len(rec.Nodes))
	for _, n := range rec.Nodes {
		if n.Name != nodeName {
			filtered = append(filtered, n)
		}
	}
	rec.Nodes = filtered
	_ = s.store.Upsert(ctx, rec)
}

func (s *Server) handleClusterPowerAction(w http.ResponseWriter, r *http.Request, powerOn bool) {
	action, stageVerb, logVerb, respStatus := "stop", "Powering off", "Stopping", "stopping"
	if powerOn {
		action, stageVerb, logVerb, respStatus = "start", "Powering on", "Starting", "starting"
	}

	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	if len(rec.Nodes) == 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Cluster has no provisioned VMs to %s", action))
		return
	}

	job, ctx, cancel, started := s.tryBeginClusterJob(r.Context(),
		rec,
		action,
		10,
		fmt.Sprintf("%s VMs for cluster %q...", stageVerb, rec.Name),
		fmt.Sprintf("=== %s VMs for cluster %q ===", logVerb, rec.Name),
		defaultWorkflowTimeout,
	)
	if !started {
		writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
		return
	}

	go s.runPowerJob(ctx, cancel, job, rec, powerOn)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": respStatus})
}

func (s *Server) isClusterJobRunning(clusterKey string) bool {
	return s.jobMgr.IsRunning(clusterKey)
}

func (s *Server) collectVMPowerStates(ctx context.Context, rec model.ClusterRecord) (map[string]string, int, int, error) {
	connCfg := s.resolvePluginConn(&rec)
	states := make(map[string]string, len(rec.Nodes))
	var runningCount, stoppedCount int
	// Reuse the cached long-lived drydock instance: this runs on a
	// poll interval, and launching a plugin subprocess per poll
	// spams start/exit logs. Background jobs keep dedicated
	// instances and are unaffected.
	err := s.withPowerDrydock(ctx, rec.Platform, connCfg, func(d *drydocks.Drydock) error {
		failures := 0
		for _, node := range rec.Nodes {
			st, err := d.GetVMPowerState(model.VMArgs{ClusterName: rec.Name, Name: node.Name})
			if err != nil {
				failures++
				slog.Warn("failed to get VM power state", "node", node.Name, "error", err)
				states[node.Name] = "unknown"
				continue
			}
			states[node.Name] = string(st)
			switch st {
			case model.PowerStateOn:
				runningCount++
			case model.PowerStateOff:
				stoppedCount++
			}
		}
		if failures > 0 && failures == len(rec.Nodes) {
			// Every RPC failed: the cached plugin process is gone
			// or wedged. Returning an error evicts it (see
			// withPowerDrydock) so the next poll relaunches.
			return fmt.Errorf("power plugin unreachable for all %d nodes", len(rec.Nodes))
		}
		return nil
	})
	if err != nil {
		return nil, 0, 0, err
	}
	return states, runningCount, stoppedCount, nil
}

// syncClusterPowerStatus derives the cluster status from VM power states,
// persists it if changed, and returns the effective (possibly new) status.
func (s *Server) syncClusterPowerStatus(ctx context.Context, rec model.ClusterRecord, runningCount, stoppedCount int) model.ClusterStatus {
	if rec.Status == model.ClusterStatusCleaned || rec.Status == model.ClusterStatusRegistered {
		return rec.Status
	}
	total := len(rec.Nodes)
	if total == 0 {
		return rec.Status
	}

	unknownCount := total - runningCount - stoppedCount
	newStatus := rec.Status

	switch {
	case unknownCount == total:
		newStatus = model.ClusterStatusUnknown
	case stoppedCount == total:
		newStatus = model.ClusterStatusStopped
	case runningCount < total:
		// Covers mixed states (e.g. some running + some stopped/unknown, or stopped + unknown)
		newStatus = model.ClusterStatusDegraded
	case runningCount == total && (rec.Status == model.ClusterStatusStopped || rec.Status == model.ClusterStatusDegraded || rec.Status == model.ClusterStatusUnknown):
		if rec.Kubeconfig != "" {
			newStatus = model.ClusterStatusReady
		} else {
			newStatus = model.ClusterStatusRunning
		}
	}

	if newStatus != rec.Status {
		rec.Status = newStatus
		_ = s.store.Upsert(ctx, rec)
	}
	return newStatus
}
