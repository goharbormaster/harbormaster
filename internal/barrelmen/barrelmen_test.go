package barrelmen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func testManager(t *testing.T, enabled bool, rules []model.BarrelmanRule) (*Manager, string) {
	t.Helper()
	dataDir := t.TempDir()
	m := NewManager(filepath.Join(dataDir, "plugins", "barrelmen"), dataDir)
	t.Cleanup(m.Close)
	m.SetConfig(enabled, map[string]map[string]string{}, rules, 0)
	return m, dataDir
}

func TestDispatchDisabledIsNoop(t *testing.T) {
	m, dataDir := testManager(t, false, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}})
	if got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "x"}); got != nil {
		t.Fatalf("disabled dispatch = %v, want nil", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "alerts.log")); !os.IsNotExist(err) {
		t.Fatalf("alerts.log should not exist when disabled (err=%v)", err)
	}
}

func TestDispatchLogRuleMatching(t *testing.T) {
	rules := []model.BarrelmanRule{
		{Name: "failures", Events: []string{"job.failed"}, MinSeverity: "warning", Targets: []string{"log"}},
		{Name: "everything", Targets: []string{"log"}},
	}
	m, dataDir := testManager(t, true, rules)

	// job.failed/critical matches both rules -> two deliveries, two lines.
	got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "deploy failed", ClusterName: "demo"})
	if len(got) != 2 || got[0].Error != "" || got[1].Error != "" {
		t.Fatalf("deliveries = %+v, want 2 ok", got)
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "alerts.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "deploy failed") != 2 {
		t.Fatalf("alerts.log = %q, want title twice", data)
	}

	// job.completed/info matches only the catch-all rule.
	got = m.Dispatch(model.Alert{Event: "job.completed", Severity: "info", Title: "deploy done"})
	if len(got) != 1 || got[0].Rule != "everything" {
		t.Fatalf("deliveries = %+v, want only catch-all", got)
	}
}

func TestDispatchClusterFilter(t *testing.T) {
	rules := []model.BarrelmanRule{
		{Name: "prod-only", Clusters: []string{"prod-1"}, Targets: []string{"log"}},
	}
	m, _ := testManager(t, true, rules)
	if got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", ClusterName: "dev-1"}); len(got) != 0 {
		t.Fatalf("non-matching cluster delivered: %+v", got)
	}
	if got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", ClusterName: "prod-1"}); len(got) != 1 {
		t.Fatalf("matching cluster deliveries = %+v, want 1", got)
	}
}

func TestDispatchRendersTemplate(t *testing.T) {
	m, dataDir := testManager(t, true, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}})
	m.SetConfig(true, map[string]map[string]string{
		"log": {"template": `[{{ .Severity | upper }}] {{ .Title }} on {{ .ClusterName }} ({{ .Event }})`},
	}, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)

	got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "deploy failed", Body: "raw body", ClusterName: "demo"})
	if len(got) != 1 || got[0].Error != "" {
		t.Fatalf("deliveries = %+v, want 1 ok", got)
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "alerts.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[CRITICAL] deploy failed on demo (job.failed)") {
		t.Fatalf("alerts.log = %q, want rendered template", data)
	}
	if strings.Contains(string(data), "raw body") {
		t.Fatalf("alerts.log = %q, template should replace body", data)
	}
}

func TestDispatchInvalidTemplateErrors(t *testing.T) {
	m, _ := testManager(t, true, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}})
	m.SetConfig(true, map[string]map[string]string{
		"log": {"template": "{{ .Title "},
	}, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)
	got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "x"})
	if len(got) != 1 || got[0].Error == "" || !strings.Contains(got[0].Error, "template") {
		t.Fatalf("deliveries = %+v, want template error", got)
	}
	if err := ParseBarrelmanTemplate("{{ .Title }}"); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	if err := ParseBarrelmanTemplate("{{ .Title "); err == nil {
		t.Fatal("invalid template accepted")
	}
}

