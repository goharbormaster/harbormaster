package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
)

const (
	quickInspectConnectTimeout = 5 * time.Second
	quickInspectQueryTimeout   = 6 * time.Second
	importClusterTimeout       = 15 * time.Second
)

func (s *Server) HandleDefaults(w http.ResponseWriter, r *http.Request) {
	cluster := s.defaultConfig
	// Prefill the create form's autoscaler section from the global
	// defaults (Settings → Node Autoscaler).
	cluster.NodeAutoscaler = s.autoscalerDefaultsSnapshot()
	// Default platform: the first installed drydock (empty when
	// none is installed — never invent one the server cannot
	// deploy with).
	platform := ""
	if entries, err := os.ReadDir(s.drydocksDir()); err == nil {
		for _, entry := range entries {
			if isDrydockPluginEntry(entry) {
				platform = pluginStem(entry.Name())
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, api.DeployRequest{
		Platform:   platform,
		PluginConn: model.PluginConfig{},
		Cluster:    redactClusterConfig(cluster),
		Force:      false,
	})
}

// applyAutoscalerDefaultsIfUnset stamps the global autoscaler
// defaults onto a cluster config that carries none at all (e.g. CLI
// deploys that never mention the autoscaler). Explicit frontend
// submissions always carry threshold values, so they are untouched.
func (s *Server) applyAutoscalerDefaultsIfUnset(cfg *model.ClusterConfig) {
	if cfg.NodeAutoscaler == (model.NodeAutoscalerConfig{}) {
		cfg.NodeAutoscaler = s.autoscalerDefaultsSnapshot()
	}
}

func (s *Server) HandleListClusters(w http.ResponseWriter, r *http.Request) {
	// Read-only: never mutate the store from a GET. (A previous version
	// backfilled ControlVIP from kubeconfig files here and Upserted per
	// request, racing with running jobs; the VIP is now captured at
	// import/deploy time.)
	list, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	redacted := redactClusterRecords(list)
	effective := s.effectiveClusterStatuses(r.Context(), redacted)
	if len(effective) == 0 {
		writeJSON(w, http.StatusOK, redacted)
		return
	}
	// Merge effectiveStatus into each record's JSON form (computed
	// per request, never persisted).
	out := make([]map[string]any, 0, len(redacted))
	for _, rec := range redacted {
		raw, merr := json.Marshal(rec)
		if merr != nil {
			writeError(w, http.StatusInternalServerError, "Failed to encode clusters: "+merr.Error())
			return
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to encode clusters: "+err.Error())
			return
		}
		if eff, ok := effective[rec.ID]; ok {
			m["effectiveStatus"] = eff
		}
		if progress, ok := s.runningJobProgress(rec); ok {
			m["jobProgress"] = progress
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// noteClusterHealth dispatches cluster.degraded / cluster.recovered
// barrelman alerts on transitions reported by reliable readiness
// probes (see effectiveClusterStatuses). In-memory state only: a
// restart re-reports a still-degraded cluster once.
func (s *Server) noteClusterHealth(rec model.ClusterRecord, degraded bool) {
	s.degradedMu.Lock()
	if s.degradedAlerted == nil {
		s.degradedAlerted = map[string]bool{}
	}
	prev := s.degradedAlerted[rec.ID]
	s.degradedAlerted[rec.ID] = degraded
	s.degradedMu.Unlock()
	switch {
	case degraded && !prev:
		s.dispatchEvent("cluster.degraded", "warning",
			fmt.Sprintf("Cluster %q degraded (NotReady nodes)", rec.Name),
			"One or more nodes are NotReady.", "health", &rec,
			map[string]string{"state": "degraded"})
	case !degraded && prev:
		s.dispatchEvent("cluster.recovered", "info",
			fmt.Sprintf("Cluster %q recovered (all nodes Ready)", rec.Name),
			"", "health", &rec, map[string]string{"state": "recovered"})
	}
}

// noteClusterReachability dispatches cluster.unreachable /
// cluster.reachable on transitions of the apiserver probe. A failed
// connect or node query is unreachable; a cancelled probe never
// reaches this function. In-memory state only, like
// noteClusterHealth.
func (s *Server) noteClusterReachability(rec model.ClusterRecord, reachable bool) {
	s.degradedMu.Lock()
	if s.unreachableAlerted == nil {
		s.unreachableAlerted = map[string]bool{}
	}
	prev := s.unreachableAlerted[rec.ID]
	s.unreachableAlerted[rec.ID] = !reachable
	s.degradedMu.Unlock()
	switch {
	case !reachable && !prev:
		s.dispatchEvent("cluster.unreachable", "warning",
			fmt.Sprintf("Cluster %q unreachable", rec.Name),
			"The apiserver could not be contacted.", "health", &rec,
			map[string]string{"state": "unreachable"})
	case reachable && prev:
		s.dispatchEvent("cluster.reachable", "info",
			fmt.Sprintf("Cluster %q reachable again", rec.Name),
			"", "health", &rec, map[string]string{"state": "reachable"})
	}
}

// forgetClusterHealth drops the degraded-tracking entry for a
// deleted cluster.
func (s *Server) forgetClusterHealth(clusterID string) {
	s.degradedMu.Lock()
	delete(s.degradedAlerted, clusterID)
	delete(s.unreachableAlerted, clusterID)
	s.degradedMu.Unlock()
	s.readinessMu.Lock()
	delete(s.readiness, clusterID)
	s.readinessMu.Unlock()
	s.scaleMu.Lock()
	delete(s.scaleLastAt, clusterID)
	delete(s.scaleSamples, clusterID)
	delete(s.scaleFailAlerted, clusterID)
	s.scaleMu.Unlock()
	s.gpuHealthMu.Lock()
	delete(s.gpuHealthAlerted, clusterID)
	s.gpuHealthMu.Unlock()
	s.jobStallMu.Lock()
	delete(s.jobStall, clusterID)
	s.jobStallMu.Unlock()
	if s.appsMgr != nil {
		s.appsMgr.ForgetClusterVulnResult(clusterID)
	}
}

// effectiveClusterStatus derives the display status from the stored
// status and a live node-readiness check: a healthy-looking cluster
// (ready/running/degraded) with any NotReady node is degraded; a
// degraded cluster whose nodes are all Ready again recovers to
// ready. When the check itself fails (apiserver unreachable), the
// stored status stands.
func effectiveClusterStatus(stored model.ClusterStatus, allReady, checkOk bool) string {
	if !checkOk {
		return string(stored)
	}
	switch stored {
	case model.ClusterStatusReady, model.ClusterStatusRunning, model.ClusterStatusDegraded:
		if !allReady {
			return string(model.ClusterStatusDegraded)
		}
		if stored == model.ClusterStatusDegraded {
			return string(model.ClusterStatusReady)
		}
	}
	return string(stored)
}

// jobActionStatus mirrors the frontend ACTION_TO_BADGE map: while
// a lifecycle job runs, the cluster's display status follows the
// job (k8s-upgrade -> reconfiguring, deploy -> provisioning, ...)
// instead of the stored status, so the cluster list mirrors the
// detail page badge during in-flight operations.
var jobActionStatus = map[string]model.ClusterStatus{
	"deploy":          model.ClusterStatusProvisioning,
	"reconfigure":     model.ClusterStatusReconfiguring,
	"destroy":         model.ClusterStatusDestroying,
	"clean":           model.ClusterStatusDestroying,
	"start":           model.ClusterStatusRunning,
	"stop":            model.ClusterStatusRunning,
	"add-node":        model.ClusterStatusProvisioning,
	"remove-node":     model.ClusterStatusDestroying,
	"k8s-upgrade":     model.ClusterStatusReconfiguring,
	"update":          model.ClusterStatusRunning,
	"vuln-scan":       model.ClusterStatusRunning,
	"bundle-install":  model.ClusterStatusRunning,
	"garbage-collect": model.ClusterStatusRunning,
}

// runningJobStatus returns the mirrored display status when a
// lifecycle job is currently running for the cluster.
func (s *Server) runningJobStatus(rec model.ClusterRecord) (string, bool) {
	if s.jobMgr != nil {
		snap := s.jobMgr.Snapshot(rec.ID)
		if snap.State == jobs.StateRunning {
			st, ok := jobActionStatus[snap.Action]
			return string(st), ok
		}
	}
	// App installs/updates/removals run as separate jobs on the apps
	// manager; mirror them as a running cluster too.
	if s.appsMgr != nil {
		for _, ref := range []string{rec.ID, rec.Name} {
			if snap := s.appsMgr.GetClusterJob(ref); snap.State == jobs.StateRunning {
				return string(model.ClusterStatusRunning), true
			}
		}
	}
	return "", false
}

// runningJobProgress returns the running job's percent (0-100), from the
// lifecycle job or an app operation.
func (s *Server) runningJobProgress(rec model.ClusterRecord) (int, bool) {
	if s.jobMgr != nil {
		if snap := s.jobMgr.Snapshot(rec.ID); snap.State == jobs.StateRunning {
			return snap.Progress, true
		}
	}
	if s.appsMgr != nil {
		for _, ref := range []string{rec.ID, rec.Name} {
			if snap := s.appsMgr.GetClusterJob(ref); snap.State == jobs.StateRunning {
				return snap.Progress, true
			}
		}
	}
	return 0, false
}

// readinessCacheTTL bounds how long a probe result is reused. The
// cluster list is polled every 2s by every open tab; without the
// cache each poll re-probed every cluster's apiserver.
const readinessCacheTTL = 15 * time.Second

func (s *Server) cachedReadiness(id string) (readinessEntry, bool) {
	s.readinessMu.Lock()
	defer s.readinessMu.Unlock()
	e, ok := s.readiness[id]
	if !ok || time.Since(e.probedAt) > readinessCacheTTL {
		return readinessEntry{}, false
	}
	return e, true
}

func (s *Server) storeReadiness(id string, e readinessEntry) {
	s.readinessMu.Lock()
	defer s.readinessMu.Unlock()
	if s.readiness == nil {
		s.readiness = make(map[string]readinessEntry)
	}
	s.readiness[id] = e
}

// effectiveClusterStatuses computes effective statuses for eligible
// clusters (inspectable stored status + kubeconfig) in parallel
// with bounded concurrency. Results are cached for readinessCacheTTL
// and concurrent probes for the same cluster are singleflighted, so
// list polling does not fan out to every apiserver on every request.
// Failures simply omit the entry.
func (s *Server) effectiveClusterStatuses(ctx context.Context, list []model.ClusterRecord) map[string]string {
	type result struct {
		rec model.ClusterRecord
		eff string
		// checkOk marks a completed readiness probe (degraded
		// transition alerts only fire on reliable checks).
		checkOk bool
		// unreachable marks a probe that failed to connect to or
		// query the apiserver (a cancelled probe stays unknown).
		unreachable bool
	}
	results := make(chan result, len(list))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	eligible := 0
	for _, rec := range list {
		switch rec.Status {
		case model.ClusterStatusReady, model.ClusterStatusRunning, model.ClusterStatusDegraded:
		default:
			continue
		}
		if rec.Kubeconfig == "" {
			continue
		}
		if cached, ok := s.cachedReadiness(rec.ID); ok {
			results <- result{rec: rec, eff: cached.eff, checkOk: cached.checkOk, unreachable: cached.unreachable}
			continue
		}
		eligible++
		wg.Add(1)
		go func(rec model.ClusterRecord) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results <- result{rec: rec, eff: effectiveClusterStatus(rec.Status, false, false)}
				return
			}
			defer func() { <-sem }()

			// Another request may have probed while we waited.
			if cached, ok := s.cachedReadiness(rec.ID); ok {
				results <- result{rec: rec, eff: cached.eff, checkOk: cached.checkOk, unreachable: cached.unreachable}
				return
			}
			v, _, _ := s.readinessGroup.Do(rec.ID, func() (any, error) {
				probeCtx, cancel := context.WithTimeout(context.Background(), quickInspectConnectTimeout+quickInspectQueryTimeout)
				defer cancel()
				client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, quickInspectConnectTimeout)
				if err != nil {
					return readinessEntry{eff: effectiveClusterStatus(rec.Status, false, false), unreachable: true, probedAt: time.Now()}, nil
				}
				cctx, cancel2 := context.WithTimeout(probeCtx, quickInspectQueryTimeout)
				defer cancel2()
				allReady, ok := client.AllNodesReady(cctx)
				return readinessEntry{eff: effectiveClusterStatus(rec.Status, allReady, ok), checkOk: ok, unreachable: !ok, probedAt: time.Now()}, nil
			})
			entry, _ := v.(readinessEntry)
			if entry.eff == "" {
				entry = readinessEntry{eff: effectiveClusterStatus(rec.Status, false, false), probedAt: time.Now()}
			}
			s.storeReadiness(rec.ID, entry)
			results <- result{rec: rec, eff: entry.eff, checkOk: entry.checkOk, unreachable: entry.unreachable}
		}(rec)
	}
	wg.Wait()
	close(results)
	out := make(map[string]string, len(list))
	for r := range results {
		out[r.rec.ID] = r.eff
		if r.checkOk {
			s.noteClusterHealth(r.rec, r.eff == string(model.ClusterStatusDegraded))
			s.noteClusterReachability(r.rec, true)
		} else if r.unreachable {
			s.noteClusterReachability(r.rec, false)
		}
	}
	// Mirror in-flight lifecycle jobs over every cluster's status
	// (a k8s-upgrade shows reconfiguring instead of the stored
	// ready), including clusters skipped by the readiness probe.
	for _, rec := range list {
		if st, ok := s.runningJobStatus(rec); ok {
			out[rec.ID] = st
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Server) HandleRegisterCluster(w http.ResponseWriter, r *http.Request) {
	var req api.DeployRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	name := strings.TrimSpace(req.Cluster.ClusterName)
	if name == "" {
		writeError(w, http.StatusBadRequest, "clusterName is required")
		return
	}
	if err := model.ValidateClusterName(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Cluster.ApplyDefaults()
	s.applyAutoscalerDefaultsIfUnset(&req.Cluster)
	if err := req.Cluster.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Names need not be unique: every registration is a new cluster
	// record with its own ID. (Node/VM names stay plain
	// "<cluster>-<role>-NN" — the ID is not embedded in them; only
	// the internal kubeconfig file name carries the short ID so
	// same-name records don't overwrite each other's file.)
	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to register cluster: "+err.Error())
		return
	}
	s.ensureWebhookSecret(r.Context(), &req.Cluster, id)

	if req.Cluster.Provision.KubeconfigOut == "" {
		req.Cluster.Provision.KubeconfigOut = name + "-" + model.ShortClusterID(id) + ".yaml"
	}
	req.Cluster.Provision.KubeconfigOut = s.kubeconfigWritePath(req.Cluster.Provision.KubeconfigOut)

	record := model.ClusterRecord{
		ID:         id,
		Name:       name,
		Domain:     req.Cluster.ClusterDomain,
		Platform:   req.Platform,
		Status:     model.ClusterStatusRegistered,
		CreatedAt:  time.Now(),
		Config:     req.Cluster,
		PluginConn: req.PluginConn,
	}

	if err := s.store.Upsert(r.Context(), record); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to register cluster: "+err.Error())
		return
	}
	s.ensureClusterZone(r.Context(), record)

	writeJSON(w, http.StatusCreated, redactClusterRecord(record))
}

func (s *Server) HandleImportCluster(w http.ResponseWriter, r *http.Request) {
	var req ImportClusterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}

	name := strings.TrimSpace(req.Name)
	rawKubeconfig := strings.TrimSpace(req.Kubeconfig)
	kubeconfigBytes := []byte(rawKubeconfig)
	isInCluster := k8s.IsInClusterPath(rawKubeconfig)

	if err := s.validateImportRequest(r.Context(), name, kubeconfigBytes); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Duplicate names are allowed; the ID is the identity. Generate it
	// up front so the kubeconfig file is named per-cluster.
	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to import cluster: "+err.Error())
		return
	}
	kubeconfigBase := name + "-" + model.ShortClusterID(id)

	// External clusters have no deployment domain; an operator-supplied
	// DNS domain maps their records (and app hosts) into a real zone.
	dnsDomain := model.NormalizeDNSDomain(req.ClusterDomain)
	if dnsDomain != "" {
		if err := model.ValidateClusterDomain(dnsDomain); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		dnsDomain = "external"
	}

	var controlVIP, kubeconfigPath string
	if isInCluster {
		// HarborMaster running as a pod manages its own cluster via the
		// ServiceAccount (see deploy/helm). No kubeconfig file involved.
		controlVIP = os.Getenv("KUBERNETES_SERVICE_HOST")
		kubeconfigPath = k8s.InClusterKubeconfigPath
	} else {
		var err error
		controlVIP, err = ParseAndExtractEndpointHost(kubeconfigBytes)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid kubeconfig format: "+err.Error())
			return
		}
		kubeconfigPath, err = s.saveKubeconfigFile(kubeconfigBase, kubeconfigBytes)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	rec := model.ClusterRecord{
		ID:         id,
		Name:       name,
		Domain:     dnsDomain,
		Platform:   "external",
		Status:     model.ClusterStatusRegistered,
		Kubeconfig: kubeconfigPath,
		Config: model.ClusterConfig{
			ClusterName:   name,
			ClusterDomain: dnsDomain,
			Provision: model.ClusterProvisionConfig{
				ControlVIP:    controlVIP,
				KubeconfigOut: kubeconfigPath,
			},
		},
	}

	// Persist first, inspect in the background: a synchronous probe
	// made registration block on apiserver dial/discovery latency
	// (measured 15.2s against an unreachable apiserver). The record
	// flips to Ready (or Failed) within seconds; the UI list polls.
	if err := s.store.Upsert(r.Context(), rec); err != nil {
		if !isInCluster {
			_ = os.Remove(kubeconfigPath)
		}
		writeError(w, http.StatusInternalServerError, "Failed to save imported cluster: "+err.Error())
		return
	}
	s.ensureClusterZone(r.Context(), rec)

	go s.finishImportedCluster(rec)
	writeJSON(w, http.StatusCreated, redactClusterRecord(rec))
}

// finishImportedCluster completes an async import: light-inspects the
// cluster and flips the record to Ready (with nodes/version) or
// Failed (apiserver unreachable / inspect error). The kubeconfig file
// is kept either way so the user can fix connectivity and retry via
// the cluster's refresh actions, or delete the record.
func (s *Server) finishImportedCluster(rec model.ClusterRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), importClusterTimeout)
	overview, err := inspectImportedCluster(ctx, rec.Kubeconfig, rec)
	cancel()

	fresh, gerr := s.store.Get(context.Background(), rec.ID)
	if gerr != nil {
		slog.Warn("imported cluster record vanished before inspect completed", "cluster", rec.Name, "error", gerr)
		return
	}
	if err != nil {
		slog.Warn("imported cluster inspect failed", "cluster", rec.Name, "error", err)
		fresh.Status = model.ClusterStatusFailed
		if uerr := s.store.Upsert(context.Background(), fresh); uerr != nil {
			slog.Warn("marking imported cluster failed failed", "cluster", rec.Name, "error", uerr)
		}
		return
	}
	fresh.Status = model.ClusterStatusReady
	fresh.Nodes = mapOverviewNodes(overview.Nodes)
	fresh.Config.Provision.KubernetesVersion = overview.ServerVersion
	if uerr := s.store.Upsert(context.Background(), fresh); uerr != nil {
		slog.Warn("saving imported cluster inspect result failed", "cluster", rec.Name, "error", uerr)
		return
	}
	slog.Info("imported cluster connected", "cluster", fresh.Name, "nodes", len(fresh.Nodes))
	s.dispatchEvent("cluster.imported", "info", fmt.Sprintf("Cluster %q imported", fresh.Name), "", "import", &fresh, nil)
}

func subtleConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ensureWebhookSecret makes sure an enabled webhook has a shared secret:
// it is custodied in the Quartermaster as a system record and the cluster
// config keeps only the "qm:<id>" reference (legacy plaintext values
// migrate here on first use). Without a vault it falls back to a
// plaintext secret.
func (s *Server) ensureWebhookSecret(ctx context.Context, cfg *model.ClusterConfig, owner string) {
	if cfg == nil || !cfg.WebhookAuth.Enabled {
		return
	}
	current := strings.TrimSpace(cfg.WebhookAuth.Secret)
	if quartermaster.IsReference(current) {
		return
	}
	if s.quartermaster == nil || strings.TrimSpace(owner) == "" {
		if current == "" {
			if id, err := model.GenerateClusterID(); err == nil {
				cfg.WebhookAuth.Secret = id
			}
		}
		return
	}
	secret := current
	if secret == "" {
		id, err := model.GenerateClusterID()
		if err != nil {
			return
		}
		secret = id
	}
	entry, _, err := s.quartermaster.EnsureSystemByName(ctx,
		"system/cluster/"+owner+"/webhook-secret", model.QuartermasterKindWebhookSecret, secret)
	if err != nil {
		slog.Warn("webhook secret custody failed", "cluster", owner, "error", err)
		if current == "" {
			cfg.WebhookAuth.Secret = secret
		}
		return
	}
	cfg.WebhookAuth.Secret = quartermaster.ReferencePrefix + entry.ID
}

