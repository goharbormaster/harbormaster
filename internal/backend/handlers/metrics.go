package handlers

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// Prometheus exporter support (GET /metrics, rendered by the backend
// package): the enabled flag is swapped live by settings saves, and
// MetricsSnapshot collects a cheap, scrape-safe view of cluster/job/
// plugin/barrelman state — stored statuses with running-job mirroring
// and configured inventory, plus cached apiserver node capacity for
// clusters without VM pools (never an uncached live probe).

// SetMetricsEnabled toggles the Prometheus exporter (Settings → Metrics).
func (s *Server) SetMetricsEnabled(enabled bool) {
	s.metricsEnabled.Store(enabled)
}

// MetricsEnabled reports whether the Prometheus exporter is on.
func (s *Server) MetricsEnabled() bool {
	return s.metricsEnabled.Load()
}

// ClusterMetricInfo is one cluster's label set for
// harbormaster_cluster_info plus its inventory gauges.
type ClusterMetricInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
	Domain   string `json:"domain"`
	Nodes    int    `json:"nodes"`
	// NodesByRole counts nodes per role (control-plane|worker|lb);
	// NodesByOrigin per origin (vm|baremetal|unknown).
	NodesByRole   map[string]int `json:"nodesByRole"`
	NodesByOrigin map[string]int `json:"nodesByOrigin"`
	// CPU/MemoryMB are the summed VM pool capacities (0 for
	// bare-metal/external nodes without VM pools).
	CPU      int `json:"cpu"`
	MemoryMB int `json:"memoryMB"`
	// GPU is the summed accelerator count of the VM pools.
	GPU int `json:"gpu"`
	// LiveCPU/LiveMemoryMB/LiveGPU are the apiserver's summed
	// allocatable capacity when the cluster was reachable (0 =
	// unknown); the UI prefers them over the static pool allocation.
	LiveCPU           int       `json:"liveCpu,omitempty"`
	LiveMemoryMB      int       `json:"liveMemoryMB,omitempty"`
	LiveGPU           int       `json:"liveGpu,omitempty"`
	AutoscalerEnabled bool      `json:"autoscalerEnabled"`
	CreatedAt         time.Time `json:"createdAt"`
}

