package api

import (
	"net/http"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// JobStatus is the wire snapshot of a background job. It is the canonical
// jobs.Status type (aliased here because it is part of the client contract).
type JobStatus = jobs.Status

// DrydockInfo describes one installed drydock plugin (GET /api/drydocks).
type DrydockInfo struct {
	Name             string                        `json:"name"`
	OS               string                        `json:"os"`
	Arch             string                        `json:"arch"`
	Path             string                        `json:"path"`
	SizeBytes        int64                         `json:"sizeBytes"`
	Description      string                        `json:"description,omitempty"`
	ConnSchema       []model.ConnFieldSchema       `json:"connSchema"`
	AdditionalSchema []model.AdditionalFieldSchema `json:"additionalSchema"`
	PerNodeSchema    []model.PerNodeFieldSchema    `json:"perNodeSchema"`
	SettingsSchema   []model.SettingsFieldSchema   `json:"settingsSchema"`
}

// BarrelmanInfo describes one installed barrelman (alerting) plugin
// (GET /api/barrelmen). Builtin entries (the log sink) have no binary.
type BarrelmanInfo struct {
	Name        string                  `json:"name"`
	OS          string                  `json:"os"`
	Arch        string                  `json:"arch"`
	Path        string                  `json:"path"`
	SizeBytes   int64                   `json:"sizeBytes"`
	Description string                  `json:"description,omitempty"`
	Schema      []model.ConnFieldSchema `json:"schema"`
	Builtin     bool                    `json:"builtin,omitempty"`
	// ConfiguredScopes lists the barrelman scopes that define a
	// connection config for this barrelman ("global",
	// "domain:<name>", "cluster:<name>").
	ConfiguredScopes []string `json:"configuredScopes,omitempty"`
}

// BarrelmanTestRequest is the payload for POST /api/barrelmen/{name}/test.
type BarrelmanTestRequest struct {
	Title       string `json:"title,omitempty"`
	Body        string `json:"body,omitempty"`
	Severity    string `json:"severity,omitempty"`
	ClusterID   string `json:"clusterId,omitempty"`
	ClusterName string `json:"clusterName,omitempty"`
	Domain      string `json:"domain,omitempty"`
}

// DomainSummary mirrors one GET /api/domains entry.
type DomainSummary struct {
	Domain      string   `json:"domain"`
	Description string   `json:"description,omitempty"`
	Managed     bool     `json:"managed"`
	Users       []string `json:"users,omitempty"`
	Groups      []string `json:"groups,omitempty"`
	LocalGroups []string `json:"localGroups,omitempty"`
}

// InstalledApp mirrors one GET /api/clusters/{id}/apps entry.
type InstalledApp struct {
	Name         string `json:"name"`
	Namespace    string `json:"namespace"`
	Chart        string `json:"chart"`
	ChartVersion string `json:"chartVersion"`
	Status       string `json:"status"`
}

// SettingsSubset is the exportable settings slice of GET /api/settings
// (HarborMaster-as-Code export subset; secret-bearing sections excluded).
type SettingsSubset struct {
	NodeAutoscaler  *GlobalAutoscalerSettings `json:"nodeAutoscaler"`
	AppRepositories []AppRepositorySetting    `json:"appRepositories"`
	Updates         *UpdatesSettings          `json:"updates"`
	Pluto           *ToolSettings             `json:"pluto"`
	Trivy           *ToolSettings             `json:"trivy"`
}

type GlobalAutoscalerSettings struct {
	Enabled                     bool `json:"enabled"`
	ScaleDownEnabled            bool `json:"scaleDownEnabled"`
	PendingThresholdMinutes     int  `json:"pendingThresholdMinutes"`
	CooldownMinutes             int  `json:"cooldownMinutes"`
	ScaleUpUtilizationPercent   int  `json:"scaleUpUtilizationPercent"`
	ScaleDownUtilizationPercent int  `json:"scaleDownUtilizationPercent"`
}

type AppRepositorySetting struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

type UpdatesSettings struct {
	CheckIntervalMinutes int `json:"checkIntervalMinutes"`
}

type ToolSettings struct {
	BinPath       string `json:"binPath"`
	AllowDownload bool   `json:"allowDownload"`
}

// DeployRequest is the payload for POST /api/deploy and the template
// returned by GET /api/defaults.
type DeployRequest struct {
	Platform   string              `json:"platform"`
	PluginConn model.PluginConfig  `json:"pluginConn"`
	Cluster    model.ClusterConfig `json:"cluster"`
	Force      bool                `json:"force"`
	// ClusterID targets one specific cluster record when several
	// clusters share a display name. Empty means: the unique cluster
	// with Cluster.ClusterName if one exists, otherwise a new cluster
	// (the server assigns its ID).
	ClusterID string `json:"clusterId,omitempty"`
	// ExistingNodes deploys Kubernetes onto already-existing VMs
	// instead of creating VMs through a drydock (deploy only). The
	// record's platform becomes "existing"; power/add-node drydock
	// operations do not apply to such clusters.
	ExistingNodes []model.Node `json:"existingNodes,omitempty"`
	// CleanNodes (destroy only): kubeadm-reset every node over SSH
	// before destroying VMs / unregistering the cluster. Aborts the
	// destroy when a node cannot be cleaned.
	CleanNodes bool `json:"cleanNodes,omitempty"`
	// Apps is the catalog app set to install once the deploy succeeds
	// (a blueprint's saved apps). Requires apps:install.
	Apps []model.AppBlueprint `json:"apps,omitempty"`
}

// DomainCreateRequest is the payload for POST /api/domains.
type DomainCreateRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Users       []string `json:"users,omitempty"`
	Groups      []string `json:"groups,omitempty"`
	LocalGroups []string `json:"localGroups,omitempty"`
}

