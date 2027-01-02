package handlers

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/drydocks"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/storage"
	"golang.org/x/sync/singleflight"
)

// powerCacheEntry is one cached power-poll drydock, or its last
// creation failure (kept for the backoff window in server.go).
type powerCacheEntry struct {
	d         *drydocks.Drydock
	lastErr   error
	lastErrAt time.Time
}

type Server struct {
	mu            sync.RWMutex
	cfg           config.Config
	store         storage.ClusterStore
	defaultConfig model.ClusterConfig
	jobMgr        *jobs.Manager
	appsMgr       *apps.Manager
	// baremetalHosts is the bare-metal host inventory (nil in tests
	// that construct Server literals; handlers guard for nil).
	baremetalHosts storage.BareMetalHostStore
	// jobStore is the persisted job history, injected by the backend
	// server after construction (SetJobStore); used by domain
	// inspection to aggregate operating users. Nil = unavailable.
	jobStore storage.JobStore
	// domains is the managed-domain record store (nil in tests that
	// construct Server literals; handlers guard for nil).
	domains storage.DomainStore
	// blueprints is the saved cluster-blueprint store (injected by the
	// backend server; nil in tests that construct Server literals).
	blueprints storage.BlueprintStore
	// networkPools/dnsRecords/dnsZones are the network-management stores
	// (injected by the backend server; nil in tests).
	networkPools storage.NetworkPoolStore
	dnsRecords   storage.DNSRecordStore
	dnsZones     storage.DNSZoneStore
	// dnsRuntime owns the embedded DNS listener and the ExternalDNS
	// webhook token (live-controlled from Settings → Networks).
	dnsRuntime dnsRuntime
	// ingressRuntime owns the optional app ingress relay.
	ingressRuntime ingressRuntime
	// metricSamples is the shared Monitoring metric history (injected by
	// the backend server; nil in tests) and metricsHistoryDays its live
	// retention.
	metricSamples          storage.MetricSampleStore
	metricsHistoryDays     atomic.Int64
	metricsHistoryDone     chan struct{}
	metricsHistoryStopOnce sync.Once
	// autoZonesDisabled/ptrRecords mirror the network settings toggles
	// (applied live on settings saves; see SetNetworkSettings).
	autoZonesDisabled atomic.Bool
	ptrRecords        atomic.Bool
	// userStore resolves managed users for domain membership
	// (injected by the backend server; nil in tests — membership
	// resolution then falls back to explicit user IDs only).
	userStore storage.UserStore
	// ownedBackend is the unified storage backend this server opened
	// itself (NewServer path; nil when borrowed from the backend
	// server via NewServerWithBackend, which owns closing it).
	ownedBackend *storage.Backend
	// quartermaster resolves SSH credential references at operation time
	// (injected by the backend server; nil in tests — resolution
	// and reference validation are then skipped).
	quartermaster *quartermaster.Service
	// oidcCreds is the brokered OIDC credential store (injected by
	// the backend server; nil in tests — connect falls back to
	// registering clusters as pending-broker-login).
	oidcCreds *auth.CredentialStore

	// pluginSettings holds operator-editable per-plugin settings
	// (guarded by mu; swapped live by settings saves).
	pluginSettings map[string]map[string]string

	// powerMu serializes read-only power-state polls; powerCache
	// holds long-lived cached plugin instances they reuse (keyed
	// by platform+config hash) so polling doesn't launch a fresh
	// plugin subprocess every few seconds. Multiple entries let
	// polls for different clusters/connections alternate without
	// evicting each other (a single-slot cache thrashes between
	// two polled clusters, relaunching the plugin every poll).
	// Background jobs keep their own dedicated drydock instances.
	powerMu    sync.Mutex
	powerCache map[string]*powerCacheEntry

	// shutdownFn, when set, is invoked by HandleShutdown instead of
	// terminating the process directly. Wired by the serve command to
	// http.Server.Shutdown so in-flight requests drain cleanly.
	shutdownFn func()

	// vulnDone stops the vulnerability auto-scan ticker (closed by
	// Close); vulnStopOnce guards double-close in tests.
	vulnDone     chan struct{}
	vulnStopOnce sync.Once

	// backupDone stops the Velero auto-backup ticker (closed by Close);
	// backupStopOnce guards double-close in tests. backupLastAt holds the
	// last time this server started a scheduled backup per cluster ID.
	backupDone     chan struct{}
	backupStopOnce sync.Once
	backupLastAt   map[string]time.Time

	// scaleDone stops the node-autoscaler reconcile loop (closed by
	// Close); scaleStopOnce guards double-close in tests.
	scaleDone     chan struct{}
	scaleStopOnce sync.Once

	// reminderDone stops the credential-reminder loop (closed by
	// Close); reminderStopOnce guards double-close in tests. reminded
	// dedupes one alert per credential/reason/day.
	// bilgeDone stops the Bilge auto-cleanup loop (closed by Close).
	bilgeDone        chan struct{}
	bilgeStopOnce    sync.Once
	reminderDone     chan struct{}
	reminderStopOnce sync.Once
	remindedMu       sync.Mutex
	reminded         map[string]bool

	// loopsWG tracks the background tick loops (vuln scan,
	// autoscaler) so Close can drain an in-flight tick before
	// closing stores underneath it.
	loopsWG sync.WaitGroup

	// autoscalerDefaults are the global node-autoscaler defaults
	// (Settings → Node Autoscaler; guarded by mu, swapped live).
	autoscalerDefaults model.NodeAutoscalerConfig

	// barrelmen dispatches alerts to alerting plugins (built-in log
	// sink plus RPC barrelmen under plugins/barrelmen/).
	barrelmen *barrelmen.Manager

	// metricsEnabled gates the Prometheus exporter (GET /metrics;
	// Settings → Metrics; atomic, swapped live on settings saves).
	metricsEnabled atomic.Bool

	// scaleMu guards the autoscaler's in-memory per-cluster state:
	// last scale-action times (cooldown) and utilization samples.
	scaleMu      sync.Mutex
	scaleLastAt  map[string]time.Time
	scaleSamples map[string][]scaleSample
	// scaleFailAlerted dedups autoscaler.scale-failed per cluster: the
	// last alerted failure key, cleared by the next successful action.
	scaleFailAlerted map[string]string

	// degradedMu guards degradedAlerted and unreachableAlerted:
	// per-cluster last reported health for cluster.degraded/recovered
	// and cluster.unreachable/reachable barrelman alerts
	// (transition-only dispatch from the list-path health check;
	// in-memory only).
	degradedMu         sync.Mutex
	degradedAlerted    map[string]bool
	unreachableAlerted map[string]bool

	// gpuHealthMu guards gpuHealthAlerted: per-cluster last reported
	// XID error code for gpu.health-degraded/recovered barrelman
	// alerts (transition-only, in-memory only).
	gpuHealthMu      sync.Mutex
	gpuHealthAlerted map[string]string

	// jobStallMu guards jobStall: per-cluster progress marks for the
	// job.stalled watchdog in the metric history tick.
	jobStallMu sync.Mutex
	jobStall   map[string]*jobStallMark

	// readinessMu guards readiness (effective-status probe cache +
	// singleflight dedup across concurrent list requests; see
	// effectiveClusterStatuses in clusters.go).
	readinessMu    sync.Mutex
	readiness      map[string]readinessEntry
	readinessGroup singleflight.Group

	// metricsSnap caches the Prometheus snapshot (TTL +
	// singleflight) so concurrent scrapes don't each re-scan the
	// stores (see MetricsSnapshot in metrics.go).
	metricsSnapMu sync.Mutex
	metricsSnap   *MetricsSnapshot
	metricsSnapAt time.Time
	metricsGroup  singleflight.Group

	// capacityMu guards capacity: per-cluster live node capacity
	// (apiserver-derived) for the monitoring overview, cached so an
	// unreachable cluster is not re-probed on every poll.
	capacityMu sync.Mutex
	capacity   map[string]capacityEntry
	// capacityGroup singleflights concurrent probes per cluster.
	capacityGroup singleflight.Group
	// capacityProbe overrides the live probe in tests (nil = k8s).
	capacityProbe func(ctx context.Context, rec model.ClusterRecord) (cpu int, memMB int, gpu int)
}

