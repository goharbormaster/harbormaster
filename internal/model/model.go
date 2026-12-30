package model

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/ssh"
	"github.com/goharbormaster/harbormaster/pkg/plugins"
	"go.yaml.in/yaml/v2"
)

// ============================================================================
// Cluster & Node Enums / Statuses
// ============================================================================

type NodeRole string

const (
	NodeRoleControlPlane NodeRole = "control-plane"
	NodeRoleWorker       NodeRole = "worker"
	NodeRoleLB           NodeRole = "lb"
)

// PowerState lives in pkg/plugins and is aliased in plugin.go.

type ClusterStatus string

const (
	ClusterStatusRegistered    ClusterStatus = "registered"
	ClusterStatusProvisioning  ClusterStatus = "provisioning"
	ClusterStatusReady         ClusterStatus = "ready"
	ClusterStatusRunning       ClusterStatus = "running"
	ClusterStatusStopped       ClusterStatus = "stopped"
	ClusterStatusDegraded      ClusterStatus = "degraded"
	ClusterStatusCleaned       ClusterStatus = "cleaned"
	ClusterStatusReconfiguring ClusterStatus = "reconfiguring"
	ClusterStatusDestroying    ClusterStatus = "destroying"
	ClusterStatusFailed        ClusterStatus = "failed"
	ClusterStatusUnknown       ClusterStatus = "unknown"
)

// Provisioning defaults shared by the API layer, the CLI and the provisioner.
const (
	DefaultPodCIDR           = "10.244.0.0/16"
	DefaultKubernetesVersion = "v1.35"
	DefaultCNI               = "flannel"
	DefaultCRI               = "containerd"
	DefaultNetInterface      = "ens33"
)

// IsInspectable reports whether a live inspection may be attempted for a
// cluster in the given status. Mirrors INSPECTABLE_STATUSES in the frontend
// (frontend/js/constants.js).
func IsInspectable(status ClusterStatus) bool {
	switch status {
	case ClusterStatusReady, ClusterStatusRunning, ClusterStatusDegraded, ClusterStatusReconfiguring:
		return true
	default:
		return false
	}
}

