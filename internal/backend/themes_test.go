package backend

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func findFamily(t *testing.T, families []themeFamily, id string) themeFamily {
	t.Helper()
	for _, f := range families {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("family %q not discovered in %v", id, families)
	return themeFamily{}
}

func TestDiscoverThemesBuiltinMetadata(t *testing.T) {
	srv := &Server{cfg: config.Config{DataDir: t.TempDir()}}
	families := srv.discoverThemes()

	for _, id := range []string{"default", "phosphor", "neongrid", "neonsunset"} {
		f := findFamily(t, families, id)
		if !f.Embedded {
			t.Errorf("%s: expected embedded builtin", id)
		}
		if f.Author == "" || f.Version == "" || f.Description == "" {
			t.Errorf("%s: metadata incomplete: %+v", id, f)
		}
		if len(f.Modes) != 2 {
			t.Errorf("%s: modes = %v, want dark+light", id, f.Modes)
		}
		// Built-in palettes ship inside the React bundle; the server
		// serves no per-family CSS file for embedded families.
		if f.CSSURL != "" {
			t.Errorf("%s: cssUrl = %q, want empty for embedded builtin", id, f.CSSURL)
		}
	}
	def := findFamily(t, families, "default")
	if def.Label != "Default" || def.Author != "HarborMaster" {
		t.Errorf("default family = %+v", def)
	}
}

func TestDiscoverThemesRuntimeMetadata(t *testing.T) {
	dataDir := t.TempDir()
	dir := filepath.Join(dataDir, "themes", "neon")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	css := `:root[data-theme="neon-dark"] { color-scheme: dark; --bg: #000; }` + "\n" +
		`:root[data-theme="neon-light"] { color-scheme: light; --bg: #fff; }`
	if err := os.WriteFile(filepath.Join(dir, "theme.css"), []byte(css), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := `{"label":"Neon Nights","icon":"🌃","author":"Jane Dev","version":"2.1.0","description":"Neon demo theme."}`
	if err := os.WriteFile(filepath.Join(dir, "theme.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := &Server{cfg: config.Config{DataDir: dataDir}}
	f := findFamily(t, srv.discoverThemes(), "neon")
	if f.Embedded {
		t.Error("runtime family must not be marked embedded")
	}
	if f.Label != "Neon Nights" || f.Icon != "🌃" || f.Author != "Jane Dev" || f.Version != "2.1.0" || f.Description != "Neon demo theme." {
		t.Errorf("runtime metadata = %+v", f)
	}
	if f.CSSURL != "/themes/neon/theme.css" {
		t.Errorf("runtime cssUrl = %q", f.CSSURL)
	}
	if len(f.Modes) != 2 {
		t.Errorf("runtime modes = %v, want dark+light", f.Modes)
	}
}