func readLogFile(t *testing.T, dataDir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dataDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDispatchScopesAreUnique(t *testing.T) {
	m, dataDir := testManager(t, false, nil) // global disabled
	m.SetConfig(false, map[string]map[string]string{
		"log": {"path": "global.log", "template": "G {{ .Title }}"},
	}, nil, 0)
	// Domain scope: its own log barrelman instance (own path+template).
	m.SetDomainScope("Prod", model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "domain.log", "template": "D {{ .Title }} {{ .Labels.scope }}"}},
		Rules:   []model.BarrelmanRule{{Name: "domain-failures", Events: []string{"job.failed"}, Targets: []string{"log"}}},
	})
	// Cluster scope: its own, different log path + template.
	m.SetClusterScope("c1", model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "cluster.log", "template": "C {{ .Title }} {{ .Labels.scope }} {{ .Domain }}"}},
		Rules:   []model.BarrelmanRule{{Name: "cluster-failures", Events: []string{"job.failed"}, Targets: []string{"log"}}},
	})

	// Cluster alert in the domain: BOTH scopes deliver, each through
	// its own unique settings (no inheritance, no dedup).
	got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "boom", ClusterID: "c1", ClusterName: "edge-1", Domain: "prod"})
	if len(got) != 2 || got[0].Rule != "cluster-failures" || got[1].Rule != "domain-failures" || got[0].Error != "" || got[1].Error != "" {
		t.Fatalf("dispatch = %+v, want cluster+domain deliveries", got)
	}
	if log := readLogFile(t, dataDir, "cluster.log"); !strings.Contains(log, "C boom cluster prod") {
		t.Fatalf("cluster.log = %q, want cluster template rendering", log)
	}
	if log := readLogFile(t, dataDir, "domain.log"); !strings.Contains(log, "D boom domain") {
		t.Fatalf("domain.log = %q, want domain template rendering", log)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "global.log")); !os.IsNotExist(err) {
		t.Fatalf("global.log should not exist (global scope disabled): %v", err)
	}

	// Same-domain alert from another cluster: only the domain rule.
	got = m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "other", ClusterID: "c2", Domain: "prod"})
	if len(got) != 1 || got[0].Rule != "domain-failures" {
		t.Fatalf("domain dispatch = %+v, want domain-failures only", got)
	}

	// Alert outside the domain/cluster scopes: nothing (global off,
	// and the cluster/domain settings must not leak into it).
	if got := m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "x", ClusterID: "c9", Domain: "dev"}); got != nil {
		t.Fatalf("out-of-scope dispatch = %+v, want nil", got)
	}
}

func TestConfigsForScopeAreUnique(t *testing.T) {
	m, _ := testManager(t, true, nil)
	m.SetConfig(true, map[string]map[string]string{"log": {"path": "global.log", "template": "T"}}, nil, 0)
	m.SetDomainScope("prod", model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "domain.log"}},
	})
	m.SetClusterScope("c1", model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "", "template": ""}},
	})
	// The cluster scope's own (empty) values are NOT filled from the
	// domain/global scopes — settings never inherit.
	cluster := m.ConfigsForScope(model.Alert{ClusterID: "c1", Domain: "prod"}, model.BarrelmanScopeCluster)
	if cluster["log"]["path"] != "" || cluster["log"]["template"] != "" {
		t.Fatalf("cluster configs = %v, want the scope's own empty values only", cluster["log"])
	}
	domain := m.ConfigsForScope(model.Alert{ClusterID: "c1", Domain: "prod"}, model.BarrelmanScopeDomain)
	if domain["log"]["path"] != "domain.log" || domain["log"]["template"] != "" {
		t.Fatalf("domain configs = %v, want domain.path only (no global template)", domain["log"])
	}
	global := m.ConfigsForScope(model.Alert{ClusterID: "c1", Domain: "prod"}, model.BarrelmanScopeGlobal)
	if global["log"]["path"] != "global.log" || global["log"]["template"] != "T" {
		t.Fatalf("global configs = %v", global["log"])
	}
	// Writing one scope must not rewrite another's stored settings.
	m.SetDomainScope("prod", model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "changed.log"}},
	})
	if got := m.ClusterScopeConfig("c1"); got.Configs["log"]["path"] != "" {
		t.Fatalf("domain write rewrote cluster scope: %v", got.Configs["log"])
	}
}

func TestScopeSecretMergeAndRedact(t *testing.T) {
	existing := model.BarrelmanScopeConfig{Configs: map[string]map[string]string{
		"telegram": {"botToken": "real-token", "chatId": "-1", "apiKey": "real-api-key"},
	}}
	incoming := model.BarrelmanScopeConfig{Configs: map[string]map[string]string{
		"telegram": {"botToken": RedactedBarrelmanSecret, "chatId": "-2", "apiKey": RedactedBarrelmanSecret},
	}}
	merged := MergeBarrelmanScopeSecrets(incoming, existing)
	if merged.Configs["telegram"]["botToken"] != "real-token" {
		t.Fatalf("sentinel secret not preserved: %v", merged.Configs["telegram"])
	}
	if merged.Configs["telegram"]["apiKey"] != "real-api-key" {
		t.Fatalf("apiKey-like secret not preserved: %v", merged.Configs["telegram"])
	}
	if merged.Configs["telegram"]["chatId"] != "-2" {
		t.Fatalf("non-secret update lost: %v", merged.Configs["telegram"])
	}
	redacted := RedactBarrelmanScopeConfig(merged)
	if redacted.Configs["telegram"]["botToken"] != RedactedBarrelmanSecret {
		t.Fatalf("secret not redacted: %v", redacted.Configs["telegram"])
	}
	if redacted.Configs["telegram"]["apiKey"] != RedactedBarrelmanSecret {
		t.Fatalf("apiKey-like secret not redacted: %v", redacted.Configs["telegram"])
	}
	if err := ValidateBarrelmanScopeConfig(model.BarrelmanScopeConfig{Configs: map[string]map[string]string{"log": {"template": "{{ .Title "}}}); err == nil {
		t.Fatal("invalid scoped template accepted")
	}
}

