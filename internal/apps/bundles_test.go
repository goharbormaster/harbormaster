package apps

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func ordersOf(b model.AppBundle) map[string]int {
	out := make(map[string]int, len(b.Apps))
	for _, a := range b.Apps {
		out[a.ID] = a.Order
	}
	return out
}

func TestResolveBundlesExtendsOrder(t *testing.T) {
	bundles := []model.AppBundle{
		{ID: "base", Apps: []model.BundleApp{
			{ID: "metrics", Order: 1}, {ID: "cert", Order: 2}, {ID: "ingress", Order: 3},
		}},
		{ID: "gitops", Extends: []string{"base"}, Apps: []model.BundleApp{
			{ID: "gitlab|gitea", Order: 1}, {ID: "argocd", Order: 2},
		}},
	}
	resolved, err := ResolveBundles(bundles)
	if err != nil {
		t.Fatal(err)
	}
	got := ordersOf(resolved[1])
	want := map[string]int{
		"metrics": 1, "cert": 2, "ingress": 3,
		// The extending bundle continues after base's last order (3).
		"gitlab|gitea": 4, "argocd": 5,
	}
	for id, order := range want {
		if got[id] != order {
			t.Errorf("%s order = %d, want %d (all: %v)", id, got[id], order, got)
		}
	}
}

func TestResolveBundlesMultipleParentsAndDedupe(t *testing.T) {
	bundles := []model.AppBundle{
		{ID: "a", Apps: []model.BundleApp{{ID: "x", Order: 1}, {ID: "y", Order: 2}}},
		{ID: "b", Apps: []model.BundleApp{{ID: "z", Order: 1}}},
		{ID: "c", Extends: []string{"a", "b"}, Apps: []model.BundleApp{
			{ID: "y", Order: 1}, // already inherited: keeps its first position
			{ID: "w", Order: 2},
		}},
	}
	resolved, err := ResolveBundles(bundles)
	if err != nil {
		t.Fatal(err)
	}
	got := ordersOf(resolved[2])
	want := map[string]int{"x": 1, "y": 2, "z": 3, "w": 5}
	for id, order := range want {
		if got[id] != order {
			t.Errorf("%s order = %d, want %d (all: %v)", id, got[id], order, got)
		}
	}
}

func TestResolveBundlesCycle(t *testing.T) {
	bundles := []model.AppBundle{
		{ID: "a", Extends: []string{"b"}},
		{ID: "b", Extends: []string{"a"}},
	}
	if _, err := ResolveBundles(bundles); err == nil {
		t.Fatal("cycle must be reported")
	}
}

func TestResolveBundlesMissingParent(t *testing.T) {
	bundles := []model.AppBundle{{ID: "a", Extends: []string{"nope"}}}
	if _, err := ResolveBundles(bundles); err == nil {
		t.Fatal("missing parent must be reported")
	}
}

func TestLoadBundlesTree(t *testing.T) {
	dir := t.TempDir()
	builtinDir := filepath.Join(dir, "builtin", "base")
	if err := os.MkdirAll(builtinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(builtinDir, "bundle.yaml"),
		[]byte("id: base\nname: Base\napps:\n  - id: a\n    order: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "custom.yaml"),
		[]byte("bundles:\n  - id: custom\n    name: Custom\n    apps:\n      - id: b\n        order: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := LoadBundles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "base" || list[1].ID != "custom" {
		t.Fatalf("loaded = %+v, want base + custom", list)
	}
	// A missing tree is simply empty.
	if list, err := LoadBundles(filepath.Join(dir, "missing")); err != nil || len(list) != 0 {
		t.Fatalf("missing dir = %+v, %v", list, err)
	}
}

func TestFirstAlternative(t *testing.T) {
	catalog := map[string]bool{"gitea": true}
	if got := FirstAlternative("gitlab|gitea", func(id string) bool { return catalog[id] }); got != "gitea" {
		t.Errorf("alternative = %q, want gitea", got)
	}
	if got := FirstAlternative("gitlab|gitea", func(string) bool { return false }); got != "gitlab" {
		t.Errorf("fallback = %q, want gitlab", got)
	}
	if got := FirstAlternative("argocd", func(string) bool { return false }); got != "argocd" {
		t.Errorf("single = %q", got)
	}
}

func TestParseBundlesRejectsUnsafeID(t *testing.T) {
	for _, id := range []string{"../escape", `..\escape`, "a/b", `a\b`, "..", ".", "has space", ""} {
		if _, err := ParseBundles([]byte("id: '" + id + "'\nname: Bad\n")); err == nil {
			t.Errorf("ParseBundles accepted unsafe id %q", id)
		}
	}
	for _, id := range []string{"base", "my-bundle_2", "Team.Bundle"} {
		if _, err := ParseBundles([]byte("id: '" + id + "'\nname: Good\n")); err != nil {
			t.Errorf("ParseBundles rejected valid id %q: %v", id, err)
		}
	}
}
