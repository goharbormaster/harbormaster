package barrelmen

import (
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// Reminder semantics: when a scope's ReminderIntervalMinutes > 0,
// every warning/critical alert the scope delivers is remembered
// (per scope + cluster + event family). On the interval the alert
// is re-delivered to the same rule targets (labels reminder=true,
// reminderCount=N) until a clearing info-severity alert for the
// same cluster and family arrives (job.completed for a job failure,
// cluster.recovered for a degradation, …). Pending reminders are
// in-memory only: a restart drops them (the underlying condition
// will re-alert when it next fires). Clearing/tracking is purely
// local to the manager; disabling a scope or zeroing its interval
// prunes its pending reminders on the next tick.

type reminderTarget struct {
	rule   string
	target string
}

type pendingReminder struct {
	scope     string
	family    string
	cluster   string // clusterKey of the original alert
	alert     model.Alert
	targets   []reminderTarget
	firstSeen time.Time
	lastSent  time.Time
	count     int // reminders sent so far
}

func (m *Manager) reminderLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case now := <-ticker.C:
			m.reminderTick(now)
		}
	}
}

// PendingReminders reports how many alerts currently await reminders.
func (m *Manager) PendingReminders() int {
	m.remindersMu.Lock()
	defer m.remindersMu.Unlock()
	return len(m.pending)
}

// reminderClusterKey identifies the cluster an alert belongs to for
// reminder tracking (ID preferred, then name, then domain).
func reminderClusterKey(alert model.Alert) string {
	if alert.ClusterID != "" {
		return "id:" + alert.ClusterID
	}
	if alert.ClusterName != "" {
		return "name:" + strings.ToLower(alert.ClusterName)
	}
	if alert.Domain != "" {
		return "domain:" + strings.ToLower(alert.Domain)
	}
	return ""
}

// reminderFamily groups related pending/clearing events: job alerts
// by job action (deploy failures clear on a deploy completion),
// cluster health together (degraded <-> recovered), everything
// else by its event prefix (plugin.removed clears on
// plugin.installed, node.cordon on node.uncordon, …).
func reminderFamily(alert model.Alert) string {
	if strings.HasPrefix(alert.Event, "job.") {
		return "job:" + strings.ToLower(strings.TrimSpace(alert.Action))
	}
	if alert.Event == "cluster.degraded" || alert.Event == "cluster.recovered" {
		return "cluster-health"
	}
	if prefix, _, ok := strings.Cut(alert.Event, "."); ok && prefix != "" {
		return "family:" + strings.ToLower(prefix)
	}
	return "event:" + strings.ToLower(alert.Event)
}

// isClearingAlert reports whether an info-severity alert clears
// pending reminders of its family (job.started does not: a fresh
// attempt has not succeeded yet).
func isClearingAlert(alert model.Alert) bool {
	if severityRank(alert.Severity) != 0 {
		return false
	}
	if alert.Event == "job.started" {
		return false
	}
	return true
}

func (m *Manager) clearRemindersFor(alert model.Alert) {
	family := reminderFamily(alert)
	cluster := reminderClusterKey(alert)
	m.remindersMu.Lock()
	defer m.remindersMu.Unlock()
	for key, p := range m.pending {
		if p.family == family && p.cluster == cluster {
			delete(m.pending, key)
		}
	}
}

func (m *Manager) trackReminder(alert model.Alert, scope, rule, target string, now time.Time) {
	key := scope + "\x00" + reminderClusterKey(alert) + "\x00" + reminderFamily(alert)
	m.remindersMu.Lock()
	defer m.remindersMu.Unlock()
	if m.pending == nil {
		m.pending = map[string]*pendingReminder{}
	}
	p, ok := m.pending[key]
	if !ok {
		p = &pendingReminder{
			scope:     scope,
			family:    reminderFamily(alert),
			cluster:   reminderClusterKey(alert),
			alert:     alert,
			firstSeen: now,
		}
		m.pending[key] = p
	} else {
		// A fresh occurrence was just delivered normally: keep the
		// newest content and restart the reminder clock.
		p.alert = alert
	}
	found := false
	for _, t := range p.targets {
		if t.rule == rule && t.target == target {
			found = true
			break
		}
	}
	if !found {
		p.targets = append(p.targets, reminderTarget{rule: rule, target: target})
	}
	p.lastSent = now
}

func (m *Manager) scopeReminderState(alert model.Alert, scope string) (active bool, intervalMinutes int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	switch scope {
	case model.BarrelmanScopeCluster:
		cfg, ok := m.clusters[alert.ClusterID]
		return ok && cfg.Enabled, cfg.ReminderIntervalMinutes
	case model.BarrelmanScopeDomain:
		cfg, ok := m.domains[strings.ToLower(strings.TrimSpace(alert.Domain))]
		return ok && cfg.Enabled, cfg.ReminderIntervalMinutes
	default:
		return m.enabled, m.reminderIntervalMinutes
	}
}

// reminderTick re-delivers every due pending reminder. Scopes that
// are disabled, removed, or have reminders turned off lose their
// pending entries.
func (m *Manager) reminderTick(now time.Time) {
	m.remindersMu.Lock()
	due := make([]*pendingReminder, 0, len(m.pending))
	prune := make([]string, 0)
	for key, p := range m.pending {
		active, interval := m.scopeReminderState(p.alert, p.scope)
		if !active || interval <= 0 {
			prune = append(prune, key)
			continue
		}
		if !now.Before(p.lastSent.Add(time.Duration(interval) * time.Minute)) {
			cp := *p
			cp.targets = append([]reminderTarget(nil), p.targets...)
			due = append(due, &cp)
		}
	}
	for _, key := range prune {
		delete(m.pending, key)
	}
	m.remindersMu.Unlock()

	for _, p := range due {
		configs := m.ConfigsForScope(p.alert, p.scope)
		for _, t := range p.targets {
			reminder := scopedAlert(p.alert, p.scope)
			if reminder.Labels == nil {
				reminder.Labels = map[string]string{}
			}
			reminder.Labels["reminder"] = "true"
			reminder.Labels["reminderCount"] = strconv.Itoa(p.count + 1)
			err := m.deliver(t.target, reminder, configs[t.target])
			if err != nil && t.target != BuiltinLogName {
				err = m.deliver(t.target, reminder, configs[t.target])
			}
			m.recordDelivery(p.scope, t.target, err)
		}
		m.remindersMu.Lock()
		key := p.scope + "\x00" + p.cluster + "\x00" + p.family
		if cur, ok := m.pending[key]; ok && cur.firstSeen.Equal(p.firstSeen) {
			cur.lastSent = now
			cur.count++
		}
		m.remindersMu.Unlock()
	}
}
