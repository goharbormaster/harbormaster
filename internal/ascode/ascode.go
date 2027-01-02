// Package ascode implements HarborMaster-as-Code: the harbor.yaml
// fleet spec (load/validate/env-expansion), redacted export of live
// state, and the plan diff engine. It is client-side only — apply
// reuses the same spec types.
package ascode

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/pkg/plugins"
	"gopkg.in/yaml.v3"
)

// FleetSpec is the harbor.yaml document (version 1).
type FleetSpec struct {
	Version  int           `yaml:"version"`
	Settings *SettingsSpec `yaml:"settings,omitempty"`
	Domains  []DomainSpec  `yaml:"domains,omitempty"`
	Clusters []ClusterSpec `yaml:"clusters,omitempty"`
	Apps     []AppSpec     `yaml:"apps,omitempty"`
}

type SettingsSpec struct {
	NodeAutoscaler  *GlobalAutoscalerSpec `yaml:"nodeAutoscaler,omitempty"`
	AppRepositories []AppRepositorySpec   `yaml:"appRepositories,omitempty"`
	Updates         *UpdatesSpec          `yaml:"updates,omitempty"`
	Pluto           *ToolSpec             `yaml:"pluto,omitempty"`
	Trivy           *ToolSpec             `yaml:"trivy,omitempty"`
}

type GlobalAutoscalerSpec struct {
	Enabled                     bool `yaml:"enabled"`
	ScaleDownEnabled            bool `yaml:"scaleDownEnabled"`
	PendingThresholdMinutes     int  `yaml:"pendingThresholdMinutes"`
	CooldownMinutes             int  `yaml:"cooldownMinutes"`
	ScaleUpUtilizationPercent   int  `yaml:"scaleUpUtilizationPercent"`
	ScaleDownUtilizationPercent int  `yaml:"scaleDownUtilizationPercent"`
}

type AppRepositorySpec struct {
	Name   string `yaml:"name"`
	Source string `yaml:"source"`
	Path   string `yaml:"path,omitempty"`
	Branch string `yaml:"branch,omitempty"`
}

type UpdatesSpec struct {
	CheckIntervalMinutes int `yaml:"checkIntervalMinutes"`
}

type ToolSpec struct {
	BinPath       string `yaml:"binPath,omitempty"`
	AllowDownload bool   `yaml:"allowDownload"`
}

type DomainSpec struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	Users       []string `yaml:"users,omitempty"`
	Groups      []string `yaml:"groups,omitempty"`
	LocalGroups []string `yaml:"localGroups,omitempty"`
}

type PoolSpec struct {
	Count int `yaml:"count"`
	CPU   int `yaml:"cpu,omitempty"`
	RAM   int `yaml:"ram,omitempty"`
	// GPU attaches accelerators to every node of the pool (worker pool
	// only) - same shape as the API's pool GPU config.
	GPU *plugins.GPUConfig `yaml:"gpu,omitempty"`
}

type PoolsSpec struct {
	ControlPlane PoolSpec `yaml:"controlPlane"`
	Worker       PoolSpec `yaml:"worker"`
	LB           PoolSpec `yaml:"lb"`
}

type ExistingNodeSpec struct {
	Name string `yaml:"name,omitempty"`
	IP   string `yaml:"ip"`
	Role string `yaml:"role"`
	// Per-node SSH credential overrides (empty = cluster SSH
	// config). sshPassword must be a ${ENV} reference; export
	// never emits per-node SSH fields.
	SSHUser     string `yaml:"sshUser,omitempty"`
	SSHPassword string `yaml:"sshPassword,omitempty"`
	SSHKey      string `yaml:"sshKey,omitempty"`
}