// DomainUpdateRequest is the payload for PUT /api/domains/{domain}
// (pointer fields: omitted = keep, explicit empty = clear).
type DomainUpdateRequest struct {
	Description *string   `json:"description,omitempty"`
	Users       *[]string `json:"users,omitempty"`
	Groups      *[]string `json:"groups,omitempty"`
	LocalGroups *[]string `json:"localGroups,omitempty"`
}

// ImportClusterRequest is the payload for POST /api/clusters/import.
type ImportClusterRequest struct {
	Name       string `json:"name"`
	Kubeconfig string `json:"kubeconfig"`
}

// ClusterSettingsRequest mirrors the cluster-settings PUT payload
// (PUT /api/clusters/{id}/settings). Pointer fields distinguish
// omitted (keep) from explicit empty (clear).
type ClusterSettingsRequest struct {
	ClusterDomain     string                      `json:"clusterDomain"`
	KubernetesVersion string                      `json:"kubernetesVersion"`
	CNI               string                      `json:"cni"`
	CNIManifest       *string                     `json:"cniManifest"`
	CRI               string                      `json:"cri"`
	CRIFields         *map[string]string          `json:"criFields"`
	CSI               *string                     `json:"csi"`
	CSIFields         *map[string]string          `json:"csiFields"`
	CSIValues         *string                     `json:"csiValues"`
	GPU               *string                     `json:"gpu"`
	GPUFields         *map[string]string          `json:"gpuFields"`
	GPUValues         *string                     `json:"gpuValues"`
	ControlVIP        string                      `json:"controlVIP"`
	PodCIDR           string                      `json:"podCIDR"`
	NetInterface      string                      `json:"netInterface"`
	SSHUser           string                      `json:"sshUser"`
	SSHPassword       string                      `json:"sshPassword"`
	SSHKey            string                      `json:"sshKey"`
	InsecureHostKey   *bool                       `json:"insecureHostKey"`
	NodeAutoscaler    *model.NodeAutoscalerConfig `json:"nodeAutoscaler"`
	OIDC              *model.ClusterOIDCConfig    `json:"oidc"`
	WebhookAuth       *model.ClusterWebhookConfig `json:"webhookAuth"`
	PluginConn        *model.PluginConfig         `json:"pluginConn"`
	Template          *string                     `json:"template"`
	ApplyNow          bool                        `json:"applyNow"`
}

// InstallAppRequest is the payload for POST /api/apps/install
// (installs a missing release; re-posting an existing release with
// new values/fields upgrades it).
type InstallAppRequest struct {
	AppID      string            `json:"appId"`
	Cluster    string            `json:"cluster"`
	Namespace  string            `json:"namespace"`
	Release    string            `json:"release"`
	ValuesYAML string            `json:"valuesYaml"`
	Fields     map[string]string `json:"fields,omitempty"`
	Force      bool              `json:"force,omitempty"`
}

type ClientOption func(*Client)

type Client struct {
	baseURL    string
	httpClient *http.Client
	token      string
	cookie     string
}

// WithToken sets the bearer token sent to authenticated APIs
// (HARBORMASTER_TOKEN). Empty means unauthenticated (local/dev mode).
func WithToken(token string) ClientOption {
	return func(c *Client) {
		c.token = strings.TrimSpace(token)
	}
}

// WithCookie sets the raw Cookie header sent with API requests — how
// the UI console forwards the caller's browser session to the CLI
// child process it spawns (env HARBORMASTER_COOKIE).
func WithCookie(cookie string) ClientOption {
	return func(c *Client) {
		c.cookie = strings.TrimSpace(cookie)
	}
}
