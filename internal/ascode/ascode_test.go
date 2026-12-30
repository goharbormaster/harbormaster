package ascode

import (
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/pkg/plugins"
)

func fixtureLive() LiveData {
	rec := model.ClusterRecord{
		ID:       "id-edge",
		Name:     "edge-01",
		Domain:   "prod",
		Platform: "vmware-workstation",
		Status:   model.ClusterStatusReady,
		PluginConn: model.PluginConfig{Conn: map[string]string{
			"baseURL":  "http://127.0.0.1:8697",
			"password": "hunter2",
		}},
		BackupIntervalMinutes: 60,
		Config: model.ClusterConfig{
			ClusterDomain: "prod",
			ControlPlane:  model.NodePoolConfig{Count: 1, VMConfig: model.CreateVMArgs{CPU: 2, RAM: 2048}},
			Worker:        model.NodePoolConfig{Count: 2, VMConfig: model.CreateVMArgs{CPU: 2, RAM: 4096, GPU: &plugins.GPUConfig{Count: 2, Vendor: "nvidia", Type: "A100"}}},
			Provision: model.ClusterProvisionConfig{
				KubernetesVersion: "v1.35",
				CNI:               "flannel",
				CRI:               "containerd",
				PodCIDR:           "10.244.0.0/16",
			},
			WebhookAuth: model.ClusterWebhookConfig{
				Enabled: true,
				URL:     "https://hm.example.com/api/webhook/tokenreview",
				Secret:  "whsec123",
			},
		},
	}
	return LiveData{
		Clusters: []model.ClusterRecord{rec},
		Domains: []LiveDomain{
			{Name: "prod", Managed: true, Description: "production", Users: []string{"u1"}},
			{Name: "lab", Managed: false},
		},
		AppsByCluster: map[string][]LiveApp{
			"id-edge": {{Release: "grafana", Namespace: "monitoring", Chart: "grafana/grafana-7.1.0", ChartVersion: "7.1.0", Status: "deployed"}},
		},
		Settings: LiveSettings{
			Updates: &UpdatesSpec{CheckIntervalMinutes: 60},
		},
	}
}

func findEntry(t *testing.T, res PlanResult, kind, name string) PlanEntry {
	t.Helper()
	for _, e := range res.Entries {
		if e.Kind == kind && e.Name == name {
			return e
		}
	}
	t.Fatalf("plan entry %s/%s not found in %+v", kind, name, res.Entries)
	return PlanEntry{}
}

func TestBuildExportRedactsSecrets(t *testing.T) {
	spec := BuildExport(fixtureLive())
	data, err := Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hunter2") || strings.Contains(string(data), "whsec123") {
		t.Fatalf("export leaked a secret:\n%s", data)
	}
	if got := spec.Clusters[0].Conn["password"]; got != "${PASSWORD}" {
		t.Errorf("conn password = %q, want ${PASSWORD}", got)
	}
	if b := spec.Clusters[0].Backup; b == nil || b.IntervalMinutes != 60 {
		t.Errorf("backup = %+v, want intervalMinutes 60", b)
	}
	// Derived-only domains are not exported.
	for _, d := range spec.Domains {
		if d.Name == "lab" {
			t.Error("derived domain lab must not be exported")
		}
	}
	// App ID derived from chart name-version.
	if len(spec.Apps) != 1 || spec.Apps[0].App != "grafana" || spec.Apps[0].Release != "grafana" {
		t.Errorf("apps = %+v", spec.Apps)
	}
}