var (
	validClusterNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	validDomainLabelRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?$`)
	validK8sVersionRe  = regexp.MustCompile(`^v?\d+\.\d+(\.\d+)?$`)
)

// ValidateClusterName checks the cluster-name rules shared by every entry point.
func ValidateClusterName(name string) error {
	if !validClusterNameRe.MatchString(name) {
		return fmt.Errorf("invalid cluster name %q: must start with an alphanumeric character and contain only alphanumeric characters, dots, dashes, or underscores (max 63 chars)", name)
	}
	return nil
}

// GenerateClusterID returns a new random cluster ID (16 bytes of
// crypto/rand, hex-encoded) — the same scheme as user/token/job IDs.
func GenerateClusterID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate cluster id: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// ShortClusterID returns the short (8-char) prefix of a cluster ID,
// used where a compact per-record suffix is needed without putting
// the ID into user-visible names (kubeconfig file names). IDs
// shorter than 8 chars are returned unchanged.
func ShortClusterID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ============================================================================
// Cluster & Node Models
// ============================================================================

type Node struct {
	Name string   `json:"name" yaml:"name"`
	IP   string   `json:"ip" yaml:"ip"`
	Role NodeRole `json:"role" yaml:"role"`
	// Origin records how the node was provisioned: "" or "vm"
	// (drydock-created VM) or "baremetal" (allocated physical host,
	// see BareMetalHost). HostID links a bare-metal node to its
	// inventory record.
	Origin string `json:"origin,omitempty" yaml:"origin,omitempty"`
	HostID string `json:"hostId,omitempty" yaml:"hostId,omitempty"`
	// Per-node SSH credential overrides for existing/bare-metal
	// nodes: each non-empty field overrides the cluster-global
	// SSHConfig for this node only (empty = inherit). SSHKey is PEM
	// private-key content. SSHPassword and SSHKey are write-only
	// over the API (blanked in redacted cluster records).
	SSHUser     string `json:"sshUser,omitempty" yaml:"sshUser,omitempty"`
	SSHPassword string `json:"sshPassword,omitempty" yaml:"sshPassword,omitempty"`
	SSHKey      string `json:"sshKey,omitempty" yaml:"sshKey,omitempty"`
	// Vault credential references for the password/key (IDs into
	// the credential manager; resolved server-side at operation
	// time, never persisted as plaintext).
	SSHPasswordQuartermasterID string `json:"sshPasswordQuartermasterId,omitempty" yaml:"sshPasswordQuartermasterId,omitempty"`
	SSHKeyQuartermasterID      string `json:"sshKeyQuartermasterId,omitempty" yaml:"sshKeyQuartermasterId,omitempty"`
}

// Node origins recorded on model.Node.Origin.
const (
	NodeOriginVM        = "vm"
	NodeOriginBareMetal = "baremetal"
)

// NormalizeExistingNodes validates and normalizes user-supplied nodes
// for an existing-VM deploy (shared by the deploy API handler and
// HarborMaster-as-Code validation): IPs must parse and be unique,
// roles must be control-plane/worker/lb ("" defaults to worker, "cp"
// aliases to control-plane), names (when given) must be unique, and
// at least one control plane is required. Origin/HostID are dropped.
func NormalizeExistingNodes(nodes []Node) ([]Node, error) {
	out := make([]Node, 0, len(nodes))
	seenIPs := make(map[string]bool, len(nodes))
	seenNames := make(map[string]bool, len(nodes))
	controlPlanes := 0
	for i, n := range nodes {
		name := strings.TrimSpace(n.Name)
		ip := strings.TrimSpace(n.IP)
		role := NodeRole(strings.ToLower(strings.TrimSpace(string(n.Role))))
		switch role {
		case "cp":
			role = NodeRoleControlPlane
		case "":
			role = NodeRoleWorker
		}
		switch role {
		case NodeRoleControlPlane, NodeRoleWorker, NodeRoleLB:
		default:
			return nil, fmt.Errorf("existingNodes[%d]: invalid role %q (expected control-plane, worker or lb)", i, n.Role)
		}
		if ip == "" || net.ParseIP(ip) == nil {
			return nil, fmt.Errorf("existingNodes[%d]: invalid IP %q", i, n.IP)
		}
		if seenIPs[ip] {
			return nil, fmt.Errorf("existingNodes: duplicate IP %q", ip)
		}
		seenIPs[ip] = true
		if name != "" {
			if seenNames[strings.ToLower(name)] {
				return nil, fmt.Errorf("existingNodes: duplicate node name %q", name)
			}
			seenNames[strings.ToLower(name)] = true
		}
		if role == NodeRoleControlPlane {
			controlPlanes++
		}
		pwCredID := strings.TrimSpace(n.SSHPasswordQuartermasterID)
		keyCredID := strings.TrimSpace(n.SSHKeyQuartermasterID)
		sshPassword := n.SSHPassword
		if pwCredID != "" {
			sshPassword = "" // a vault reference replaces inline plaintext
		}
		sshKey := strings.TrimSpace(n.SSHKey)
		if keyCredID != "" {
			sshKey = "" // a vault reference replaces inline plaintext
		}
		out = append(out, Node{
			Name:                       name,
			IP:                         ip,
			Role:                       role,
			SSHUser:                    strings.TrimSpace(n.SSHUser),
			SSHPassword:                sshPassword,
			SSHKey:                     sshKey,
			SSHPasswordQuartermasterID: pwCredID,
			SSHKeyQuartermasterID:      keyCredID,
		})
	}
	if controlPlanes == 0 {
		return nil, fmt.Errorf("existingNodes: at least one control-plane node is required")
	}
	return out, nil
}

// BareMetalHost is one physical host in the bare-metal inventory
// (managed from a cluster's Nodes tab). Hostname is the planned
// Kubernetes node name: join preparation renames the host to it via
// hostnamectl, and the autoscaler's placeholder Pod pins to it.
// Address is the SSH-reachable IP/hostname. State machine: free →
// reserved (allocated, join pending) → in-use (joined node) → free
// (released after clean); maintenance and error are
// operator-/system-held states excluded from allocation. Per-host
// SSH credentials override the cluster SSH config when set; they
// are write-only over the API (sentinel-redacted in responses).
type BareMetalHost struct {
	ID          string `json:"id"`
	Hostname    string `json:"hostname"`
	Address     string `json:"address"`
	SSHUser     string `json:"sshUser,omitempty"`     // "" = cluster SSH user
	SSHPassword string `json:"sshPassword,omitempty"` // "" = cluster SSH password (write-only)
	SSHKey      string `json:"sshKey,omitempty"`      // PEM private key content; "" = cluster SSH key (write-only)
	// Vault credential references (resolved at operation time;
	// when set, the inline SSHPassword/SSHKey stay empty).
	SSHPasswordQuartermasterID string            `json:"sshPasswordQuartermasterId,omitempty"`
	SSHKeyQuartermasterID      string            `json:"sshKeyQuartermasterId,omitempty"`
	State                      string            `json:"state"`
	ClusterID                  string            `json:"clusterId,omitempty"`
	NodeName                   string            `json:"nodeName,omitempty"`
	Labels                     map[string]string `json:"labels,omitempty"`
	Notes                      string            `json:"notes,omitempty"`
	LastError                  string            `json:"lastError,omitempty"`
	CreatedAt                  time.Time         `json:"createdAt"`
	UpdatedAt                  time.Time         `json:"updatedAt"`
}

// BareMetalHost states.
const (
	BareMetalStateFree        = "free"
	BareMetalStateReserved    = "reserved"
	BareMetalStateInUse       = "in-use"
	BareMetalStateMaintenance = "maintenance"
	BareMetalStateError       = "error"
)

type NodePoolConfig struct {
	Role     NodeRole     `json:"role" yaml:"role"`
	Count    int          `json:"count" yaml:"count"`
	VMConfig CreateVMArgs `json:"vmConfig" yaml:"vmConfig"`
}

type ClusterProvisionConfig struct {
	ControlVIP string `json:"ControlVIP" yaml:"controlVIP"`
	// CRI selects the container runtime catalog app (type "cri"):
	// "containerd" (default, installed by the provisioner) or another
	// catalog CRI app (e.g. "crio") whose installScript runs on every
	// node during preparation. Empty means the default.
	CRI string `json:"CRI,omitempty" yaml:"cri,omitempty"`
	// CRIFields holds values for the selected CRI app's declared
	// fields (e.g. cgroupDriver), rendered into its installScript.
	CRIFields map[string]string `json:"criFields,omitempty" yaml:"criFields,omitempty"`
	// CSI selects the storage catalog app (type "csi") installed once
	// the cluster is up. Empty means None: no storage driver.
	CSI string `json:"CSI,omitempty" yaml:"csi,omitempty"`
	// CSIFields holds values for the selected CSI app's declared
	// fields, rendered into its helm values template.
	CSIFields map[string]string `json:"csiFields,omitempty" yaml:"csiFields,omitempty"`
	// CSIValues is a raw YAML values override applied on top of the
	// rendered CSI chart values.
	CSIValues string `json:"csiValues,omitempty" yaml:"csiValues,omitempty"`
	// GPU selects the GPU device-plugin catalog app (type "gpu")
	// installed once the cluster is up. Empty means None: no GPU
	// device plugin.
	GPU string `json:"GPU,omitempty" yaml:"gpu,omitempty"`
	// GPUFields holds values for the selected GPU app's declared
	// fields, rendered into its helm values template.
	GPUFields map[string]string `json:"gpuFields,omitempty" yaml:"gpuFields,omitempty"`
	// GPUValues is a raw YAML values override applied on top of the
	// rendered GPU chart values.
	GPUValues         string        `json:"gpuValues,omitempty" yaml:"gpuValues,omitempty"`
	PodCIDR           string        `json:"PodCIDR" yaml:"podCIDR"`
	KubernetesVersion string        `json:"KubernetesVersion" yaml:"kubernetesVersion"`
	CNI               string        `json:"CNI" yaml:"cni"`
	CNIManifest       string        `json:"CNIManifest" yaml:"cniManifest"`
	KubeVIPImage      string        `json:"KubeVIPImage" yaml:"kubeVIPImage"`
	NetInterface      string        `json:"NetInterface" yaml:"netInterface"`
	KubeconfigOut     string        `json:"KubeconfigOut" yaml:"kubeconfigOut"`
	SSHConfig         ssh.SSHConfig `json:"SSHConfig" yaml:"sshConfig"`
}

// AppRepositoryConfig is one configured app repository (Settings →
// Apps): Source is a git URL or a local directory path, Path is the
// subdirectory inside it that contains apps (each app a directory
// with app.yaml, same shape as builtin/custom catalog entries),
// Branch optionally pins the git branch (git sources only).
type AppRepositoryConfig struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Path   string `json:"path,omitempty"`
	Branch string `json:"branch,omitempty"`
}

// EffectiveName returns the repository's display/cache name: the
// configured Name, or one derived from the source's base name.
func (r AppRepositoryConfig) EffectiveName() string {
	if n := strings.TrimSpace(r.Name); n != "" {
		return n
	}
	src := strings.TrimSpace(r.Source)
	src = strings.TrimSuffix(src, "/")
	src = strings.TrimSuffix(src, ".git")
	if idx := strings.LastIndex(src, "/"); idx >= 0 {
		src = src[idx+1:]
	}
	if idx := strings.LastIndex(src, "\\"); idx >= 0 {
		src = src[idx+1:]
	}
	if src == "" {
		return "repository"
	}
	return src
}

// NodeAutoscalerConfig controls the per-cluster node autoscaler:
// every node is represented in the target cluster by a pinned
// placeholder Pod (see internal/k8s node placeholders), and the
// backend reconciler adds/removes drydock-provisioned worker VMs
// when workload Pods stay unschedulable (or the VM worker count
// drops below MinWorkers), bounded by
// MinWorkers/MaxWorkers and a per-cluster cooldown. Bare-metal
// nodes are fixed physical capacity: they are never counted as
// scalable workers and never added/removed by the autoscaler
// (see BareMetalHost).
type NodeAutoscalerConfig struct {
	Enabled bool `json:"enabled" yaml:"enabled"`
	// MinWorkers is the scale-down floor / scale-up target minimum
	// (0 = no floor).
	MinWorkers int `json:"minWorkers" yaml:"minWorkers"`
	// MaxWorkers caps the worker count (0 = unlimited).
	MaxWorkers int `json:"maxWorkers" yaml:"maxWorkers"`
	// ScaleDownEnabled allows removing idle worker VMs above the floor.
	ScaleDownEnabled bool `json:"scaleDownEnabled" yaml:"scaleDownEnabled"`
	// PendingThresholdMinutes is how long a workload Pod must stay
	// Pending before it counts as unschedulable demand (0 = default).
	PendingThresholdMinutes int `json:"pendingThresholdMinutes" yaml:"pendingThresholdMinutes"`
	// CooldownMinutes is the minimum interval between two scale
	// actions on this cluster (0 = default).
	CooldownMinutes int `json:"cooldownMinutes" yaml:"cooldownMinutes"`
	// ScaleDownUtilizationPercent is the cluster CPU/memory ceiling
	// (both must be below it) for scale-down (0 = default).
	ScaleDownUtilizationPercent int `json:"scaleDownUtilizationPercent" yaml:"scaleDownUtilizationPercent"`
	// ScaleUpUtilizationPercent is the sustained cluster load
	// (average CPU or memory utilization, or pod-capacity fill) at
	// or above which a worker is added even when no Pod is pending
	// (0 = default).
	ScaleUpUtilizationPercent int `json:"scaleUpUtilizationPercent" yaml:"scaleUpUtilizationPercent"`
}

const (
	DefaultAutoscalerPendingThresholdMinutes = 2
	DefaultAutoscalerCooldownMinutes         = 5
	DefaultAutoscalerScaleDownUtilPercent    = 30
	DefaultAutoscalerScaleUpUtilPercent      = 85
)

// PendingThreshold returns the effective unschedulable-pod age threshold.
func (c NodeAutoscalerConfig) PendingThreshold() time.Duration {
	if c.PendingThresholdMinutes <= 0 {
		return DefaultAutoscalerPendingThresholdMinutes * time.Minute
	}
	return time.Duration(c.PendingThresholdMinutes) * time.Minute
}

// Cooldown returns the effective minimum interval between scale actions.
func (c NodeAutoscalerConfig) Cooldown() time.Duration {
	if c.CooldownMinutes <= 0 {
		return DefaultAutoscalerCooldownMinutes * time.Minute
	}
	return time.Duration(c.CooldownMinutes) * time.Minute
}

// ScaleDownUtilization returns the effective scale-down utilization ceiling (%).
func (c NodeAutoscalerConfig) ScaleDownUtilization() float64 {
	if c.ScaleDownUtilizationPercent <= 0 {
		return DefaultAutoscalerScaleDownUtilPercent
	}
	return float64(c.ScaleDownUtilizationPercent)
}

// ScaleUpUtilization returns the effective sustained-load scale-up threshold (%).
func (c NodeAutoscalerConfig) ScaleUpUtilization() float64 {
	if c.ScaleUpUtilizationPercent <= 0 {
		return DefaultAutoscalerScaleUpUtilPercent
	}
	return float64(c.ScaleUpUtilizationPercent)
}

// Validate checks autoscaler bounds (min ≤ max when set, no negatives).
func (c NodeAutoscalerConfig) Validate() error {
	if c.MinWorkers < 0 {
		return fmt.Errorf("nodeAutoscaler.minWorkers must not be negative")
	}
	if c.MaxWorkers < 0 {
		return fmt.Errorf("nodeAutoscaler.maxWorkers must not be negative")
	}
	if c.MaxWorkers > 0 && c.MinWorkers > c.MaxWorkers {
		return fmt.Errorf("nodeAutoscaler.minWorkers (%d) must not exceed maxWorkers (%d)", c.MinWorkers, c.MaxWorkers)
	}
	if c.PendingThresholdMinutes < 0 || c.CooldownMinutes < 0 || c.ScaleDownUtilizationPercent < 0 || c.ScaleUpUtilizationPercent < 0 {
		return fmt.Errorf("nodeAutoscaler thresholds must not be negative")
	}
	if c.ScaleDownUtilizationPercent > 100 {
		return fmt.Errorf("nodeAutoscaler.scaleDownUtilizationPercent must be at most 100")
	}
	if c.ScaleUpUtilizationPercent > 100 {
		return fmt.Errorf("nodeAutoscaler.scaleUpUtilizationPercent must be at most 100")
	}
	return nil
}

// ClusterOIDCConfig configures kube-apiserver OIDC authentication
// for clusters HarborMaster provisions (apiserver --oidc-* flags at
// kubeadm init). End users then authenticate to the cluster with
// tokens from IssuerURL (see docs/oidc-clusters.md); HarborMaster
// itself keeps using the admin kubeconfig. Changing these values
// takes effect on the next (re)deploy.
type ClusterOIDCConfig struct {
	Enabled       bool   `json:"enabled" yaml:"enabled"`
	IssuerURL     string `json:"issuerUrl" yaml:"issuerUrl"`
	ClientID      string `json:"clientId" yaml:"clientId"`
	UsernameClaim string `json:"usernameClaim,omitempty" yaml:"usernameClaim,omitempty"`
	GroupsClaim   string `json:"groupsClaim,omitempty" yaml:"groupsClaim,omitempty"`
	// ProviderAppID optionally references a builtin oidc-type app
	// (Dex/Keycloak/…) whose fields produced IssuerURL/ClientID;
	// ProviderFields keeps the entered values for reference.
	ProviderAppID  string            `json:"providerAppId,omitempty" yaml:"providerAppId,omitempty"`
	ProviderFields map[string]string `json:"providerFields,omitempty" yaml:"providerFields,omitempty"`
}

// Defaults applied when OIDC is enabled but claims are unset
// (mirrors common IdP setups: preferred_username → kube username,
// groups claim → kube groups).
const (
	DefaultOIDCUsernameClaim = "preferred_username"
	DefaultOIDCGroupsClaim   = "groups"
)

// Validate checks OIDC settings (required fields when enabled).
func (c ClusterOIDCConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	issuer := strings.TrimSpace(c.IssuerURL)
	if issuer == "" {
		return fmt.Errorf("oidc.issuerUrl is required when OIDC is enabled")
	}
	u, err := url.Parse(issuer)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("invalid oidc.issuerUrl %q: expected http(s) URL", c.IssuerURL)
	}
	if strings.TrimSpace(c.ClientID) == "" {
		return fmt.Errorf("oidc.clientId is required when OIDC is enabled")
	}
	// Client ID and claim names end up as kubeadm CLI arguments;
	// reject whitespace/control/shell metacharacters outright
	// (defense in depth on top of shell quoting at render time).
	for field, v := range map[string]string{
		"oidc.clientId":      c.ClientID,
		"oidc.usernameClaim": c.UsernameClaim,
		"oidc.groupsClaim":   c.GroupsClaim,
		"oidc.issuerUrl":     c.IssuerURL,
	} {
		if strings.ContainsAny(v, " \t\r\n\x00$`\"'\\;|&<>(){}[]*?!~#") {
			return fmt.Errorf("invalid %s %q: contains whitespace or shell metacharacters", field, v)
		}
	}
	return nil
}

