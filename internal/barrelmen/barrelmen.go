package barrelmen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// BuiltinLogName is the built-in barrelman that appends alert JSON
// lines to a file in the data directory (no plugin binary needed).
const BuiltinLogName = "log"

// LogSchema is the connection schema of the built-in log barrelman.
var LogSchema = []model.ConnFieldSchema{
	{Key: "path", Label: "Log file path (relative to data dir)", Type: "text", Placeholder: "alerts.log"},
}

// Delivery is one attempted alert delivery (for logging/tests).
type Delivery struct {
	Rule   string `json:"rule,omitempty"`
	Target string `json:"target"`
	Error  string `json:"error,omitempty"`
}

// Manager owns barrelman configuration and dispatches alerts to
// barrelmen — the built-in log sink plus RPC plugins discovered
// under <data-dir>/plugins/barrelmen/. Configuration exists in
// three scopes: the HarborMaster-wide global scope (settings), a
// per-domain scope, and a per-cluster scope. Scopes are fully
// independent: there is NO inheritance between them. Each scope
// stores and uses only its own settings — to deliver through a
// barrelman in a scope, that scope must add the barrelman and
// configure its connection fields itself (different scopes may
// point the same barrelman at different chats/endpoints). A scope
// only routes when enabled, and scoped rules only see alerts from
// their own scope.
type Manager struct {
	baseDir string
	dataDir string

	mu      sync.RWMutex
	enabled bool
	configs map[string]map[string]string
	rules   []model.BarrelmanRule
	// reminderIntervalMinutes is the global scope's reminder
	// interval (cluster/domain scopes carry their own).
	reminderIntervalMinutes int
	// clusters/domains hold the scoped configs by cluster ID /
	// lower-cased domain name. Absent (or empty) = scope not added.
	clusters map[string]model.BarrelmanScopeConfig
	domains  map[string]model.BarrelmanScopeConfig

	// deliveries counts completed delivery attempts by
	// (scope, target, result) for the Prometheus exporter.
	deliveriesMu sync.Mutex
	deliveries   map[deliveryKey]uint64

	// pending holds alerts awaiting reminders (see reminders.go).
	pending     map[string]*pendingReminder
	remindersMu sync.Mutex
	stopCh      chan struct{}
	stopOnce    sync.Once
	wg          sync.WaitGroup
	// secretResolver resolves references in channel configs at
	// delivery time (nil keeps values unchanged).
	secretResolver SecretResolver
}

// SecretResolver resolves one channel config value at delivery time
// (e.g. "qm:<id>" to the Quartermaster secret). Nil keeps values as-is.
type SecretResolver func(value string) (string, error)

type deliveryKey struct {
	scope  string
	target string
	result string // "success" | "failed"
}

// DeliveryMetric is one counted delivery series for the exporter.
type DeliveryMetric struct {
	Scope  string
	Target string
	Result string
	Count  uint64
}

// ScopeMetrics summarizes configured barrelman scopes (exporter).
type ScopeMetrics struct {
	GlobalEnabled     bool
	GlobalConfigured  int
	ClusterConfigured int
	ClusterEnabled    int
	DomainConfigured  int
	DomainEnabled     int
}

func (m *Manager) recordDelivery(scope, target string, err error) {
	result := "success"
	if err != nil {
		result = "failed"
	}
	m.deliveriesMu.Lock()
	defer m.deliveriesMu.Unlock()
	if m.deliveries == nil {
		m.deliveries = map[deliveryKey]uint64{}
	}
	m.deliveries[deliveryKey{scope: scope, target: target, result: result}]++
}

// DeliveryMetrics returns the counted deliveries, sorted by
// (scope, target, result) for stable exposition.
func (m *Manager) DeliveryMetrics() []DeliveryMetric {
	m.deliveriesMu.Lock()
	defer m.deliveriesMu.Unlock()
	out := make([]DeliveryMetric, 0, len(m.deliveries))
	for k, v := range m.deliveries {
		out = append(out, DeliveryMetric{Scope: k.scope, Target: k.target, Result: k.result, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		if out[i].Target != out[j].Target {
			return out[i].Target < out[j].Target
		}
		return out[i].Result < out[j].Result
	})
	return out
}

// ScopeMetrics summarizes the configured/enabled scopes.
func (m *Manager) ScopeMetrics() ScopeMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := ScopeMetrics{GlobalEnabled: m.enabled, GlobalConfigured: len(m.configs)}
	for _, cfg := range m.clusters {
		out.ClusterConfigured++
		if cfg.Enabled {
			out.ClusterEnabled++
		}
	}
	for _, cfg := range m.domains {
		out.DomainConfigured++
		if cfg.Enabled {
			out.DomainEnabled++
		}
	}
	return out
}

