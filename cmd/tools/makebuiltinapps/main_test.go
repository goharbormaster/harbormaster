package main

import "testing"

func testCatalog() []appSpec {
	return []appSpec{
		{ID: "prometheus"},
		{ID: "grafana"},
		{ID: "flannel"},
		{ID: "dex"},
	}
}

func ids(apps []appSpec) []string {
	out := make([]string, 0, len(apps))
	for _, a := range apps {
		out = append(out, a.ID)
	}
	return out
}

func equalIDs(t *testing.T, got []appSpec, want ...string) {
	t.Helper()
	gotIDs := ids(got)
	if len(gotIDs) != len(want) {
		t.Fatalf("ids = %v, want %v", gotIDs, want)
	}
	for i := range want {
		if gotIDs[i] != want[i] {
			t.Fatalf("ids = %v, want %v (catalog order)", gotIDs, want)
		}
	}
}

func TestSelectAppsEmptySelectsAll(t *testing.T) {
	got, err := selectApps(testCatalog(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, got, "prometheus", "grafana", "flannel", "dex")
}

func TestSelectAppsFlagAndPositional(t *testing.T) {
	got, err := selectApps(testCatalog(), []string{"dex", "prometheus"}, []string{"grafana"})
	if err != nil {
		t.Fatal(err)
	}
	// Catalog order wins over selection order.
	equalIDs(t, got, "prometheus", "grafana", "dex")
}

func TestSelectAppsCommaSeparatedPositional(t *testing.T) {
	got, err := selectApps(testCatalog(), nil, []string{" flannel, dex "})
	if err != nil {
		t.Fatal(err)
	}
	equalIDs(t, got, "flannel", "dex")
}

func TestSelectAppsUnknownID(t *testing.T) {
	if _, err := selectApps(testCatalog(), []string{"prometheus"}, []string{"nope"}); err == nil {
		t.Fatal("expected error for unknown app id")
	}
}
