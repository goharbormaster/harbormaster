package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/ascode"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

// HarborMaster-as-Code apply: client-side reconcile of
// a harbor.yaml fleet spec through the existing API/jobs. Ordering:
// domains → clusters → apps → settings. Blocked plan entries are
// reported, never attempted; nothing is ever deleted (no prune);
// failures are collected and reported in a final summary (exit 1
// when anything failed or was blocked). Secrets arrive expanded
// from ${ENV} refs by the caller (ExpandEnv) — the spec file itself
// never holds plaintext (Validate enforces that).

// fleetAPI is the slice of the API client apply needs (satisfied by
// *api.Client; faked in tests).
type fleetAPI interface {
	ListClusters() ([]model.ClusterRecord, error)
	ListDomains() ([]api.DomainSummary, error)
	GetSettingsSubset() (*api.SettingsSubset, error)
	ListClusterApps(cluster string) ([]api.InstalledApp, error)
	CreateDomain(req api.DomainCreateRequest) error
	UpdateDomain(name string, req api.DomainUpdateRequest) error
	ImportCluster(name, kubeconfig string) (model.ClusterRecord, error)
	CreateCluster(req api.DeployRequest) error
	UpdateClusterSettings(clusterRef string, req api.ClusterSettingsRequest) error
	SetBackupSchedule(clusterRef string, intervalMinutes int) error
	InstallApp(req api.InstallAppRequest) error
	GetSettingsRaw() (map[string]any, error)
	PutSettingsRaw(settings map[string]any) error
}

type applyEntry struct {
	Kind   string
	Name   string
	Action string // created | updated | unchanged | blocked | failed
	Detail string
}

type fleetApplier struct {
	client  fleetAPI
	live    *ascode.LiveData
	baseDir string // spec file dir; relative kubeconfig/values paths resolve here
	wait    bool
	watch   func(clusterName string) error // nil = never wait
	out     io.Writer

	planIdx map[string]ascode.PlanEntry
	// clusterRefs maps a desired cluster ref (lower-cased name, or
	// "id:<id>") to the server ref used for follow-up calls.
	clusterRefs map[string]string
	clusterOK   map[string]bool
	results     []applyEntry
}

func (a *fleetApplier) record(kind, name, action, detail string) {
	a.results = append(a.results, applyEntry{Kind: kind, Name: name, Action: action, Detail: detail})
	line := fmt.Sprintf("%-9s %-10s %s", action, kind, name)
	if detail != "" {
		line += " — " + detail
	}
	fmt.Fprintln(a.out, line)
}

func (a *fleetApplier) planEntry(kind, name string) (ascode.PlanEntry, bool) {
	e, ok := a.planIdx[kind+"\x00"+strings.ToLower(name)]
	return e, ok
}

// resolveLiveCluster mirrors plan identity resolution (D1): pinned
// id first, else unique name; ambiguous or mismatched pins block.
// Returns ("found", rec), ("missing", _), or ("blocked", detail).
func resolveLiveCluster(want ascode.ClusterSpec, clusters []model.ClusterRecord) (string, model.ClusterRecord, string) {
	if want.ID != "" {
		for _, rec := range clusters {
			if rec.ID == want.ID {
				if strings.EqualFold(rec.Name, want.Name) {
					return "found", rec, ""
				}
				return "blocked", model.ClusterRecord{}, fmt.Sprintf("pinned id %s belongs to cluster %q", want.ID, rec.Name)
			}
		}
		return "blocked", model.ClusterRecord{}, fmt.Sprintf("pinned id %s not found on server", want.ID)
	}
	var found *model.ClusterRecord
	count := 0
	for i := range clusters {
		if strings.EqualFold(clusters[i].Name, want.Name) {
			found = &clusters[i]
			count++
		}
	}
	switch {
	case count == 1:
		return "found", *found, ""
	case count > 1:
		return "blocked", model.ClusterRecord{}, fmt.Sprintf("name matches %d live clusters; pin id to disambiguate", count)
	default:
		return "missing", model.ClusterRecord{}, ""
	}
}

