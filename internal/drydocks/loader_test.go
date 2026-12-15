package drydocks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// The renew command must clear the PERSISTENT systemd-networkd lease
// files copied from the template (/var/lib/systemd/network/lease-*),
// not just runtime state — otherwise networkd re-requests the
// template's remembered IP after restart and clones keep colliding.
func TestBuildMachineIDAndDHCPRenewCmdClearsPersistentNetworkdLeases(t *testing.T) {
	cmd := buildMachineIDAndDHCPRenewCmd("ens33")
	for _, want := range []string{
		"/var/lib/systemd/network/lease-*",
		"/run/systemd/netif/leases/*",
		"systemd-machine-id-setup || true",
		"grep -oE \"dev [^ ]+\"",
		"systemctl restart wicked",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("renew cmd missing %q:\n%s", want, cmd)
		}
	}
}

func TestWithAdditionalKeysMigrated(t *testing.T) {
	schema := []model.AdditionalFieldSchema{
		{ConnFieldSchema: model.ConnFieldSchema{Key: "disksControllerType"}},
	}

	cfg := model.PluginConfig{
		Conn:       map[string]string{"baseURL": "http://127.0.0.1:8697", "disksControllerType": "pvscsi"},
		Additional: map[string]string{},
	}
	got := withAdditionalKeysMigrated(cfg, schema)
	if got.Additional["disksControllerType"] != "pvscsi" {
		t.Errorf("additional key not migrated: %+v", got)
	}
	if _, leaked := got.Conn["disksControllerType"]; leaked {
		t.Errorf("key left in conn after migration: %+v", got)
	}
	if got.Conn["baseURL"] != "http://127.0.0.1:8697" {
		t.Errorf("baseURL disturbed: %+v", got)
	}
	// Input must not be mutated.
	if cfg.Conn["disksControllerType"] != "pvscsi" {
		t.Errorf("input config mutated: %+v", cfg)
	}
}

func TestWithAdditionalKeysMigratedDoesNotOverwrite(t *testing.T) {
	schema := []model.AdditionalFieldSchema{
		{ConnFieldSchema: model.ConnFieldSchema{Key: "disksControllerType"}},
	}
	cfg := model.PluginConfig{
		Conn:       map[string]string{"disksControllerType": "buslogic"},
		Additional: map[string]string{"disksControllerType": "pvscsi"},
	}
	got := withAdditionalKeysMigrated(cfg, schema)
	if got.Additional["disksControllerType"] != "pvscsi" {
		t.Errorf("existing additional value overwritten: %+v", got)
	}
}

func TestWithAdditionalKeysMigratedNoSchemaIsNoop(t *testing.T) {
	cfg := model.PluginConfig{Conn: map[string]string{"a": "1"}}
	got := withAdditionalKeysMigrated(cfg, nil)
	if got.Conn["a"] != "1" || len(got.Additional) != 0 {
		t.Errorf("empty schema must be a noop: %+v", got)
	}
}

func TestLoadPluginSchemaCacheHitAndInvalidation(t *testing.T) {
	baseDir := t.TempDir()
	pluginPath, err := PluginBinaryPath(baseDir, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(pluginPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pluginPath, []byte("not a real binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Prime the cache for the current file identity: the loader must
	// return the cached schema without launching the (invalid) binary.
	info, _ := os.Stat(pluginPath)
	key := schemaCacheKey{path: pluginPath, modNano: info.ModTime().UnixNano(), size: info.Size()}
	wantConn := []model.ConnFieldSchema{{Key: "baseURL"}}
	schemaCache.Store(key, schemaPair{conn: wantConn, additional: nil})

	conn, _, _, _, err := LoadPluginSchema(baseDir, "fake")
	if err != nil {
		t.Fatalf("cache hit should not launch plugin: %v", err)
	}
	if len(conn) != 1 || conn[0].Key != "baseURL" {
		t.Errorf("cached schema mismatch: %v", conn)
	}

	// Changing the binary (size) invalidates the entry: now it must try
	// to launch and fail rather than serving the stale schema.
	if err := os.WriteFile(pluginPath, []byte("not a real binary, now longer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := LoadPluginSchema(baseDir, "fake"); err == nil {
		t.Error("changed binary must not serve stale cached schema")
	}
}