// ClusterWebhookConfig configures kube-apiserver webhook token
// authentication for clusters HarborMaster provisions
// (--authentication-token-webhook): the apiserver forwards bearer
// tokens to HarborMaster's TokenReview endpoint, which validates
// HarborMaster-issued cluster tokens (and personal API tokens) and
// returns the user/groups. Secret is the per-cluster shared
// secret the apiserver presents to the webhook (auto-generated at
// register/deploy when empty); it is stored in the cluster record
// like the SSH password and never served by the API redaction path
// beyond cluster-config views.
type ClusterWebhookConfig struct {
	Enabled               bool   `json:"enabled" yaml:"enabled"`
	URL                   string `json:"url" yaml:"url"` // TokenReview endpoint, e.g. https://km.example.com/api/webhook/tokenreview
	Secret                string `json:"secret,omitempty" yaml:"secret,omitempty"`
	CACertData            string `json:"caCertData,omitempty" yaml:"caCertData,omitempty"`
	InsecureSkipTLSVerify bool   `json:"insecureSkipTlsVerify,omitempty" yaml:"insecureSkipTlsVerify,omitempty"`
}

// Validate checks webhook settings (URL required when enabled).
func (c ClusterWebhookConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	raw := strings.TrimSpace(c.URL)
	if raw == "" {
		return fmt.Errorf("webhookAuth.url is required when webhook authentication is enabled")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("invalid webhookAuth.url %q: expected http(s) URL", c.URL)
	}
	return nil
}