func NewManager(baseDir, dataDir string) *Manager {
	m := &Manager{
		baseDir:  baseDir,
		dataDir:  dataDir,
		configs:  map[string]map[string]string{},
		clusters: map[string]model.BarrelmanScopeConfig{},
		domains:  map[string]model.BarrelmanScopeConfig{},
		pending:  map[string]*pendingReminder{},
		stopCh:   make(chan struct{}),
	}
	m.wg.Add(1)
	go m.reminderLoop()
	return m
}

// Close stops the reminder ticker (idempotent).
func (m *Manager) Close() {
	m.stopOnce.Do(func() {
		if m.stopCh != nil {
			close(m.stopCh)
		}
	})
	m.wg.Wait()
}

// SetConfig replaces the global barrelman configuration (settings saves).
// reminderIntervalMinutes > 0 re-delivers warning/critical alerts on
// that interval until a clearing info alert arrives (0 = off).
func (m *Manager) SetConfig(enabled bool, configs map[string]map[string]string, rules []model.BarrelmanRule, reminderIntervalMinutes int) {
	cloned := make(map[string]map[string]string, len(configs))
	for name, values := range configs {
		inner := make(map[string]string, len(values))
		for k, v := range values {
			inner[k] = v
		}
		cloned[name] = inner
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.enabled = enabled
	m.configs = cloned
	m.rules = append([]model.BarrelmanRule(nil), rules...)
	m.reminderIntervalMinutes = reminderIntervalMinutes
}

// SetClusterScope replaces one cluster's barrelman scope config
// (an empty config removes the scope).
func (m *Manager) SetClusterScope(clusterID string, cfg model.BarrelmanScopeConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clusters == nil {
		m.clusters = map[string]model.BarrelmanScopeConfig{}
	}
	if cfg.IsEmpty() {
		delete(m.clusters, clusterID)
		return
	}
	m.clusters[clusterID] = cfg.Clone()
}

// SetDomainScope replaces one domain's barrelman scope config
// (domain names are matched case-insensitively; an empty config
// removes the scope).
func (m *Manager) SetDomainScope(domain string, cfg model.BarrelmanScopeConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.domains == nil {
		m.domains = map[string]model.BarrelmanScopeConfig{}
	}
	key := strings.ToLower(strings.TrimSpace(domain))
	if cfg.IsEmpty() {
		delete(m.domains, key)
		return
	}
	m.domains[key] = cfg.Clone()
}

// SetScopedConfigs wholesale-replaces the per-cluster and
// per-domain scope configs (startup load from the stores).
func (m *Manager) SetScopedConfigs(clusters, domains map[string]model.BarrelmanScopeConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clusters = make(map[string]model.BarrelmanScopeConfig, len(clusters))
	for id, cfg := range clusters {
		if !cfg.IsEmpty() {
			m.clusters[id] = cfg.Clone()
		}
	}
	m.domains = make(map[string]model.BarrelmanScopeConfig, len(domains))
	for name, cfg := range domains {
		if !cfg.IsEmpty() {
			m.domains[strings.ToLower(strings.TrimSpace(name))] = cfg.Clone()
		}
	}
}

// ClusterScopeConfig returns a copy of a cluster's scope config
// (zero when the scope was never added).
func (m *Manager) ClusterScopeConfig(clusterID string) model.BarrelmanScopeConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.clusters[clusterID].Clone()
}

// DomainScopeConfig returns a copy of a domain's scope config
// (zero when the scope was never added).
func (m *Manager) DomainScopeConfig(domain string) model.BarrelmanScopeConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.domains[strings.ToLower(strings.TrimSpace(domain))].Clone()
}

// GlobalConfigNames lists the barrelmen with a global-scope
// connection config (for scope annotations in the barrelmen list).
func (m *Manager) GlobalConfigNames() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.configs))
	for name := range m.configs {
		names = append(names, name)
	}
	return names
}

// Enabled reports whether barrelman dispatch is on.
func (m *Manager) Enabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled
}

func severityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return 2
	case "warning":
		return 1
	case "info", "":
		return 0
	default:
		return 1
	}
}

