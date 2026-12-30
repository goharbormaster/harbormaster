package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/drydocks"
	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

const shutdownDelay = 300 * time.Millisecond

// NewServerWithBackend builds the handlers server on an already-open
// unified storage backend (owned/closed by the caller).
func NewServerWithBackend(cfg config.Config, b *storage.Backend) (*Server, error) {
	cfg.Normalize()

	st := b.Clusters
	bmHosts := b.BareMetalHosts
	domStore := b.Domains

	jobMgr := jobs.NewManager()
	// Mirror job log lines into the server log. The internal flag tells
	// multiHandler these lines are already in the job log (no duplication).
	jobMgr.SetLogHook(func(cluster string, level slog.Level, msg string) {
		slog.Default().Log(context.Background(), level, msg,
			slog.String("cluster", cluster),
			slog.Bool(internalLogFlag, true),
		)
	})

	appsMgr := apps.NewManagerWithJobs(cfg.AppsDir, jobMgr)
	appsMgr.SetRepositories(cfg.HelmRepoOverrides, cfg.ImageRegistryMirror)
	appsMgr.SetCatalogRepositories(cfg.AppRepositories)
	appsMgr.SetPlutoSettings(cfg.PlutoBinPath, cfg.PlutoAllowDownload)
	appsMgr.SetTrivySettings(cfg.TrivyBinPath, cfg.TrivyAllowDownload)

	srv := &Server{
		cfg:            cfg,
		store:          st,
		defaultConfig:  model.DefaultClusterConfig(),
		jobMgr:         jobMgr,
		appsMgr:        appsMgr,
		baremetalHosts: bmHosts,
		domains:        domStore,
		blueprints:     b.Blueprints,
		networkPools:   b.NetworkPools,
		dnsRecords:     b.DNSRecords,
		dnsZones:       b.DNSZones,
		metricSamples:  b.MetricSamples,
		dnsRuntime:     dnsRuntime{desired: strings.TrimSpace(cfg.DNSAddr), token: strings.TrimSpace(cfg.ExternalDNSToken)},
	}
	srv.SetPluginSettings(cfg.PluginSettings)
	srv.SetNetworkSettings(!cfg.DNSAutoZoneDisabled, cfg.DNSPTRRecords)
	srv.SetNodeAutoscalerDefaults(autoscalerDefaultsFromConfig(cfg))
	srv.metricsEnabled.Store(cfg.PrometheusEnabled)
	srv.barrelmen = barrelmen.NewManager(cfg.BarrelmenDir, cfg.DataDir)
	srv.barrelmen.SetConfig(cfg.BarrelmenEnabled, cfg.BarrelmenInstances, cfg.BarrelmanRules, cfg.BarrelmenReminderIntervalMinutes)
	srv.refreshBarrelmenScopes(context.Background())
	appsMgr.SetOnVulnScanComplete(func(rec model.ClusterRecord, res apps.VulnScanResult) {
		severity := "info"
		if res.Totals.Critical > 0 {
			severity = "critical"
		} else if res.Totals.High > 0 {
			severity = "warning"
		}
		srv.dispatchEvent("vuln.scan-completed", severity,
			fmt.Sprintf("Vulnerability scan completed for cluster %q", rec.Name),
			fmt.Sprintf("%d image(s) scanned, %d with vulnerabilities (%d total: critical %d, high %d, medium %d, low %d).",
				res.ImagesScanned, res.ImagesWithVulns, res.Totals.Total,
				res.Totals.Critical, res.Totals.High, res.Totals.Medium, res.Totals.Low),
			"vuln-scan", &rec,
			map[string]string{
				"critical": fmt.Sprintf("%d", res.Totals.Critical),
				"high":     fmt.Sprintf("%d", res.Totals.High),
				"medium":   fmt.Sprintf("%d", res.Totals.Medium),
				"low":      fmt.Sprintf("%d", res.Totals.Low),
				"total":    fmt.Sprintf("%d", res.Totals.Total),
			})
	})
	srv.vulnDone = make(chan struct{})
	srv.loopsWG.Add(1)
	go srv.vulnAutoScanLoop()
	srv.backupDone = make(chan struct{})
	srv.backupLastAt = make(map[string]time.Time)
	srv.loopsWG.Add(1)
	go srv.backupScheduleLoop()
	srv.scaleDone = make(chan struct{})
	srv.scaleLastAt = make(map[string]time.Time)
	srv.scaleSamples = make(map[string][]scaleSample)
	srv.loopsWG.Add(1)
	go srv.nodeAutoscaleLoop()
	srv.reminderDone = make(chan struct{})
	srv.loopsWG.Add(1)
	go srv.credentialReminderLoop()
	srv.SetMetricsHistoryDays(cfg.MetricsHistoryRetentionDays)
	appsMgr.SetOnAppChanged(srv.onAppChanged)
	srv.bilgeDone = make(chan struct{})
	srv.loopsWG.Add(1)
	go srv.bilgeLoop()
	srv.metricsHistoryDone = make(chan struct{})
	srv.loopsWG.Add(1)
	go srv.metricHistoryLoop()
	return srv, nil
}