// GarbageCollectorConfig is the per-cluster Bilge automation: automatic
// cleanup of the safe garbage categories at a fixed interval.
type GarbageCollectorConfig struct {
	Enabled         bool      `json:"enabled" yaml:"enabled"`
	IntervalMinutes int       `json:"intervalMinutes,omitempty" yaml:"intervalMinutes,omitempty"`
	LastRunAt       time.Time `json:"lastRunAt,omitempty" yaml:"lastRunAt,omitempty"`
	// Rules select which object types are scanned and how risky each is
	// (dangerous items are never removed automatically). Empty = every
	// type scanned as safe.
	Rules []GarbageRule `json:"rules,omitempty" yaml:"rules,omitempty"`
	// MinAgeMinutes protects recent objects from scans and auto cleanup
	// (0 = 15 minutes for scans, 24h for auto cleanup).
	MinAgeMinutes int `json:"minAgeMinutes,omitempty" yaml:"minAgeMinutes,omitempty"`
}

// GarbageRule configures one scannable object type of the Bilge.
type GarbageRule struct {
	Type    string `json:"type" yaml:"type"` // pods | jobs | replicasets | orphans | namespaces
	Enabled bool   `json:"enabled" yaml:"enabled"`
	Risk    string `json:"risk" yaml:"risk"` // safe | dangerous
}