// applyFleet reconciles the (env-expanded) desired spec against the
// live snapshot the caller fetched. It returns the per-entry results
// and a non-nil error (exit code 1) when anything failed or blocked.
func applyFleet(client fleetAPI, desired *ascode.FleetSpec, live *ascode.LiveData, baseDir string, wait bool, watch func(string) error, out io.Writer) ([]applyEntry, error) {
	a := &fleetApplier{
		client:      client,
		live:        live,
		baseDir:     baseDir,
		wait:        wait,
		watch:       watch,
		out:         out,
		planIdx:     map[string]ascode.PlanEntry{},
		clusterRefs: map[string]string{},
		clusterOK:   map[string]bool{},
	}
	plan := ascode.Plan(desired, ascode.BuildExport(*live))
	for _, e := range plan.Entries {
		a.planIdx[e.Kind+"\x00"+strings.ToLower(e.Name)] = e
	}

	a.applyDomains(desired)
	a.applyClusters(desired)
	a.applyApps(desired)
	a.applySettings(desired)

	var created, updated, unchanged, blocked, failed int
	for _, r := range a.results {
		switch r.Action {
		case "created":
			created++
		case "updated":
			updated++
		case "unchanged":
			unchanged++
		case "blocked":
			blocked++
		case "failed":
			failed++
		}
	}
	fmt.Fprintf(out, "apply summary: %d created, %d updated, %d unchanged, %d blocked, %d failed\n",
		created, updated, unchanged, blocked, failed)
	if blocked > 0 || failed > 0 {
		return a.results, &exitError{code: 1}
	}
	return a.results, nil
}

func (a *fleetApplier) applyDomains(desired *ascode.FleetSpec) {
	for _, d := range desired.Domains {
		entry, _ := a.planEntry("domain", d.Name)
		switch entry.Action {
		case ascode.ActionCreate:
			err := a.client.CreateDomain(api.DomainCreateRequest{
				Name: d.Name, Description: d.Description,
				Users: d.Users, Groups: d.Groups, LocalGroups: d.LocalGroups,
			})
			if err != nil {
				a.record("domain", d.Name, "failed", err.Error())
			} else {
				a.record("domain", d.Name, "created", "")
			}
		case ascode.ActionUpdate:
			desc := d.Description
			users := append([]string(nil), d.Users...)
			groups := append([]string(nil), d.Groups...)
			local := append([]string(nil), d.LocalGroups...)
			err := a.client.UpdateDomain(d.Name, api.DomainUpdateRequest{
				Description: &desc, Users: &users, Groups: &groups, LocalGroups: &local,
			})
			if err != nil {
				a.record("domain", d.Name, "failed", err.Error())
			} else {
				a.record("domain", d.Name, "updated", entry.Detail)
			}
		case ascode.ActionBlocked:
			a.record("domain", d.Name, "blocked", entry.Detail)
		default: // noop / removed-from-file
			a.record("domain", d.Name, "unchanged", "")
		}
	}
}

func (a *fleetApplier) registerCluster(want ascode.ClusterSpec, ref string, ok bool) {
	key := strings.ToLower(want.Name)
	a.clusterRefs[key] = ref
	a.clusterOK[key] = ok
	if want.ID != "" {
		a.clusterRefs["id:"+want.ID] = ref
		a.clusterOK["id:"+want.ID] = ok
	}
}

func (a *fleetApplier) applyClusters(desired *ascode.FleetSpec) {
	for _, want := range desired.Clusters {
		entry, _ := a.planEntry("cluster", want.Name)
		state, liveRec, _ := resolveLiveCluster(want, a.live.Clusters)
		switch {
		case entry.Action == ascode.ActionBlocked || state == "blocked":
			detail := entry.Detail
			if detail == "" {
				_, _, detail = resolveLiveCluster(want, a.live.Clusters)
			}
			a.registerCluster(want, "", false)
			a.record("cluster", want.Name, "blocked", detail)
		case entry.Action == ascode.ActionCreate || state == "missing":
			a.createCluster(want)
		case entry.Action == ascode.ActionUpdate:
			a.updateCluster(want, liveRec, entry.Detail)
		default: // noop
			a.registerCluster(want, liveRec.ID, true)
			a.record("cluster", want.Name, "unchanged", "")
		}
	}
}

