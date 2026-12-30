package ascode

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/goharbormaster/harbormaster/pkg/plugins"
)

// Plan actions.
const (
	ActionCreate  = "create"
	ActionUpdate  = "update"
	ActionNoop    = "noop"
	ActionBlocked = "blocked"
	ActionRemoved = "removed-from-file"
)

// PlanEntry is one classified object in a plan.
type PlanEntry struct {
	Kind   string `json:"kind"` // cluster | domain | app | settings
	Name   string `json:"name"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

// PlanResult is the full diff between desired and live specs.
type PlanResult struct {
	Entries []PlanEntry `json:"entries"`
	Drift   bool        `json:"drift"`
}

// Plan diffs desired (env-expanded) against live (exported) state.
// Secret values are normalized to ${ENV} refs on both sides before
// comparison, so secret rotation is invisible to plan by design.
// Only fields present in the desired spec are compared (subset
// semantics for provision/settings-like fields).
func Plan(desired, live *FleetSpec) PlanResult {
	d := cloneSpec(desired)
	l := cloneSpec(live)
	redactSpecSecrets(d)
	Normalize(d)
	Normalize(l)

	var entries []PlanEntry
	add := func(kind, name, action, detail string) {
		entries = append(entries, PlanEntry{Kind: kind, Name: name, Action: action, Detail: detail})
	}

	matchedLiveClusters := map[string]bool{}    // live ID -> matched
	matchedDesiredClusters := map[string]bool{} // desired cluster ref (lower name or "id:<id>") -> matched a live cluster

	liveByID := map[string]*ClusterSpec{}
	liveByName := map[string][]*ClusterSpec{}
	for i := range l.Clusters {
		c := &l.Clusters[i]
		liveByID[c.ID] = c
		liveByName[strings.ToLower(c.Name)] = append(liveByName[strings.ToLower(c.Name)], c)
	}

	for i := range d.Clusters {
		want := &d.Clusters[i]
		var found *ClusterSpec
		if want.ID != "" {
			found = liveByID[want.ID]
			if found == nil {
				// ID pin does not resolve: by-name fallback is unsafe
				// (could bind the wrong record), so block.
				add("cluster", want.Name, ActionBlocked, fmt.Sprintf("pinned id %s not found on server", want.ID))
				continue
			}
			if !strings.EqualFold(found.Name, want.Name) {
				add("cluster", want.Name, ActionBlocked, fmt.Sprintf("pinned id %s belongs to cluster %q", want.ID, found.Name))
				continue
			}
		} else if candidates := liveByName[strings.ToLower(want.Name)]; len(candidates) == 1 {
			found = candidates[0]
		} else if len(candidates) > 1 {
			add("cluster", want.Name, ActionBlocked, fmt.Sprintf("name matches %d live clusters; pin id to disambiguate", len(candidates)))
			continue
		}
		if found == nil {
			add("cluster", want.Name, ActionCreate, "not found on server")
			continue
		}
		matchedLiveClusters[found.ID] = true
		matchedDesiredClusters[strings.ToLower(want.Name)] = true
		if want.ID != "" {
			matchedDesiredClusters["id:"+want.ID] = true
		}
		blocked, updates := clusterDiffs(want, found)
		switch {
		case len(blocked) > 0:
			add("cluster", want.Name, ActionBlocked, strings.Join(blocked, "; "))
		case len(updates) > 0:
			add("cluster", want.Name, ActionUpdate, strings.Join(updates, "; "))
		default:
			add("cluster", want.Name, ActionNoop, "")
		}
	}
	for i := range l.Clusters {
		live := &l.Clusters[i]
		if !matchedLiveClusters[live.ID] {
			add("cluster", live.Name, ActionRemoved, "removed from file, still running (never deleted by plan/apply)")
		}
	}

	// Domains.
	liveDomains := map[string]*DomainSpec{}
	for i := range l.Domains {
		liveDomains[strings.ToLower(l.Domains[i].Name)] = &l.Domains[i]
	}
	matchedDomains := map[string]bool{}
	for _, want := range d.Domains {
		key := strings.ToLower(want.Name)
		found := liveDomains[key]
		if found == nil {
			add("domain", want.Name, ActionCreate, "not found on server")
			continue
		}
		matchedDomains[key] = true
		var diffs []string
		if found.Description != want.Description {
			diffs = append(diffs, "description differs")
		}
		if !equalStrings(found.Users, want.Users) {
			diffs = append(diffs, "users differ")
		}
		if !equalStrings(found.Groups, want.Groups) {
			diffs = append(diffs, "groups differ")
		}
		if !equalStrings(found.LocalGroups, want.LocalGroups) {
			diffs = append(diffs, "localGroups differ")
		}
		if len(diffs) > 0 {
			add("domain", want.Name, ActionUpdate, strings.Join(diffs, "; "))
		} else {
			add("domain", want.Name, ActionNoop, "")
		}
	}
	for _, liveDomain := range l.Domains {
		if !matchedDomains[strings.ToLower(liveDomain.Name)] {
			add("domain", liveDomain.Name, ActionRemoved, "removed from file, still present on server")
		}
	}

	// Apps (presence-based).
	liveApps := map[string]*AppSpec{}
	for i := range l.Apps {
		a := &l.Apps[i]
		liveApps[appMatchKey(a)] = a
	}
	matchedApps := map[string]bool{}
	for _, want := range d.Apps {
		name := want.Cluster + "/" + want.Namespace + "/" + appKey(want)
		// Resolve the desired cluster ref to the live cluster's ref form
		// (export uses the cluster name, or its ID when names duplicate).
		candidates := appMatchKeyFor(want, d, liveByID)
		matchedKey := ""
		for _, k := range candidates {
			if _, ok := liveApps[k]; ok {
				matchedKey = k
				break
			}
		}
		if matchedKey != "" {
			matchedApps[matchedKey] = true
			add("app", name, ActionNoop, "")
		} else if clusterRefResolves(want, matchedDesiredClusters) {
			add("app", name, ActionCreate, "not installed on cluster")
		} else {
			add("app", name, ActionBlocked, "cluster reference does not resolve to a live cluster")
		}
	}
	for key, a := range liveApps {
		if !matchedApps[key] {
			add("app", a.Cluster+"/"+a.Namespace+"/"+appKey(*a), ActionRemoved, "installed but not in file (never uninstalled by plan/apply)")
		}
	}

	// Settings subset (per-section entries; absent desired section = skip).
	if d.Settings != nil {
		liveSettings := l.Settings
		if d.Settings.NodeAutoscaler != nil {
			liveNA := (*GlobalAutoscalerSpec)(nil)
			if liveSettings != nil {
				liveNA = liveSettings.NodeAutoscaler
			}
			if liveNA == nil || *liveNA != *d.Settings.NodeAutoscaler {
				add("settings", "nodeAutoscaler", ActionUpdate, "global autoscaler defaults differ")
			} else {
				add("settings", "nodeAutoscaler", ActionNoop, "")
			}
		}
		if d.Settings.AppRepositories != nil {
			var liveRepos []AppRepositorySpec
			if liveSettings != nil {
				liveRepos = liveSettings.AppRepositories
			}
			if !reflect.DeepEqual(liveRepos, d.Settings.AppRepositories) {
				add("settings", "appRepositories", ActionUpdate, "app repositories differ")
			} else {
				add("settings", "appRepositories", ActionNoop, "")
			}
		}
		if d.Settings.Updates != nil {
			var liveUpdates *UpdatesSpec
			if liveSettings != nil {
				liveUpdates = liveSettings.Updates
			}
			if liveUpdates == nil || *liveUpdates != *d.Settings.Updates {
				add("settings", "updates", ActionUpdate, "update-check interval differs")
			} else {
				add("settings", "updates", ActionNoop, "")
			}
		}
		if d.Settings.Pluto != nil {
			var livePluto *ToolSpec
			if liveSettings != nil {
				livePluto = liveSettings.Pluto
			}
			if livePluto == nil || *livePluto != *d.Settings.Pluto {
				add("settings", "pluto", ActionUpdate, "pluto settings differ")
			} else {
				add("settings", "pluto", ActionNoop, "")
			}
		}
		if d.Settings.Trivy != nil {
			var liveTrivy *ToolSpec
			if liveSettings != nil {
				liveTrivy = liveSettings.Trivy
			}
			if liveTrivy == nil || *liveTrivy != *d.Settings.Trivy {
				add("settings", "trivy", ActionUpdate, "trivy settings differ")
			} else {
				add("settings", "trivy", ActionNoop, "")
			}
		}
	}

	drift := false
	for _, e := range entries {
		if e.Action != ActionNoop {
			drift = true
			break
		}
	}
	return PlanResult{Entries: entries, Drift: drift}
}

func cloneSpec(spec *FleetSpec) *FleetSpec {
	if spec == nil {
		return &FleetSpec{Version: 1}
	}
	data, err := Marshal(spec)
	if err != nil {
		return &FleetSpec{Version: 1}
	}
	out, err := LoadSpec(data)
	if err != nil {
		return &FleetSpec{Version: 1}
	}
	return out
}

func redactSpecSecrets(spec *FleetSpec) {
	if spec == nil {
		return
	}
	for i := range spec.Clusters {
		c := &spec.Clusters[i]
		c.Conn = RedactSecrets(c.Conn)
		c.Additional = RedactSecrets(c.Additional)
		if c.OIDC != nil {
			c.OIDC.ProviderFields = RedactSecrets(c.OIDC.ProviderFields)
		}
	}
	for i := range spec.Apps {
		spec.Apps[i].Fields = RedactSecrets(spec.Apps[i].Fields)
	}
	if spec.Settings != nil {
		for i := range spec.Settings.AppRepositories {
			spec.Settings.AppRepositories[i].Source = RedactURLPassword(spec.Settings.AppRepositories[i].Source)
		}
	}
}

func normalizeRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "cp":
		return "control-plane"
	case "":
		return "worker"
	default:
		return strings.ToLower(strings.TrimSpace(role))
	}
}

func clusterDiffs(want, live *ClusterSpec) (blocked []string, updates []string) {
	// Structural (blocked) differences.
	if want.Platform != "" && !strings.EqualFold(want.Platform, live.Platform) {
		blocked = append(blocked, fmt.Sprintf("platform %s -> %s", live.Platform, want.Platform))
	}
	if len(want.ExistingNodes) > 0 {
		if live.Platform != "existing" {
			blocked = append(blocked, "existingNodes set but live cluster is not on existing nodes")
		} else if !existingNodesEqual(want.ExistingNodes, live.ExistingNodes) {
			blocked = append(blocked, "existingNodes differ")
		}
	}
	if strings.TrimSpace(want.Kubeconfig) != "" && live.Platform != "external" {
		blocked = append(blocked, "kubeconfig source differs from live cluster")
	}
	if want.Pools != nil {
		if live.Pools != nil {
			if want.Pools.ControlPlane.Count != live.Pools.ControlPlane.Count ||
				want.Pools.Worker.Count != live.Pools.Worker.Count ||
				want.Pools.LB.Count != live.Pools.LB.Count {
				blocked = append(blocked, "pool counts differ")
			}
			if poolSizeDiffers(want.Pools.ControlPlane, live.Pools.ControlPlane) ||
				poolSizeDiffers(want.Pools.Worker, live.Pools.Worker) ||
				poolSizeDiffers(want.Pools.LB, live.Pools.LB) {
				blocked = append(blocked, "pool cpu/ram/gpu differ")
			}
		}
	}

	// Settings-like (update) differences.
	if want.Domain != "" && want.Domain != live.Domain {
		updates = append(updates, "domain differs")
	}
	if mapDiffers(want.Conn, live.Conn) {
		updates = append(updates, "conn differs")
	}
	if mapDiffers(want.Additional, live.Additional) {
		updates = append(updates, "additional differs")
	}
	if want.Provision != nil && live.Provision != nil {
		w, l := want.Provision, live.Provision
		for _, f := range []struct{ name, wv, lv string }{
			{"kubernetesVersion", w.KubernetesVersion, l.KubernetesVersion},
			{"cni", w.CNI, l.CNI},
			{"cniManifest", w.CNIManifest, l.CNIManifest},
			{"cri", w.CRI, l.CRI},
			{"csi", w.CSI, l.CSI},
			{"csiValues", w.CSIValues, l.CSIValues},
			{"gpu", w.GPU, l.GPU},
			{"gpuValues", w.GPUValues, l.GPUValues},
			{"controlVIP", w.ControlVIP, l.ControlVIP},
			{"podCIDR", w.PodCIDR, l.PodCIDR},
			{"netInterface", w.NetInterface, l.NetInterface},
			{"kubeVIPImage", w.KubeVIPImage, l.KubeVIPImage},
		} {
			if f.wv != "" && f.wv != f.lv {
				updates = append(updates, f.name+" differs")
			}
		}
		if mapDiffers(w.CRIFields, l.CRIFields) {
			updates = append(updates, "provision.criFields differ")
		}
		if mapDiffers(w.CSIFields, l.CSIFields) {
			updates = append(updates, "provision.csiFields differ")
		}
		if mapDiffers(w.GPUFields, l.GPUFields) {
			updates = append(updates, "provision.gpuFields differ")
		}
	}
	if want.NodeAutoscaler != nil && live.NodeAutoscaler != nil {
		w, l := want.NodeAutoscaler, live.NodeAutoscaler
		if w.Enabled != l.Enabled || w.ScaleDownEnabled != l.ScaleDownEnabled ||
			(w.MinWorkers != 0 && w.MinWorkers != l.MinWorkers) ||
			(w.MaxWorkers != 0 && w.MaxWorkers != l.MaxWorkers) ||
			(w.PendingThresholdMinutes != 0 && w.PendingThresholdMinutes != l.PendingThresholdMinutes) ||
			(w.CooldownMinutes != 0 && w.CooldownMinutes != l.CooldownMinutes) ||
			(w.ScaleUpUtilizationPercent != 0 && w.ScaleUpUtilizationPercent != l.ScaleUpUtilizationPercent) ||
			(w.ScaleDownUtilizationPercent != 0 && w.ScaleDownUtilizationPercent != l.ScaleDownUtilizationPercent) {
			updates = append(updates, "nodeAutoscaler differs")
		}
	}
	if want.OIDC != nil && live.OIDC != nil {
		w, l := want.OIDC, live.OIDC
		if w.Enabled != l.Enabled ||
			(w.IssuerURL != "" && w.IssuerURL != l.IssuerURL) ||
			(w.ClientID != "" && w.ClientID != l.ClientID) ||
			(w.UsernameClaim != "" && w.UsernameClaim != l.UsernameClaim) ||
			(w.GroupsClaim != "" && w.GroupsClaim != l.GroupsClaim) ||
			(w.ProviderAppID != "" && w.ProviderAppID != l.ProviderAppID) {
			updates = append(updates, "oidc differs")
		}
		if mapDiffers(w.ProviderFields, l.ProviderFields) {
			updates = append(updates, "oidc.providerFields differ")
		}
	}
	if want.WebhookAuth != nil && live.WebhookAuth != nil {
		w, l := want.WebhookAuth, live.WebhookAuth
		if w.Enabled != l.Enabled || (w.URL != "" && w.URL != l.URL) || w.InsecureSkipTLSVerify != l.InsecureSkipTLSVerify {
			updates = append(updates, "webhookAuth differs")
		}
	}
	if want.Backup != nil {
		if live.Backup == nil || want.Backup.IntervalMinutes != live.Backup.IntervalMinutes {
			updates = append(updates, "backup interval differs")
		}
	}
	return blocked, updates
}

func poolSizeDiffers(want, live PoolSpec) bool {
	return (want.CPU != 0 && want.CPU != live.CPU) ||
		(want.RAM != 0 && want.RAM != live.RAM) ||
		(want.GPU != nil && !gpuConfigEqual(want.GPU, live.GPU))
}

// gpuConfigEqual compares a pool GPU request semantically: an unset
// taint equals the default (tainted), device maps compare by value.
func gpuConfigEqual(a, b *plugins.GPUConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Count == b.Count && a.Vendor == b.Vendor && a.Type == b.Type &&
		a.Tainted() == b.Tainted() &&
		len(a.Device) == len(b.Device) && !mapDiffers(a.Device, b.Device)
}

// existingNodesEqual compares structural identity only (name/IP/
// role). Per-node SSH auth is intentionally ignored here: export
// never emits it, and secret rotation is invisible to plan by
// design (see Plan).
func existingNodesEqual(a, b []ExistingNodeSpec) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(n ExistingNodeSpec) string {
		return strings.ToLower(n.Name) + "|" + n.IP + "|" + normalizeRole(n.Role)
	}
	seen := map[string]int{}
	for _, n := range b {
		seen[key(n)]++
	}
	for _, n := range a {
		k := key(n)
		if seen[k] == 0 {
			return false
		}
		seen[k]--
	}
	return true
}

func mapDiffers(want, live map[string]string) bool {
	for k, v := range want {
		if lv, ok := live[k]; !ok || lv != v {
			return true
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range b {
		seen[s]++
	}
	for _, s := range a {
		if seen[s] == 0 {
			return false
		}
		seen[s]--
	}
	return true
}

// appMatchKey indexes a live app by its exported cluster ref.
func appMatchKey(a *AppSpec) string {
	return strings.ToLower(a.Cluster) + "|" + strings.ToLower(a.Namespace) + "|" + strings.ToLower(appKey(*a))
}

// appMatchKeyFor resolves a desired app's cluster ref (name or pinned
// id) to candidate live-export keys (name form and ID form; export
// uses the ID form when live cluster names duplicate).
func appMatchKeyFor(want AppSpec, desired *FleetSpec, liveByID map[string]*ClusterSpec) []string {
	ref := want.Cluster
	var live *ClusterSpec
	for i := range desired.Clusters {
		c := &desired.Clusters[i]
		if strings.EqualFold(c.Name, ref) || (c.ID != "" && c.ID == ref) {
			if c.ID != "" {
				live = liveByID[c.ID]
			}
			break
		}
	}
	suffix := "|" + strings.ToLower(want.Namespace) + "|" + strings.ToLower(appKey(want))
	if live == nil {
		return []string{strings.ToLower(ref) + suffix}
	}
	keys := []string{strings.ToLower(live.Name) + suffix}
	if live.ID != "" && !strings.EqualFold(live.ID, live.Name) {
		keys = append(keys, strings.ToLower(live.ID)+suffix)
	}
	return keys
}

// clusterRefResolves reports whether the desired cluster for an app
// matched a live cluster during cluster matching.
func clusterRefResolves(want AppSpec, matchedDesiredClusters map[string]bool) bool {
	if matchedDesiredClusters[strings.ToLower(want.Cluster)] {
		return true
	}
	return matchedDesiredClusters["id:"+want.Cluster]
}