// eventPatternMatches reports whether one rule event pattern
// matches an alert. Patterns are matched against the alert's event
// ("job.failed") and, for job events, its action-qualified form
// ("deploy.failed"); a trailing "*" is a prefix wildcard ("job.*"
// matches every job state, "install.*" every install outcome).
func eventPatternMatches(pattern string, alert model.Alert) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	candidates := []string{alert.Event}
	if state, ok := strings.CutPrefix(alert.Event, "job."); ok && alert.Action != "" {
		candidates = append(candidates, alert.Action+"."+state)
	}
	for _, c := range candidates {
		if pattern == c {
			return true
		}
		if strings.HasSuffix(pattern, "*") && strings.HasPrefix(c, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}

func ruleMatches(rule model.BarrelmanRule, alert model.Alert) bool {
	if len(rule.Events) > 0 {
		found := false
		for _, e := range rule.Events {
			if eventPatternMatches(e, alert) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(rule.Actions) > 0 {
		found := false
		for _, a := range rule.Actions {
			if strings.EqualFold(strings.TrimSpace(a), alert.Action) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if severityRank(alert.Severity) < severityRank(rule.MinSeverity) {
		return false
	}
	if len(rule.Clusters) > 0 {
		found := false
		for _, c := range rule.Clusters {
			if c == alert.ClusterID || c == alert.ClusterName {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(rule.Domains) > 0 {
		found := false
		for _, d := range rule.Domains {
			if strings.EqualFold(d, alert.Domain) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func cloneBarrelmanConfigs(in map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(in))
	for name, values := range in {
		inner := make(map[string]string, len(values))
		for k, v := range values {
			inner[k] = v
		}
		out[name] = inner
	}
	return out
}

// ConfigsForScope returns the connection configs of exactly one
// scope for an alert — scopes never inherit from each other, so a
// cluster scope sees only the cluster's own barrelman settings,
// a domain scope only the domain's, and the global scope only the
// HarborMaster-wide ones.
func (m *Manager) ConfigsForScope(alert model.Alert, scope string) map[string]map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	switch scope {
	case model.BarrelmanScopeCluster:
		if cc, ok := m.clusters[alert.ClusterID]; ok {
			return cloneBarrelmanConfigs(cc.Configs)
		}
	case model.BarrelmanScopeDomain:
		if dc, ok := m.domains[strings.ToLower(strings.TrimSpace(alert.Domain))]; ok {
			return cloneBarrelmanConfigs(dc.Configs)
		}
	}
	return cloneBarrelmanConfigs(m.configs)
}

// scopedAlert clones an alert for delivery through one scope: the
// scope is recorded in the labels ({{ .Labels.scope }} in
// templates, and visible to plugins/logs) without mutating the
// caller's alert.
func scopedAlert(alert model.Alert, scope string) model.Alert {
	out := alert
	labels := make(map[string]string, len(alert.Labels)+2)
	for k, v := range alert.Labels {
		labels[k] = v
	}
	labels["scope"] = scope
	if alert.Domain != "" {
		labels["domain"] = alert.Domain
	}
	out.Labels = labels
	return out
}

// Dispatch routes an alert through the matching rules of every
// applicable scope (most specific first: cluster, then domain, then
// the HarborMaster-global scope) to its target barrelmen and
// returns one Delivery per attempt. Scopes are independent — there
// is no inheritance: a scope participates only when enabled, its
// rules only see alerts from its own scope (the cluster itself /
// clusters in the domain), and deliveries use only that scope's own
// connection configs. Several scopes may each deliver the same
// alert (e.g. a cluster chat and a domain chat) — each scope's
// barrelmen are unique to it. Plugin deliveries retry once after a
// brief pause; the built-in log sink does not.
func (m *Manager) Dispatch(alert model.Alert) []Delivery {
	// A clearing info alert (job.completed, cluster.recovered, …)
	// stops reminders for its cluster+family in every scope.
	if isClearingAlert(alert) {
		m.clearRemindersFor(alert)
	}
	m.mu.RLock()
	globalEnabled := m.enabled
	globalConfigs := m.configs
	globalRules := m.rules
	globalReminder := m.reminderIntervalMinutes
	domainKey := strings.ToLower(strings.TrimSpace(alert.Domain))
	domainCfg, hasDomain := m.domains[domainKey]
	clusterCfg, hasCluster := m.clusters[alert.ClusterID]
	m.mu.RUnlock()

	type layer struct {
		scope            string
		active           bool
		rules            []model.BarrelmanRule
		configs          map[string]map[string]string
		reminderInterval int
	}
	layers := make([]layer, 0, 3)
	if alert.ClusterID != "" && hasCluster {
		layers = append(layers, layer{
			scope:            model.BarrelmanScopeCluster,
			active:           clusterCfg.Enabled,
			rules:            clusterCfg.Rules,
			configs:          clusterCfg.Configs,
			reminderInterval: clusterCfg.ReminderIntervalMinutes,
		})
	}
	if alert.Domain != "" && hasDomain {
		layers = append(layers, layer{
			scope:            model.BarrelmanScopeDomain,
			active:           domainCfg.Enabled,
			rules:            domainCfg.Rules,
			configs:          domainCfg.Configs,
			reminderInterval: domainCfg.ReminderIntervalMinutes,
		})
	}
	layers = append(layers, layer{
		scope:            model.BarrelmanScopeGlobal,
		active:           globalEnabled,
		rules:            globalRules,
		configs:          globalConfigs,
		reminderInterval: globalReminder,
	})

	anyActive := false
	for _, l := range layers {
		if l.active {
			anyActive = true
			break
		}
	}
	if !anyActive {
		return nil
	}

	var out []Delivery
	now := time.Now()
	trackable := severityRank(alert.Severity) >= 1
	for _, l := range layers {
		if !l.active {
			continue
		}
		scoped := scopedAlert(alert, l.scope)
		for _, rule := range l.rules {
			if !ruleMatches(rule, alert) {
				continue
			}
			for _, target := range rule.Targets {
				err := m.deliver(target, scoped, l.configs[target])
				if err != nil && target != BuiltinLogName {
					time.Sleep(time.Second)
					err = m.deliver(target, scoped, l.configs[target])
				}
				m.recordDelivery(l.scope, target, err)
				d := Delivery{Rule: rule.Name, Target: target}
				if err != nil {
					d.Error = err.Error()
				}
				out = append(out, d)
				if trackable && l.reminderInterval > 0 {
					m.trackReminder(alert, l.scope, rule.Name, target, now)
				}
			}
		}
	}
	return out
}

// DeliverTo sends one alert to a single barrelman through the
// global scope (used by the global test endpoint; bypasses rules
// but not the built-in/plugin split).
func (m *Manager) DeliverTo(target string, alert model.Alert) error {
	return m.DeliverToScoped(target, alert, model.BarrelmanScopeGlobal)
}

// DeliverToScoped sends one alert to a single barrelman using only
// the given scope's own connection config (used by the per-scope
// test endpoints; bypasses rules and the enabled checks).
func (m *Manager) DeliverToScoped(target string, alert model.Alert, scope string) error {
	err := m.deliver(target, scopedAlert(alert, scope), m.ConfigsForScope(alert, scope)[target])
	m.recordDelivery(scope, target, err)
	return err
}

// ScopeEnabledFor reports whether exactly the given scope (as
// applicable to this alert) is enabled — scopes are unique, so a
// test at the cluster level requires the cluster scope's own
// toggle, and likewise for domain/global.
func (m *Manager) ScopeEnabledFor(alert model.Alert, scope string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	switch scope {
	case model.BarrelmanScopeCluster:
		cc, ok := m.clusters[alert.ClusterID]
		return ok && cc.Enabled
	case model.BarrelmanScopeDomain:
		dc, ok := m.domains[strings.ToLower(strings.TrimSpace(alert.Domain))]
		return ok && dc.Enabled
	default:
		return m.enabled
	}
}

// SetSecretResolver wires the resolver used for channel config values
// (nil disables resolution).
func (m *Manager) SetSecretResolver(fn SecretResolver) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.secretResolver = fn
}

// resolvedConfig returns conn with secret references resolved.
func (m *Manager) resolvedConfig(target string, conn map[string]string) (map[string]string, error) {
	m.mu.RLock()
	resolver := m.secretResolver
	m.mu.RUnlock()
	if resolver == nil || len(conn) == 0 {
		return conn, nil
	}
	out := make(map[string]string, len(conn))
	for key, value := range conn {
		resolved, err := resolver(value)
		if err != nil {
			return nil, fmt.Errorf("barrelman %s config %q: %w", target, key, err)
		}
		out[key] = resolved
	}
	return out, nil
}

func (m *Manager) deliver(target string, alert model.Alert, conn map[string]string) error {
	resolved, err := m.resolvedConfig(target, conn)
	if err != nil {
		return err
	}
	conn = resolved
	if tmpl := strings.TrimSpace(conn["template"]); tmpl != "" {
		rendered, err := RenderBarrelmanTemplate(tmpl, alert)
		if err != nil {
			return fmt.Errorf("barrelman %s template: %w", target, err)
		}
		alert.Body = rendered
	}
	if target == BuiltinLogName {
		return m.deliverLog(conn, alert)
	}
	return NotifyBarrelman(m.baseDir, target, conn, alert)
}

func (m *Manager) deliverLog(conn map[string]string, alert model.Alert) error {
	rel := strings.TrimSpace(conn["path"])
	if rel == "" {
		rel = "alerts.log"
	}
	full := rel
	if !filepath.IsAbs(full) {
		full = filepath.Join(m.dataDir, rel)
	}
	if relToData, err := filepath.Rel(m.dataDir, full); err != nil || relToData == ".." || strings.HasPrefix(relToData, ".."+string(filepath.Separator)) {
		return fmt.Errorf("barrelman log path %q escapes the data dir", rel)
	}
	if dir := filepath.Dir(full); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create barrelman log dir: %w", err)
		}
	}
	line, err := json.Marshal(alert)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open barrelman log: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write barrelman log: %w", err)
	}
	return nil
}
