package apps

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.4", "1.2.3", 1},
		{"1.2.3", "1.2.4", -1},
		{"1.10.0", "1.9.9", 1}, // numeric, not lexical
		{"v1.35", "1.35.0", 0},
		{"1.35", "1.35.1", -1},
		{"7.10.0", "7.3.1", 1},
		{"2.0", "10.0", -1},
		{"", "1.0.0", -1},
		{"1.0.0", "", 1},
		{"v2.11.0", "2.11.0", 0},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestLooksLikeVersion(t *testing.T) {
	for _, s := range []string{"1.2.3", "v1.35", "7.3.0", "2.11.0-alpha.1"} {
		if !LooksLikeVersion(s) {
			t.Errorf("LooksLikeVersion(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "Official Helm Chart", "latest", "v1.x"} {
		if LooksLikeVersion(s) {
			t.Errorf("LooksLikeVersion(%q) = true, want false", s)
		}
	}
}

func TestFetchChartVersions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.yaml" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`apiVersion: v1
entries:
  argo-cd:
  - version: 7.2.0
  - version: 7.10.0
  - version: 7.3.1
  - version: 7.10.0
  other-chart:
  - version: 1.0.0
generated: "2024-01-01T00:00:00Z"
`))
	}))
	defer srv.Close()

	all, err := fetchChartVersions(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Newest first, de-duplicated, regardless of the index's own order.
	want := []string{"7.10.0", "7.3.1", "7.2.0"}
	if got := all["argo-cd"]; len(got) != len(want) {
		t.Fatalf("argo-cd versions = %v, want %v", got, want)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("argo-cd versions = %v, want %v", got, want)
			}
		}
	}
	if got := all["other-chart"]; len(got) != 1 || got[0] != "1.0.0" {
		t.Errorf("other-chart versions = %v, want [1.0.0]", got)
	}
}

func TestValidateChartVersion(t *testing.T) {
	for _, ok := range []string{"", "7.10.0", "v1.2.3-rc.1", "1.0.0+build.5"} {
		if err := validateChartVersion(ok); err != nil {
			t.Errorf("validateChartVersion(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"--set", "-1.0.0", "1.0 0", "1.0.0;rm"} {
		if err := validateChartVersion(bad); err == nil {
			t.Errorf("validateChartVersion(%q) = nil, want error", bad)
		}
	}
}

func TestDecodeHelmReleaseMetadataChartVersion(t *testing.T) {
	payload := map[string]any{
		"chart": map[string]any{
			"metadata": map[string]any{
				"name":       "argo-cd",
				"version":    "7.3.0",
				"appVersion": "v2.11.0",
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	encoded := []byte(base64.StdEncoding.EncodeToString(buf.Bytes()))

	chartFull, chartVersion, appVersion := decodeHelmReleaseMetadata(encoded)
	if chartFull != "argo-cd-7.3.0" || chartVersion != "7.3.0" || appVersion != "v2.11.0" {
		t.Errorf("got (%q,%q,%q), want (argo-cd-7.3.0, 7.3.0, v2.11.0)", chartFull, chartVersion, appVersion)
	}
}

func TestGroupManifestInstances(t *testing.T) {
	objs := []InstalledManifestObject{
		{AppID: "app-a", Release: "rel-a", Namespace: "ns1", Kind: "Deployment", Name: "a"},
		{AppID: "app-a", Release: "rel-a", Namespace: "ns1", Kind: "Service", Name: "a", AppVersion: "1.0.0"},
		{AppID: "app-a", Release: "rel-a", Namespace: "ns1", Kind: "ConfigMap", Name: "a", AppVersion: "9.9.9"},
		{AppID: "app-b", Release: "rel-b", Namespace: "ns2", Kind: "Deployment", Name: "b"},
	}
	got := groupManifestInstances(objs)
	if len(got) != 2 {
		t.Fatalf("groups = %d, want 2: %+v", len(got), got)
	}
	// Sorted by app id: app-a first; first non-empty stamp wins.
	if got[0].AppID != "app-a" || got[0].Objects != 3 || got[0].AppVersion != "1.0.0" {
		t.Errorf("app-a group = %+v, want 3 objects @1.0.0", got[0])
	}
	if got[1].AppID != "app-b" || got[1].AppVersion != "" {
		t.Errorf("app-b group = %+v, want untagged", got[1])
	}
}

func TestManifestInstanceUpdate(t *testing.T) {
	catalogApp := &AppPackage{ID: "app-a", Name: "App A", Version: "2.0.0"}
	byID := map[string]*AppPackage{"app-a": catalogApp}

	older := manifestInstanceUpdate(manifestInstance{AppID: "app-a", Release: "r", Namespace: "ns", AppVersion: "1.0.0"}, byID)
	if !older.UpdateAvailable || !older.VersionKnown || older.LatestVersion != "2.0.0" || !older.InCatalog {
		t.Errorf("older = %+v, want update available to 2.0.0", older)
	}

	current := manifestInstanceUpdate(manifestInstance{AppID: "app-a", Release: "r", Namespace: "ns", AppVersion: "2.0.0"}, byID)
	if current.UpdateAvailable {
		t.Errorf("current = %+v, want no update", current)
	}

	untagged := manifestInstanceUpdate(manifestInstance{AppID: "app-a", Release: "r", Namespace: "ns"}, byID)
	if !untagged.UpdateAvailable || untagged.VersionKnown {
		t.Errorf("untagged = %+v, want update available with VersionKnown=false", untagged)
	}
	if !strings.Contains(untagged.Note, "version tagging") {
		t.Errorf("untagged note = %q, want version-tagging explanation", untagged.Note)
	}

	missing := manifestInstanceUpdate(manifestInstance{AppID: "gone", Release: "r", Namespace: "ns", AppVersion: "1.0.0"}, byID)
	if missing.InCatalog || missing.UpdateAvailable {
		t.Errorf("missing = %+v, want not in catalog, no update", missing)
	}
}

func TestMatchCatalogAppForRelease(t *testing.T) {
	catalog := []AppPackage{
		{ID: "argocd", HelmChart: "argo/argo-cd"},
		{ID: "grafana", HelmChart: "grafana/grafana"},
	}
	rel := InstalledHelmRelease{Name: "my-argocd", Chart: "argo-cd-7.3.0"}
	got := matchCatalogAppForRelease(rel, catalog)
	if got == nil || got.ID != "argocd" {
		t.Errorf("chart-prefix match = %+v, want argocd", got)
	}
	rel2 := InstalledHelmRelease{Name: "grafana", Chart: "grafana-6.0.0"}
	if got := matchCatalogAppForRelease(rel2, catalog); got == nil || got.ID != "grafana" {
		t.Errorf("release-name match = %+v, want grafana", got)
	}
	rel3 := InstalledHelmRelease{Name: "unknown", Chart: "other-1.0.0"}
	if got := matchCatalogAppForRelease(rel3, catalog); got != nil {
		t.Errorf("no match = %+v, want nil", got)
	}
}
