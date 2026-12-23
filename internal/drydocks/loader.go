package drydocks

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/hashicorp/go-plugin"

	"github.com/goharbormaster/harbormaster/internal/logger"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/proc"
)

// PluginBinaryPath resolves and validates the platform-specific path for a
// drydock plugin binary under baseDir (<baseDir>/<GOOS>/<GOARCH>/<name>.hdp).
// An empty baseDir falls back to "plugins/drydocks" relative to the
// working directory (historical behaviour).
func PluginBinaryPath(baseDir, name string) (string, error) {
	cleanName := filepath.Base(strings.TrimSpace(name))
	cleanName = strings.TrimSuffix(cleanName, model.DrydockBinaryExt)
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		return "", fmt.Errorf("invalid plugin name %q", name)
	}
	if strings.TrimSpace(baseDir) == "" {
		baseDir = filepath.Join("plugins", "drydocks")
	}
	return filepath.Join(baseDir, runtime.GOOS, runtime.GOARCH, cleanName+model.DrydockBinaryExt), nil
}

// dispensePlugin launches the plugin subprocess and dispenses the raw PluginProvider without calling Init.
func dispensePlugin(baseDir, name string) (model.PluginProvider, func(), error) {
	pluginPath, err := PluginBinaryPath(baseDir, name)
	if err != nil {
		return nil, nil, err
	}

	info, err := os.Stat(pluginPath)
	if err != nil {
		return nil, nil, fmt.Errorf("plugin %q not found at %s: %w", name, pluginPath, err)
	}
	if info.IsDir() {
		return nil, nil, fmt.Errorf("plugin path %s is a directory, expected executable binary", pluginPath)
	}

	pluginCmd := exec.Command(pluginPath)
	proc.Hide(pluginCmd)
	pClient := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig: model.Handshake,
		Plugins:         model.PluginMap,
		Cmd:             pluginCmd,
		AllowedProtocols: []plugin.Protocol{
			plugin.ProtocolNetRPC,
		},
		Logger: logger.NewHCLogAdapter(slog.Default()),
	})

	rpcClient, err := pClient.Client()
	if err != nil {
		pClient.Kill()
		return nil, nil, fmt.Errorf("connect to plugin %s: %w", pluginPath, err)
	}

	raw, err := rpcClient.Dispense(model.DrydockPluginName)
	if err != nil {
		pClient.Kill()
		return nil, nil, fmt.Errorf("dispense %s plugin %s: %w", model.DrydockPluginName, pluginPath, err)
	}

	provider, ok := raw.(model.PluginProvider)
	if !ok {
		pClient.Kill()
		return nil, nil, fmt.Errorf("invalid plugin interface in %s", pluginPath)
	}

	return provider, pClient.Kill, nil
}

// LoadPlugin launches, dispenses, and initializes a drydock plugin with connection config.
func LoadPlugin(baseDir, name string, config model.PluginConfig) (model.PluginProvider, func(), error) {
	if strings.TrimSpace(name) == "" {
		return nil, nil, errors.New("plugin name is required")
	}

	provider, closeFn, err := dispensePlugin(baseDir, name)
	if err != nil {
		return nil, nil, err
	}

	// Legacy records stored plugin config in a flat map (all keys in Conn).
	// Move any keys the plugin declares as Additional back to Additional so
	// plugins reading config.Additional keep working with old records.
	if schema, schemaErr := provider.GetAdditionalSchema(); schemaErr == nil {
		config = withAdditionalKeysMigrated(config, schema)
	} else {
		slog.Warn("failed to query plugin additional schema for legacy config migration", "plugin", name, "error", schemaErr)
	}

	if err := provider.Init(config); err != nil {
		closeFn()
		return nil, nil, fmt.Errorf("init %s drydock: %w", name, err)
	}

	return provider, closeFn, nil
}

// withAdditionalKeysMigrated moves schema-declared Additional keys from Conn
// to Additional (without overwriting existing Additional values) and returns
// the adjusted config. The input maps are not mutated when a move happens.
func withAdditionalKeysMigrated(cfg model.PluginConfig, schema []model.AdditionalFieldSchema) model.PluginConfig {
	moved := false
	for _, field := range schema {
		if _, inConn := cfg.Conn[field.Key]; inConn {
			if _, inAdditional := cfg.Additional[field.Key]; !inAdditional {
				moved = true
				break
			}
		}
	}
	if !moved {
		return cfg
	}

	out := model.PluginConfig{
		Conn:       maps.Clone(cfg.Conn),
		Additional: maps.Clone(cfg.Additional),
		Settings:   maps.Clone(cfg.Settings),
	}
	if out.Additional == nil {
		out.Additional = make(map[string]string)
	}
	for _, field := range schema {
		if val, inConn := out.Conn[field.Key]; inConn {
			if _, inAdditional := out.Additional[field.Key]; !inAdditional {
				out.Additional[field.Key] = val
				delete(out.Conn, field.Key)
			}
		}
	}
	return out
}