func (a *fleetApplier) createCluster(want ascode.ClusterSpec) {
	fail := func(err error) {
		a.registerCluster(want, "", false)
		a.record("cluster", want.Name, "failed", err.Error())
	}
	if strings.TrimSpace(want.Kubeconfig) != "" {
		path := resolveRunnerPath(a.baseDir, want.Kubeconfig)
		data, err := os.ReadFile(path)
		if err != nil {
			fail(fmt.Errorf("read kubeconfig %q: %w", want.Kubeconfig, err))
			return
		}
		rec, err := a.client.ImportCluster(want.Name, string(data))
		if err != nil {
			fail(err)
			return
		}
		ref := rec.ID
		if ref == "" {
			ref = want.Name
		}
		a.registerCluster(want, ref, true)
		a.record("cluster", want.Name, "created", "imported via kubeconfig")
		if want.Domain != "" && !strings.EqualFold(want.Domain, "external") {
			if err := a.client.UpdateClusterSettings(ref, api.ClusterSettingsRequest{ClusterDomain: want.Domain}); err != nil {
				a.record("cluster", want.Name, "failed", "set domain: "+err.Error())
				a.clusterOK[strings.ToLower(want.Name)] = false
			}
		}
		if b := want.Backup; b != nil && b.IntervalMinutes > 0 {
			if err := a.client.SetBackupSchedule(ref, b.IntervalMinutes); err != nil {
				a.record("cluster", want.Name, "failed", "set backup schedule: "+err.Error())
				a.clusterOK[strings.ToLower(want.Name)] = false
			}
		}
		return
	}

	isExisting := len(want.ExistingNodes) > 0
	if !isExisting && want.Pools == nil {
		fail(fmt.Errorf("pools are required to create cluster %q from spec", want.Name))
		return
	}
	cfg := buildClusterConfig(want)
	cfg.ApplyDefaults()
	req := api.DeployRequest{
		Platform:   want.Platform,
		PluginConn: model.PluginConfig{Conn: want.Conn, Additional: want.Additional},
		Cluster:    cfg,
	}
	if isExisting {
		req.Platform = "existing"
		for _, n := range want.ExistingNodes {
			req.ExistingNodes = append(req.ExistingNodes, model.Node{Name: n.Name, IP: n.IP, Role: model.NodeRole(n.Role), SSHUser: n.SSHUser, SSHPassword: n.SSHPassword, SSHKey: n.SSHKey})
		}
	}
	if err := a.client.CreateCluster(req); err != nil {
		fail(err)
		return
	}
	a.registerCluster(want, want.Name, true)
	if b := want.Backup; b != nil && b.IntervalMinutes > 0 {
		if err := a.client.SetBackupSchedule(want.Name, b.IntervalMinutes); err != nil {
			a.clusterOK[strings.ToLower(want.Name)] = false
			a.record("cluster", want.Name, "failed", "set backup schedule: "+err.Error())
			return
		}
	}
	detail := "deploy started"
	if a.wait && a.watch != nil {
		if err := a.watch(want.Name); err != nil {
			a.clusterOK[strings.ToLower(want.Name)] = false
			a.record("cluster", want.Name, "failed", err.Error())
			return
		}
		detail = "created"
	}
	a.record("cluster", want.Name, "created", detail)
}

