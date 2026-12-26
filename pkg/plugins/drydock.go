package plugins

import (
	"bytes"
	"encoding/json"
)

// PluginProvider defines the contract all infrastructure drydock plugins must implement.
type PluginProvider interface {
	GetConnectionSchema() ([]ConnFieldSchema, error)
	GetAdditionalSchema() ([]AdditionalFieldSchema, error)
	// GetSettingsSchema declares the plugin's operator-editable settings
	// (rendered dynamically in Settings → Drydocks). Return nil for none.
	// Hosts degrade gracefully for pre-existing binaries built against
	// an older SDK that lack this RPC method.
	GetSettingsSchema() ([]SettingsFieldSchema, error)
	// GetPerNodeSchema declares fields rendered per network interface
	// and per disk in the host UI (Target "network" / "disk"); values
	// arrive in Network.NetworkConfig / Disk.DiskConfig by key.
	// Return nil for none. Hosts degrade gracefully for pre-existing
	// binaries built against an older SDK that lack this RPC method.
	GetPerNodeSchema() ([]PerNodeFieldSchema, error)
	Init(config PluginConfig) error
	CreateVM(args CreateVMArgs) error
	DeleteVM(args DeleteVMArgs) error
	GetVMIP(args VMArgs) (string, error)
	StartVM(args VMArgs) error
	StopVM(args VMArgs) error
	GetVMPowerState(args VMArgs) (PowerState, error)
}

// Plugin is the host-side wrapper managing an active plugin instance and its cleanup.
type Plugin struct {
	Name     string
	Provider PluginProvider
	CloseFn  func()
}

// PluginConfig holds gob-serializable connection settings for RPC transport.
//
// Conn, Additional and Settings are distinct namespaces (a plugin may
// define the same key in more than one, and reads them separately — see
// e.g. a drydock's disksControllerType additional field). They must
// never be merged into one flat map. Settings values come from the
// operator's per-plugin settings (Settings → Drydocks), not from the
// deploy form or the stored cluster record.
type PluginConfig struct {
	Conn       map[string]string `json:"conn,omitempty" yaml:"conn"`
	Additional map[string]string `json:"additional,omitempty" yaml:"additional,omitempty"`
	Settings   map[string]string `json:"settings,omitempty" yaml:"settings,omitempty"`
}

// MarshalJSON emits the structured form
// {"conn":{...},"additional":{...},"settings":{...}}.
// UnmarshalJSON still accepts the legacy flat form for stored records,
// treating every key as a connection key.
func (p PluginConfig) MarshalJSON() ([]byte, error) {
	if len(p.Conn) == 0 && len(p.Additional) == 0 && len(p.Settings) == 0 {
		return []byte("{}"), nil
	}

	return json.Marshal(struct {
		Conn       map[string]string `json:"conn,omitempty"`
		Additional map[string]string `json:"additional,omitempty"`
		Settings   map[string]string `json:"settings,omitempty"`
	}{
		Conn:       p.Conn,
		Additional: p.Additional,
		Settings:   p.Settings,
	})
}

func (p *PluginConfig) UnmarshalJSON(data []byte) error {
	if string(bytes.TrimSpace(data)) == "null" {
		return nil
	}

	var structured struct {
		Conn       map[string]string `json:"conn"`
		Additional map[string]string `json:"additional"`
		Settings   map[string]string `json:"settings"`
	}
	if err := json.Unmarshal(data, &structured); err == nil && (structured.Conn != nil || structured.Additional != nil || structured.Settings != nil) {
		p.Conn = structured.Conn
		p.Additional = structured.Additional
		p.Settings = structured.Settings
		return nil
	}

	// Legacy flat form: every key belongs to Conn.
	var flat map[string]string
	if err := json.Unmarshal(data, &flat); err != nil {
		return err
	}
	if len(flat) == 0 {
		p.Conn = nil
		p.Additional = nil
		p.Settings = nil
		return nil
	}
	p.Conn = flat
	p.Additional = nil
	p.Settings = nil
	return nil
}