type schemaPair struct {
	conn       []model.ConnFieldSchema
	additional []model.AdditionalFieldSchema
	perNode    []model.PerNodeFieldSchema
	settings   []model.SettingsFieldSchema
}

type schemaCacheKey struct {
	path    string
	modNano int64
	size    int64
}

// schemaCache avoids relaunching plugin processes on every drydock list
// or upload validation; entries invalidate on binary mtime/size change.
var schemaCache sync.Map // map[schemaCacheKey]schemaPair

// LoadPluginSchema launches the plugin ONCE to query all configuration
// schemas (connection, additional, per-node, settings) without calling
// Init (previously multiple launches per query). The per-node and
// settings schemas are best-effort: binaries built against an older
// SDK have no such RPC methods and simply yield empty schemas.
func LoadPluginSchema(baseDir, platform string) ([]model.ConnFieldSchema, []model.AdditionalFieldSchema, []model.PerNodeFieldSchema, []model.SettingsFieldSchema, error) {
	pluginPath, err := PluginBinaryPath(baseDir, platform)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	info, err := os.Stat(pluginPath)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("plugin %q not found at %s: %w", platform, pluginPath, err)
	}
	key := schemaCacheKey{path: pluginPath, modNano: info.ModTime().UnixNano(), size: info.Size()}
	if cached, ok := schemaCache.Load(key); ok {
		pair := cached.(schemaPair)
		return pair.conn, pair.additional, pair.perNode, pair.settings, nil
	}

	provider, closeFn, err := dispensePlugin(baseDir, platform)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer closeFn()

	conn, err := provider.GetConnectionSchema()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	additional, err := provider.GetAdditionalSchema()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	perNode, err := provider.GetPerNodeSchema()
	if err != nil {
		slog.Debug("plugin per-node schema unavailable (older plugin binary?)", "plugin", platform, "error", err)
		perNode = nil
	}
	settings, err := provider.GetSettingsSchema()
	if err != nil {
		slog.Debug("plugin settings schema unavailable (older plugin binary?)", "plugin", platform, "error", err)
		settings = nil
	}
	schemaCache.Store(key, schemaPair{conn: conn, additional: additional, perNode: perNode, settings: settings})
	return conn, additional, perNode, settings, nil
}

// LoadPluginConnSchema is retained for callers needing only the connection
// schema; it shares the LoadPluginSchema cache/dispense.
func LoadPluginConnSchema(baseDir, platform string) ([]model.ConnFieldSchema, error) {
	conn, _, _, _, err := LoadPluginSchema(baseDir, platform)
	return conn, err
}

// LoadPluginAdditionalSchema is retained for callers needing only the
// additional schema; it shares the LoadPluginSchema cache/dispense.
func LoadPluginAdditionalSchema(baseDir, platform string) ([]model.AdditionalFieldSchema, error) {
	_, additional, _, _, err := LoadPluginSchema(baseDir, platform)
	return additional, err
}

// LoadPluginPerNodeSchema returns only the per-node schema; it
// shares the LoadPluginSchema cache/dispense.
func LoadPluginPerNodeSchema(baseDir, platform string) ([]model.PerNodeFieldSchema, error) {
	_, _, perNode, _, err := LoadPluginSchema(baseDir, platform)
	return perNode, err
}

// LoadPluginSettingsSchema returns only the plugin-settings schema; it
// shares the LoadPluginSchema cache/dispense.
func LoadPluginSettingsSchema(baseDir, platform string) ([]model.SettingsFieldSchema, error) {
	_, _, _, settings, err := LoadPluginSchema(baseDir, platform)
	return settings, err
}

func NewDrydock(baseDir, name string, config model.PluginConfig) (*Drydock, error) {
	provider, closeFn, err := LoadPlugin(baseDir, name, config)
	if err != nil {
		return nil, fmt.Errorf("create plugin: %w", err)
	}

	slog.Debug("initiated plugin", "platform", name)

	return &Drydock{
		Plugin: model.Plugin{
			Name:     name,
			Provider: provider,
			CloseFn:  closeFn,
		},
		config: config,
	}, nil
}

func (d *Drydock) Close() {
	if d != nil && d.CloseFn != nil {
		d.CloseFn()
		d.CloseFn = nil
	}
}