func TestValidateFleetSpec(t *testing.T) {
	valid := &FleetSpec{
		Version: 1,
		Clusters: []ClusterSpec{{
			Name:     "edge-01",
			Platform: "vmware-workstation",
			Conn:     map[string]string{"password": "${VMWARE_PASSWORD}"},
			Pools:    &PoolsSpec{Worker: PoolSpec{GPU: &plugins.GPUConfig{Count: 1, Vendor: "nvidia"}}},
		}},
		Apps: []AppSpec{{Cluster: "edge-01", App: "grafana", Namespace: "monitoring"}},
	}
	if err := Validate(valid); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}

	cases := map[string]func(s *FleetSpec){
		"duplicate cluster name": func(s *FleetSpec) {
			s.Clusters = append(s.Clusters, ClusterSpec{Name: "EDGE-01", Platform: "mock"})
		},
		"plaintext secret": func(s *FleetSpec) {
			s.Clusters[0].Conn["password"] = "hunter2"
		},
		"unknown app cluster": func(s *FleetSpec) {
			s.Apps[0].Cluster = "nope"
		},
		"two sources": func(s *FleetSpec) {
			s.Clusters[0].ExistingNodes = []ExistingNodeSpec{{IP: "192.0.2.10", Role: "control-plane"}}
		},
		"existing nodes without control plane": func(s *FleetSpec) {
			s.Clusters[0].Platform = ""
			s.Clusters[0].ExistingNodes = []ExistingNodeSpec{{IP: "192.0.2.10", Role: "worker"}}
		},
		"bad version": func(s *FleetSpec) { s.Version = 2 },
		"gpu on control plane": func(s *FleetSpec) {
			s.Clusters[0].Pools = &PoolsSpec{ControlPlane: PoolSpec{GPU: &plugins.GPUConfig{Count: 1, Vendor: "nvidia"}}}
		},
		"unknown gpu vendor": func(s *FleetSpec) {
			s.Clusters[0].Pools = &PoolsSpec{Worker: PoolSpec{GPU: &plugins.GPUConfig{Count: 1, Vendor: "quantum"}}}
		},
		"bad backup interval": func(s *FleetSpec) {
			s.Clusters[0].Backup = &BackupSpec{IntervalMinutes: 45}
		},
	}
	for name, mutate := range cases {
		spec := &FleetSpec{
			Version: 1,
			Clusters: []ClusterSpec{{
				Name:     "edge-01",
				Platform: "vmware-workstation",
				Conn:     map[string]string{"password": "${VMWARE_PASSWORD}"},
			}},
			Apps: []AppSpec{{Cluster: "edge-01", App: "grafana", Namespace: "monitoring"}},
		}
		mutate(spec)
		if err := Validate(spec); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestLoadSpecStrictAndExpandEnv(t *testing.T) {
	if _, err := LoadSpec([]byte("version: 1\nbogus: true\n")); err == nil {
		t.Error("unknown field must fail strict decode")
	}

	t.Setenv("VMWARE_PASSWORD", "s3cret-value")
	spec, err := LoadSpec([]byte("version: 1\nclusters:\n  - name: edge-01\n    platform: vmware-workstation\n    conn:\n      password: \"${VMWARE_PASSWORD}\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := ExpandEnv(spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := expanded.Clusters[0].Conn["password"]; got != "s3cret-value" {
		t.Errorf("expanded password = %q", got)
	}

	t.Setenv("VMWARE_PASSWORD", "")
	// LookupEnv with empty-but-set still counts as set; use a fresh name.
	spec.Clusters[0].Conn["password"] = "${DEFINITELY_UNSET_VAR_42}"
	if _, err := ExpandEnv(spec); err == nil {
		t.Error("missing env var must fail expansion")
	}
}

func TestPlanClassifications(t *testing.T) {
	live := BuildExport(fixtureLive())
	exportBytes, err := Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	desired, err := LoadSpec(exportBytes)
	if err != nil {
		t.Fatal(err)
	}

	// Identical desired vs live: no drift.
	res := Plan(desired, live)
	if res.Drift {
		t.Fatalf("identical spec must not drift: %+v", res.Entries)
	}
	if e := findEntry(t, res, "cluster", "edge-01"); e.Action != ActionNoop {
		t.Errorf("cluster action = %s, want noop", e.Action)
	}
	if e := findEntry(t, res, "app", "edge-01/monitoring/grafana"); e.Action != ActionNoop {
		t.Errorf("app action = %s, want noop", e.Action)
	}

	// Structural change blocks; settings-like change updates; missing
	// objects create; dropped objects report removed.
	mutated, err := LoadSpec(exportBytes)
	if err != nil {
		t.Fatal(err)
	}
	mutated.Clusters[0].Pools.ControlPlane.Count = 3
	mutated.Clusters[0].Provision.CNI = "calico"
	mutated.Clusters = append(mutated.Clusters, ClusterSpec{
		Name:     "new-01",
		Platform: "mock",
		Pools:    &PoolsSpec{ControlPlane: PoolSpec{Count: 1}},
	})
	mutated.Domains[0].Description = "changed"
	mutated.Settings.Updates.CheckIntervalMinutes = 30

	res = Plan(mutated, live)
	if !res.Drift {
		t.Fatal("mutated spec must drift")
	}
	if e := findEntry(t, res, "cluster", "edge-01"); e.Action != ActionBlocked {
		t.Errorf("pool change action = %s (%s), want blocked", e.Action, e.Detail)
	}
	if e := findEntry(t, res, "cluster", "new-01"); e.Action != ActionCreate {
		t.Errorf("new cluster action = %s, want create", e.Action)
	}
	if e := findEntry(t, res, "domain", "prod"); e.Action != ActionUpdate {
		t.Errorf("domain action = %s, want update", e.Action)
	}
	if e := findEntry(t, res, "settings", "updates"); e.Action != ActionUpdate {
		t.Errorf("settings.updates action = %s, want update", e.Action)
	}

	// Dropping the only cluster reports it removed, never deleted.
	empty := &FleetSpec{Version: 1}
	res = Plan(empty, live)
	if e := findEntry(t, res, "cluster", "edge-01"); e.Action != ActionRemoved {
		t.Errorf("dropped cluster action = %s, want removed-from-file", e.Action)
	}
}

func TestPlanBackupInterval(t *testing.T) {
	live := BuildExport(fixtureLive())
	want := BuildExport(fixtureLive())
	want.Clusters[0].Backup.IntervalMinutes = 30
	res := Plan(want, live)
	e := findEntry(t, res, "cluster", "edge-01")
	if e.Action != ActionUpdate || !strings.Contains(e.Detail, "backup interval differs") {
		t.Fatalf("backup change = %s (%s), want update with backup interval differs", e.Action, e.Detail)
	}
}

func TestPlanPoolGPU(t *testing.T) {
	live := BuildExport(fixtureLive())

	// Same GPU expressed two ways (unset taint vs explicit default) is no drift.
	want := BuildExport(fixtureLive())
	yes := true
	want.Clusters[0].Pools.Worker.GPU.Taint = &yes
	if res := Plan(want, live); res.Drift {
		t.Fatalf("default taint must not drift: %+v", res.Entries)
	}

	// A changed GPU count is a structural pool change: blocked.
	want = BuildExport(fixtureLive())
	want.Clusters[0].Pools.Worker.GPU.Count = 3
	res := Plan(want, live)
	if !res.Drift {
		t.Fatal("gpu count change must drift")
	}
	if e := findEntry(t, res, "cluster", "edge-01"); e.Action != ActionBlocked || !strings.Contains(e.Detail, "gpu") {
		t.Errorf("gpu change action = %s (%s), want blocked on gpu", e.Action, e.Detail)
	}
}