// SetPluginSettings replaces the operator-editable per-plugin settings
// delivered to drydock plugins at Init time (settings saves).
func (s *Server) SetPluginSettings(settings map[string]map[string]string) {
	cloned := make(map[string]map[string]string, len(settings))
	for plugin, values := range settings {
		inner := make(map[string]string, len(values))
		for k, v := range values {
			inner[k] = v
		}
		cloned[plugin] = inner
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pluginSettings = cloned
}

// pluginSettingsFor returns a copy of the configured settings for one
// plugin (nil when none).
func (s *Server) pluginSettingsFor(plugin string) map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	values, ok := s.pluginSettings[plugin]
	if !ok || len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = v
	}
	return out
}

// newDrydock loads a drydock plugin, injecting the operator's
// per-plugin settings (PluginConfig.Settings) from live settings.
// newDrydock loads a drydock plugin with its operator settings and any
// Quartermaster references resolved: the plugin sees plaintext secrets,
// never references.
func (s *Server) newDrydock(ctx context.Context, platform string, cfg model.PluginConfig) (*drydocks.Drydock, error) {
	cfg.Settings = s.pluginSettingsFor(platform)
	resolved, err := s.resolvePluginSecrets(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return drydocks.NewDrydock(s.cfg.DrydocksDir, platform, resolved)
}

// resolveClusterConfigSecrets resolves Quartermaster references in the
// per-node network/disk config maps of a cluster config right before the
// drydock creates the VMs.
func (s *Server) resolveClusterConfigSecrets(ctx context.Context, cfg *model.ClusterConfig) error {
	if cfg == nil {
		return nil
	}
	for _, pool := range []*model.CreateVMArgs{&cfg.ControlPlane.VMConfig, &cfg.Worker.VMConfig, &cfg.LB.VMConfig} {
		if err := s.resolveNodeConfigSecrets(ctx, pool.Networks, pool.Disks); err != nil {
			return err
		}
		if pool.GPU != nil && s.quartermaster != nil {
			resolved, err := s.quartermaster.ResolveMap(ctx, pool.GPU.Device)
			if err != nil {
				return err
			}
			pool.GPU.Device = resolved
		}
	}
	return nil
}

// resolveNodeConfigSecrets resolves Quartermaster references in per-node
// network/disk config maps (deploy and add-node paths alike).
func (s *Server) resolveNodeConfigSecrets(ctx context.Context, networks []model.Network, disks []model.Disk) error {
	if s.quartermaster == nil {
		return nil
	}
	for i := range networks {
		resolved, err := s.quartermaster.ResolveMap(ctx, networks[i].NetworkConfig)
		if err != nil {
			return fmt.Errorf("network config: %w", err)
		}
		networks[i].NetworkConfig = resolved
	}
	for i := range disks {
		resolved, err := s.quartermaster.ResolveMap(ctx, disks[i].DiskConfig)
		if err != nil {
			return fmt.Errorf("disk config: %w", err)
		}
		disks[i].DiskConfig = resolved
	}
	return nil
}

// resolvePluginSecrets resolves "qm:<id>" references in every plugin
// config value (conn/additional/settings); plain values pass through.
func (s *Server) resolvePluginSecrets(ctx context.Context, cfg model.PluginConfig) (model.PluginConfig, error) {
	if s.quartermaster == nil {
		return cfg, nil
	}
	resolve := func(section string, in map[string]string) (map[string]string, error) {
		out, err := s.quartermaster.ResolveMap(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", section, err)
		}
		return out, nil
	}
	var err error
	if cfg.Conn, err = resolve("conn", cfg.Conn); err != nil {
		return cfg, err
	}
	if cfg.Additional, err = resolve("additional", cfg.Additional); err != nil {
		return cfg, err
	}
	if cfg.Settings, err = resolve("settings", cfg.Settings); err != nil {
		return cfg, err
	}
	return cfg, nil
}

const (
	// powerCreateBackoff suppresses plugin relaunch attempts after
	// a creation failure (e.g. Init rejecting the stored config
	// or the binary failing to handshake): without it, a broken
	// plugin is relaunched and killed on every 5s power poll,
	// spamming start/exit logs.
	powerCreateBackoff = 30 * time.Second
	// powerCacheMax bounds cached drydock instances; creating a
	// new entry beyond it evicts an arbitrary other entry.
	powerCacheMax = 8
)

// withPowerDrydock runs fn against the cached long-lived drydock
// instance for the platform+config key. The cluster-detail power
// poll fires every few seconds; launching (and immediately
// killing) a fresh plugin subprocess per poll spams plugin
// start/exit logs and churns processes. Instances are cached per
// key (closed on eviction/shutdown) and creation failures back
// off; a plugin that dies mid-use is evicted by fn returning an
// error, so the next poll relaunches cleanly instead of serving
// every call from a corpse. Background jobs keep dedicated
// instances via newDrydock, unaffected by this cache.
func (s *Server) withPowerDrydock(ctx context.Context, platform string, cfg model.PluginConfig, fn func(d *drydocks.Drydock) error) error {
	s.powerMu.Lock()
	defer s.powerMu.Unlock()

	cfg.Settings = s.pluginSettingsFor(platform)
	key := platform + "\x00" + pluginConfigKey(cfg)
	if s.powerCache == nil {
		s.powerCache = make(map[string]*powerCacheEntry)
	}
	ent := s.powerCache[key]
	if ent != nil && ent.d == nil && ent.lastErr != nil && time.Since(ent.lastErrAt) < powerCreateBackoff {
		return ent.lastErr
	}
	if ent == nil || ent.d == nil {
		resolved, err := s.resolvePluginSecrets(ctx, cfg)
		if err != nil {
			s.powerCache[key] = &powerCacheEntry{lastErr: err, lastErrAt: time.Now()}
			return err
		}
		d, err := drydocks.NewDrydock(s.cfg.DrydocksDir, platform, resolved)
		if err != nil {
			s.powerCache[key] = &powerCacheEntry{lastErr: err, lastErrAt: time.Now()}
			return err
		}
		if len(s.powerCache) >= powerCacheMax {
			for k, other := range s.powerCache {
				if k != key {
					other.d.Close()
					delete(s.powerCache, k)
					break
				}
			}
		}
		ent = &powerCacheEntry{d: d}
		s.powerCache[key] = ent
	}
	if err := fn(ent.d); err != nil {
		ent.d.Close()
		delete(s.powerCache, key)
		return err
	}
	return nil
}

func pluginConfigKey(cfg model.PluginConfig) string {
	var b strings.Builder
	writeSection := func(name string, m map[string]string) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s:%s=%s\n", name, k, m[k])
		}
	}
	writeSection("conn", cfg.Conn)
	writeSection("additional", cfg.Additional)
	writeSection("settings", cfg.Settings)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// SetOIDCCredentials injects the brokered OIDC credential store
