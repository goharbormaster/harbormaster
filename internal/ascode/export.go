package ascode

import (
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// LiveDomain is the export-relevant slice of a domain summary.
type LiveDomain struct {
	Name        string
	Description string
	Managed     bool
	Users       []string
	Groups      []string
	LocalGroups []string
}

// LiveApp is one installed Helm release as reported by the
// installed-apps inventory.
type LiveApp struct {
	Release      string
	Namespace    string
	Chart        string
	ChartVersion string
	Status       string
}

// LiveSettings is the settings subset included in exports.
type LiveSettings struct {
	NodeAutoscaler  *GlobalAutoscalerSpec
	AppRepositories []AppRepositorySpec
	Updates         *UpdatesSpec
	Pluto           *ToolSpec
	Trivy           *ToolSpec
}

// LiveData bundles everything BuildExport needs from the API.
type LiveData struct {
	Clusters      []model.ClusterRecord
	Domains       []LiveDomain
	AppsByCluster map[string][]LiveApp // keyed by cluster ID
	Settings      LiveSettings
}

// BuildExport converts live state into a canonical FleetSpec.
// Secrets are redacted to ${ENV} references (see RedactSecrets);
// SSH credentials and webhook secrets are never included.
func BuildExport(live LiveData) *FleetSpec {
	spec := &FleetSpec{Version: 1}

	if s := live.Settings; s.NodeAutoscaler != nil || s.Updates != nil || s.Pluto != nil || s.Trivy != nil || len(s.AppRepositories) > 0 {
		settings := &SettingsSpec{
			NodeAutoscaler: s.NodeAutoscaler,
			Updates:        s.Updates,
			Pluto:          s.Pluto,
			Trivy:          s.Trivy,
		}
		for _, r := range s.AppRepositories {
			settings.AppRepositories = append(settings.AppRepositories, AppRepositorySpec{
				Name:   r.Name,
				Source: RedactURLPassword(r.Source),
				Path:   r.Path,
				Branch: r.Branch,
			})
		}
		spec.Settings = settings
	}

	for _, d := range live.Domains {
		if !d.Managed {
			continue // derived domains are computed, not declared
		}
		spec.Domains = append(spec.Domains, DomainSpec{
			Name:        d.Name,
			Description: d.Description,
			Users:       d.Users,
			Groups:      d.Groups,
			LocalGroups: d.LocalGroups,
		})
	}

	// Duplicate live names need ID refs in app entries (see D1).
	nameCounts := map[string]int{}
	for _, rec := range live.Clusters {
		nameCounts[strings.ToLower(rec.Name)]++
	}
	clusterRef := func(rec model.ClusterRecord) string {
		if nameCounts[strings.ToLower(rec.Name)] > 1 {
			return rec.ID
		}
		return rec.Name
	}

	for _, rec := range live.Clusters {
		cfg := rec.Config
		cs := ClusterSpec{
			Name:       rec.Name,
			ID:         rec.ID,
			Platform:   rec.Platform,
			Domain:     rec.Domain,
			Conn:       RedactSecrets(copyMap(rec.PluginConn.Conn)),
			Additional: RedactSecrets(copyMap(rec.PluginConn.Additional)),
			Pools: &PoolsSpec{
				ControlPlane: poolOf(cfg.ControlPlane),
				Worker:       poolOf(cfg.Worker),
				LB:           poolOf(cfg.LB),
			},
			Provision: &ProvisionSpec{
				KubernetesVersion: cfg.Provision.KubernetesVersion,
				CNI:               cfg.Provision.CNI,
				CNIManifest:       cfg.Provision.CNIManifest,
				CRI:               cfg.Provision.CRI,
				CRIFields:         copyMap(cfg.Provision.CRIFields),
				CSI:               cfg.Provision.CSI,
				CSIFields:         copyMap(cfg.Provision.CSIFields),
				CSIValues:         cfg.Provision.CSIValues,
				GPU:               cfg.Provision.GPU,
				GPUFields:         copyMap(cfg.Provision.GPUFields),
				GPUValues:         cfg.Provision.GPUValues,
				ControlVIP:        cfg.Provision.ControlVIP,
				PodCIDR:           cfg.Provision.PodCIDR,
				NetInterface:      cfg.Provision.NetInterface,
				KubeVIPImage:      cfg.Provision.KubeVIPImage,
			},
		}
		if rec.Platform == "existing" {
			for _, n := range rec.Nodes {
				cs.ExistingNodes = append(cs.ExistingNodes, ExistingNodeSpec{
					Name: n.Name,
					IP:   n.IP,
					Role: string(n.Role),
				})
			}
		}
		if na := cfg.NodeAutoscaler; na.Enabled || na.ScaleDownEnabled || na.MinWorkers != 0 || na.MaxWorkers != 0 || na.PendingThresholdMinutes != 0 || na.CooldownMinutes != 0 || na.ScaleUpUtilizationPercent != 0 || na.ScaleDownUtilizationPercent != 0 {
			cs.NodeAutoscaler = &AutoscalerSpec{
				Enabled:                     na.Enabled,
				MinWorkers:                  na.MinWorkers,
				MaxWorkers:                  na.MaxWorkers,
				ScaleDownEnabled:            na.ScaleDownEnabled,
				PendingThresholdMinutes:     na.PendingThresholdMinutes,
				CooldownMinutes:             na.CooldownMinutes,
				ScaleUpUtilizationPercent:   na.ScaleUpUtilizationPercent,
				ScaleDownUtilizationPercent: na.ScaleDownUtilizationPercent,
			}
		}
		if oidc := cfg.OIDC; oidc.Enabled || oidc.IssuerURL != "" || oidc.ClientID != "" {
			cs.OIDC = &OidcSpec{
				Enabled:        oidc.Enabled,
				IssuerURL:      oidc.IssuerURL,
				ClientID:       oidc.ClientID,
				UsernameClaim:  oidc.UsernameClaim,
				GroupsClaim:    oidc.GroupsClaim,
				ProviderAppID:  oidc.ProviderAppID,
				ProviderFields: RedactSecrets(copyMap(oidc.ProviderFields)),
			}
		}
		if wh := cfg.WebhookAuth; wh.Enabled || wh.URL != "" {
			cs.WebhookAuth = &WebhookSpec{
				Enabled:               wh.Enabled,
				URL:                   wh.URL,
				InsecureSkipTLSVerify: wh.InsecureSkipTLSVerify,
			}
		}
		if rec.BackupIntervalMinutes > 0 {
			cs.Backup = &BackupSpec{IntervalMinutes: rec.BackupIntervalMinutes}
		}
		spec.Clusters = append(spec.Clusters, cs)

		for _, app := range live.AppsByCluster[rec.ID] {
			spec.Apps = append(spec.Apps, AppSpec{
				Cluster:   clusterRef(rec),
				App:       deriveAppID(app.Chart, app.Release),
				Namespace: app.Namespace,
				Release:   app.Release,
			})
		}
	}

	Normalize(spec)
	return spec
}

func poolOf(p model.NodePoolConfig) PoolSpec {
	return PoolSpec{Count: p.Count, CPU: p.VMConfig.CPU, RAM: p.VMConfig.RAM, GPU: p.VMConfig.GPU}
}

func copyMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// deriveAppID approximates the catalog app ID from a Helm chart
// string ("repo/name-1.2.3" or "name-1.2.3" -> "name").
func deriveAppID(chart, fallback string) string {
	base := chart
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndex(base, "-"); i > 0 {
		suffix := base[i+1:]
		if suffix != "" && suffix[0] >= '0' && suffix[0] <= '9' {
			base = base[:i]
		}
	}
	if strings.TrimSpace(base) == "" {
		return fallback
	}
	return base
}

// RedactURLPassword replaces the password in a URL's userinfo with
// an env reference placeholder.
func RedactURLPassword(raw string) string {
	idx := strings.Index(raw, "://")
	if idx < 0 {
		return raw
	}
	rest := raw[idx+3:]
	at := strings.Index(rest, "@")
	if at < 0 {
		return raw
	}
	userinfo := rest[:at]
	colon := strings.Index(userinfo, ":")
	if colon < 0 {
		return raw
	}
	return raw[:idx+3] + userinfo[:colon] + ":${APP_REPOSITORY_PASSWORD}@" + rest[at+1:]
}