func buildClusterConfig(want ascode.ClusterSpec) model.ClusterConfig {
	domain := strings.TrimSpace(want.Domain)
	if domain == "" {
		domain = "external"
	}
	cfg := model.ClusterConfig{
		ClusterName:   want.Name,
		ClusterDomain: domain,
	}
	if want.Pools != nil {
		cfg.ControlPlane = poolConfig(model.NodeRoleControlPlane, want.Pools.ControlPlane)
		cfg.Worker = poolConfig(model.NodeRoleWorker, want.Pools.Worker)
		cfg.LB = poolConfig(model.NodeRoleLB, want.Pools.LB)
	} else if len(want.ExistingNodes) > 0 {
		// Derive pool counts from the existing-node roles so
		// server-side provisioning validation (CP >= 1) passes.
		for _, n := range want.ExistingNodes {
			switch model.NodeRole(strings.ToLower(n.Role)) {
			case model.NodeRoleControlPlane, "cp":
				cfg.ControlPlane.Count++
				cfg.ControlPlane.Role = model.NodeRoleControlPlane
			case model.NodeRoleLB:
				cfg.LB.Count++
				cfg.LB.Role = model.NodeRoleLB
			default:
				cfg.Worker.Count++
				cfg.Worker.Role = model.NodeRoleWorker
			}
		}
	}
	if p := want.Provision; p != nil {
		cfg.Provision = model.ClusterProvisionConfig{
			KubernetesVersion: p.KubernetesVersion,
			CNI:               p.CNI,
			CNIManifest:       p.CNIManifest,
			CRI:               p.CRI,
			CRIFields:         copyStringMap(p.CRIFields),
			CSI:               p.CSI,
			CSIFields:         copyStringMap(p.CSIFields),
			CSIValues:         p.CSIValues,
			GPU:               p.GPU,
			GPUFields:         copyStringMap(p.GPUFields),
			GPUValues:         p.GPUValues,
			ControlVIP:        p.ControlVIP,
			PodCIDR:           p.PodCIDR,
			NetInterface:      p.NetInterface,
			KubeVIPImage:      p.KubeVIPImage,
			SSHConfig: ssh.SSHConfig{
				SSHUser:         p.SSHUser,
				SSHPassword:     p.SSHPassword,
				SSHKey:          p.SSHKey,
				InsecureHostKey: p.InsecureHostKey,
			},
		}
	}
	if na := want.NodeAutoscaler; na != nil {
		cfg.NodeAutoscaler = autoscalerConfig(*na)
	}
	if o := want.OIDC; o != nil {
		cfg.OIDC = model.ClusterOIDCConfig{
			Enabled:        o.Enabled,
			IssuerURL:      o.IssuerURL,
			ClientID:       o.ClientID,
			UsernameClaim:  o.UsernameClaim,
			GroupsClaim:    o.GroupsClaim,
			ProviderAppID:  o.ProviderAppID,
			ProviderFields: copyStringMap(o.ProviderFields),
		}
	}
	if w := want.WebhookAuth; w != nil {
		cfg.WebhookAuth = model.ClusterWebhookConfig{
			Enabled:               w.Enabled,
			URL:                   w.URL,
			InsecureSkipTLSVerify: w.InsecureSkipTLSVerify,
		}
	}
	return cfg
}

func poolConfig(role model.NodeRole, p ascode.PoolSpec) model.NodePoolConfig {
	return model.NodePoolConfig{
		Role:     role,
		Count:    p.Count,
		VMConfig: model.CreateVMArgs{CPU: p.CPU, RAM: p.RAM, GPU: p.GPU},
	}
}

func autoscalerConfig(s ascode.AutoscalerSpec) model.NodeAutoscalerConfig {
	return model.NodeAutoscalerConfig{
		Enabled:                     s.Enabled,
		MinWorkers:                  s.MinWorkers,
		MaxWorkers:                  s.MaxWorkers,
		ScaleDownEnabled:            s.ScaleDownEnabled,
		PendingThresholdMinutes:     s.PendingThresholdMinutes,
		CooldownMinutes:             s.CooldownMinutes,
		ScaleUpUtilizationPercent:   s.ScaleUpUtilizationPercent,
		ScaleDownUtilizationPercent: s.ScaleDownUtilizationPercent,
	}
}

