package cmd

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/ascode"
	"github.com/goharbormaster/harbormaster/internal/model"
)

type fakeFleetAPI struct {
	clusters      []model.ClusterRecord
	domains       []api.DomainSummary
	settings      *api.SettingsSubset
	appsByCluster map[string][]api.InstalledApp
	rawSettings   map[string]any

	errCreateDomain error
	errCreate       error

	order           []string
	createdDomains  []api.DomainCreateRequest
	updatedDomains  []string
	imports         []string // kubeconfig contents
	deploys         []api.DeployRequest
	settingsUpdates []api.ClusterSettingsRequest
	settingsRefs    []string
	backupRefs      []string
	backupIntervals []int
	installs        []api.InstallAppRequest
	putRaw          map[string]any
	watchCalls      []string
}

func (f *fakeFleetAPI) ListClusters() ([]model.ClusterRecord, error) { return f.clusters, nil }
func (f *fakeFleetAPI) ListDomains() ([]api.DomainSummary, error)    { return f.domains, nil }
func (f *fakeFleetAPI) GetSettingsSubset() (*api.SettingsSubset, error) {
	return f.settings, nil
}
func (f *fakeFleetAPI) ListClusterApps(cluster string) ([]api.InstalledApp, error) {
	return f.appsByCluster[cluster], nil
}
func (f *fakeFleetAPI) CreateDomain(req api.DomainCreateRequest) error {
	f.order = append(f.order, "domain")
	f.createdDomains = append(f.createdDomains, req)
	return f.errCreateDomain
}
func (f *fakeFleetAPI) UpdateDomain(name string, req api.DomainUpdateRequest) error {
	f.order = append(f.order, "domain-update")
	f.updatedDomains = append(f.updatedDomains, name)
	return nil
}
func (f *fakeFleetAPI) ImportCluster(name, kubeconfig string) (model.ClusterRecord, error) {
	f.order = append(f.order, "import")
	f.imports = append(f.imports, kubeconfig)
	return model.ClusterRecord{ID: "imp1", Name: name, Platform: "external"}, nil
}
func (f *fakeFleetAPI) CreateCluster(req api.DeployRequest) error {
	f.order = append(f.order, "deploy")
	f.deploys = append(f.deploys, req)
	return f.errCreate
}
func (f *fakeFleetAPI) UpdateClusterSettings(ref string, req api.ClusterSettingsRequest) error {
	f.order = append(f.order, "settings")
	f.settingsRefs = append(f.settingsRefs, ref)
	f.settingsUpdates = append(f.settingsUpdates, req)
	return nil
}
func (f *fakeFleetAPI) SetBackupSchedule(ref string, intervalMinutes int) error {
	f.order = append(f.order, "backup-schedule")
	f.backupRefs = append(f.backupRefs, ref)
	f.backupIntervals = append(f.backupIntervals, intervalMinutes)
	return nil
}
func (f *fakeFleetAPI) InstallApp(req api.InstallAppRequest) error {
	f.order = append(f.order, "app")
	f.installs = append(f.installs, req)
	return nil
}
func (f *fakeFleetAPI) GetSettingsRaw() (map[string]any, error) { return f.rawSettings, nil }
func (f *fakeFleetAPI) PutSettingsRaw(settings map[string]any) error {
	f.order = append(f.order, "put-settings")
	f.putRaw = settings
	return nil
}

func liveDataFor(f *fakeFleetAPI) *ascode.LiveData {
	live := &ascode.LiveData{Clusters: f.clusters, AppsByCluster: map[string][]ascode.LiveApp{}}
	for _, d := range f.domains {
		live.Domains = append(live.Domains, ascode.LiveDomain{Name: d.Domain, Description: d.Description, Managed: d.Managed, Users: d.Users, Groups: d.Groups, LocalGroups: d.LocalGroups})
	}
	for id, apps := range f.appsByCluster {
		for _, a := range apps {
			live.AppsByCluster[id] = append(live.AppsByCluster[id], ascode.LiveApp{Release: a.Name, Namespace: a.Namespace, Chart: a.Chart, Status: a.Status})
		}
	}
	if f.settings != nil {
		if s := f.settings.NodeAutoscaler; s != nil {
			live.Settings.NodeAutoscaler = &ascode.GlobalAutoscalerSpec{Enabled: s.Enabled, ScaleDownEnabled: s.ScaleDownEnabled, PendingThresholdMinutes: s.PendingThresholdMinutes, CooldownMinutes: s.CooldownMinutes, ScaleUpUtilizationPercent: s.ScaleUpUtilizationPercent, ScaleDownUtilizationPercent: s.ScaleDownUtilizationPercent}
		}
	}
	return live
}