// FindClusterByWebhookSecret returns the cluster whose enabled
// webhook-auth shared secret matches (constant-time comparison),
// for the TokenReview webhook endpoint. Custodied secrets are resolved
// from the Quartermaster before comparing.
func (s *Server) FindClusterByWebhookSecret(ctx context.Context, secret string) (model.ClusterRecord, bool) {
	secret = strings.TrimSpace(secret)
	if secret == "" || s.store == nil {
		return model.ClusterRecord{}, false
	}
	clusters, err := s.store.List(ctx)
	if err != nil {
		return model.ClusterRecord{}, false
	}
	for _, rec := range clusters {
		if !rec.Config.WebhookAuth.Enabled {
			continue
		}
		stored := strings.TrimSpace(rec.Config.WebhookAuth.Secret)
		if s.quartermaster != nil {
			resolved, err := s.quartermaster.ResolveRef(ctx, stored)
			if err != nil {
				continue
			}
			stored = resolved
		}
		if subtleConstantTimeEqual(stored, secret) {
			return rec, true
		}
	}
	return model.ClusterRecord{}, false
}

// ClusterRecordByRef resolves a cluster reference (ID or unique
// name) for the backend package's webhook endpoints.
func (s *Server) ClusterRecordByRef(ctx context.Context, ref string) (model.ClusterRecord, bool) {
	rec, err := s.resolveCluster(ctx, ref)
	if err != nil {
		return model.ClusterRecord{}, false
	}
	return rec, true
}