func (a *fleetApplier) updateCluster(want ascode.ClusterSpec, liveRec model.ClusterRecord, detail string) {
	req := api.ClusterSettingsRequest{ApplyNow: false}
	if want.Domain != "" && want.Domain != liveRec.Domain {
		req.ClusterDomain = want.Domain
	}
	liveProv := liveRec.Config.Provision
	if p := want.Provision; p != nil {
		if p.KubernetesVersion != "" && p.KubernetesVersion != liveProv.KubernetesVersion {
			req.KubernetesVersion = p.KubernetesVersion
		}
		if p.CNI != "" && p.CNI != liveProv.CNI {
			req.CNI = p.CNI
		}
		if p.CNIManifest != "" && p.CNIManifest != liveProv.CNIManifest {
			v := p.CNIManifest
			req.CNIManifest = &v
		}
		if p.CRI != "" && p.CRI != liveProv.CRI {
			req.CRI = p.CRI
		}
		if len(p.CRIFields) > 0 && !stringMapsSubsetEqual(p.CRIFields, liveProv.CRIFields) {
			merged := copyStringMapNonNil(liveProv.CRIFields)
			for k, v := range p.CRIFields {
				merged[k] = v
			}
			req.CRIFields = &merged
		}
		if p.GPU != "" && p.GPU != liveProv.GPU {
			v := p.GPU
			req.GPU = &v
		}
		if len(p.GPUFields) > 0 && !stringMapsSubsetEqual(p.GPUFields, liveProv.GPUFields) {
			merged := copyStringMapNonNil(liveProv.GPUFields)
			for k, v := range p.GPUFields {
				merged[k] = v
			}
			req.GPUFields = &merged
		}
		if p.GPUValues != "" && p.GPUValues != liveProv.GPUValues {
			v := p.GPUValues
			req.GPUValues = &v
		}
		if p.CSI != "" && p.CSI != liveProv.CSI {
			v := p.CSI
			req.CSI = &v
		}
		if len(p.CSIFields) > 0 && !stringMapsSubsetEqual(p.CSIFields, liveProv.CSIFields) {
			merged := copyStringMapNonNil(liveProv.CSIFields)
			for k, v := range p.CSIFields {
				merged[k] = v
			}
			req.CSIFields = &merged
		}
		if p.CSIValues != "" && p.CSIValues != liveProv.CSIValues {
			v := p.CSIValues
			req.CSIValues = &v
		}
		if p.ControlVIP != "" && p.ControlVIP != liveProv.ControlVIP {
			req.ControlVIP = p.ControlVIP
		}
		if p.PodCIDR != "" && p.PodCIDR != liveProv.PodCIDR {
			req.PodCIDR = p.PodCIDR
		}
		if p.NetInterface != "" && p.NetInterface != liveProv.NetInterface {
			req.NetInterface = p.NetInterface
		}
		if p.SSHUser != "" {
			req.SSHUser = p.SSHUser
		}
		if p.SSHPassword != "" {
			req.SSHPassword = p.SSHPassword
		}
		if p.SSHKey != "" {
			req.SSHKey = p.SSHKey
		}
		if p.InsecureHostKey {
			v := true
			req.InsecureHostKey = &v
		}
	}
	if na := want.NodeAutoscaler; na != nil {
		merged := liveRec.Config.NodeAutoscaler
		merged.Enabled = na.Enabled
		merged.ScaleDownEnabled = na.ScaleDownEnabled
		if na.MinWorkers != 0 {
			merged.MinWorkers = na.MinWorkers
		}
		if na.MaxWorkers != 0 {
			merged.MaxWorkers = na.MaxWorkers
		}
		if na.PendingThresholdMinutes != 0 {
			merged.PendingThresholdMinutes = na.PendingThresholdMinutes
		}
		if na.CooldownMinutes != 0 {
			merged.CooldownMinutes = na.CooldownMinutes
		}
		if na.ScaleUpUtilizationPercent != 0 {
			merged.ScaleUpUtilizationPercent = na.ScaleUpUtilizationPercent
		}
		if na.ScaleDownUtilizationPercent != 0 {
			merged.ScaleDownUtilizationPercent = na.ScaleDownUtilizationPercent
		}
		if merged != liveRec.Config.NodeAutoscaler {
			req.NodeAutoscaler = &merged
		}
	}
	if o := want.OIDC; o != nil {
		merged := liveRec.Config.OIDC
		merged.Enabled = o.Enabled
		if o.IssuerURL != "" {
			merged.IssuerURL = o.IssuerURL
		}
		if o.ClientID != "" {
			merged.ClientID = o.ClientID
		}
		if o.UsernameClaim != "" {
			merged.UsernameClaim = o.UsernameClaim
		}
		if o.GroupsClaim != "" {
			merged.GroupsClaim = o.GroupsClaim
		}
		if o.ProviderAppID != "" {
			merged.ProviderAppID = o.ProviderAppID
		}
		// ProviderFields merge server-side over the stored record
		// (sentinel/omitted secrets preserved), so send the spec subset.
		merged.ProviderFields = copyStringMap(o.ProviderFields)
		req.OIDC = &merged
	}
	if w := want.WebhookAuth; w != nil {
		merged := liveRec.Config.WebhookAuth
		merged.Enabled = w.Enabled
		if w.URL != "" {
			merged.URL = w.URL
		}
		merged.InsecureSkipTLSVerify = w.InsecureSkipTLSVerify
		req.WebhookAuth = &merged
	}
	if len(want.Conn) > 0 || len(want.Additional) > 0 {
		// Live records arrive redacted (secret keys dropped); the
		// server restores stored secrets for absent secret keys,
		// and non-secret keys are authoritative — so send the full
		// merged map (live non-secret keys overlaid with the spec).
		mergedConn := copyStringMapNonNil(liveRec.PluginConn.Conn)
		for k, v := range want.Conn {
			mergedConn[k] = v
		}
		mergedAdd := copyStringMapNonNil(liveRec.PluginConn.Additional)
		for k, v := range want.Additional {
			mergedAdd[k] = v
		}
		req.PluginConn = &model.PluginConfig{Conn: mergedConn, Additional: mergedAdd}
	}

	ref := liveRec.ID
	if ref == "" {
		ref = want.Name
	}
	a.registerCluster(want, ref, true)
	if err := a.client.UpdateClusterSettings(ref, req); err != nil {
		a.clusterOK[strings.ToLower(want.Name)] = false
		a.record("cluster", want.Name, "failed", err.Error())
		return
	}
	if b := want.Backup; b != nil && b.IntervalMinutes != liveRec.BackupIntervalMinutes {
		if err := a.client.SetBackupSchedule(ref, b.IntervalMinutes); err != nil {
			a.clusterOK[strings.ToLower(want.Name)] = false
			a.record("cluster", want.Name, "failed", "set backup schedule: "+err.Error())
			return
		}
	}
	a.record("cluster", want.Name, "updated", detail)
}