func TestApplyCreatesDomainClusterAndApp(t *testing.T) {
	fake := &fakeFleetAPI{settings: &api.SettingsSubset{}}
	desired := &ascode.FleetSpec{
		Version: 1,
		Domains: []ascode.DomainSpec{{Name: "prod", Description: "Production"}},
		Clusters: []ascode.ClusterSpec{{
			Name:     "edge-01",
			Platform: "vmware-workstation",
			Domain:   "prod",
			Conn:     map[string]string{"baseURL": "http://127.0.0.1:8697", "password": "s3cret"},
			Pools:    &ascode.PoolsSpec{ControlPlane: ascode.PoolSpec{Count: 1, CPU: 4, RAM: 8}, Worker: ascode.PoolSpec{Count: 2, CPU: 2, RAM: 4}},
			Provision: &ascode.ProvisionSpec{
				KubernetesVersion: "v1.35.0",
				SSHUser:           "admin",
				SSHPassword:       "pw",
			},
			Backup: &ascode.BackupSpec{IntervalMinutes: 60},
		}},
		Apps: []ascode.AppSpec{{Cluster: "edge-01", App: "grafana", Namespace: "monitoring", Fields: map[string]string{"adminPassword": "x"}}},
	}
	var out bytes.Buffer
	watch := func(name string) error { fake.watchCalls = append(fake.watchCalls, name); return nil }
	_, err := applyFleet(fake, desired, liveDataFor(fake), t.TempDir(), true, watch, &out)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	if len(fake.order) < 4 || fake.order[0] != "domain" || fake.order[1] != "deploy" || fake.order[len(fake.order)-1] != "app" {
		t.Fatalf("call order = %v, want domain, deploy, backup-schedule, app", fake.order)
	}
	if len(fake.backupIntervals) != 1 || fake.backupIntervals[0] != 60 || fake.backupRefs[0] != "edge-01" {
		t.Fatalf("backup schedule = %v / %v", fake.backupRefs, fake.backupIntervals)
	}
	if len(fake.createdDomains) != 1 || fake.createdDomains[0].Name != "prod" {
		t.Fatalf("createdDomains = %+v", fake.createdDomains)
	}
	if len(fake.deploys) != 1 {
		t.Fatalf("deploys = %d, want 1", len(fake.deploys))
	}
	dep := fake.deploys[0]
	if dep.Platform != "vmware-workstation" || dep.Cluster.ClusterName != "edge-01" || dep.Cluster.ClusterDomain != "prod" {
		t.Fatalf("deploy identity = %+v", dep)
	}
	if dep.PluginConn.Conn["password"] != "s3cret" {
		t.Fatalf("conn password not expanded into deploy: %v", dep.PluginConn.Conn)
	}
	if dep.Cluster.ControlPlane.Count != 1 || dep.Cluster.ControlPlane.VMConfig.CPU != 4 || dep.Cluster.Worker.Count != 2 {
		t.Fatalf("pools wrong: %+v / %+v", dep.Cluster.ControlPlane, dep.Cluster.Worker)
	}
	if dep.Cluster.Provision.SSHConfig.SSHPassword != "pw" || dep.Cluster.Provision.KubernetesVersion != "v1.35.0" {
		t.Fatalf("provision wrong: %+v", dep.Cluster.Provision)
	}
	if len(fake.watchCalls) != 1 || fake.watchCalls[0] != "edge-01" {
		t.Fatalf("watchCalls = %v, want [edge-01]", fake.watchCalls)
	}
	if len(fake.installs) != 1 || fake.installs[0].Cluster != "edge-01" || fake.installs[0].Fields["adminPassword"] != "x" {
		t.Fatalf("installs = %+v", fake.installs)
	}
}