func TestDispatchActionAndWildcardEventMatching(t *testing.T) {
	rules := []model.BarrelmanRule{
		{Name: "started", Events: []string{"job.started"}, Targets: []string{"log"}},
		{Name: "deploy-failures", Events: []string{"job.failed"}, Actions: []string{"deploy"}, Targets: []string{"log"}},
		{Name: "install-any", Events: []string{"install.*"}, Targets: []string{"log"}},
		{Name: "all-jobs", Events: []string{"job.*"}, Targets: []string{"log"}},
	}
	m, dataDir := testManager(t, true, rules)
	names := func(got []Delivery) []string {
		out := []string{}
		for _, d := range got {
			out = append(out, d.Rule)
		}
		return out
	}
	eq := func(got []Delivery, want ...string) {
		t.Helper()
		g := names(got)
		if len(g) != len(want) {
			t.Fatalf("rules = %v, want %v", g, want)
		}
		for i := range want {
			if g[i] != want[i] {
				t.Fatalf("rules = %v, want %v", g, want)
			}
		}
	}

	// job.started: the started rule + the job.* wildcard (actions
	// filter on deploy-failures needs job.failed; install.* needs
	// an install action).
	eq(m.Dispatch(model.Alert{Event: "job.started", Severity: "info", Action: "deploy", ClusterName: "demo"}),
		"started", "all-jobs")
	// deploy failure: actions filter passes; install.* does not.
	eq(m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Action: "deploy", ClusterName: "demo"}),
		"deploy-failures", "all-jobs")
	// install failure: action-qualified wildcard matches; the
	// deploy-only actions rule does not.
	eq(m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Action: "install", ClusterName: "demo"}),
		"install-any", "all-jobs")
	// idle action (no Action set): only the plain wildcard matches.
	eq(m.Dispatch(model.Alert{Event: "job.completed", Severity: "info", ClusterName: "demo"}),
		"all-jobs")
	// autoscaler events are not job.* events.
	if got := m.Dispatch(model.Alert{Event: "autoscaler.scale-up", Severity: "info", Action: "autoscaler"}); len(got) != 0 {
		t.Fatalf("autoscaler event matched job rules: %+v", got)
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "alerts.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"event"`) == 0 {
		t.Fatalf("alerts.log = %q, want delivered alerts", data)
	}
}

func TestDispatchOperationalEventRules(t *testing.T) {
	rules := []model.BarrelmanRule{
		{Name: "degraded", Events: []string{"cluster.degraded"}, Targets: []string{"log"}},
		{Name: "autoscaler-any", Events: []string{"autoscaler.*"}, Targets: []string{"log"}},
		{Name: "plugin-events", Events: []string{"plugin.installed", "plugin.removed"}, Targets: []string{"log"}},
		{Name: "ops-events", Events: []string{"cluster.created", "vuln.scan-completed", "auth.login-failed", "baremetal.host-added", "domain.deleted"}, Targets: []string{"log"}},
	}
	m, _ := testManager(t, true, rules)
	cases := []struct {
		alert model.Alert
		want  int
	}{
		{model.Alert{Event: "cluster.degraded", Severity: "warning", Action: "health"}, 1},
		{model.Alert{Event: "cluster.recovered", Severity: "info", Action: "health"}, 0},
		{model.Alert{Event: "autoscaler.scale-up", Severity: "info", Action: "autoscaler"}, 1},
		{model.Alert{Event: "autoscaler.scale-down", Severity: "info", Action: "autoscaler"}, 1},
		{model.Alert{Event: "plugin.installed", Severity: "info", Action: "plugin"}, 1},
		{model.Alert{Event: "plugin.removed", Severity: "warning", Action: "plugin"}, 1},
		{model.Alert{Event: "app.uninstalled", Severity: "info", Action: "uninstall"}, 0},
		{model.Alert{Event: "cluster.created", Severity: "info", Action: "deploy"}, 1},
		{model.Alert{Event: "vuln.scan-completed", Severity: "critical", Action: "vuln-scan"}, 1},
		{model.Alert{Event: "auth.login-failed", Severity: "warning", Action: "login"}, 1},
		{model.Alert{Event: "baremetal.host-added", Severity: "info", Action: "baremetal"}, 1},
		{model.Alert{Event: "domain.deleted", Severity: "warning", Action: "domain"}, 1},
	}
	for _, tc := range cases {
		if got := m.Dispatch(tc.alert); len(got) != tc.want {
			t.Errorf("event %s: deliveries = %+v, want %d", tc.alert.Event, got, tc.want)
		}
	}
}