type ProvisionSpec struct {
	KubernetesVersion string            `yaml:"kubernetesVersion,omitempty"`
	CNI               string            `yaml:"cni,omitempty"`
	CNIManifest       string            `yaml:"cniManifest,omitempty"`
	CRI               string            `yaml:"cri,omitempty"`
	CRIFields         map[string]string `yaml:"criFields,omitempty"`
	CSI               string            `yaml:"csi,omitempty"`
	CSIFields         map[string]string `yaml:"csiFields,omitempty"`
	CSIValues         string            `yaml:"csiValues,omitempty"`
	GPU               string            `yaml:"gpu,omitempty"`
	GPUFields         map[string]string `yaml:"gpuFields,omitempty"`
	GPUValues         string            `yaml:"gpuValues,omitempty"`
	ControlVIP        string            `yaml:"controlVIP,omitempty"`
	PodCIDR           string            `yaml:"podCIDR,omitempty"`
	NetInterface      string            `yaml:"netInterface,omitempty"`
	KubeVIPImage      string            `yaml:"kubeVIPImage,omitempty"`
	// SSH credentials for provisioning (used when apply creates
	// a cluster; never exported).
	// Hand-written specs only: export never emits them. sshPassword
	// must be a ${ENV} ref (plaintext is rejected by Validate);
	// sshKey is a key-file path on the server host.
	SSHUser         string `yaml:"sshUser,omitempty"`
	SSHPassword     string `yaml:"sshPassword,omitempty"`
	SSHKey          string `yaml:"sshKey,omitempty"`
	InsecureHostKey bool   `yaml:"insecureHostKey,omitempty"`
}

type AutoscalerSpec struct {
	Enabled                     bool `yaml:"enabled"`
	MinWorkers                  int  `yaml:"minWorkers"`
	MaxWorkers                  int  `yaml:"maxWorkers"`
	ScaleDownEnabled            bool `yaml:"scaleDownEnabled"`
	PendingThresholdMinutes     int  `yaml:"pendingThresholdMinutes"`
	CooldownMinutes             int  `yaml:"cooldownMinutes"`
	ScaleUpUtilizationPercent   int  `yaml:"scaleUpUtilizationPercent"`
	ScaleDownUtilizationPercent int  `yaml:"scaleDownUtilizationPercent"`
}

// BackupSpec is a cluster's Velero auto-backup schedule
// (intervalMinutes 0 = off; 30/60/360/1440 when on).
type BackupSpec struct {
	IntervalMinutes int `yaml:"intervalMinutes"`
}

type OidcSpec struct {
	Enabled        bool              `yaml:"enabled"`
	IssuerURL      string            `yaml:"issuerUrl,omitempty"`
	ClientID       string            `yaml:"clientId,omitempty"`
	UsernameClaim  string            `yaml:"usernameClaim,omitempty"`
	GroupsClaim    string            `yaml:"groupsClaim,omitempty"`
	ProviderAppID  string            `yaml:"providerAppId,omitempty"`
	ProviderFields map[string]string `yaml:"providerFields,omitempty"`
}

type WebhookSpec struct {
	Enabled               bool   `yaml:"enabled"`
	URL                   string `yaml:"url,omitempty"`
	InsecureSkipTLSVerify bool   `yaml:"insecureSkipTlsVerify,omitempty"`
}

type ClusterSpec struct {
	Name           string             `yaml:"name"`
	ID             string             `yaml:"id,omitempty"`
	Platform       string             `yaml:"platform,omitempty"`
	Domain         string             `yaml:"domain,omitempty"`
	Conn           map[string]string  `yaml:"conn,omitempty"`
	Additional     map[string]string  `yaml:"additional,omitempty"`
	Pools          *PoolsSpec         `yaml:"pools,omitempty"`
	ExistingNodes  []ExistingNodeSpec `yaml:"existingNodes,omitempty"`
	Kubeconfig     string             `yaml:"kubeconfig,omitempty"`
	Provision      *ProvisionSpec     `yaml:"provision,omitempty"`
	NodeAutoscaler *AutoscalerSpec    `yaml:"nodeAutoscaler,omitempty"`
	OIDC           *OidcSpec          `yaml:"oidc,omitempty"`
	WebhookAuth    *WebhookSpec       `yaml:"webhookAuth,omitempty"`
	Backup         *BackupSpec        `yaml:"backup,omitempty"`
}