func TestApplyUpdateBlockedAndAssumedAppUpgrade(t *testing.T) {
	liveCfg := func(domain string) model.ClusterConfig {
		return model.ClusterConfig{
			ClusterName:   domain,
			ClusterDomain: "lab",
			ControlPlane:  model.NodePoolConfig{Role: model.NodeRoleControlPlane, Count: 1},
			Worker:        model.NodePoolConfig{Role: model.NodeRoleWorker, Count: 1},
			Provision:     model.ClusterProvisionConfig{PodCIDR: "10.0.0.0/16"},
			NodeAutoscaler: model.NodeAutoscalerConfig{
				Enabled: false, MinWorkers: 1, PendingThresholdMinutes: 7,
			},
		}
	}
	cfg1 := liveCfg("edge-01")
	cfg2 := liveCfg("edge-02")
	fake := &fakeFleetAPI{
		settings: &api.SettingsSubset{NodeAutoscaler: &api.GlobalAutoscalerSettings{Enabled: false}},
		clusters: []model.ClusterRecord{
			{ID: "c1", Name: "edge-01", Domain: "lab", Platform: "vmware-workstation", Config: cfg1},
			{ID: "c2", Name: "edge-02", Domain: "lab", Platform: "proxmox", Config: cfg2,
				PluginConn: model.PluginConfig{Conn: map[string]string{"baseURL": "http://old"}}},
		},
		appsByCluster: map[string][]api.InstalledApp{
			"c2": {{Name: "grafana", Namespace: "monitoring", Chart: "grafana"}},
		},
		rawSettings: map[string]any{
			"nodeAutoscaler": map[string]any{"enabled": false},
			"server":         map[string]any{"addr": "127.0.0.1:8080"},
		},
	}
	desired := &ascode.FleetSpec{
		Version:  1,
		Settings: &ascode.SettingsSpec{NodeAutoscaler: &ascode.GlobalAutoscalerSpec{Enabled: true}},
		Clusters: []ascode.ClusterSpec{
			{Name: "edge-01", Platform: "vmware-workstation", Pools: &ascode.PoolsSpec{ControlPlane: ascode.PoolSpec{Count: 1}, Worker: ascode.PoolSpec{Count: 5}}},
			{Name: "edge-02", Platform: "proxmox", Domain: "prod",
				Pools:          &ascode.PoolsSpec{ControlPlane: ascode.PoolSpec{Count: 1}, Worker: ascode.PoolSpec{Count: 1}},
				NodeAutoscaler: &ascode.AutoscalerSpec{Enabled: true, MinWorkers: 2},
				Conn:           map[string]string{"baseURL": "http://new"}},
		},
		Apps: []ascode.AppSpec{
			{Cluster: "edge-01", App: "grafana", Namespace: "monitoring"},
			{Cluster: "edge-02", App: "grafana", Namespace: "monitoring", Fields: map[string]string{"adminPassword": "y"}},
		},
	}
	var out bytes.Buffer
	results, err := applyFleet(fake, desired, liveDataFor(fake), t.TempDir(), false, nil, &out)
	if err == nil {
		t.Fatalf("apply with a blocked cluster must return an error\n%s", out.String())
	}
	blocked := false
	for _, r := range results {
		if r.Kind == "cluster" && r.Name == "edge-01" && r.Action == "blocked" {
			blocked = true
		}
	}
	if !blocked {
		t.Fatalf("results = %+v, want edge-01 blocked", results)
	}
	if len(fake.settingsUpdates) != 1 || fake.settingsRefs[0] != "c2" {
		t.Fatalf("settingsUpdates refs = %v (%+v), want only c2", fake.settingsRefs, fake.settingsUpdates)
	}
	upd := fake.settingsUpdates[0]
	if upd.ClusterDomain != "prod" {
		t.Fatalf("ClusterDomain = %q, want prod", upd.ClusterDomain)
	}
	if upd.NodeAutoscaler == nil || !upd.NodeAutoscaler.Enabled || upd.NodeAutoscaler.MinWorkers != 2 || upd.NodeAutoscaler.PendingThresholdMinutes != 7 {
		t.Fatalf("autoscaler merge wrong: %+v", upd.NodeAutoscaler)
	}
	if upd.PluginConn == nil || upd.PluginConn.Conn["baseURL"] != "http://new" {
		t.Fatalf("pluginConn merge wrong: %+v", upd.PluginConn)
	}
	if len(fake.installs) != 1 || fake.installs[0].Cluster != "c2" {
		t.Fatalf("installs = %+v, want assumed upgrade on c2 only", fake.installs)
	}
	if fake.putRaw == nil {
		t.Fatalf("settings PUT not called")
	}
	na, _ := fake.putRaw["nodeAutoscaler"].(map[string]any)
	if na["enabled"] != true {
		t.Fatalf("put nodeAutoscaler = %v, want enabled=true", na)
	}
	if _, ok := fake.putRaw["server"]; !ok {
		t.Fatalf("unrelated settings section lost in PUT: %v", fake.putRaw)
	}
}