type ClusterConfig struct {
	// NOTE: VMs and node hostnames are named from the plain
	// ClusterName ("<cluster>-<role>-NN.<domain>") — cluster IDs are
	// NOT embedded in node names. (A brief experiment with an
	// ID-suffixed machine segment was reverted: it leaked record IDs
	// into hostnames. Stored "machineName" keys from that window are
	// simply ignored on decode.)
	ClusterName   string `json:"clusterName" yaml:"clusterName"`
	ClusterDomain string `json:"clusterDomain" yaml:"clusterDomain"`
	// IngressAddress is the address app ingress hosts resolve to
	// (empty = auto-detect from the ingress controller service, then
	// fall back to the control VIP / node IP).
	IngressAddress string                 `json:"ingressAddress,omitempty" yaml:"ingressAddress,omitempty"`
	ControlPlane   NodePoolConfig         `json:"controlPlane" yaml:"controlPlane"`
	Worker         NodePoolConfig         `json:"worker" yaml:"worker"`
	LB             NodePoolConfig         `json:"lb" yaml:"lb"`
	Provision      ClusterProvisionConfig `json:"provision" yaml:"provision"`
	NodeAutoscaler NodeAutoscalerConfig   `json:"nodeAutoscaler" yaml:"nodeAutoscaler"`
	OIDC           ClusterOIDCConfig      `json:"oidc" yaml:"oidc"`
	WebhookAuth    ClusterWebhookConfig   `json:"webhookAuth" yaml:"webhookAuth"`
	// Barrelmen is this cluster's own barrelman scope config
	// (alerting plugins for this cluster only; empty = inherit the
	// domain/global scopes). Managed via the cluster barrelmen
	// endpoints, not the general cluster-settings patch.
	Barrelmen BarrelmanScopeConfig `json:"barrelmen,omitempty" yaml:"barrelmen,omitempty"`
	// GarbageCollector is this cluster's Bilge automation (auto cleanup).
	GarbageCollector GarbageCollectorConfig `json:"garbageCollector,omitempty" yaml:"garbageCollector,omitempty"`
}

// AllowedBackupIntervals are the accepted Velero auto-backup cadences
// (minutes); 0 disables scheduled backups.
var AllowedBackupIntervals = map[int]bool{0: true, 30: true, 60: true, 360: true, 1440: true}

type ClusterRecord struct {
	// ID is the cluster's primary identity, assigned at creation.
	// Names are display labels and need not be unique; every lookup
	// that must be unambiguous uses the ID.
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Domain     string        `json:"domain"`
	Platform   string        `json:"platform"`
	Status     ClusterStatus `json:"status"`
	CreatedAt  time.Time     `json:"createdAt"`
	Kubeconfig string        `json:"kubeconfig,omitempty"`
	// VulnScanIntervalMinutes is the Trivy auto-scan cadence for
	// this cluster (0 = off; allowed: 30/60/360/1440). The backend
	// starts a scan when the last one is older than the interval.
	VulnScanIntervalMinutes int `json:"vulnScanIntervalMinutes,omitempty"`
	// BackupIntervalMinutes is the Velero auto-backup cadence for this
	// cluster (0 = off; allowed: 30/60/360/1440). The backend starts a
	// backup when the last one it started is older than the interval.
	BackupIntervalMinutes int           `json:"backupIntervalMinutes,omitempty"`
	Nodes                 []Node        `json:"nodes,omitempty"`
	Config                ClusterConfig `json:"config"`
	PluginConn            PluginConfig  `json:"pluginConn"`
	// BlueprintApps is the app set carried from the blueprint a cluster
	// was created from: installed once the next deploy succeeds, then
	// cleared (failed entries stay for the next attempt).
	BlueprintApps []AppBlueprint `json:"blueprintApps,omitempty"`
}

