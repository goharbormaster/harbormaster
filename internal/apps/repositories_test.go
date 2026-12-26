package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func testRepoSource(t *testing.T) (appsDir, repoRoot string) {
	t.Helper()
	root := t.TempDir()
	writeTestApp(t, filepath.Join(root, "builtin"), "app1", "name: Builtin One\ntype: manifest\ndefaultNamespace: default\n")
	repoRoot = filepath.Join(root, "repo-src")
	writeTestApp(t, filepath.Join(repoRoot, "apps"), "app2", "name: Repo Two\ntype: manifest\ndefaultNamespace: default\n")
	writeTestApp(t, filepath.Join(repoRoot, "apps"), "app1", "name: Repo One (shadowed)\ntype: manifest\ndefaultNamespace: default\n")
	return root, repoRoot
}

func TestRepoAppsListedMarkedAndDeduped(t *testing.T) {
	root, repoRoot := testRepoSource(t)
	m := NewManager(root)
	m.SetCatalogRepositories([]model.AppRepositoryConfig{
		{Name: "mine", Source: repoRoot, Path: "apps"},
	})

	apps, err := m.ListApps()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]AppPackage{}
	for _, a := range apps {
		byID[a.ID] = a
	}
	if got := byID["app1"]; !got.BuiltIn || got.Source != "" {
		t.Errorf("app1 = %+v, want builtin winning over repo copy", got)
	}
	got, ok := byID["app2"]
	if !ok {
		t.Fatalf("repo app2 missing from catalog: %v", appIDs(apps))
	}
	if got.Source != "repo:mine" {
		t.Errorf("app2.Source = %q, want repo:mine", got.Source)
	}
	if got.Category != "mine" {
		t.Errorf("app2.Category = %q, want mine (repo name)", got.Category)
	}
	if got.BuiltIn {
		t.Error("repo app must not be marked builtin")
	}

	if err := m.DeleteApp("app2"); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Errorf("DeleteApp(repo app) err = %v, want repository refusal", err)
	}
}

func TestRepoSyncLocalAndMissing(t *testing.T) {
	root, repoRoot := testRepoSource(t)
	m := NewManager(root)
	m.SetCatalogRepositories([]model.AppRepositoryConfig{
		{Name: "mine", Source: repoRoot, Path: "apps"},
		{Name: "gone", Source: filepath.Join(root, "does-not-exist")},
	})

	statuses, err := m.SyncAppRepositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]AppRepositoryStatus{}
	for _, s := range statuses {
		byName[s.Name] = s
	}
	if st := byName["mine"]; st.State != AppRepoStateOK || st.Apps != 2 {
		t.Errorf("mine status = %+v, want ok with 2 apps", st)
	}
	if st := byName["gone"]; st.State != AppRepoStateError || st.LastError == "" {
		t.Errorf("gone status = %+v, want error with message", st)
	}

	// After sync the catalog still lists repo apps (invalidated cache).
	apps, err := m.ListApps()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range apps {
		if a.ID == "app2" {
			found = true
		}
	}
	if !found {
		t.Errorf("app2 missing after sync: %v", appIDs(apps))
	}
}

func TestRepoSyncImportsBundles(t *testing.T) {
	root, repoRoot := testRepoSource(t)
	bundlePath := filepath.Join(repoRoot, "bundles.yaml")
	bundleYAML := "bundles:\n  - id: repo-bundle\n    name: Repo Bundle\n    readme: \"# Repo Bundle\"\n    apps:\n      - id: app2\n        order: 1\n"
	if err := os.WriteFile(bundlePath, []byte(bundleYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(filepath.Join(root, "data", "apps"))
	repo := model.AppRepositoryConfig{Name: "mine", Source: repoRoot, Path: "apps"}
	m.SetCatalogRepositories([]model.AppRepositoryConfig{repo})

	statuses, err := m.SyncAppRepositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 1 || statuses[0].Bundles != 1 {
		t.Fatalf("statuses = %+v, want one repository with 1 bundle", statuses)
	}
	bundles, err := LoadBundles(m.bundlesDir())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range bundles {
		if b.ID == "repo-bundle" {
			found = true
			if b.Source != BundleSourceRepository {
				t.Errorf("repo-bundle source = %q, want %q", b.Source, BundleSourceRepository)
			}
		}
	}
	if !found {
		t.Fatalf("repo-bundle not loaded: %+v", bundles)
	}
	bundleDir := filepath.Join(m.bundlesDir(), bundlesReposDirName, repoCacheSlug(repo), "repo-bundle")
	for _, name := range []string{"repo-bundle.yaml", "README.md"} {
		if _, err := os.Stat(filepath.Join(bundleDir, name)); err != nil {
			t.Errorf("synced bundle file %s: %v", name, err)
		}
	}

	// A repository that stops shipping bundles loses its synced copy.
	if err := os.Remove(bundlePath); err != nil {
		t.Fatal(err)
	}
	statuses, err = m.SyncAppRepositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if statuses[0].Bundles != 0 {
		t.Errorf("bundles after repo removal = %d, want 0", statuses[0].Bundles)
	}

	// Unconfiguring the repository prunes its synced bundles.
	if err := os.WriteFile(bundlePath, []byte(bundleYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SyncAppRepositories(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.SetCatalogRepositories(nil)
	entries, err := os.ReadDir(filepath.Join(m.bundlesDir(), bundlesReposDirName))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("synced bundle files left after unconfiguring: %d", len(entries))
	}
}