func TestApplyImportsKubeconfig(t *testing.T) {
	dir := t.TempDir()
	kc := "apiVersion: v1\nkind: Config\n"
	if err := os.WriteFile(filepath.Join(dir, "kc.yaml"), []byte(kc), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := &fakeFleetAPI{settings: &api.SettingsSubset{}}
	desired := &ascode.FleetSpec{
		Version:  1,
		Clusters: []ascode.ClusterSpec{{Name: "imported-01", Kubeconfig: "kc.yaml", Domain: "prod"}},
	}
	var out bytes.Buffer
	if _, err := applyFleet(fake, desired, liveDataFor(fake), dir, true, nil, &out); err != nil {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	if len(fake.imports) != 1 || fake.imports[0] != kc {
		t.Fatalf("imports = %q, want kubeconfig contents", fake.imports)
	}
	if len(fake.settingsUpdates) != 1 || fake.settingsUpdates[0].ClusterDomain != "prod" || fake.settingsRefs[0] != "imp1" {
		t.Fatalf("post-import domain settings = %+v refs=%v", fake.settingsUpdates, fake.settingsRefs)
	}
}

func TestApplyExistingNodesDerivesPools(t *testing.T) {
	fake := &fakeFleetAPI{settings: &api.SettingsSubset{}}
	desired := &ascode.FleetSpec{
		Version: 1,
		Clusters: []ascode.ClusterSpec{{
			Name: "bare-01",
			ExistingNodes: []ascode.ExistingNodeSpec{
				{Name: "bare-01-cp-01", IP: "10.0.0.10", Role: "control-plane"},
				{Name: "bare-01-w-01", IP: "10.0.0.11", Role: "worker"},
			},
			Provision: &ascode.ProvisionSpec{SSHUser: "root", SSHPassword: "pw"},
		}},
	}
	var out bytes.Buffer
	if _, err := applyFleet(fake, desired, liveDataFor(fake), t.TempDir(), false, nil, &out); err != nil {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	if len(fake.deploys) != 1 {
		t.Fatalf("deploys = %d, want 1", len(fake.deploys))
	}
	dep := fake.deploys[0]
	if dep.Platform != "existing" || len(dep.ExistingNodes) != 2 {
		t.Fatalf("existing deploy = platform %q nodes %d", dep.Platform, len(dep.ExistingNodes))
	}
	if dep.Cluster.ControlPlane.Count != 1 || dep.Cluster.Worker.Count != 1 {
		t.Fatalf("derived pools = cp %d w %d", dep.Cluster.ControlPlane.Count, dep.Cluster.Worker.Count)
	}
}

func TestApplyContinuesAfterDomainFailure(t *testing.T) {
	fake := &fakeFleetAPI{settings: &api.SettingsSubset{}, errCreateDomain: errors.New("boom")}
	desired := &ascode.FleetSpec{
		Version:  1,
		Domains:  []ascode.DomainSpec{{Name: "prod"}},
		Clusters: []ascode.ClusterSpec{{Name: "edge-01", Platform: "mock", Pools: &ascode.PoolsSpec{ControlPlane: ascode.PoolSpec{Count: 1}}}},
	}
	var out bytes.Buffer
	results, err := applyFleet(fake, desired, liveDataFor(fake), t.TempDir(), false, nil, &out)
	if err == nil {
		t.Fatal("expected error when a domain create fails")
	}
	var sawFailed, sawCreated bool
	for _, r := range results {
		if r.Kind == "domain" && r.Action == "failed" {
			sawFailed = true
		}
		if r.Kind == "cluster" && r.Action == "created" {
			sawCreated = true
		}
	}
	if !sawFailed || !sawCreated {
		t.Fatalf("results = %+v, want domain failed + cluster created (continue-on-error)", results)
	}
	if len(fake.deploys) != 1 {
		t.Fatalf("cluster create not attempted after domain failure: deploys=%d", len(fake.deploys))
	}
}