type AppSpec struct {
	Cluster   string            `yaml:"cluster"`
	App       string            `yaml:"app"`
	Namespace string            `yaml:"namespace,omitempty"`
	Release   string            `yaml:"release,omitempty"`
	Values    string            `yaml:"values,omitempty"`
	Fields    map[string]string `yaml:"fields,omitempty"`
}

// LoadSpec strictly parses a harbor.yaml document (unknown fields are
// errors). It does not expand ${ENV} references.
func LoadSpec(data []byte) (*FleetSpec, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var spec FleetSpec
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("parse fleet spec: %w", err)
	}
	return &spec, nil
}

// Marshal renders the spec as canonical YAML (stable key order comes
// from the struct definitions; slices are sorted by Normalize).
func Marshal(spec *FleetSpec) ([]byte, error) {
	Normalize(spec)
	out, err := yaml.Marshal(spec)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Normalize sorts slices/maps into canonical order for diffing and
// export. It does not mutate semantics.
func Normalize(spec *FleetSpec) {
	if spec == nil {
		return
	}
	sort.Slice(spec.Domains, func(i, j int) bool {
		return strings.ToLower(spec.Domains[i].Name) < strings.ToLower(spec.Domains[j].Name)
	})
	for i := range spec.Domains {
		sort.Strings(spec.Domains[i].Users)
		sort.Strings(spec.Domains[i].Groups)
		sort.Strings(spec.Domains[i].LocalGroups)
	}
	sort.Slice(spec.Clusters, func(i, j int) bool {
		if spec.Clusters[i].Name == spec.Clusters[j].Name {
			return spec.Clusters[i].ID < spec.Clusters[j].ID
		}
		return strings.ToLower(spec.Clusters[i].Name) < strings.ToLower(spec.Clusters[j].Name)
	})
	for i := range spec.Clusters {
		nodes := spec.Clusters[i].ExistingNodes
		sort.Slice(nodes, func(a, b int) bool {
			if nodes[a].Name == nodes[b].Name {
				return nodes[a].IP < nodes[b].IP
			}
			return nodes[a].Name < nodes[b].Name
		})
	}
	sort.Slice(spec.Apps, func(i, j int) bool {
		if spec.Apps[i].Cluster != spec.Apps[j].Cluster {
			return spec.Apps[i].Cluster < spec.Apps[j].Cluster
		}
		if spec.Apps[i].Namespace != spec.Apps[j].Namespace {
			return spec.Apps[i].Namespace < spec.Apps[j].Namespace
		}
		return appKey(spec.Apps[i]) < appKey(spec.Apps[j])
	})
}

func appKey(a AppSpec) string {
	release := a.Release
	if release == "" {
		release = a.App
	}
	return release
}

var envRefRe = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

// IsEnvRef reports whether v is exactly one ${VAR} reference.
func IsEnvRef(v string) bool { return envRefRe.MatchString(v) }

// EnvRefName derives the canonical env-var name for a secret field
// key ("dbPassword" -> "DB_PASSWORD").
func EnvRefName(key string) string {
	var b strings.Builder
	for i, r := range key {
		switch {
		case r >= 'A' && r <= 'Z':
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r)
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 'a' + 'A')
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// SecretLikeKey reports whether a field key looks secret-bearing.
func SecretLikeKey(key string) bool {
	k := strings.ToLower(key)
	for _, marker := range []string{"password", "passwd", "token", "secret", "apikey", "api_key", "privatekey", "private_key", "accesskey", "access_key"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}

// RedactSecrets replaces secret-looking values with ${ENV} refs named
// after their key (already-ref values pass through).
func RedactSecrets(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if v != "" && SecretLikeKey(k) && !IsEnvRef(v) {
			out[k] = "${" + EnvRefName(k) + "}"
		} else {
			out[k] = v
		}
	}
	return out
}

// ExpandEnv returns a copy of the spec with every ${VAR} reference in
// string values replaced from the environment. Missing variables are
// an error naming the first missing variable.
func ExpandEnv(spec *FleetSpec) (*FleetSpec, error) {
	data, err := yaml.Marshal(spec)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := yaml.Unmarshal(data, &generic); err != nil {
		return nil, err
	}
	expanded, err := expandValue(generic)
	if err != nil {
		return nil, err
	}
	out, err := yaml.Marshal(expanded)
	if err != nil {
		return nil, err
	}
	loaded, err := LoadSpec(out)
	if err != nil {
		return nil, fmt.Errorf("expanded spec: %w", err)
	}
	return loaded, nil
}

func expandValue(v any) (any, error) {
	switch t := v.(type) {
	case string:
		m := envRefRe.FindStringSubmatch(t)
		if m == nil {
			// Also expand embedded refs (e.g. URLs with ${HOST}).
			return expandEmbedded(t)
		}
		val, ok := os.LookupEnv(m[1])
		if !ok {
			return nil, fmt.Errorf("environment variable %s is not set (referenced by the spec)", m[1])
		}
		return val, nil
	case map[string]any:
		for k, elem := range t {
			expanded, err := expandValue(elem)
			if err != nil {
				return nil, err
			}
			t[k] = expanded
		}
		return t, nil
	case []any:
		for i, elem := range t {
			expanded, err := expandValue(elem)
			if err != nil {
				return nil, err
			}
			t[i] = expanded
		}
		return t, nil
	default:
		return v, nil
	}
}

var embeddedRefRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func expandEmbedded(s string) (string, error) {
	var firstErr error
	out := embeddedRefRe.ReplaceAllStringFunc(s, func(match string) string {
		name := embeddedRefRe.FindStringSubmatch(match)[1]
		val, ok := os.LookupEnv(name)
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("environment variable %s is not set (referenced by the spec)", name)
			}
			return match
		}
		return val
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// Validate checks the spec's internal consistency (no server needed):
// version, unique names, exactly one cluster source, existing-node
// sanity, app cluster references, and secret hygiene.
func Validate(spec *FleetSpec) error {
	var errs []string
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf(format, args...))
	}
	if spec == nil {
		return fmt.Errorf("empty fleet spec")
	}
	if spec.Version != 1 {
		fail("version must be 1, got %d", spec.Version)
	}

	clusterNames := map[string]bool{}
	for i, c := range spec.Clusters {
		where := fmt.Sprintf("clusters[%d]", i)
		if strings.TrimSpace(c.Name) == "" {
			fail("%s: name is required", where)
			continue
		}
		where = fmt.Sprintf("cluster %q", c.Name)
		if clusterNames[strings.ToLower(c.Name)] {
			fail("%s: duplicate cluster name (names must be unique per file; use id to pin one)", c.Name)
		}
		clusterNames[strings.ToLower(c.Name)] = true

		sources := 0
		if strings.TrimSpace(c.Platform) != "" && !strings.EqualFold(c.Platform, "existing") {
			sources++
		}
		if len(c.ExistingNodes) > 0 {
			sources++
		}
		if strings.TrimSpace(c.Kubeconfig) != "" {
			sources++
		}
		if sources != 1 {
			fail("%s: exactly one source required (platform, existingNodes, or kubeconfig)", where)
		}
		if len(c.ExistingNodes) > 0 {
			if err := validateExistingNodes(c.ExistingNodes); err != nil {
				fail("%s: %v", where, err)
			}
			for idx, n := range c.ExistingNodes {
				if n.SSHPassword != "" && !IsEnvRef(n.SSHPassword) {
					fail("%s.existingNodes[%d].sshPassword: plaintext secret value — store a ${ENV} reference instead", where, idx)
				}
			}
		}
		checkSecretMap(c.Conn, where+".conn", fail)
		checkSecretMap(c.Additional, where+".additional", fail)
		if c.OIDC != nil {
			checkSecretMap(c.OIDC.ProviderFields, where+".oidc.providerFields", fail)
		}
		if c.Backup != nil && !model.AllowedBackupIntervals[c.Backup.IntervalMinutes] {
			fail("%s.backup.intervalMinutes must be one of 0 (off), 30, 60, 360, 1440", where)
		}
		if c.Provision != nil && c.Provision.SSHPassword != "" && !IsEnvRef(c.Provision.SSHPassword) {
			fail("%s.provision.sshPassword: plaintext secret value — store a ${ENV} reference instead", where)
		}
		if c.Pools != nil && (c.Pools.ControlPlane.Count < 0 || c.Pools.Worker.Count < 0 || c.Pools.LB.Count < 0) {
			fail("%s: pool counts must be >= 0", where)
		}
		if c.Pools != nil {
			for _, pool := range []struct {
				name string
				spec PoolSpec
			}{
				{"controlPlane", c.Pools.ControlPlane},
				{"worker", c.Pools.Worker},
				{"lb", c.Pools.LB},
			} {
				role := model.NodeRoleControlPlane
				if pool.name == "worker" {
					role = model.NodeRoleWorker
				}
				if err := model.ValidatePoolGPU(pool.name, role, pool.spec.GPU); err != nil {
					fail("%s.pools: %v", where, err)
				}
			}
		}
	}

	domainNames := map[string]bool{}
	for i, d := range spec.Domains {
		if strings.TrimSpace(d.Name) == "" {
			fail("domains[%d]: name is required", i)
			continue
		}
		if domainNames[strings.ToLower(d.Name)] {
			fail("domain %q: duplicate domain name", d.Name)
		}
		domainNames[strings.ToLower(d.Name)] = true
	}

	seenApps := map[string]bool{}
	for i, a := range spec.Apps {
		where := fmt.Sprintf("apps[%d]", i)
		if strings.TrimSpace(a.Cluster) == "" {
			fail("%s: cluster is required", where)
		} else if !clusterNames[strings.ToLower(a.Cluster)] {
			// Cluster may also be referenced by its pinned id.
			foundByID := false
			for _, c := range spec.Clusters {
				if c.ID != "" && c.ID == a.Cluster {
					foundByID = true
					break
				}
			}
			if !foundByID {
				fail("%s: unknown cluster %q (declare it under clusters first)", where, a.Cluster)
			}
		}
		if strings.TrimSpace(a.App) == "" {
			fail("%s: app is required", where)
		}
		key := strings.ToLower(a.Cluster) + "/" + strings.ToLower(a.Namespace) + "/" + strings.ToLower(appKey(a))
		if seenApps[key] {
			fail("%s: duplicate app entry (cluster+namespace+release)", where)
		}
		seenApps[key] = true
		checkSecretMap(a.Fields, fmt.Sprintf("%s (%s).fields", where, a.App), fail)
	}

	if spec.Settings != nil {
		for i, r := range spec.Settings.AppRepositories {
			if strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Source) == "" {
				fail("settings.appRepositories[%d]: name and source are required", i)
			}
			if hasURLPassword(r.Source) {
				fail("settings.appRepositories[%d] (%s): source URL embeds a password — use an env ref (${VAR}) instead", i, r.Name)
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func checkSecretMap(m map[string]string, where string, fail func(string, ...any)) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := m[k]
		if v != "" && SecretLikeKey(k) && !IsEnvRef(v) {
			fail("%s.%s: plaintext secret value — store a ${ENV} reference instead", where, k)
		}
	}
}

func validateExistingNodes(nodes []ExistingNodeSpec) error {
	modelNodes := make([]model.Node, len(nodes))
	for i, n := range nodes {
		modelNodes[i] = model.Node{Name: n.Name, IP: n.IP, Role: model.NodeRole(n.Role), SSHUser: n.SSHUser, SSHPassword: n.SSHPassword, SSHKey: n.SSHKey}
	}
	_, err := model.NormalizeExistingNodes(modelNodes)
	return err
}

func hasURLPassword(raw string) bool {
	// scheme://user:password@host — look for ':' before-social '@' in authority.
	s := raw
	idx := strings.Index(s, "://")
	if idx < 0 {
		return false
	}
	rest := s[idx+3:]
	at := strings.Index(rest, "@")
	if at < 0 {
		return false
	}
	userinfo := rest[:at]
	return strings.Contains(userinfo, ":")
}
