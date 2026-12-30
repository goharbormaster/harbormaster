package plugins

// Schema field types shared by the host UI and plugins. A
// FieldTypeCredential value is a secret or a Quartermaster reference
// ("qm:<credential-id>"): the host resolves references right before
// Init/delivery, so plugins always receive the plaintext secret.
const (
	FieldTypeText       = "text"
	FieldTypePassword   = "password"
	FieldTypeNumber     = "number"
	FieldTypeStringList = "stringlist"
	FieldTypeCredential = "credential"
	FieldTypeSelect     = "select"
	FieldTypeCheckbox   = "checkbox"
)

// PowerState is a VM power state reported by drydock plugins.
type PowerState string

const (
	PowerStateOn      PowerState = "on"
	PowerStateOff     PowerState = "off"
	PowerStateUnknown PowerState = "unknown"
)

// ConnFieldSchema describes a single connection configuration field required by a plugin.
type ConnFieldSchema struct {
	Key   string `json:"key" yaml:"key"`
	Label string `json:"label" yaml:"label"`
	// Labels optionally localizes Label by language code ("ru", ...);
	// the host picks the UI language's entry and falls back to Label.
	Labels map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	// Hint is a short how-to-fill text shown by the host UI when the
	// operator presses the field's info button (press-to-show hint,
	// next to any Description). Hints localizes it by language code;
	// both fall back to Hint.
	Hint        string            `json:"hint,omitempty" yaml:"hint,omitempty"`
	Hints       map[string]string `json:"hints,omitempty" yaml:"hints,omitempty"`
	Type        string            `json:"type" yaml:"type"` // "text", "password", "number", "stringlist" (repeatable text rows; value is comma-joined), "credential" (secret or Quartermaster "qm:<id>" reference, resolved at Init)
	Placeholder string            `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	Default     string            `json:"default,omitempty" yaml:"default,omitempty"`
	// Options lists allowed values for select-typed fields. Used by
	// barrelman schemas (Alerter.GetSchema); drydock connection
	// fields do not use it. Gob decoding tolerates the extra field
	// in both directions, so older binaries remain compatible.
	Options  []string `json:"options,omitempty" yaml:"options,omitempty"`
	Required bool     `json:"required" yaml:"required"`
}

type AdditionalFieldSchema struct {
	ConnFieldSchema
	Options []string `json:"options,omitempty" yaml:"options,omitempty"`
	// Target optionally declares which per-node object the field
	// belongs to (PerNodeTargetNetwork / PerNodeTargetDisk). Only
	// meaningful in PerNodeSchema entries; empty in the classic
	// deployment-wide Additional schema.
	Target string `json:"target,omitempty" yaml:"target,omitempty"`
}

// Per-node schema targets: fields are rendered per network
// interface / per disk / per GPU in the host UI, and values are
// delivered in Network.NetworkConfig / Disk.DiskConfig /
// CreateVMArgs.GPU.Device by key.
const (
	PerNodeTargetNetwork = "network"
	PerNodeTargetDisk    = "disk"
	PerNodeTargetGPU     = "gpu"
)

// PerNodeFieldSchema is one field of a plugin's per-node schema
// (see PluginProvider.GetPerNodeSchema). It reuses the additional
// field shape plus a mandatory Target.
type PerNodeFieldSchema = AdditionalFieldSchema

// SettingsFieldSchema describes one operator-editable plugin setting:
// a server-wide plugin value (defaults/tuning such as timeouts) set in
// Settings → Drydocks, persisted by the host, and delivered to the plugin
// on every Init via PluginConfig.Settings. Distinct from Conn fields
// (per-connection credentials/endpoint) and Additional fields
// (per-deployment overrides).
type SettingsFieldSchema struct {
	Key   string `json:"key" yaml:"key"`
	Label string `json:"label" yaml:"label"`
	// Labels localizes Label by language code; Descriptions likewise
	// localizes Description. Both fall back to the singular fields.
	Labels       map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Type         string            `json:"type" yaml:"type"` // "text", "password", "number", "select", "checkbox", "stringlist", "credential" (secret or Quartermaster "qm:<id>" reference, resolved before Init)
	Placeholder  string            `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	Default      string            `json:"default,omitempty" yaml:"default,omitempty"`
	Required     bool              `json:"required" yaml:"required"`
	Options      []string          `json:"options,omitempty" yaml:"options,omitempty"`
	Description  string            `json:"description,omitempty" yaml:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty" yaml:"descriptions,omitempty"`
	// Hint is a short how-to-fill text shown next to Description in
	// the host UI's press-to-show field hints. Hints localizes it.
	Hint  string            `json:"hint,omitempty" yaml:"hint,omitempty"`
	Hints map[string]string `json:"hints,omitempty" yaml:"hints,omitempty"`
}
