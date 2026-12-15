package apps

import (
	"context"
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