// (owned by the backend server) used by OIDC cluster connect.
func (s *Server) SetOIDCCredentials(store *auth.CredentialStore) {
	s.oidcCreds = store
}

// SetJobStore injects the persisted job-history store (owned by the
// backend server) for read aggregations such as domain inspection.
func (s *Server) SetJobStore(store storage.JobStore) {
	s.jobStore = store
}

// SetUserStore injects the managed-user store (owned by the backend
// server) for domain membership resolution.
func (s *Server) SetUserStore(store storage.UserStore) {
	s.userStore = store
}

// SetJobRecordHook registers the job-history sink on the shared jobs
// manager (cluster workflows and app installs alike).
func (s *Server) SetJobRecordHook(fn func(model.JobRecord)) {
	s.jobMgr.SetRecordHook(fn)
}

// SetCatalogRepositories replaces the configured app repositories
// (Settings → Apps) on the app manager at runtime.
func (s *Server) SetCatalogRepositories(repos []model.AppRepositoryConfig) {
	if s.appsMgr != nil {
		s.appsMgr.SetCatalogRepositories(repos)
	}
}

// SyncAppRepositories fetches every configured app repository and
// returns post-sync statuses (startup sync + POST sync endpoint).
func (s *Server) SyncAppRepositories(ctx context.Context) ([]apps.AppRepositoryStatus, error) {
	if s.appsMgr == nil {
		return nil, nil
	}
	return s.appsMgr.SyncAppRepositories(ctx)
}