// readinessEntry is one cached effective-status probe result.
type readinessEntry struct {
	eff     string
	checkOk bool
	// unreachable marks a probe that failed to connect to or query
	// the apiserver (as opposed to a cancelled probe, which is
	// unknown and must not alert).
	unreachable bool
	probedAt    time.Time
}

type multiHandler struct {
	base   slog.Handler
	server *Server
	attrs  []slog.Attr
	groups []string
}

// --- API Request & Response DTOs ---
// DeployRequest and JobStatus live in internal/api (shared client/server
// contract); see internal/api/types.go.

type ImportClusterRequest struct {
	Name       string `json:"name"`
	Kubeconfig string `json:"kubeconfig"`
	// ClusterDomain optionally sets the cluster's DNS domain at import
	// (external clusters otherwise use the "external" placeholder);
	// existing domains get their DNS zone ensured.
	ClusterDomain string `json:"clusterDomain,omitempty"`
}

type UpdateClusterSettingsRequest struct {
	ClusterDomain     string `json:"clusterDomain"`
	KubernetesVersion string `json:"kubernetesVersion"`
	CNI               string `json:"cni"`
	// CNIManifest is a pointer so "field omitted" (keep existing) is
	// distinguishable from "field set to empty" (clear it).
	CNIManifest *string `json:"cniManifest"`
	// CRI selects the container runtime catalog app (type "cri");
	// empty keeps the existing selection.
	CRI string `json:"cri"`
	// CRIFields is a pointer so "field omitted" (keep existing) is
	// distinguishable from "field set to empty" (clear it).
	CRIFields *map[string]string `json:"criFields"`
	// CSI selects the storage catalog app (type "csi"); a pointer
	// so "field omitted" (keep existing) is distinguishable from an
	// explicit empty value (None - no storage driver).
	CSI *string `json:"csi"`
	// CSIFields is a pointer so "field omitted" (keep existing) is
	// distinguishable from "field set to empty" (clear it).
	CSIFields *map[string]string `json:"csiFields"`
	// CSIValues is a pointer for the same omitted-vs-explicit
	// distinction (raw YAML values override).
	CSIValues *string `json:"csiValues"`
	// GPU selects the GPU device-plugin catalog app (type "gpu"); a
	// pointer so "field omitted" (keep existing) is distinguishable
	// from an explicit empty value (None).
	GPU *string `json:"gpu"`
	// GPUFields is a pointer so "field omitted" (keep existing) is
	// distinguishable from "field set to empty" (clear it).
	GPUFields *map[string]string `json:"gpuFields"`
	// GPUValues is a pointer for the same omitted-vs-explicit
	// distinction (raw YAML values override).
	GPUValues    *string `json:"gpuValues"`
	ControlVIP   string  `json:"controlVIP"`
	PodCIDR      string  `json:"podCIDR"`
	NetInterface string  `json:"netInterface"`
	SSHUser      string  `json:"sshUser"`
	SSHPassword  string  `json:"sshPassword"`
	SSHKey       string  `json:"sshKey"`
	// SSH Quartermaster references (pointers: omitted keeps the
	// stored reference, explicit empty clears it; a non-empty
	// reference replaces the inline plaintext secret).
	SSHPasswordQuartermasterID *string `json:"sshPasswordQuartermasterId"`
	SSHKeyQuartermasterID      *string `json:"sshKeyQuartermasterId"`
	// InsecureHostKey is a pointer so an explicit false (re-enable
	// verification) is distinguishable from omitted (keep existing).
	InsecureHostKey *bool `json:"insecureHostKey"`
	// NodeAutoscaler is a pointer so "field omitted" (keep existing)
	// is distinguishable from an explicit per-cluster value.
	NodeAutoscaler *model.NodeAutoscalerConfig `json:"nodeAutoscaler"`
	// OIDC is a pointer for the same omitted-vs-explicit distinction.
	OIDC *model.ClusterOIDCConfig `json:"oidc"`
	// WebhookAuth is a pointer for the same omitted-vs-explicit
	// distinction. Its Secret is server-preserved: an empty
	// incoming secret keeps the stored one.
	WebhookAuth *model.ClusterWebhookConfig `json:"webhookAuth"`
	// PluginConn updates the cluster's drydock connection/additional
	// values (schema-driven Drydock settings section). Secret-looking
	// keys submitted empty or as the redaction sentinel keep the
	// stored value; the Settings namespace is not per-cluster and
	// is preserved as-is.
	PluginConn *model.PluginConfig `json:"pluginConn"`
	// Template, when non-nil, sets the VM template on every node
	// pool (applies to future deploys/add-node operations).
	Template *string `json:"template"`
	ApplyNow bool    `json:"applyNow"`
}

// DrydockInfo lives in internal/api (shared client/server contract).

type QuickClusterSummary struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Domain        string              `json:"domain"`
	Platform      string              `json:"platform"`
	Status        model.ClusterStatus `json:"status"`
	ControlVIP    string              `json:"controlVIP"`
	PodCIDR       string              `json:"podCIDR"`
	K8sVersion    string              `json:"k8sVersion,omitempty"`
	Healthy       bool                `json:"healthy"`
	TotalCPUs     int                 `json:"totalCPUs"`
	TotalRAMMB    int                 `json:"totalRAMMB"`
	Nodes         []model.Node        `json:"nodes"`
	LiveNodeStats []k8s.NodeDetail    `json:"liveNodeStats,omitempty"`
	// Metrics carries live kubelet-stats utilization when the
	// enrichment probe succeeded (zero when unavailable).
	Metrics k8s.ClusterMetrics `json:"metrics,omitempty"`
}

type ClusterPowerResponse struct {
	Total   int                 `json:"total"`
	Running int                 `json:"running"`
	Stopped int                 `json:"stopped"`
	Status  model.ClusterStatus `json:"status"`
	Nodes   map[string]string   `json:"nodes"`
}
