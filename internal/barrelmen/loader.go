package barrelmen

import (
	"fmt"
	"log/slog"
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

// PluginBinaryPath resolves the platform-specific path for a barrelman
// binary under baseDir (<baseDir>/<GOOS>/<GOARCH>/<name>.hbp). An empty
// baseDir falls back to "plugins/barrelmen" relative to the working
// directory (historical behaviour, mirroring drydocks).
func PluginBinaryPath(baseDir, name string) (string, error) {
	cleanName := filepath.Base(strings.TrimSpace(name))
	cleanName = strings.TrimSuffix(cleanName, model.BarrelmanBinaryExt)
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		return "", fmt.Errorf("invalid barrelman name %q", name)
	}
	if strings.TrimSpace(baseDir) == "" {
		baseDir = filepath.Join("plugins", "barrelmen")
	}
	return filepath.Join(baseDir, runtime.GOOS, runtime.GOARCH, cleanName+model.BarrelmanBinaryExt), nil
}

func dispenseBarrelmanPath(pluginPath string) (model.Alerter, func(), error) {
	info, err := os.Stat(pluginPath)
	if err != nil {
		return nil, nil, fmt.Errorf("barrelman plugin %s not found: %w", pluginPath, err)
	}
	if info.IsDir() {
		return nil, nil, fmt.Errorf("barrelman path %s is a directory, expected executable binary", pluginPath)
	}

	pluginCmd := exec.Command(pluginPath)
	proc.Hide(pluginCmd)
	pClient := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig:  model.Handshake,
		Plugins:          model.AlerterPluginMap,
		Cmd:              pluginCmd,
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolNetRPC},
		Logger:           logger.NewHCLogAdapter(slog.Default()),
	})

	rpcClient, err := pClient.Client()
	if err != nil {
		pClient.Kill()
		return nil, nil, fmt.Errorf("connect to barrelman plugin %s: %w", pluginPath, err)
	}

	raw, err := rpcClient.Dispense(model.AlerterPluginName)
	if err != nil {
		pClient.Kill()
		return nil, nil, fmt.Errorf("dispense %s barrelman plugin %s: %w", model.AlerterPluginName, pluginPath, err)
	}

	alerter, ok := raw.(model.Alerter)
	if !ok {
		pClient.Kill()
		return nil, nil, fmt.Errorf("invalid barrelman interface in %s", pluginPath)
	}
	return alerter, pClient.Kill, nil
}

func dispenseBarrelman(baseDir, name string) (model.Alerter, func(), error) {
	pluginPath, err := PluginBinaryPath(baseDir, name)
	if err != nil {
		return nil, nil, err
	}
	return dispenseBarrelmanPath(pluginPath)
}

type schemaCacheKey struct {
	path    string
	modNano int64
	size    int64
}

// schemaCache avoids relaunching barrelman processes on every list or
// test send; entries invalidate on binary mtime/size change.
var schemaCache sync.Map // map[schemaCacheKey][]model.ConnFieldSchema

// LoadBarrelmanSchema launches the plugin once to query its connection
// schema (without Init), cached by path/mtime/size.
func LoadBarrelmanSchema(baseDir, name string) ([]model.ConnFieldSchema, error) {
	pluginPath, err := PluginBinaryPath(baseDir, name)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(pluginPath)
	if err != nil {
		return nil, fmt.Errorf("barrelman plugin %q not found at %s: %w", name, pluginPath, err)
	}
	key := schemaCacheKey{path: pluginPath, modNano: info.ModTime().UnixNano(), size: info.Size()}
	if cached, ok := schemaCache.Load(key); ok {
		return cached.([]model.ConnFieldSchema), nil
	}
	alerter, closeFn, err := dispenseBarrelmanPath(pluginPath)
	if err != nil {
		return nil, err
	}
	defer closeFn()
	schema, err := alerter.GetSchema()
	if err != nil {
		return nil, err
	}
	if schema == nil {
		schema = []model.ConnFieldSchema{}
	}
	schemaCache.Store(key, schema)
	return schema, nil
}

// ValidateBarrelmanFile launches a staged upload by path and queries
// its schema (install-time validation, mirroring drydock installs).
func ValidateBarrelmanFile(pluginPath string) ([]model.ConnFieldSchema, error) {
	alerter, closeFn, err := dispenseBarrelmanPath(pluginPath)
	if err != nil {
		return nil, err
	}
	defer closeFn()
	return alerter.GetSchema()
}

// NotifyBarrelman launches the plugin, initializes it with the
// operator-configured connection values, delivers one alert, and
// shuts the process down.
func NotifyBarrelman(baseDir, name string, conn map[string]string, alert model.Alert) error {
	alerter, closeFn, err := dispenseBarrelman(baseDir, name)
	if err != nil {
		return err
	}
	defer closeFn()
	if err := alerter.Init(conn); err != nil {
		return fmt.Errorf("init barrelman %s: %w", name, err)
	}
	if err := alerter.Notify(alert); err != nil {
		return fmt.Errorf("barrelman %s notify: %w", name, err)
	}
	return nil
}