// SetAppRepositories applies repository settings (Helm overrides + image
// mirror) to the app installer at runtime.
func (s *Server) SetAppRepositories(overrides map[string]string, imageMirror string) {
	if s.appsMgr != nil {
		s.appsMgr.SetRepositories(overrides, imageMirror)
	}
}

// SetPlutoSettings applies Settings → Pluto values (explicit binary
// path + auto-download toggle) to the app manager at runtime.
func (s *Server) SetPlutoSettings(binPath string, allowDownload bool) {
	if s.appsMgr != nil {
		s.appsMgr.SetPlutoSettings(binPath, allowDownload)
	}
}

// PlutoStatus returns the currently resolved Pluto binary status
// (no download), for the Settings API response.
func (s *Server) PlutoStatus() apps.PlutoBinaryStatus {
	if s.appsMgr == nil {
		return apps.PlutoBinaryStatus{}
	}
	return s.appsMgr.PlutoStatus()
}

// SetTrivySettings applies Settings → Trivy values (explicit binary
// path + auto-download toggle) to the app manager at runtime.
func (s *Server) SetTrivySettings(binPath string, allowDownload bool) {
	if s.appsMgr != nil {
		s.appsMgr.SetTrivySettings(binPath, allowDownload)
	}
}

// TrivyStatus returns the currently resolved Trivy binary status
// (no download), for the Settings API response.
func (s *Server) TrivyStatus() apps.TrivyBinaryStatus {
	if s.appsMgr == nil {
		return apps.TrivyBinaryStatus{}
	}
	return s.appsMgr.TrivyStatus()
}

// SetShutdownFunc registers the graceful-shutdown callback invoked by
// HandleShutdown (typically http.Server.Shutdown wired in the serve command).
func (s *Server) SetShutdownFunc(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shutdownFn = fn
}

// autoscalerDefaultsFromConfig builds the model autoscaler defaults
// from the flat runtime config fields.
func autoscalerDefaultsFromConfig(cfg config.Config) model.NodeAutoscalerConfig {
	return model.NodeAutoscalerConfig{
		Enabled:                     cfg.NodeAutoscalerEnabled,
		ScaleDownEnabled:            cfg.NodeAutoscalerScaleDownEnabled,
		PendingThresholdMinutes:     cfg.NodeAutoscalerPendingThresholdMinutes,
		CooldownMinutes:             cfg.NodeAutoscalerCooldownMinutes,
		ScaleUpUtilizationPercent:   cfg.NodeAutoscalerScaleUpUtilizationPercent,
		ScaleDownUtilizationPercent: cfg.NodeAutoscalerScaleDownUtilizationPercent,
	}
}