// Domain is a managed domain record (Domains view). Domains also
// exist implicitly from cluster records (see domainOf in handlers);
// a stored record makes a domain manageable (description, explicit
// create/delete) even before/without any cluster referencing it.
type Domain struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Users holds managed-user IDs assigned to the domain at
	// creation (displayed in user info; membership alone grants
	// no extra permissions).
	Users []string `json:"users,omitempty"`
	// Groups holds IdP group names bound to the domain (Keycloak
	// `groups` claim values / LDAP group CNs or DNs). A user —
	// managed, OIDC, or LDAP — counts as a domain member when any
	// of their groups matches (case-insensitive). Role mapping
	// (groups → roles) stays separate, in auth settings.
	Groups []string `json:"groups,omitempty"`
	// LocalGroups holds HarborMaster managed-group names bound to
	// the domain: managed users in those groups count as members.
	LocalGroups []string  `json:"localGroups,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	// Barrelmen is this domain's barrelman scope config (alerting
	// plugins for every cluster in the domain; empty = inherit the
	// global scope). Storing barrelmen settings for an implicit
	// (cluster-derived) domain creates a managed record for it.
	Barrelmen BarrelmanScopeConfig `json:"barrelmen,omitempty"`
}

// APIToken is the persisted record for one per-user personal API token
// (see internal/auth). Only the SHA-256 hash of the plaintext token is
// stored; the plaintext is shown exactly once, at creation. The identity
// fields are a snapshot of the minting user: roles are re-resolved from
// Groups at authentication time. For tokens minted by a managed (DB)
// user, UserID links the token to its user record and roles/profile are
// re-resolved from that record instead.
type APIToken struct {
	ID        string    `json:"id"`
	Label     string    `json:"label,omitempty"`
	Subject   string    `json:"subject"`
	UserID    string    `json:"userId,omitempty"` // managed user ID ("" for external/env subjects)
	Provider  string    `json:"provider"`
	Username  string    `json:"username,omitempty"`
	Email     string    `json:"email,omitempty"`
	Groups    []string  `json:"groups,omitempty"`
	Hash      string    `json:"hash"` // hex SHA-256 of the plaintext token
	CreatedAt time.Time `json:"createdAt"`
	LastUsed  time.Time `json:"lastUsedAt,omitempty"`
	Revoked   bool      `json:"revoked,omitempty"`
}

// JobRecord is the persisted history entry for one background job
// (cluster workflow or app install). Written by the jobs manager via a
// record hook: inserted at start (State "running") and updated at the
// terminal transition (completed/failed/cancelled). The Jobs view and
// GET /api/jobs read these; retention pruning (settings) bounds growth.
type JobRecord struct {
	ID        string `json:"id"`
	Cluster   string `json:"cluster"`
	ClusterID string `json:"clusterId,omitempty"` // cluster primary key at job start ("" on legacy records)
	// Domain is the cluster's managed domain at job start ("" when the
	// cluster has none or on legacy records) - filters and labels the
	// Jobs view.
	Domain   string   `json:"domain,omitempty"`
	User     string   `json:"user,omitempty"` // username ("" when auth disabled/unknown)
	Subject  string   `json:"subject,omitempty"`
	Provider string   `json:"provider,omitempty"` // local/managed/oidc/ldap/token
	Groups   []string `json:"groups,omitempty"`   // runner's groups at start (visibility scoping)
	Action   string   `json:"action"`
	AppID    string   `json:"appId,omitempty"`
	AppName  string   `json:"appName,omitempty"`
	State    string   `json:"state"` // running|completed|failed|cancelled
	Error    string   `json:"error,omitempty"`
	Progress int      `json:"progress"`
	// Logs holds the tail of the job's log buffer, persisted when the
	// job reaches a terminal state (running records carry none; the
	// detail endpoint merges live logs for running jobs).
	Logs       []string   `json:"logs,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// JobFilter narrows job-history listings. Cluster/Domain/User are
// case-insensitive substring matches (User also matches Subject);
// State is exact ("" = any). Subjects/Groups implement
// group-based visibility scoping: when either is set, a record
// matches only if its Subject is listed or its group snapshot
// intersects Groups. Both empty means unrestricted (privileged
// callers and internal queries).
type JobFilter struct {
	Cluster string `json:"cluster,omitempty"`
	Domain  string `json:"domain,omitempty"`
	User    string `json:"user,omitempty"`
	State   string `json:"state,omitempty"`
	// From/To bound StartedAt as a half-open interval [From, To);
	// nil bounds are unbounded.
	From     *time.Time `json:"from,omitempty"`
	To       *time.Time `json:"to,omitempty"`
	Subjects []string   `json:"-"`
	Groups   []string   `json:"-"`
	// Sort is one of "", "startedAt", "cluster", "user", "action",
	// "state" ("" = startedAt). Desc=false selects ascending order.
	Sort string `json:"sort,omitempty"`
	Desc bool   `json:"desc,omitempty"`
}

// UserAccount is a managed (database) user: a first-class login identity
// with its own password, administered via the Users API/UI. Groups holds
// the names of the UserGroups the user belongs to (membership).
// PasswordHash is a bcrypt hash and must never be served over the API.
type UserAccount struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Email        string `json:"email,omitempty"`
	PasswordHash string `json:"passwordHash,omitempty"` // bcrypt; stripped (hence omitted) in API views
	DisplayName  string `json:"displayName,omitempty"`
	FirstName    string `json:"firstName,omitempty"`
	LastName     string `json:"lastName,omitempty"`
	Title        string `json:"title,omitempty"`
	Bio          string `json:"bio,omitempty"`
	// ShowConsole is the user's web-console visibility preference
	// (nil = shown, the default). Unchecked hides the console
	// drawer for this user in the UI; the exec endpoint stays
	// RBAC-gated regardless.
	ShowConsole *bool      `json:"showConsole,omitempty"`
	Disabled    bool       `json:"disabled,omitempty"`
	Groups      []string   `json:"groups,omitempty"` // group names
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`
}

// UserGroup is a managed directory group. Permissions are direct
// per-permission grants every member receives (the primary mechanism,
// picked per-permission in the UI); Roles are the legacy role-bundle
// grants, still honored for groups created before direct permissions
// (in addition to any roles/permissions the group NAME maps to via
// the settings/env group->role mapping). The group ID is its name:
// group names are immutable (rename = delete + recreate).
type UserGroup struct {
	ID          string    `json:"id"` // == Name
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Roles       []string  `json:"roles,omitempty"`
	Permissions []string  `json:"permissions,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ============================================================================
// Cluster Configuration Loading & Defaults
// ============================================================================

func LoadClusterConfig(path string) (ClusterConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ClusterConfig{}, fmt.Errorf("reading cluster config %q: %w", path, err)
	}

	var cfg ClusterConfig
	if err := yaml.UnmarshalStrict(data, &cfg); err != nil {
		return ClusterConfig{}, fmt.Errorf("parsing YAML config %q: %w", path, err)
	}

	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return ClusterConfig{}, fmt.Errorf("invalid cluster config %q: %w", path, err)
	}
	return cfg, nil
}