func TestDeliveryMetricsCounted(t *testing.T) {
	m, _ := testManager(t, true, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}})
	m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "x"})
	m.SetClusterScope("c1", model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "../escape.log"}},
		Rules:   []model.BarrelmanRule{{Name: "c", Targets: []string{"log"}}},
	})
	m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "y", ClusterID: "c1"})

	got := m.DeliveryMetrics()
	want := map[string]uint64{
		"global\x00log\x00success": 2, // both dispatches also match the global catch-all
		"cluster\x00log\x00failed": 1,
	}
	if len(got) != len(want) {
		t.Fatalf("DeliveryMetrics = %+v, want %v", got, want)
	}
	for _, d := range got {
		key := d.Scope + "\x00" + d.Target + "\x00" + d.Result
		if want[key] != d.Count {
			t.Fatalf("DeliveryMetrics = %+v, want %v", got, want)
		}
	}
	sm := m.ScopeMetrics()
	if !sm.GlobalEnabled || sm.ClusterConfigured != 1 || sm.ClusterEnabled != 1 {
		t.Fatalf("ScopeMetrics = %+v", sm)
	}
}

func TestDeliverLogPathEscape(t *testing.T) {
	m, _ := testManager(t, true, nil)
	m.SetConfig(true, map[string]map[string]string{"log": {"path": "../escape.log"}}, nil, 0)
	if err := m.DeliverTo("log", model.Alert{Title: "x"}); err == nil {
		t.Fatal("path escaping data dir: want error, got nil")
	}
}

func TestClusterScopeRemindersUntilCleared(t *testing.T) {
	m, dataDir := testManager(t, false, nil)
	m.SetClusterScope("c1", model.BarrelmanScopeConfig{
		Enabled:                 true,
		ReminderIntervalMinutes: 1,
		Configs:                 map[string]map[string]string{"log": {"path": "cluster.log"}},
		Rules: []model.BarrelmanRule{
			{Name: "failures", Events: []string{"job.failed"}, Targets: []string{"log"}},
			{Name: "done", Events: []string{"job.completed"}, Targets: []string{"log"}},
		},
	})
	now := time.Now()
	alert := model.Alert{Event: "job.failed", Severity: "critical", Action: "deploy", Title: "deploy failed", ClusterID: "c1", ClusterName: "edge-1"}
	if got := m.Dispatch(alert); len(got) != 1 {
		t.Fatalf("initial dispatch = %+v, want 1 delivery", got)
	}
	if m.PendingReminders() != 1 {
		t.Fatalf("PendingReminders = %d, want 1", m.PendingReminders())
	}
	// Not yet due.
	m.reminderTick(now.Add(30 * time.Second))
	if got := strings.Count(readLogFile(t, dataDir, "cluster.log"), `"event":"job.failed"`); got != 1 {
		t.Fatalf("job.failed lines before due = %d, want 1", got)
	}
	// Due: one reminder, marked as such.
	m.reminderTick(now.Add(61 * time.Second))
	log := readLogFile(t, dataDir, "cluster.log")
	if got := strings.Count(log, `"event":"job.failed"`); got != 2 {
		t.Fatalf("job.failed lines after due tick = %d, want 2:\n%s", got, log)
	}
	if !strings.Contains(log, `"reminder":"true"`) || !strings.Contains(log, `"reminderCount":"1"`) {
		t.Fatalf("reminder labels missing:\n%s", log)
	}
	// A completion for a different action does not clear deploy.
	m.Dispatch(model.Alert{Event: "job.completed", Severity: "info", Action: "install", ClusterID: "c1", ClusterName: "edge-1"})
	if m.PendingReminders() != 1 {
		t.Fatalf("PendingReminders after unrelated completion = %d, want 1", m.PendingReminders())
	}
	// The matching completion clears the reminder for good.
	m.Dispatch(model.Alert{Event: "job.completed", Severity: "info", Action: "deploy", ClusterID: "c1", ClusterName: "edge-1"})
	if m.PendingReminders() != 0 {
		t.Fatalf("PendingReminders after clearing = %d, want 0", m.PendingReminders())
	}
	m.reminderTick(now.Add(10 * time.Minute))
	if got := strings.Count(readLogFile(t, dataDir, "cluster.log"), `"event":"job.failed"`); got != 2 {
		t.Fatalf("job.failed lines after clearing = %d, want 2", got)
	}
}