// SetNodeAutoscalerDefaults replaces the global node-autoscaler
// defaults at runtime (Settings saves).
func (s *Server) SetNodeAutoscalerDefaults(def model.NodeAutoscalerConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.autoscalerDefaults = def
}

// autoscalerDefaultsSnapshot returns the current global defaults.
func (s *Server) autoscalerDefaultsSnapshot() model.NodeAutoscalerConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.autoscalerDefaults
}

// effectiveAutoscalerConfig merges a cluster's per-cluster config
// with the global defaults: zero per-cluster thresholds inherit the
// global values (built-in defaults apply when those are also zero).
// Enabled/Min/Max/ScaleDown are strictly per-cluster.
func (s *Server) effectiveAutoscalerConfig(rec model.ClusterRecord) model.NodeAutoscalerConfig {
	cfg := rec.Config.NodeAutoscaler
	def := s.autoscalerDefaultsSnapshot()
	if cfg.PendingThresholdMinutes == 0 {
		cfg.PendingThresholdMinutes = def.PendingThresholdMinutes
	}
	if cfg.CooldownMinutes == 0 {
		cfg.CooldownMinutes = def.CooldownMinutes
	}
	if cfg.ScaleUpUtilizationPercent == 0 {
		cfg.ScaleUpUtilizationPercent = def.ScaleUpUtilizationPercent
	}
	if cfg.ScaleDownUtilizationPercent == 0 {
		cfg.ScaleDownUtilizationPercent = def.ScaleDownUtilizationPercent
	}
	return cfg
}

func (s *Server) Close() error {
	s.StopDNS()
	s.StopIngressRelay()
	if s.barrelmen != nil {
		s.barrelmen.Close()
	}
	s.vulnStopOnce.Do(func() {
		if s.vulnDone != nil {
			close(s.vulnDone)
		}
	})
	s.backupStopOnce.Do(func() {
		if s.backupDone != nil {
			close(s.backupDone)
		}
	})
	s.scaleStopOnce.Do(func() {
		if s.scaleDone != nil {
			close(s.scaleDone)
		}
	})
	s.reminderStopOnce.Do(func() {
		if s.reminderDone != nil {
			close(s.reminderDone)
		}
	})
	s.bilgeStopOnce.Do(func() {
		if s.bilgeDone != nil {
			close(s.bilgeDone)
		}
	})
	s.metricsHistoryStopOnce.Do(func() {
		if s.metricsHistoryDone != nil {
			close(s.metricsHistoryDone)
		}
	})
	// Drain in-flight ticks before closing stores underneath them
	// (bounded so a wedged tick cannot hang shutdown forever).
	drained := make(chan struct{})
	go func() {
		s.loopsWG.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(10 * time.Second):
	}
	s.powerMu.Lock()
	for key, ent := range s.powerCache {
		if ent != nil {
			ent.d.Close()
		}
		delete(s.powerCache, key)
	}
	s.powerMu.Unlock()
	if s.ownedBackend != nil {
		return s.ownedBackend.Close()
	}
	if s.baremetalHosts != nil {
		_ = s.baremetalHosts.Close()
	}
	if s.domains != nil {
		_ = s.domains.Close()
	}
	if s.store != nil {
		return s.store.Close()
	}
	return nil
}

func (s *Server) HandleStatus(w http.ResponseWriter, r *http.Request) {
	clusterName := strings.TrimSpace(r.URL.Query().Get("cluster"))
	writeJSON(w, http.StatusOK, s.snapshotClusterJobStatus(r.Context(), clusterName))
}

func (s *Server) HandleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "shutting down"})

	s.mu.RLock()
	fn := s.shutdownFn
	s.mu.RUnlock()

	go func() {
		time.Sleep(shutdownDelay)
		if fn == nil {
			slog.Error("shutdown requested but no shutdown function is registered")
			return
		}
		fn()
	}()
}
