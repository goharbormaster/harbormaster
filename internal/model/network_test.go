package model

import (
	"strings"
	"testing"
)

func TestValidateDNSRecord(t *testing.T) {
	cases := []struct {
		name    string
		rec     DNSRecord
		wantErr string // substring; "" = valid
	}{
		{"A valid", DNSRecord{Name: "api", Type: "A", Value: "10.0.0.50"}, ""},
		{"A invalid", DNSRecord{Name: "api", Type: "A", Value: "10.0.0.999"}, "IPv4"},
		{"A rejects v6", DNSRecord{Name: "api", Type: "A", Value: "fd00::1"}, "IPv4"},
		{"AAAA valid", DNSRecord{Name: "api", Type: "AAAA", Value: "fd00::1"}, ""},
		{"AAAA rejects v4", DNSRecord{Name: "api", Type: "AAAA", Value: "10.0.0.1"}, "IPv6"},
		{"CNAME valid", DNSRecord{Name: "www", Type: "CNAME", Value: "api.prod.example.com."}, ""},
		{"CNAME apex rejected", DNSRecord{Name: "@", Type: "CNAME", Value: "api.example.com"}, "apex"},
		{"CNAME bad target", DNSRecord{Name: "www", Type: "CNAME", Value: "not a host"}, "hostname"},
		{"TXT valid", DNSRecord{Name: "@", Type: "TXT", Value: "v=spf1 -all"}, ""},
		{"PTR valid", DNSRecord{Name: "50", Type: "PTR", Value: "api.prod.example.com"}, ""},
		{"MX valid", DNSRecord{Name: "@", Type: "MX", Value: "mail.example.com", Priority: 10}, ""},
		{"MX bad priority", DNSRecord{Name: "@", Type: "MX", Value: "mail.example.com", Priority: 70000}, "priority"},
		{"SRV valid", DNSRecord{Name: "_http._tcp", Type: "SRV", Value: "svc.example.com", Priority: 1, Weight: 5, Port: 8080}, ""},
		{"SRV bad port", DNSRecord{Name: "_http._tcp", Type: "SRV", Value: "svc.example.com", Port: 0}, "port"},
		{"CAA valid", DNSRecord{Name: "@", Type: "CAA", Value: "letsencrypt.org", Tag: "issue", Flags: 0}, ""},
		{"CAA bad tag", DNSRecord{Name: "@", Type: "CAA", Value: "x", Tag: "nope"}, "CAA tag"},
		{"NS delegation", DNSRecord{Name: "sub", Type: "NS", Value: "ns1.sub.example.com"}, ""},
		{"SOA generated", DNSRecord{Name: "@", Type: "SOA", Value: "ns1. x."}, "generated"},
		{"DNSSEC unsupported", DNSRecord{Name: "@", Type: "DS", Value: "x"}, "generated or unsupported"},
		{"unknown type", DNSRecord{Name: "x", Type: "WAT", Value: "x"}, "unsupported record type"},
		{"empty value", DNSRecord{Name: "x", Type: "A"}, "value is required"},
		{"ttl too big", DNSRecord{Name: "x", Type: "A", Value: "10.0.0.1", TTL: 90000}, "ttl"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateDNSRecord(c.rec)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestDNSSerialHelpers(t *testing.T) {
	zone := DNSZone{Domain: "Prod.Example.COM."}.WithDefaults()
	if zone.Domain != "prod.example.com" {
		t.Errorf("domain = %q, want normalized", zone.Domain)
	}
	if zone.PrimaryNS != "ns1.prod.example.com" || zone.AdminEmail != "hostmaster.prod.example.com" {
		t.Errorf("SOA defaults = %q / %q", zone.PrimaryNS, zone.AdminEmail)
	}
	if zone.Serial == 0 {
		t.Error("serial must be seeded")
	}
	if next := NextSerial(zone.Serial); next != zone.Serial+1 {
		t.Errorf("NextSerial = %d, want %d", next, zone.Serial+1)
	}
	if next := NextSerial(4294967295); next != 1 {
		t.Errorf("serial wrap = %d, want 1", next)
	}
	if _, err := (DNSZone{Domain: "x"}).WithDefaults(), error(nil); err != nil {
		_ = err
	}
}