// EnsureClusterWebhookSecret custodies the webhook shared secret for a
// cluster that has webhook auth enabled (generating one when missing,
// migrating plaintext values into the Quartermaster), returning the
// updated record.
func (s *Server) EnsureClusterWebhookSecret(ctx context.Context, rec model.ClusterRecord) (model.ClusterRecord, error) {
	if !rec.Config.WebhookAuth.Enabled {
		return rec, nil
	}
	before := rec.Config.WebhookAuth.Secret
	s.ensureWebhookSecret(ctx, &rec.Config, rec.ID)
	if rec.Config.WebhookAuth.Secret == before {
		return rec, nil
	}
	if err := s.store.Upsert(ctx, rec); err != nil {
		return rec, err
	}
	return rec, nil
}

func (s *Server) HandleDeploy(w http.ResponseWriter, r *http.Request) {
	var req api.DeployRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Installing the blueprint's app set after deploy is an app install:
	// clusters:deploy alone must not grant it.
	if len(req.Apps) > 0 {
		if identity, ok := auth.IdentityFromContext(r.Context()); ok && identity != nil && !identity.HasPermission(auth.PermAppsInstall) {
			writeError(w, http.StatusForbidden, "installing apps requires apps:install")
			return
		}
	}
	req.Cluster.ApplyDefaults()
	s.applyAutoscalerDefaultsIfUnset(&req.Cluster)
	if strings.TrimSpace(req.Cluster.Provision.KubeVIPImage) == "" && strings.TrimSpace(s.cfg.DefaultKubeVIPImage) != "" {
		req.Cluster.Provision.KubeVIPImage = s.cfg.DefaultKubeVIPImage
	}
	if err := req.Cluster.ValidateForProvision(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, hasExisting, err := s.resolveDeployTarget(r.Context(), &req)
	if err != nil {
		writeClusterResolveError(w, err)
		return
	}
	s.ensureWebhookSecret(r.Context(), &req.Cluster, req.ClusterID)
	if len(req.ExistingNodes) > 0 {
		nodes, verr := validateExistingNodes(req.ExistingNodes)
		if verr != nil {
			writeError(w, http.StatusBadRequest, verr.Error())
			return
		}
		for _, n := range nodes {
			if req.ClusterID != "" && strings.Contains(strings.ToLower(n.Name), strings.ToLower(req.ClusterID)) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("existing node name %q must not contain the cluster ID", n.Name))
				return
			}
		}
		req.ExistingNodes = nodes
		req.Platform = "existing"
		req.PluginConn = model.PluginConfig{}
	}
	if err := s.validateSSHCredentialRefs(r.Context(), req.Cluster, req.ExistingNodes); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.startJob(r.Context(), "deploy", req, existing, hasExisting) {
		writeError(w, http.StatusConflict, "A job is already running")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (s *Server) HandleDeployByName(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}

	var body struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	cfg := rec.Config
	cfg.ApplyDefaults()
	if strings.TrimSpace(cfg.Provision.KubeVIPImage) == "" && strings.TrimSpace(s.cfg.DefaultKubeVIPImage) != "" {
		cfg.Provision.KubeVIPImage = s.cfg.DefaultKubeVIPImage
	}
	if err := cfg.ValidateForProvision(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req := api.DeployRequest{
		Platform:   rec.Platform,
		PluginConn: rec.PluginConn,
		Cluster:    cfg,
		Force:      body.Force,
		ClusterID:  rec.ID,
	}

	existing, hasExisting, err := s.resolveDeployTarget(r.Context(), &req)
	if err != nil {
		writeClusterResolveError(w, err)
		return
	}
	if !s.startJob(r.Context(), "deploy", req, existing, hasExisting) {
		writeError(w, http.StatusConflict, "Another job is currently running")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "deploying"})
}

