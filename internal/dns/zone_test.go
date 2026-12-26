package dns

import (
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func testZone() model.DNSZone {
	return model.DNSZone{Domain: "prod.example.com", Serial: 2026122101}
}

func testClusters() []model.ClusterRecord {
	return []model.ClusterRecord{
		{
			ID: "c1", Name: "prod-1",
			Config: model.ClusterConfig{
				ClusterDomain: "prod.example.com",
				Provision:     model.ClusterProvisionConfig{ControlVIP: "10.0.0.10"},
			},
			Nodes: []model.Node{
				{Name: "prod-1-cp-01", IP: "10.0.0.11"},
				{Name: "prod-1-w-01", IP: "10.0.0.12"},
			},
		},
		{
			ID: "c2", Name: "other",
			Config: model.ClusterConfig{
				ClusterDomain: "other.example.com",
				Provision:     model.ClusterProvisionConfig{ControlVIP: "10.9.0.10"},
			},
		},
	}
}

func entry(t *testing.T, entries []Entry, name, kind string) []Entry {
	t.Helper()
	var out []Entry
	for _, e := range entries {
		if e.Name == name && e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestBuildZone(t *testing.T) {
	manual := []model.DNSRecord{
		{Domain: "prod.example.com", Name: "www", Type: "CNAME", Value: "api.prod.example.com"},
		{Domain: "prod.example.com", Name: "prod-1", Type: "A", Value: "10.0.0.99"}, // shadows the derived VIP A
		{Domain: "other.example.com", Name: "x", Type: "A", Value: "10.9.0.1"},      // another zone
	}
	apps := []AppHost{
		{Host: "grafana.prod.example.com", Address: "10.0.0.10", Cluster: "prod-1"},
		{Host: "elsewhere.other.example.com", Address: "10.9.0.10", Cluster: "other"},
	}
	entries := BuildZone(testZone(), testClusters(), apps, manual)

	if got := entry(t, entries, "@", "SOA"); len(got) != 1 {
		t.Fatalf("SOA entries = %d, want 1", len(got))
	}
	if got := entry(t, entries, "@", "NS"); len(got) != 1 || got[0].Value != "ns1.prod.example.com" {
		t.Fatalf("NS = %+v", got)
	}
	api := entry(t, entries, "prod-1", "A")
	if len(api) != 1 || api[0].Value != "10.0.0.99" || api[0].Source != "manual" {
		t.Fatalf("prod-1 A = %+v, want the manual shadow only", api)
	}
	if got := entry(t, entries, "prod-1-cp-01", "A"); len(got) != 1 || got[0].Value != "10.0.0.11" {
		t.Fatalf("node A = %+v", got)
	}
	if got := entry(t, entries, "grafana", "A"); len(got) != 1 || got[0].Source != "app" {
		t.Fatalf("app A = %+v", got)
	}
	for _, e := range entries {
		if strings.Contains(e.Value, "10.9.") || strings.Contains(e.Value, "elsewhere") {
			t.Fatalf("foreign zone data leaked: %+v", e)
		}
	}
	if got := entry(t, entries, "www", "CNAME"); len(got) != 1 {
		t.Fatalf("www CNAME = %+v", got)
	}
}

func TestBuildZoneAppHostsDoNotShadow(t *testing.T) {
	apps := []AppHost{
		{Host: "prod-1.prod.example.com", Address: "10.0.0.50", Cluster: "prod-1"}, // collides with the VIP A
		{Host: "grafana.prod.example.com", Address: "10.0.0.10", Cluster: "prod-1"},
	}
	entries := BuildZone(testZone(), testClusters(), apps, nil)
	if got := entry(t, entries, "prod-1", "A"); len(got) != 1 || got[0].Value != "10.0.0.10" {
		t.Fatalf("cluster VIP A = %+v, app host must not shadow it", got)
	}
	if got := entry(t, entries, "grafana", "A"); len(got) != 1 || got[0].Source != "app" {
		t.Fatalf("app A = %+v", got)
	}
}

func TestBuildZoneDeduplicatesAndSorts(t *testing.T) {
	rec := model.DNSRecord{Domain: "prod.example.com", Name: "dup", Type: "A", Value: "10.0.0.1"}
	entries := BuildZone(testZone(), testClusters(), nil, []model.DNSRecord{rec, rec})
	if got := entry(t, entries, "dup", "A"); len(got) != 1 {
		t.Fatalf("duplicate manual records: %+v", got)
	}
	for i := 2; i < len(entries); i++ {
		if entries[i-1].Name > entries[i].Name {
			t.Fatalf("entries not sorted at %d: %q > %q", i, entries[i-1].Name, entries[i].Name)
		}
	}
}

func TestRenderZone(t *testing.T) {
	entries := BuildZone(testZone(), testClusters(), nil, []model.DNSRecord{
		{Domain: "prod.example.com", Name: "www", Type: "CNAME", Value: "api.prod.example.com"},
		{Domain: "prod.example.com", Name: "@", Type: "MX", Value: "mail.prod.example.com", Priority: 10},
	})
	out := RenderZone(testZone(), entries)
	for _, want := range []string{
		"$ORIGIN prod.example.com.",
		"@ IN SOA ns1.prod.example.com. hostmaster.prod.example.com. (",
		"2026122101 ; serial",
		"IN CNAME api.prod.example.com.",
		"IN MX    10 mail.prod.example.com.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("zone file missing %q:\n%s", want, out)
		}
	}
}

func TestFQDN(t *testing.T) {
	cases := map[string]string{
		"@":   "prod.example.com.",
		"":    "prod.example.com.",
		"api": "api.prod.example.com.",
	}
	for name, want := range cases {
		if got := FQDN("prod.example.com", name); got != want {
			t.Errorf("FQDN(%q) = %q, want %q", name, got, want)
		}
	}
}