// DefaultClusterConfig returns the default cluster configuration served by
// GET /api/defaults and used to prefill the deploy form. Mirrors the form
// defaults in frontend/partials/cluster-create.html.
func DefaultClusterConfig() ClusterConfig {
	cfg := ClusterConfig{
		ClusterDomain: "k8s.local",
		ControlPlane: NodePoolConfig{
			Count:    1,
			VMConfig: CreateVMArgs{CPU: 1, RAM: 1024},
		},
		Worker: NodePoolConfig{
			Count:    0,
			VMConfig: CreateVMArgs{CPU: 1, RAM: 1024},
		},
		LB: NodePoolConfig{
			Count:    0,
			VMConfig: CreateVMArgs{CPU: 1, RAM: 512},
		},
	}
	cfg.ApplyDefaults()
	return cfg
}

func (c *ClusterConfig) ApplyDefaults() {
	if c.ControlPlane.Role == "" {
		c.ControlPlane.Role = NodeRoleControlPlane
	}
	if c.Worker.Role == "" {
		c.Worker.Role = NodeRoleWorker
	}
	if c.LB.Role == "" {
		c.LB.Role = NodeRoleLB
	}
	if strings.TrimSpace(c.Provision.PodCIDR) == "" {
		c.Provision.PodCIDR = DefaultPodCIDR
	}
	if strings.TrimSpace(c.Provision.KubernetesVersion) == "" {
		c.Provision.KubernetesVersion = DefaultKubernetesVersion
	}
	if strings.TrimSpace(c.Provision.CNI) == "" {
		c.Provision.CNI = DefaultCNI
	}
	if strings.TrimSpace(c.Provision.CRI) == "" {
		c.Provision.CRI = DefaultCRI
	}
	if strings.TrimSpace(c.Provision.NetInterface) == "" {
		c.Provision.NetInterface = DefaultNetInterface
	}
	if c.OIDC.Enabled {
		if strings.TrimSpace(c.OIDC.UsernameClaim) == "" {
			c.OIDC.UsernameClaim = DefaultOIDCUsernameClaim
		}
		if strings.TrimSpace(c.OIDC.GroupsClaim) == "" {
			c.OIDC.GroupsClaim = DefaultOIDCGroupsClaim
		}
	}
}

// Validate checks structural invariants that must hold for any cluster
// config (registered, imported, or about to be provisioned). It assumes
// ApplyDefaults has been called.
func (c ClusterConfig) Validate() error {
	if err := ValidateClusterName(c.ClusterName); err != nil {
		return err
	}
	if err := validateClusterDomain(c.ClusterDomain); err != nil {
		return err
	}

	pools := []struct {
		label string
		pool  NodePoolConfig
	}{
		{"controlPlane", c.ControlPlane},
		{"worker", c.Worker},
		{"lb", c.LB},
	}
	for _, p := range pools {
		if p.pool.Count < 0 {
			return fmt.Errorf("%s count must not be negative", p.label)
		}
		switch p.pool.Role {
		case "", NodeRoleControlPlane, NodeRoleWorker, NodeRoleLB:
		default:
			return fmt.Errorf("%s role %q is not one of %q, %q, %q", p.label, p.pool.Role, NodeRoleControlPlane, NodeRoleWorker, NodeRoleLB)
		}
		if p.pool.VMConfig.CPU < 0 || p.pool.VMConfig.RAM < 0 {
			return fmt.Errorf("%s vmConfig cpu/ram must not be negative", p.label)
		}
		for i, d := range p.pool.VMConfig.Disks {
			if d.SizeGB < 0 {
				return fmt.Errorf("%s disk %d sizeGB must not be negative", p.label, i)
			}
			if err := validateDiskLayout(p.label, i, d); err != nil {
				return err
			}
		}
		if err := validateDiskMounts(p.label, p.pool.VMConfig.Disks); err != nil {
			return err
		}
		if err := ValidatePoolGPU(p.label, p.pool.Role, p.pool.VMConfig.GPU); err != nil {
			return err
		}
	}

	if err := c.NodeAutoscaler.Validate(); err != nil {
		return err
	}
	if err := c.OIDC.Validate(); err != nil {
		return err
	}
	if err := c.WebhookAuth.Validate(); err != nil {
		return err
	}

	prov := c.Provision
	if prov.PodCIDR != "" {
		if _, _, err := net.ParseCIDR(strings.TrimSpace(prov.PodCIDR)); err != nil {
			return fmt.Errorf("invalid podCIDR %q: %w", prov.PodCIDR, err)
		}
	}
	if vip := strings.TrimSpace(prov.ControlVIP); vip != "" && net.ParseIP(vip) == nil {
		return fmt.Errorf("invalid controlVIP %q: not an IP address", prov.ControlVIP)
	}
	if ver := strings.TrimSpace(prov.KubernetesVersion); ver != "" && !validK8sVersionRe.MatchString(ver) {
		return fmt.Errorf("invalid kubernetesVersion %q: expected e.g. %q", prov.KubernetesVersion, DefaultKubernetesVersion)
	}
	return nil
}