func (s *Server) HandleCleanCluster(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}

	if len(rec.Nodes) == 0 {
		writeError(w, http.StatusBadRequest, "Cluster has no provisioned nodes to clean")
		return
	}

	job, ctx, cancel, started := s.tryBeginClusterJob(r.Context(),
		rec,
		"clean",
		5,
		fmt.Sprintf("Cleaning Kubernetes from %d nodes...", len(rec.Nodes)),
		fmt.Sprintf("=== Cleaning Kubernetes on cluster %q ===", rec.Name),
		defaultWorkflowTimeout,
	)
	if !started {
		writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
		return
	}

	go s.runCleanJob(ctx, cancel, job, rec)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "cleaning"})
}

func (s *Server) HandleDeleteCluster(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}

	// Optional body: {"cleanNodes": true} kubeadm-resets every node
	// over SSH before the destroy/unregister proceeds (the job aborts
	// when a node cannot be cleaned).
	var cleanNodes bool
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			CleanNodes bool `json:"cleanNodes"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		cleanNodes = body.CleanNodes
	}

	if rec.Platform == "external" {
		if rec.Kubeconfig != "" {
			_ = os.Remove(rec.Kubeconfig)
		}
		if err := s.store.Delete(r.Context(), rec.ID); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to remove cluster from store: "+err.Error())
			return
		}
		s.bumpClusterZoneSerial(r.Context(), rec)
		if s.barrelmen != nil {
			s.barrelmen.SetClusterScope(rec.ID, model.BarrelmanScopeConfig{})
		}
		s.forgetClusterHealth(rec.ID)
		s.dispatchEvent("cluster.deleted", "warning", fmt.Sprintf("Cluster %q deleted", rec.Name), "", "delete", &rec, nil)
		writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
		return
	}

	req := api.DeployRequest{
		Platform:   rec.Platform,
		PluginConn: rec.PluginConn,
		Cluster:    rec.Config,
		ClusterID:  rec.ID,
		CleanNodes: cleanNodes,
	}
	existing, hasExisting, err := s.resolveDeployTarget(r.Context(), &req)
	if err != nil {
		writeClusterResolveError(w, err)
		return
	}
	if !s.startJob(r.Context(), "destroy", req, existing, hasExisting) {
		writeError(w, http.StatusConflict, "Another job is currently running")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "destroying"})
}

// HandleUpdateClusterDNS sets a cluster's DNS mapping - its clusterDomain
// and the address app ingress hosts resolve to - and moves the derived DNS
// records to the new zone. PUT /api/clusters/{id}/dns.
func (s *Server) HandleUpdateClusterDNS(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	var req struct {
		Domain         string `json:"domain"`
		IngressAddress string `json:"ingressAddress"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	domain := model.NormalizeDNSDomain(req.Domain)
	if domain != "" {
		if err := model.ValidateClusterDomain(domain); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	ingress := strings.TrimSpace(req.IngressAddress)
	if ingress != "" && net.ParseIP(ingress) == nil {
		writeError(w, http.StatusBadRequest, "ingressAddress must be an IP address")
		return
	}
	oldDomain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
	if domain == "" {
		if rec.Platform == "external" {
			domain = "external"
		} else {
			domain = oldDomain
		}
	}
	rec.Config.ClusterDomain = domain
	rec.Config.IngressAddress = ingress
	if rec.Platform == "external" {
		// Imported clusters have no deployment domain: the grouping
		// label follows the DNS domain.
		rec.Domain = domain
	}
	if err := s.store.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save cluster DNS settings: "+err.Error())
		return
	}
	s.ensureClusterZone(r.Context(), rec)
	if oldDomain != domain {
		if err := s.bumpDNSZoneSerial(r.Context(), oldDomain); err != nil {
			slog.Warn("dns: bump old cluster zone failed", "domain", oldDomain, "error", err)
		}
	}
	writeJSON(w, http.StatusOK, redactClusterRecord(rec))
}