// PluginMetricInfo is one installed drydock/barrelman plugin.
type PluginMetricInfo struct {
	Name    string `json:"name"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Builtin bool   `json:"builtin"`
}

// JobActionStateKey identifies one persisted-job count series.
type JobActionStateKey struct {
	Action string
	State  string
}

// JobDurationSample is one finished job's wall-clock duration.
type JobDurationSample struct {
	Action  string
	Seconds float64
}

// BarrelmanDeliveryMetric mirrors barrelmen.DeliveryMetric for the
// snapshot (kept as a type alias so the renderer need not import
// the manager internals beyond this package).
type BarrelmanDeliveryMetric = barrelmen.DeliveryMetric

// MetricsSnapshot is the data behind one /metrics scrape.
type MetricsSnapshot struct {
	Clusters         []ClusterMetricInfo
	ByStatus         map[string]int
	ByPlatform       map[string]int
	ByDomain         map[string]int
	TotalNodes       int
	RunningJobs      int
	RunningByAction  map[string]int
	JobsByStatus     map[string]int // nil when job history is unavailable
	JobsByAction     map[JobActionStateKey]int
	JobDurations     []JobDurationSample
	TotalJobsScanned int
	// DomainsTotal counts distinct domains (cluster-derived union
	// managed records); ManagedDomains counts stored records only.
	DomainsTotal   int
	ManagedDomains int
	Drydocks       []PluginMetricInfo
	Barrelmen      []PluginMetricInfo
	// BarrelmanScopes/Deliveries come from the live manager
	// (zero/nil when barrelmen are unavailable, e.g. in tests).
	BarrelmanScopes     barrelmen.ScopeMetrics
	BarrelmanDeliveries []BarrelmanDeliveryMetric
}

// MetricsSnapshot collects current cluster/job/plugin counts. It
// reads only local stores and in-memory state, so scrapes stay cheap
// even when some target clusters are unreachable.
// metricsSnapshotTTL bounds snapshot reuse across scrapes.
const metricsSnapshotTTL = 10 * time.Second

// MetricsSnapshot returns the (cached, singleflighted) exporter
// snapshot. Concurrent scrapes share one collection; the request
// context bounds the underlying store reads.
func (s *Server) MetricsSnapshot(ctx context.Context) (MetricsSnapshot, error) {
	s.metricsSnapMu.Lock()
	if s.metricsSnap != nil && time.Since(s.metricsSnapAt) < metricsSnapshotTTL {
		snap := *s.metricsSnap
		s.metricsSnapMu.Unlock()
		return snap, nil
	}
	s.metricsSnapMu.Unlock()

	v, err, _ := s.metricsGroup.Do("snapshot", func() (any, error) {
		return s.collectMetricsSnapshot(ctx)
	})
	if err != nil {
		// Stale cache beats an error for a scrape.
		s.metricsSnapMu.Lock()
		if s.metricsSnap != nil {
			snap := *s.metricsSnap
			s.metricsSnapMu.Unlock()
			return snap, nil
		}
		s.metricsSnapMu.Unlock()
		return MetricsSnapshot{
			ByStatus:        make(map[string]int),
			ByPlatform:      make(map[string]int),
			ByDomain:        make(map[string]int),
			RunningByAction: make(map[string]int),
		}, err
	}
	snap, _ := v.(MetricsSnapshot)
	s.metricsSnapMu.Lock()
	cp := snap
	s.metricsSnap = &cp
	s.metricsSnapAt = time.Now()
	s.metricsSnapMu.Unlock()
	return snap, nil
}

func (s *Server) collectMetricsSnapshot(ctx context.Context) (MetricsSnapshot, error) {
	snap := MetricsSnapshot{
		ByStatus:        make(map[string]int),
		ByPlatform:      make(map[string]int),
		ByDomain:        make(map[string]int),
		RunningByAction: make(map[string]int),
	}
	if s.store == nil {
		return snap, nil
	}
	listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	clusters, err := s.store.List(listCtx)
	if err != nil {
		return snap, err
	}
	domainsSeen := make(map[string]bool)
	for i := range clusters {
		rec := &clusters[i]
		status := string(rec.Status)
		if st, ok := s.runningJobStatus(*rec); ok {
			status = st
		}
		platform := rec.Platform
		if platform == "" {
			platform = "unknown"
		}
		domain := domainOf(*rec)
		nodes := countRecordNodes(rec)
		byRole, byOrigin := countNodesByRoleOrigin(rec)
		cpu, memMB, gpu := clusterCapacity(rec)
		info := ClusterMetricInfo{
			ID:                rec.ID,
			Name:              rec.Name,
			Platform:          platform,
			Status:            status,
			Domain:            domain,
			Nodes:             nodes,
			NodesByRole:       byRole,
			NodesByOrigin:     byOrigin,
			CPU:               cpu,
			MemoryMB:          memMB,
			GPU:               gpu,
			AutoscalerEnabled: rec.Config.NodeAutoscaler.Enabled,
			CreatedAt:         rec.CreatedAt,
		}
		// No pool allocation (external/bare-metal): ask the apiserver
		// for the real node capacity, cached per cluster.
		if cpu == 0 && memMB == 0 {
			info.LiveCPU, info.LiveMemoryMB, info.LiveGPU = s.liveClusterCapacity(ctx, *rec)
		} else if gpu == 0 {
			// GPU attached outside the node pools (device plugin on a
			// node the pools did not provision): the pool sum cannot
			// see it, so fill the GPU count only - CPU/memory keep the
			// pool values they already show.
			_, _, info.LiveGPU = s.liveClusterCapacity(ctx, *rec)
		}
		snap.ByStatus[status]++
		snap.ByPlatform[platform]++
		snap.ByDomain[domain]++
		domainsSeen[strings.ToLower(domain)] = true
		snap.TotalNodes += nodes
		snap.Clusters = append(snap.Clusters, info)
		if s.jobMgr != nil && s.jobMgr.IsRunning(rec.ID) {
			snap.RunningJobs++
			action := s.jobMgr.Snapshot(rec.ID).Action
			if action == "" {
				action = "unknown"
			}
			snap.RunningByAction[action]++
		}
	}
	sort.Slice(snap.Clusters, func(i, j int) bool { return snap.Clusters[i].ID < snap.Clusters[j].ID })

	if s.domains != nil {
		if stored, derr := s.domains.List(listCtx); derr == nil {
			snap.ManagedDomains = len(stored)
			for _, d := range stored {
				domainsSeen[strings.ToLower(d.Name)] = true
			}
		}
	}
	snap.DomainsTotal = len(domainsSeen)

	if s.jobStore != nil {
		if recs, _, err := s.jobStore.List(listCtx, model.JobFilter{}, 1000, 0); err == nil {
			counts := make(map[string]int)
			byAction := make(map[JobActionStateKey]int)
			for _, jr := range recs {
				state := jr.State
				if state == "" {
					state = "unknown"
				}
				action := jr.Action
				if action == "" {
					action = "unknown"
				}
				counts[state]++
				byAction[JobActionStateKey{Action: action, State: state}]++
				if jr.FinishedAt != nil && jr.FinishedAt.After(jr.StartedAt) {
					snap.JobDurations = append(snap.JobDurations, JobDurationSample{
						Action:  action,
						Seconds: jr.FinishedAt.Sub(jr.StartedAt).Seconds(),
					})
				}
			}
			snap.JobsByStatus = counts
			snap.JobsByAction = byAction
			snap.TotalJobsScanned = len(recs)
		}
	}

	snap.Drydocks = listInstalledPlugins(s.drydocksDir(), false)
	snap.Barrelmen = append([]PluginMetricInfo{{
		Name: barrelmen.BuiltinLogName, OS: runtime.GOOS, Arch: runtime.GOARCH, Builtin: true,
	}}, listInstalledPlugins(s.barrelmenDir(), false)...)
	if s.barrelmen != nil {
		snap.BarrelmanScopes = s.barrelmen.ScopeMetrics()
		snap.BarrelmanDeliveries = s.barrelmen.DeliveryMetrics()
	}
	return snap, nil
}

// capacityCacheTTL bounds reuse of live capacity probes: the monitoring
// overview is polled continuously, so an unreachable apiserver must not
// be re-probed on every poll.
const capacityCacheTTL = 60 * time.Second

// capacityEntry is one cached live-capacity probe result (0/0/0 = the
// cluster was unreachable or had no nodes).
type capacityEntry struct {
	cpu      int
	memMB    int
	gpu      int
	probedAt time.Time
}

func (s *Server) cachedCapacity(id string) (capacityEntry, bool) {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	e, ok := s.capacity[id]
	if !ok || time.Since(e.probedAt) > capacityCacheTTL {
		return capacityEntry{}, false
	}
	return e, true
}

func (s *Server) storeCapacity(id string, e capacityEntry) {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	if s.capacity == nil {
		s.capacity = make(map[string]capacityEntry)
	}
	s.capacity[id] = e
}

// liveClusterCapacity probes a cluster's apiserver for node capacity
// (one cheap nodes list), cached per cluster and singleflighted.
// Unreachable clusters cache a zero result so they are not retried on
// every poll.
func (s *Server) liveClusterCapacity(ctx context.Context, rec model.ClusterRecord) (int, int, int) {
	if strings.TrimSpace(rec.Kubeconfig) == "" {
		return 0, 0, 0
	}
	if e, ok := s.cachedCapacity(rec.ID); ok {
		return e.cpu, e.memMB, e.gpu
	}
	v, _, _ := s.capacityGroup.Do(rec.ID, func() (any, error) {
		if e, ok := s.cachedCapacity(rec.ID); ok {
			return e, nil
		}
		probe := s.capacityProbe
		if probe == nil {
			probe = probeNodeCapacity
		}
		pctx, cancel := context.WithTimeout(context.Background(), quickInspectConnectTimeout+quickInspectQueryTimeout)
		defer cancel()
		cpu, memMB, gpu := probe(pctx, rec)
		return capacityEntry{cpu: cpu, memMB: memMB, gpu: gpu, probedAt: time.Now()}, nil
	})
	e, _ := v.(capacityEntry)
	s.storeCapacity(rec.ID, e)
	return e.cpu, e.memMB, e.gpu
}

// probeNodeCapacity is the default live probe: connect to the cluster
// and sum the nodes' allocatable CPU/memory/GPU capacity.
func probeNodeCapacity(ctx context.Context, rec model.ClusterRecord) (int, int, int) {
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, quickInspectConnectTimeout)
	if err != nil {
		return 0, 0, 0
	}
	cpu, mem, gpu, err := client.NodeCapacityTotals(ctx)
	if err != nil {
		return 0, 0, 0
	}
	return int(cpu + 0.5), int(mem / (1024 * 1024)), gpu
}

// monitoringJobActionCount is one (action,state) job-history count
// row in the monitoring overview response (the snapshot's map key
// type cannot JSON-marshal as a map key in a slice-friendly way).
type monitoringJobActionCount struct {
	Action string `json:"action"`
	State  string `json:"state"`
	Count  int    `json:"count"`
}

// monitoringOverviewResponse is the JSON shape behind
// GET /api/monitoring/overview (Monitoring view): the same cached
// snapshot that feeds the Prometheus exporter, reshaped for the UI.
type monitoringOverviewResponse struct {
	GeneratedAt      time.Time                  `json:"generatedAt"`
	Clusters         []ClusterMetricInfo        `json:"clusters"`
	ByStatus         map[string]int             `json:"byStatus"`
	ByPlatform       map[string]int             `json:"byPlatform"`
	ByDomain         map[string]int             `json:"byDomain"`
	TotalNodes       int                        `json:"totalNodes"`
	RunningJobs      int                        `json:"runningJobs"`
	RunningByAction  map[string]int             `json:"runningByAction"`
	JobsByStatus     map[string]int             `json:"jobsByStatus"`
	JobsByAction     []monitoringJobActionCount `json:"jobsByAction"`
	TotalJobsScanned int                        `json:"totalJobsScanned"`
	DomainsTotal     int                        `json:"domainsTotal"`
	ManagedDomains   int                        `json:"managedDomains"`
	Drydocks         []PluginMetricInfo         `json:"drydocks"`
	// MetricHistoryDays is the stored-history retention (days; 0 = off),
	// so the UI can offer only ranges the store can keep.
	MetricHistoryDays int                `json:"metricHistoryDays"`
	Barrelmen         []PluginMetricInfo `json:"barrelmen"`
}

// HandleMonitoringOverview serves GET /api/monitoring/overview
// (clusters:read). Data comes from the cached metrics snapshot —
// local stores only, no live apiserver probes — so polling is cheap.
func (s *Server) HandleMonitoringOverview(w http.ResponseWriter, r *http.Request) {
	snap, err := s.MetricsSnapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to collect monitoring overview: "+err.Error())
		return
	}
	resp := monitoringOverviewResponse{
		GeneratedAt:       time.Now().UTC(),
		Clusters:          snap.Clusters,
		ByStatus:          snap.ByStatus,
		ByPlatform:        snap.ByPlatform,
		ByDomain:          snap.ByDomain,
		TotalNodes:        snap.TotalNodes,
		RunningJobs:       snap.RunningJobs,
		RunningByAction:   snap.RunningByAction,
		JobsByStatus:      snap.JobsByStatus,
		TotalJobsScanned:  snap.TotalJobsScanned,
		DomainsTotal:      snap.DomainsTotal,
		ManagedDomains:    snap.ManagedDomains,
		Drydocks:          snap.Drydocks,
		Barrelmen:         snap.Barrelmen,
		MetricHistoryDays: s.metricsHistoryRetention(),
	}
	if resp.Clusters == nil {
		resp.Clusters = []ClusterMetricInfo{}
	}
	if resp.ByStatus == nil {
		resp.ByStatus = map[string]int{}
	}
	if resp.ByPlatform == nil {
		resp.ByPlatform = map[string]int{}
	}
	if resp.ByDomain == nil {
		resp.ByDomain = map[string]int{}
	}
	if resp.RunningByAction == nil {
		resp.RunningByAction = map[string]int{}
	}
	if resp.JobsByStatus == nil {
		resp.JobsByStatus = map[string]int{}
	}
	resp.JobsByAction = []monitoringJobActionCount{}
	for k, v := range snap.JobsByAction {
		resp.JobsByAction = append(resp.JobsByAction, monitoringJobActionCount{Action: k.Action, State: k.State, Count: v})
	}
	sort.Slice(resp.JobsByAction, func(i, j int) bool {
		if resp.JobsByAction[i].Count != resp.JobsByAction[j].Count {
			return resp.JobsByAction[i].Count > resp.JobsByAction[j].Count
		}
		return resp.JobsByAction[i].Action < resp.JobsByAction[j].Action
	})
	writeJSON(w, http.StatusOK, resp)
}

// listInstalledPlugins returns the sorted plugin names (.hdp/.hbp
// stems) installed for the current OS/arch under dir.
func listInstalledPlugins(dir string, _ bool) []PluginMetricInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []PluginMetricInfo
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".hdp") || strings.HasSuffix(name, ".hbp")) {
			continue
		}
		out = append(out, PluginMetricInfo{
			Name: pluginStem(name), OS: runtime.GOOS, Arch: runtime.GOARCH,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// countNodesByRoleOrigin tallies configured nodes by role and
// origin. Without a persisted node list, the provision pools define
// the counts (VM origin).
func countNodesByRoleOrigin(rec *model.ClusterRecord) (byRole, byOrigin map[string]int) {
	byRole = make(map[string]int)
	byOrigin = make(map[string]int)
	if len(rec.Nodes) > 0 {
		for _, n := range rec.Nodes {
			role := string(n.Role)
			if role == "" {
				role = "unknown"
			}
			byRole[role]++
			origin := n.Origin
			if origin != model.NodeOriginBareMetal {
				origin = "vm"
			}
			byOrigin[origin]++
		}
		return byRole, byOrigin
	}
	pools := []struct {
		role  model.NodeRole
		count int
	}{
		{model.NodeRoleControlPlane, rec.Config.ControlPlane.Count},
		{model.NodeRoleWorker, rec.Config.Worker.Count},
		{model.NodeRoleLB, rec.Config.LB.Count},
	}
	for _, p := range pools {
		if p.count > 0 {
			byRole[string(p.role)] = p.count
			byOrigin["vm"] += p.count
		}
	}
	return byRole, byOrigin
}

// clusterCapacity sums VM pool CPU/RAM capacities.
func clusterCapacity(rec *model.ClusterRecord) (cpu, memMB, gpu int) {
	pools := []model.NodePoolConfig{rec.Config.ControlPlane, rec.Config.Worker, rec.Config.LB}
	for _, p := range pools {
		cpu += p.Count * p.VMConfig.CPU
		memMB += p.Count * p.VMConfig.RAM
		if p.VMConfig.GPU != nil {
			gpu += p.Count * p.VMConfig.GPU.Count
		}
	}
	return cpu, memMB, gpu
}

// countRecordNodes returns the configured node count for a cluster:
// the persisted node list when present, otherwise the provision pools.
func countRecordNodes(rec *model.ClusterRecord) int {
	if len(rec.Nodes) > 0 {
		return len(rec.Nodes)
	}
	return rec.Config.ControlPlane.Count + rec.Config.Worker.Count + rec.Config.LB.Count
}