func (a *fleetApplier) applyApps(desired *ascode.FleetSpec) {
	for _, app := range desired.Apps {
		release := app.Release
		if release == "" {
			release = app.App
		}
		name := app.Cluster + "/" + app.Namespace + "/" + release
		entry, _ := a.planEntry("app", name)
		refKey := strings.ToLower(app.Cluster)
		if !a.clusterOK[refKey] && !a.clusterOK["id:"+app.Cluster] {
			a.record("app", name, "blocked", "cluster reference does not resolve to a usable cluster")
			continue
		}
		ref := a.clusterRefs[refKey]
		if ref == "" {
			ref = a.clusterRefs["id:"+app.Cluster]
		}
		if ref == "" {
			ref = app.Cluster
		}
		switch entry.Action {
		case ascode.ActionBlocked:
			// Plan blocks apps whose cluster did not exist live at
			// plan time; when this apply just created (or confirmed)
			// that cluster, the block no longer applies — install.
			if a.clusterOK[refKey] || a.clusterOK["id:"+app.Cluster] {
				a.installApp(app, ref, name, "created")
			} else {
				a.record("app", name, "blocked", entry.Detail)
			}
		case ascode.ActionCreate:
			a.installApp(app, ref, name, "created")
		case ascode.ActionNoop:
			if app.Values != "" || len(app.Fields) > 0 {
				// D6: installed-apps inventory exposes no values,
				// so presence + declared values/fields is an
				// assumed update via the idempotent install path.
				a.installApp(app, ref, name, "updated (assumed: values/fields differ from inventory)")
			} else {
				a.record("app", name, "unchanged", "")
			}
		default: // update (not produced by plan for apps)
			a.installApp(app, ref, name, "updated")
		}
	}
}