func (s *Server) HandleQuickInspect(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}

	summary := buildQuickClusterSummary(rec)
	if rec.Kubeconfig != "" {
		s.enrichSummaryWithLiveStats(r.Context(), rec, &summary)
	}

	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) HandleUpdateClusterSettings(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}

	if rec.Platform == "external" {
		writeError(w, http.StatusBadRequest, "Settings reconfiguration is not supported for imported external clusters")
		return
	}

	var req UpdateClusterSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if req.NodeAutoscaler != nil {
		if err := req.NodeAutoscaler.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.OIDC != nil {
		if err := req.OIDC.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.WebhookAuth != nil {
		if err := req.WebhookAuth.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.SSHPasswordQuartermasterID != nil {
		if err := s.validateQuartermasterRef(r.Context(), strings.TrimSpace(*req.SSHPasswordQuartermasterID), sshPasswordKinds...); err != nil {
			writeError(w, http.StatusBadRequest, "sshPasswordQuartermasterId: "+err.Error())
			return
		}
	}
	if req.SSHKeyQuartermasterID != nil {
		if err := s.validateQuartermasterRef(r.Context(), strings.TrimSpace(*req.SSHKeyQuartermasterID), sshKeyKinds...); err != nil {
			writeError(w, http.StatusBadRequest, "sshKeyQuartermasterId: "+err.Error())
			return
		}
	}

	wasAutoscalerEnabled := rec.Config.NodeAutoscaler.Enabled
	oldZoneDomain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
	applyClusterSettingsPatch(&rec, req)
	s.ensureWebhookSecret(r.Context(), &rec.Config, rec.ID)

	// Validate the patched config as a whole (version/CIDR/VIP/…):
	// per-field patching must not be able to store values the
	// register path would reject.
	if err := rec.Config.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.store.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save cluster settings: "+err.Error())
		return
	}
	// A renamed clusterDomain moves the derived records: ensure the
	// new zone and invalidate the old one (it keeps only manual data).
	s.ensureClusterZone(r.Context(), rec)
	if oldZoneDomain != model.NormalizeDNSDomain(rec.Config.ClusterDomain) {
		if err := s.bumpDNSZoneSerial(r.Context(), oldZoneDomain); err != nil {
			slog.Warn("dns: bump old cluster zone failed", "domain", oldZoneDomain, "error", err)
		}
	}
	if s.barrelmen != nil {
		s.barrelmen.SetClusterScope(rec.ID, rec.Config.Barrelmen)
	}
	s.dispatchEvent("cluster.settings-updated", "info",
		fmt.Sprintf("Cluster %q settings updated", rec.Name), "", "settings", &rec,
		map[string]string{"applyNow": fmt.Sprintf("%t", req.ApplyNow)})

	// Toggling the autoscaler off removes its node placeholder Pods
	// (best-effort; the reconciler also stops acting immediately).
	if wasAutoscalerEnabled && !rec.Config.NodeAutoscaler.Enabled {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		s.deleteAllNodePlaceholders(ctx, rec)
		cancel()
	}

	if req.ApplyNow {
		job, ctx, cancel, started := s.tryBeginClusterJob(r.Context(),
			rec,
			"reconfigure",
			5,
			"Applying new cluster settings...",
			fmt.Sprintf("=== Reconfiguring cluster %q (K8s: %s, CNI: %s, CRI: %s, CSI: %s, GPU: %s) ===", rec.Name, rec.Config.Provision.KubernetesVersion, rec.Config.Provision.CNI, rec.Config.Provision.CRI, rec.Config.Provision.CSI, rec.Config.Provision.GPU),
			defaultWorkflowTimeout,
		)
		if !started {
			writeError(w, http.StatusConflict, fmt.Sprintf("Settings saved, but a job is already running for cluster %q", rec.Name))
			return
		}

		rec.Status = model.ClusterStatusReconfiguring
		_ = s.store.Upsert(ctx, rec)
		go s.runReconfigureJob(ctx, cancel, job, rec)
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "reconfiguring"})
		return
	}

	writeJSON(w, http.StatusOK, redactClusterRecord(rec))
}

