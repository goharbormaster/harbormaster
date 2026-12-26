package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"sort"

	"github.com/goharbormaster/harbormaster/internal/dns"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// DNSZoneData implements dns.Provider for the embedded listener: every
// stored zone rendered against the current fleet, in-memory zones for
// cluster domains without a stored record, and generated reverse zones
// when PTR records are enabled. It reads the entity store per query
// (stateless answers, identical on every replica) and never writes.
func (s *Server) DNSZoneData(ctx context.Context) ([]dns.ZoneData, error) {
	if s.dnsZones == nil {
		return nil, fmt.Errorf("DNS zone store unavailable")
	}
	clusters, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	zones, err := s.dnsZones.List(ctx)
	if err != nil {
		return nil, err
	}
	var records []model.DNSRecord
	if s.dnsRecords != nil {
		records, err = s.dnsRecords.List(ctx)
		if err != nil {
			return nil, err
		}
	}
	byDomain := map[string][]model.DNSRecord{}
	for _, rec := range records {
		d := model.NormalizeDNSDomain(rec.Domain)
		byDomain[d] = append(byDomain[d], rec)
	}

	out := make([]dns.ZoneData, 0, len(zones)+len(clusters))
	seen := map[string]bool{}
	for _, zone := range zones {
		zone.Domain = model.NormalizeDNSDomain(zone.Domain)
		if zone.Domain == "" || seen[zone.Domain] {
			continue
		}
		seen[zone.Domain] = true
		out = append(out, dns.ZoneData{
			Zone:    zone,
			Entries: s.withNSAddress(zone.Domain, filterReverseZoneEntries(zone.Domain, dns.BuildZone(zone, clusters, nil, byDomain[zone.Domain]))),
		})
	}
	// A cluster domain always resolves, even without a stored zone.
	for _, rec := range clusters {
		domain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
		if domain == "" || domain == "external" || domain == "default" || seen[domain] {
			continue
		}
		entries := s.withNSAddress(domain, dns.BuildZone(model.DNSZone{Domain: domain}, clusters, nil, nil))
		seen[domain] = true
		out = append(out, dns.ZoneData{
			Zone:    model.DNSZone{Domain: domain, Serial: dns.SerialFor(entries)},
			Entries: entries,
		})
	}
	// Reverse (PTR) zones generated from the pools merge into the stored
	// reverse zones (manual PTR records keep living there) or stand alone.
	reverse := s.reverseZoneEntries(ctx, clusters)
	for zoneName, entries := range reverse {
		merged := false
		for i := range out {
			if out[i].Zone.Domain != zoneName {
				continue
			}
			out[i].Entries = append(out[i].Entries, entries...)
			merged = true
			break
		}
		if merged {
			continue
		}
		zone := model.DNSZone{Domain: zoneName}.WithDefaults()
		zone.Serial = dns.SerialFor(entries)
		entries = append([]dns.Entry{{Name: "@", Type: "NS", Value: zone.PrimaryNS, TTL: 60, Source: "ns"}}, entries...)
		out = append(out, dns.ZoneData{Zone: zone, Entries: entries})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Zone.Domain < out[j].Zone.Domain })
	return out, nil
}

// reverseZoneEntries generates the PTR entries per reverse zone from
// every address pool (empty when PTR records are disabled).
func (s *Server) reverseZoneEntries(ctx context.Context, clusters []model.ClusterRecord) map[string][]dns.Entry {
	out := map[string][]dns.Entry{}
	if !s.PTRRecordsEnabled() || s.networkPools == nil {
		return out
	}
	pools, err := s.networkPools.List(ctx)
	if err != nil {
		slog.Warn("dns: list pools for reverse zones failed", "error", err)
		return out
	}
	for _, pool := range pools {
		zoneName, err := dns.ReverseZoneName(pool.CIDR)
		if err != nil {
			continue
		}
		out[zoneName] = append(out[zoneName], dns.BuildReverseEntries(zoneName, dns.PTRTargets(pool, clusters))...)
	}
	for name, entries := range out {
		seen := map[string]bool{}
		deduped := entries[:0]
		for _, e := range entries {
			key := e.Name + "|" + e.Type + "|" + e.Value
			if seen[key] {
				continue
			}
			seen[key] = true
			deduped = append(deduped, e)
		}
		sort.SliceStable(deduped, func(i, j int) bool {
			if deduped[i].Name != deduped[j].Name {
				return deduped[i].Name < deduped[j].Name
			}
			return deduped[i].Value < deduped[j].Value
		})
		out[name] = deduped
	}
	return out
}

// withNSAddress adds the ns1 A record (the server's own DNS address)
// when one is configured - forward zones only: reverse zones hold only
// PTR/CNAME/NS.
func (s *Server) withNSAddress(domain string, entries []dns.Entry) []dns.Entry {
	if dns.IsReverseZone(domain) {
		return entries
	}
	if host := s.dnsNSHost(); host != "" {
		entries = append(entries, dns.Entry{Name: "ns1", Type: "A", Value: host, TTL: 60, Source: "ns"})
	}
	return entries
}

// filterReverseZoneEntries drops record types that cannot live in a
// reverse zone (only PTR, CNAME, NS and the generated SOA stay).
func filterReverseZoneEntries(domain string, entries []dns.Entry) []dns.Entry {
	if !dns.IsReverseZone(domain) {
		return entries
	}
	out := entries[:0]
	for _, e := range entries {
		if dns.RecordTypeAllowedInZone(domain, e.Type) {
			out = append(out, e)
		}
	}
	return out
}