func (a *fleetApplier) installApp(app ascode.AppSpec, clusterRef, name, action string) {
	valuesYAML := ""
	if app.Values != "" {
		data, err := os.ReadFile(resolveRunnerPath(a.baseDir, app.Values))
		if err != nil {
			a.record("app", name, "failed", fmt.Sprintf("read values %q: %v", app.Values, err))
			return
		}
		valuesYAML = string(data)
	}
	release := app.Release
	if release == "" {
		release = app.App
	}
	err := a.client.InstallApp(api.InstallAppRequest{
		AppID:      app.App,
		Cluster:    clusterRef,
		Namespace:  app.Namespace,
		Release:    release,
		ValuesYAML: valuesYAML,
		Fields:     copyStringMap(app.Fields),
	})
	if err != nil {
		a.record("app", name, "failed", err.Error())
		return
	}
	a.record("app", name, action, "")
}

func (a *fleetApplier) applySettings(desired *ascode.FleetSpec) {
	s := desired.Settings
	if s == nil {
		return
	}
	// Only sections the plan flagged update are written.
	pending := map[string]bool{}
	var pendingOrder []string
	for _, section := range []string{"nodeAutoscaler", "appRepositories", "updates", "pluto", "trivy"} {
		if e, ok := a.planEntry("settings", section); ok && e.Action == ascode.ActionUpdate {
			pending[section] = true
			pendingOrder = append(pendingOrder, section)
		}
	}
	if len(pending) == 0 {
		return
	}
	failAll := func(err error) {
		for _, section := range pendingOrder {
			a.record("settings", section, "failed", err.Error())
		}
	}
	raw, err := a.client.GetSettingsRaw()
	if err != nil {
		failAll(fmt.Errorf("get settings: %w", err))
		return
	}
	if pending["nodeAutoscaler"] && s.NodeAutoscaler != nil {
		na := s.NodeAutoscaler
		raw["nodeAutoscaler"] = map[string]any{
			"enabled":                     na.Enabled,
			"scaleDownEnabled":            na.ScaleDownEnabled,
			"pendingThresholdMinutes":     na.PendingThresholdMinutes,
			"cooldownMinutes":             na.CooldownMinutes,
			"scaleUpUtilizationPercent":   na.ScaleUpUtilizationPercent,
			"scaleDownUtilizationPercent": na.ScaleDownUtilizationPercent,
		}
	}
	if pending["appRepositories"] && s.AppRepositories != nil {
		repos := make([]any, 0, len(s.AppRepositories))
		for _, r := range s.AppRepositories {
			repos = append(repos, map[string]any{
				"name": r.Name, "source": r.Source, "path": r.Path, "branch": r.Branch,
			})
		}
		raw["appRepositories"] = repos
	}
	if pending["updates"] && s.Updates != nil {
		raw["updates"] = map[string]any{"checkIntervalMinutes": s.Updates.CheckIntervalMinutes}
	}
	if pending["pluto"] && s.Pluto != nil {
		raw["pluto"] = map[string]any{"binPath": s.Pluto.BinPath, "allowDownload": s.Pluto.AllowDownload}
	}
	if pending["trivy"] && s.Trivy != nil {
		raw["trivy"] = map[string]any{"binPath": s.Trivy.BinPath, "allowDownload": s.Trivy.AllowDownload}
	}
	if err := a.client.PutSettingsRaw(raw); err != nil {
		failAll(err)
		return
	}
	for _, section := range pendingOrder {
		a.record("settings", section, "updated", "")
	}
}

func resolveRunnerPath(baseDir, p string) string {
	if filepath.IsAbs(p) || baseDir == "" {
		return p
	}
	return filepath.Join(baseDir, p)
}

func copyStringMapNonNil(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func stringMapsSubsetEqual(want, live map[string]string) bool {
	for k, v := range want {
		if lv, ok := live[k]; !ok || lv != v {
			return false
		}
	}
	return true
}
