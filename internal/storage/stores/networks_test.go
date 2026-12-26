package stores

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestJSONNetworkPoolStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "networks.json")
	s, err := NewJSONNetworkPoolStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool := model.NetworkPool{
		ID:        "pool-1",
		Name:      "prod",
		Domain:    "prod.example.com",
		CIDR:      "10.0.0.0/24",
		Gateway:   "10.0.0.1",
		VLAN:      120,
		Excluded:  []string{"10.0.0.1", "10.0.0.2"},
		DNS:       []string{"10.0.0.53"},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := s.Upsert(ctx, pool); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetByID(ctx, "pool-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.CIDR != pool.CIDR || got.VLAN != pool.VLAN || len(got.Excluded) != 2 {
		t.Fatalf("round trip = %+v", got)
	}
	// A new instance reads the persisted file.
	s2, err := NewJSONNetworkPoolStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.GetByID(ctx, "pool-1"); err != nil {
		t.Fatalf("reloaded store missing pool: %v", err)
	}
	if err := s2.Delete(ctx, "pool-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.GetByID(ctx, "pool-1"); err == nil {
		t.Fatal("deleted pool still resolves")
	}
}

func TestJSONDNSRecordStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dns-records.json")
	s, err := NewJSONDNSRecordStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := model.DNSRecord{
		ID: "rec-1", Domain: "prod.example.com", Name: "api", Type: "A",
		Value: "10.0.0.50", TTL: 60, CreatedAt: time.Now().UTC(),
	}
	if err := s.Upsert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetByID(ctx, "rec-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "api" || got.Value != "10.0.0.50" || got.Type != "A" {
		t.Fatalf("round trip = %+v", got)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
}

func TestJSONDNSZoneStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dns-zones.json")
	s, err := NewJSONDNSZoneStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	zone := model.DNSZone{Domain: "Prod.Example.com.", PTREnabled: true}.WithDefaults()
	if err := s.Upsert(ctx, zone); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "prod.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.Domain != "prod.example.com" || got.Serial == 0 || !got.PTREnabled {
		t.Fatalf("zone = %+v", got)
	}
	if got.PrimaryNS != "ns1.prod.example.com" || got.Refresh != model.DefaultSOARefresh {
		t.Fatalf("defaults not applied: %+v", got)
	}
	// Serial must move forward.
	next := model.NextSerial(got.Serial)
	if next <= got.Serial {
		t.Fatalf("NextSerial(%d) = %d, want a larger value", got.Serial, next)
	}
	if err := s.Delete(ctx, "prod.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "prod.example.com"); err == nil {
		t.Fatal("deleted zone still resolves")
	}
}
