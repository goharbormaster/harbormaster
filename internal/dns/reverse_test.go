package dns

import (
	"net"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestReverseZoneName(t *testing.T) {
	cases := map[string]string{
		"10.0.0.0/24":    "0.0.10.in-addr.arpa",
		"10.0.0.0/16":    "0.10.in-addr.arpa",
		"10.0.0.0/8":     "10.in-addr.arpa",
		"10.0.0.0/20":    "0.10.in-addr.arpa", // octet boundary below the prefix
		"fd00::/64":      "0.0.0.0.0.0.0.0.0.0.0.0.0.0.d.f.ip6.arpa",
		"fd00::/48":      "0.0.0.0.0.0.0.0.0.0.d.f.ip6.arpa",
		"192.168.1.5/32": "5.1.168.192.in-addr.arpa",
	}
	for cidr, want := range cases {
		got, err := ReverseZoneName(cidr)
		if err != nil {
			t.Errorf("%s: %v", cidr, err)
			continue
		}
		if got != want {
			t.Errorf("ReverseZoneName(%q) = %q, want %q", cidr, got, want)
		}
	}
	if _, err := ReverseZoneName("nope"); err == nil {
		t.Error("invalid CIDR must fail")
	}
}

func TestReverseName(t *testing.T) {
	cases := []struct {
		zone, ip, want string
		ok             bool
	}{
		{"0.0.10.in-addr.arpa", "10.0.0.50", "50", true},
		{"0.10.in-addr.arpa", "10.0.0.50", "50.0", true},
		{"10.in-addr.arpa", "10.0.0.50", "50.0.0", true},
		{"0.0.10.in-addr.arpa", "192.168.1.5", "", false},
		{"0.0.10.in-addr.arpa", "fd00::1", "", false},
		{"0.0.0.0.0.0.0.0.0.0.0.0.0.0.d.f.ip6.arpa", "fd00::1", "1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0", true},
	}
	for _, c := range cases {
		got, ok := ReverseName(c.zone, net.ParseIP(c.ip))
		if ok != c.ok || got != c.want {
			t.Errorf("ReverseName(%q, %q) = %q,%v want %q,%v", c.zone, c.ip, got, ok, c.want, c.ok)
		}
	}
}

func TestPTRTargets(t *testing.T) {
	pool := model.NetworkPool{CIDR: "10.0.0.0/24", Gateway: "10.0.0.1"}
	clusters := []model.ClusterRecord{
		{
			ID: "c1", Name: "prod-1",
			Config: model.ClusterConfig{
				ClusterDomain: "prod.example.com",
				Provision:     model.ClusterProvisionConfig{ControlVIP: "10.0.0.10"},
			},
			Nodes: []model.Node{
				{Name: "prod-1-cp-01", IP: "10.0.0.11"},
				{Name: "prod-1-w-01", IP: "192.168.1.5"}, // outside the pool
			},
		},
	}
	targets := PTRTargets(pool, clusters)
	if len(targets) != 2 {
		t.Fatalf("targets = %+v, want 2", targets)
	}
	if targets[0].Address != "10.0.0.10" || targets[0].Host != "prod-1.prod.example.com" {
		t.Errorf("vip target = %+v", targets[0])
	}
	if targets[1].Address != "10.0.0.11" || targets[1].Host != "prod-1-cp-01.prod.example.com" {
		t.Errorf("node target = %+v", targets[1])
	}

	entries := BuildReverseEntries("0.0.10.in-addr.arpa", targets)
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Name != "10" || entries[0].Type != "PTR" || entries[0].Value != "prod-1.prod.example.com" {
		t.Errorf("first entry = %+v", entries[0])
	}
	if entries[1].Name != "11" {
		t.Errorf("second entry = %+v", entries[1])
	}

	out := RenderReverseZone("0.0.10.in-addr.arpa", entries)
	for _, want := range []string{
		"$ORIGIN 0.0.10.in-addr.arpa.",
		"PTR   prod-1.prod.example.com.",
		"PTR   prod-1-cp-01.prod.example.com.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("reverse zone missing %q:\n%s", want, out)
		}
	}
}