// validateDiskLayout checks one disk's guest-side layout fields:
// default layout takes no manager/mount; custom layout requires an
// absolute mount point other than "/" and a known manager (empty
// manager means the LVM default).
func validateDiskLayout(poolLabel string, idx int, d Disk) error {
	layout := strings.TrimSpace(strings.ToLower(d.Layout))
	switch layout {
	case "":
		if strings.TrimSpace(d.DiskManager) != "" {
			return fmt.Errorf("%s disk %d: diskManager is only valid with custom layout", poolLabel, idx)
		}
		if len(d.EffectiveMounts()) > 0 {
			return fmt.Errorf("%s disk %d: mountPoints are only valid with custom layout", poolLabel, idx)
		}
		return nil
	case DiskLayoutDefault:
		if strings.TrimSpace(d.DiskManager) != "" {
			return fmt.Errorf("%s disk %d: diskManager is only valid with custom layout", poolLabel, idx)
		}
		if len(d.EffectiveMounts()) > 0 {
			return fmt.Errorf("%s disk %d: mountPoints are only valid with custom layout", poolLabel, idx)
		}
		return nil
	case DiskLayoutCustom:
		switch strings.TrimSpace(strings.ToLower(d.DiskManager)) {
		case "", DiskManagerLVM, DiskManagerParted:
		default:
			return fmt.Errorf("%s disk %d: diskManager %q must be %q or %q", poolLabel, idx, d.DiskManager, DiskManagerLVM, DiskManagerParted)
		}
		mounts := d.EffectiveMounts()
		if len(mounts) == 0 {
			return fmt.Errorf("%s disk %d: custom layout requires at least one mount point", poolLabel, idx)
		}
		for _, mp := range mounts {
			if strings.ContainsAny(mp, "|,\n") {
				return fmt.Errorf("%s disk %d: mountPoint %q must not contain ',', '|' or newlines", poolLabel, idx, mp)
			}
			cleaned := path.Clean(mp)
			if !path.IsAbs(cleaned) || cleaned == "/" {
				return fmt.Errorf("%s disk %d: mountPoint %q must be an absolute path other than /", poolLabel, idx, mp)
			}
		}
		return nil
	default:
		return fmt.Errorf("%s disk %d: layout %q must be %q or %q", poolLabel, idx, d.Layout, DiskLayoutDefault, DiskLayoutCustom)
	}
}

// validateDiskMounts rejects duplicate mount points within one pool
// (all nodes in the pool receive the same disks); duplicates within
// a single disk's mount list count too.
// ValidatePoolGPU checks one pool's GPU request: only worker nodes may
// carry GPUs, a set GPU needs a positive count and a known vendor.
func ValidatePoolGPU(poolLabel string, role NodeRole, g *GPUConfig) error {
	if g == nil || g.Count <= 0 {
		return nil
	}
	if role != NodeRoleWorker {
		return fmt.Errorf("%s: GPUs are only supported on worker nodes", poolLabel)
	}
	if !plugins.ValidGPUVendor(g.Vendor) {
		return fmt.Errorf("%s: GPU vendor %q must be one of nvidia, amd, intel, other", poolLabel, g.Vendor)
	}
	return nil
}

func validateDiskMounts(poolLabel string, disks []Disk) error {
	seen := make(map[string]int)
	for i, d := range disks {
		if d.EffectiveLayout() != DiskLayoutCustom {
			continue
		}
		for _, m := range d.EffectiveMounts() {
			mp := path.Clean(m)
			if prev, dup := seen[mp]; dup {
				return fmt.Errorf("%s disk %d: mountPoint %q already used by disk %d", poolLabel, i, mp, prev)
			}
			seen[mp] = i
		}
	}
	return nil
}

// ParseKubernetesVersion parses a Kubernetes version ("v1.35",
// "1.35.2", ...) into components. A missing patch reads as 0.
func ParseKubernetesVersion(version string) (major, minor, patch int, ok bool) {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if !validK8sVersionRe.MatchString("v" + v) {
		return 0, 0, 0, false
	}
	parts := strings.Split(v, ".")
	nums := make([]int, 3)
	for i, p := range parts {
		if i > 2 {
			break
		}
		n, err := parseVersionPart(p)
		if err != nil {
			return 0, 0, 0, false
		}
		nums[i] = n
	}
	return nums[0], nums[1], nums[2], true
}

func parseVersionPart(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, fmt.Errorf("empty version component")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid version component %q", s)
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}

// CompareKubernetesVersions compares two Kubernetes versions
// component-wise ("v1.35.2" > "v1.35", "v1.36" > "v1.35.9") and
// returns -1, 0, or 1. Unparsable input sorts as the empty version.
func CompareKubernetesVersions(a, b string) int {
	amaj, amin, apat, _ := ParseKubernetesVersion(a)
	bmaj, bmin, bpat, _ := ParseKubernetesVersion(b)
	switch {
	case amaj != bmaj:
		return compareInts(amaj, bmaj)
	case amin != bmin:
		return compareInts(amin, bmin)
	default:
		return compareInts(apat, bpat)
	}
}

func compareInts(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// ValidateForProvision additionally checks everything provisioning itself
// requires, so bad configs fail at the API boundary instead of minutes
// into an SSH session.
func (c ClusterConfig) ValidateForProvision() error {
	if err := c.Validate(); err != nil {
		return err
	}
	if c.ControlPlane.Count < 1 {
		return fmt.Errorf("at least one control plane node is required")
	}
	sshCfg := c.Provision.SSHConfig
	if strings.TrimSpace(sshCfg.SSHKey) == "" && sshCfg.SSHPassword == "" {
		return fmt.Errorf("ssh credentials are required for provisioning (sshKey or sshPassword)")
	}
	if strings.EqualFold(strings.TrimSpace(c.Provision.CNI), "custom") && strings.TrimSpace(c.Provision.CNIManifest) == "" {
		return fmt.Errorf("custom CNI selected, but cniManifest is empty")
	}
	return nil
}

// ValidateClusterDomain checks an operator-supplied DNS domain for a
// cluster (labels only; empty is allowed and means "no DNS domain").
func ValidateClusterDomain(domain string) error { return validateClusterDomain(domain) }

func validateClusterDomain(domain string) error {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return nil
	}
	if strings.ContainsAny(domain, "/\\ \t") {
		return fmt.Errorf("invalid clusterDomain %q", domain)
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || !validDomainLabelRe.MatchString(label) {
			return fmt.Errorf("invalid clusterDomain %q", domain)
		}
	}
	return nil
}