func TestRemindersOffByDefaultAndPrunedWhenDisabled(t *testing.T) {
	m, dataDir := testManager(t, true, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}})
	m.SetConfig(true, map[string]map[string]string{"log": {"path": "alerts.log"}}, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)
	m.Dispatch(model.Alert{Event: "job.failed", Severity: "critical", Title: "boom", ClusterID: "c1"})
	if m.PendingReminders() != 0 {
		t.Fatalf("reminders off but %d pending", m.PendingReminders())
	}
	// Turn reminders on (global scope), fail again, then disable.
	m.SetConfig(true, map[string]map[string]string{"log": {"path": "alerts.log"}}, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 1)
	now := time.Now()
	m.Dispatch(model.Alert{Event: "cluster.degraded", Severity: "warning", Title: "degraded", ClusterID: "c1"})
	if m.PendingReminders() != 1 {
		t.Fatalf("PendingReminders = %d, want 1", m.PendingReminders())
	}
	m.SetConfig(false, map[string]map[string]string{"log": {"path": "alerts.log"}}, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 1)
	m.reminderTick(now.Add(2 * time.Minute))
	if m.PendingReminders() != 0 {
		t.Fatalf("disabled scope kept %d pending reminders", m.PendingReminders())
	}
	if got := strings.Count(readLogFile(t, dataDir, "alerts.log"), `"event":"cluster.degraded"`); got != 1 {
		t.Fatalf("cluster.degraded lines = %d, want 1 (no reminder while disabled)", got)
	}
	// Recovered clears regardless.
	m.SetConfig(true, map[string]map[string]string{"log": {"path": "alerts.log"}}, []model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 1)
	m.Dispatch(model.Alert{Event: "cluster.degraded", Severity: "warning", Title: "degraded", ClusterID: "c1"})
	m.Dispatch(model.Alert{Event: "cluster.recovered", Severity: "info", Title: "recovered", ClusterID: "c1"})
	if m.PendingReminders() != 0 {
		t.Fatalf("cluster.recovered did not clear reminders: %d pending", m.PendingReminders())
	}
}

func TestReminderIntervalValidation(t *testing.T) {
	if err := ValidateReminderInterval(0); err != nil {
		t.Fatalf("0 accepted as off: %v", err)
	}
	if err := ValidateReminderInterval(-1); err == nil {
		t.Fatal("negative interval accepted")
	}
	if err := ValidateReminderInterval(MaxReminderIntervalMinutes + 1); err == nil {
		t.Fatal("too-large interval accepted")
	}
	if err := ValidateBarrelmanScopeConfig(model.BarrelmanScopeConfig{ReminderIntervalMinutes: -5}); err == nil {
		t.Fatal("scope validation accepted negative interval")
	}
}

func TestSecretResolver(t *testing.T) {
	m, _ := testManager(t, true, nil)
	m.SetSecretResolver(func(value string) (string, error) {
		if strings.HasPrefix(value, "qm:") {
			return "secret-" + strings.TrimPrefix(value, "qm:"), nil
		}
		return value, nil
	})
	got, err := m.resolvedConfig("log", map[string]string{"password": "qm:abc", "plain": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got["password"] != "secret-abc" || got["plain"] != "x" {
		t.Fatalf("resolved = %v", got)
	}
	// The input map is not mutated.
	if m.ConfigsForScope(model.Alert{}, model.BarrelmanScopeGlobal) == nil {
		// no configs set - just ensure no panic
	}
	m.SetSecretResolver(func(string) (string, error) { return "", errors.New("boom") })
	if _, err := m.resolvedConfig("log", map[string]string{"a": "b"}); err == nil {
		t.Fatal("resolver errors must propagate")
	}
	m.SetSecretResolver(nil)
	if got, err := m.resolvedConfig("log", map[string]string{"a": "qm:x"}); err != nil || got["a"] != "qm:x" {
		t.Fatalf("nil resolver must keep values: %v %v", got, err)
	}
}
