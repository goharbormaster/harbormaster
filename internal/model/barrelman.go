package model

// Barrelman scopes: alerting can be configured globally
// (HarborMaster-wide, in settings), per domain (a managed Domain
// record), and per cluster (the cluster record's config). Each scope
// carries its own unique barrelman settings — enabled flag,
// per-barrelman connection configs, and routing rules — when added.
// There is NO inheritance between scopes: a scope delivers only
// through barrelmen it added and configured itself (different
// scopes may point the same barrelman plugin at different chats or
// endpoints), and configuring one scope never reads or rewrites
// another scope's settings. Scopes that were never configured stay
// inactive.
const (
	BarrelmanScopeGlobal  = "global"
	BarrelmanScopeDomain  = "domain"
	BarrelmanScopeCluster = "cluster"
)

// BarrelmanScopeConfig is one scope's barrelman settings (see the
// scope constants above). Configs maps a barrelman name to its
// connection values; the reserved "template" key holds a Go
// text/template message template rendered host-side before delivery.
type BarrelmanScopeConfig struct {
	Enabled bool                         `json:"enabled"`
	Configs map[string]map[string]string `json:"configs,omitempty"`
	Rules   []BarrelmanRule              `json:"rules,omitempty"`
	// ReminderIntervalMinutes, when > 0, re-delivers warning/critical
	// alerts in this scope on that interval until a clearing
	// (info-severity, same event family) alert arrives for the same
	// cluster. 0 = reminders off. Per-scope setting (each cluster,
	// domain, and the global scope carries its own).
	ReminderIntervalMinutes int `json:"reminderIntervalMinutes,omitempty"`
}

// IsEmpty reports whether the scope was never configured (inactive).
func (c BarrelmanScopeConfig) IsEmpty() bool {
	return !c.Enabled && len(c.Configs) == 0 && len(c.Rules) == 0 && c.ReminderIntervalMinutes == 0
}

// Clone returns a deep copy of the scope config.
func (c BarrelmanScopeConfig) Clone() BarrelmanScopeConfig {
	out := BarrelmanScopeConfig{Enabled: c.Enabled, ReminderIntervalMinutes: c.ReminderIntervalMinutes}
	if c.Configs != nil {
		out.Configs = make(map[string]map[string]string, len(c.Configs))
		for name, values := range c.Configs {
			inner := make(map[string]string, len(values))
			for k, v := range values {
				inner[k] = v
			}
			out.Configs[name] = inner
		}
	}
	if c.Rules != nil {
		out.Rules = append([]BarrelmanRule(nil), c.Rules...)
	}
	return out
}

// BarrelmanRule routes alerts to barrelmen (alerting plugins): an
// alert matches when its event, job action, and severity pass the
// rule and it belongs to a listed cluster/domain (empty lists match
// everything). Events are job-state based ("job.started",
// "job.completed", "job.failed", "job.cancelled") and may also be
// action-qualified ("deploy.failed", "install.*") or wildcarded
// ("job.*" = every job state); Actions lists job actions as shown
// in the Jobs view (deploy, destroy, clean, reconfigure, add-node,
// remove-node, start, stop, install, update, k8s-upgrade,
// vuln-scan). The alert is then delivered to every barrelman named
// in Targets (plus the built-in "log" barrelman when listed). Test
// sends are not events — they bypass rules via the test buttons.
// Operational (non-job) events carry their own Action values
// (autoscaler, uninstall, pluto-scan, login, plugin, import, …),
// which the Actions filter also matches when named via the API;
// the UI selects those events directly instead.
// Rules defined in a scoped config only ever see alerts from that
// scope (the cluster itself, or clusters in the domain) regardless
// of these filters.
type BarrelmanRule struct {
	Name        string   `json:"name,omitempty"`
	Events      []string `json:"events,omitempty"`      // empty = all events; supports "job.*" and "<action>.<state>" patterns
	Actions     []string `json:"actions,omitempty"`     // job actions (Jobs view) (empty = all actions)
	MinSeverity string   `json:"minSeverity,omitempty"` // info|warning|critical (empty = info)
	Clusters    []string `json:"clusters,omitempty"`    // cluster IDs or names (empty = all)
	Domains     []string `json:"domains,omitempty"`     // domain names (empty = all)
	Targets     []string `json:"targets"`               // barrelman names ("log" = built-in file sink)
}