func inspectImportedCluster(ctx context.Context, kubeconfigPath string, rec model.ClusterRecord) (*k8s.ClusterOverview, error) {
	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, importClusterTimeout)
	if err != nil {
		return nil, fmt.Errorf("failed to build k8s client: %w", err)
	}

	inspectCtx, cancel := context.WithTimeout(ctx, importClusterTimeout)
	defer cancel()

	// Light inspection (version + nodes only): registration does not
	// need the full sweep (discovery/pod list/kubelet stats), which
	// made import/connect block for seconds-to-timeout per call.
	overview, err := client.InspectLight(inspectCtx, rec)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to external cluster: %w", err)
	}

	return overview, nil
}

func buildQuickClusterSummary(rec model.ClusterRecord) QuickClusterSummary {
	cfg := rec.Config
	totalCPUs := cfg.ControlPlane.Count*cfg.ControlPlane.VMConfig.CPU +
		cfg.Worker.Count*cfg.Worker.VMConfig.CPU +
		cfg.LB.Count*cfg.LB.VMConfig.CPU
	totalRAM := cfg.ControlPlane.Count*cfg.ControlPlane.VMConfig.RAM +
		cfg.Worker.Count*cfg.Worker.VMConfig.RAM +
		cfg.LB.Count*cfg.LB.VMConfig.RAM

	return QuickClusterSummary{
		ID:         rec.ID,
		Name:       rec.Name,
		Domain:     rec.Domain,
		Platform:   rec.Platform,
		Status:     rec.Status,
		ControlVIP: cfg.Provision.ControlVIP,
		PodCIDR:    cfg.Provision.PodCIDR,
		TotalCPUs:  totalCPUs,
		TotalRAMMB: totalRAM,
		Nodes:      rec.Nodes,
		K8sVersion: cfg.Provision.KubernetesVersion,
	}
}

func (s *Server) enrichSummaryWithLiveStats(parentCtx context.Context, rec model.ClusterRecord, summary *QuickClusterSummary) {
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, quickInspectConnectTimeout)
	if err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(parentCtx, quickInspectQueryTimeout)
	defer cancel()

	overview, err := client.Inspect(ctx, rec)
	if err != nil {
		return
	}

	summary.K8sVersion = overview.ServerVersion
	summary.Healthy = overview.Healthy
	summary.Metrics = overview.Metrics
	summary.LiveNodeStats = append(summary.LiveNodeStats, overview.Nodes...)
}

// trimmedFields copies a settings field map, dropping empty keys and
// trimming keys and values (the request contract for CRI/CSI/GPU
// declared fields).
func trimmedFields(in map[string]string) map[string]string {
	fields := make(map[string]string, len(in))
	for k, v := range in {
		if key := strings.TrimSpace(k); key != "" {
			fields[key] = strings.TrimSpace(v)
		}
	}
	return fields
}

func applyClusterSettingsPatch(rec *model.ClusterRecord, req UpdateClusterSettingsRequest) {
	if v := strings.TrimSpace(req.ClusterDomain); v != "" {
		rec.Domain = v
		rec.Config.ClusterDomain = v
	}
	if v := strings.TrimSpace(req.KubernetesVersion); v != "" {
		rec.Config.Provision.KubernetesVersion = v
	}
	if v := strings.TrimSpace(req.CNI); v != "" {
		rec.Config.Provision.CNI = v
	}
	if req.CNIManifest != nil {
		rec.Config.Provision.CNIManifest = strings.TrimSpace(*req.CNIManifest)
	}
	if v := strings.TrimSpace(req.CRI); v != "" {
		rec.Config.Provision.CRI = v
	}
	if req.CRIFields != nil {
		rec.Config.Provision.CRIFields = trimmedFields(*req.CRIFields)
	}
	if req.CSI != nil {
		rec.Config.Provision.CSI = strings.TrimSpace(*req.CSI)
	}
	if req.CSIFields != nil {
		rec.Config.Provision.CSIFields = trimmedFields(*req.CSIFields)
	}
	if req.CSIValues != nil {
		rec.Config.Provision.CSIValues = *req.CSIValues
	}
	if req.GPU != nil {
		rec.Config.Provision.GPU = strings.TrimSpace(*req.GPU)
	}
	if req.GPUFields != nil {
		rec.Config.Provision.GPUFields = trimmedFields(*req.GPUFields)
	}
	if req.GPUValues != nil {
		rec.Config.Provision.GPUValues = *req.GPUValues
	}
	if v := strings.TrimSpace(req.ControlVIP); v != "" {
		rec.Config.Provision.ControlVIP = v
	}
	if v := strings.TrimSpace(req.PodCIDR); v != "" {
		rec.Config.Provision.PodCIDR = v
	}
	if v := strings.TrimSpace(req.NetInterface); v != "" {
		rec.Config.Provision.NetInterface = v
	}
	if v := strings.TrimSpace(req.SSHUser); v != "" {
		rec.Config.Provision.SSHConfig.SSHUser = v
	}
	if req.SSHPassword != "" && req.SSHPassword != bareMetalSecretSentinel {
		rec.Config.Provision.SSHConfig.SSHPassword = req.SSHPassword
		rec.Config.Provision.SSHConfig.SSHPasswordQuartermasterID = ""
	}
	if req.SSHKey != "" && req.SSHKey != bareMetalSecretSentinel {
		rec.Config.Provision.SSHConfig.SSHKey = req.SSHKey
		rec.Config.Provision.SSHConfig.SSHKeyQuartermasterID = ""
	}
	if req.SSHPasswordQuartermasterID != nil {
		v := strings.TrimSpace(*req.SSHPasswordQuartermasterID)
		rec.Config.Provision.SSHConfig.SSHPasswordQuartermasterID = v
		if v != "" {
			rec.Config.Provision.SSHConfig.SSHPassword = ""
		}
	}
	if req.SSHKeyQuartermasterID != nil {
		v := strings.TrimSpace(*req.SSHKeyQuartermasterID)
		rec.Config.Provision.SSHConfig.SSHKeyQuartermasterID = v
		if v != "" {
			rec.Config.Provision.SSHConfig.SSHKey = ""
		}
	}
	if req.InsecureHostKey != nil {
		rec.Config.Provision.SSHConfig.InsecureHostKey = *req.InsecureHostKey
	}
	if req.NodeAutoscaler != nil {
		rec.Config.NodeAutoscaler = *req.NodeAutoscaler
	}
	if req.OIDC != nil {
		preservedFields := rec.Config.OIDC.ProviderFields
		rec.Config.OIDC = *req.OIDC
		rec.Config.OIDC.ProviderFields = mergeProviderFields(req.OIDC.ProviderFields, preservedFields)
	}
	if req.WebhookAuth != nil {
		preservedSecret := rec.Config.WebhookAuth.Secret
		rec.Config.WebhookAuth = *req.WebhookAuth
		if s := strings.TrimSpace(rec.Config.WebhookAuth.Secret); s == "" || s == bareMetalSecretSentinel {
			rec.Config.WebhookAuth.Secret = preservedSecret
		}
	}
	if req.Template != nil {
		tmpl := strings.TrimSpace(*req.Template)
		rec.Config.ControlPlane.VMConfig.Template = tmpl
		rec.Config.Worker.VMConfig.Template = tmpl
		rec.Config.LB.VMConfig.Template = tmpl
	}
	if req.PluginConn != nil {
		rec.PluginConn.Conn = mergePreservedSecrets(req.PluginConn.Conn, rec.PluginConn.Conn)
		rec.PluginConn.Additional = mergePreservedSecrets(req.PluginConn.Additional, rec.PluginConn.Additional)
		// PluginConfig.Settings is operator-wide plugin settings
		// (Settings → Drydocks), not per-cluster: keep stored value.
	}
}

// mergePreservedSecrets returns incoming with secret-looking values
// that were submitted empty or as the redaction sentinel restored
// from existing (write-only secret semantics, like barrelmen
// scoped configs). Non-secret keys are authoritative from incoming.
func mergePreservedSecrets(incoming, existing map[string]string) map[string]string {
	if len(existing) == 0 {
		return incoming
	}
	out := make(map[string]string, len(incoming))
	for k, v := range incoming {
		out[k] = v
	}
	for key, existingValue := range existing {
		if !isSecretPluginKey(key) {
			continue
		}
		if v, present := out[key]; !present || v == "" || v == bareMetalSecretSentinel {
			out[key] = existingValue
		}
	}
	return out
}

// mergeProviderFields restores sentinel/omitted secret provider
// field values from the stored record (write-only semantics).
func mergeProviderFields(incoming, existing map[string]string) map[string]string {
	if len(existing) == 0 {
		return incoming
	}
	out := make(map[string]string, len(existing)+len(incoming))
	for k, v := range existing {
		out[k] = v
	}
	for k, v := range incoming {
		if v == bareMetalSecretSentinel {
			continue // keep stored secret
		}
		out[k] = v
	}
	return out
}

// secretKeyMarkers are the substrings that mark a config key as
// credential-bearing. The same list drives both response redaction and
// write-only restore on save, so a redacted key is always preserved.
var secretKeyMarkers = []string{"password", "secret", "token", "credential", "api_key", "apikey", "api-key"}

// isSecretPluginKey reports whether a plugin-config key looks like a
// credential (shared by redaction and merge-preserve).
func isSecretPluginKey(key string) bool {
	k := strings.ToLower(key)
	for _, marker := range secretKeyMarkers {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}
