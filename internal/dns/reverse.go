package dns

import (
	"bytes"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// PTRTarget is one reverse record: an address and the forward name it
// points back to.
type PTRTarget struct {
	Address string `json:"address"`
	Host    string `json:"host"`
	Cluster string `json:"cluster,omitempty"`
}

// IsReverseZone reports whether domain is an in-addr.arpa or ip6.arpa
// zone (PTR records).
func IsReverseZone(domain string) bool {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	return d == "in-addr.arpa" || strings.HasSuffix(d, ".in-addr.arpa") ||
		d == "ip6.arpa" || strings.HasSuffix(d, ".ip6.arpa")
}

// RecordTypeAllowedInZone reports whether a record type may live in the
// zone: reverse zones hold only PTR, CNAME, NS and the generated SOA.
func RecordTypeAllowedInZone(domain, kind string) bool {
	if !IsReverseZone(domain) {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(kind)) {
	case "PTR", "CNAME", "NS", "SOA":
		return true
	}
	return false
}

// ReverseZoneName returns the reverse zone apex for a CIDR: the octet
// (IPv4) or nibble (IPv6) boundary at or below the prefix -
// 10.0.0.0/24 -> 0.0.10.in-addr.arpa, fd00::/64 -> <16 nibbles>.ip6.arpa.
func ReverseZoneName(cidr string) (string, error) {
	_, ipnet, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return "", fmt.Errorf("invalid CIDR %q: %w", cidr, err)
	}
	ones, bits := ipnet.Mask.Size()
	if bits == 32 {
		octets := ones / 8
		if octets < 1 {
			octets = 1
		}
		ip4 := ipnet.IP.To4()
		parts := make([]string, 0, octets+2)
		for i := octets - 1; i >= 0; i-- {
			parts = append(parts, fmt.Sprintf("%d", ip4[i]))
		}
		return strings.Join(append(parts, "in-addr", "arpa"), "."), nil
	}
	nibbles := ones / 4
	if nibbles < 1 {
		nibbles = 1
	}
	hex := ipv6Hex(ipnet.IP)
	parts := make([]string, 0, nibbles+2)
	for i := nibbles - 1; i >= 0; i-- {
		parts = append(parts, string(hex[i]))
	}
	return strings.Join(append(parts, "ip6", "arpa"), "."), nil
}

func ipv6Hex(ip net.IP) string {
	v6 := ip.To16()
	var b strings.Builder
	for _, by := range v6 {
		fmt.Fprintf(&b, "%02x", by)
	}
	return b.String()
}

// ReverseName returns the owner name of ip inside zone ("@" when the
// address is the zone apex itself) and whether ip fits the zone.
func ReverseName(zone string, ip net.IP) (string, bool) {
	zone = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(zone)), ".")
	var full []string
	if v4 := ip.To4(); v4 != nil {
		if !strings.HasSuffix(zone, "in-addr.arpa") {
			return "", false
		}
		for i := 3; i >= 0; i-- {
			full = append(full, fmt.Sprintf("%d", v4[i]))
		}
	} else if v6 := ip.To16(); v6 != nil {
		if !strings.HasSuffix(zone, "ip6.arpa") {
			return "", false
		}
		hex := ipv6Hex(v6)
		for i := len(hex) - 1; i >= 0; i-- {
			full = append(full, string(hex[i]))
		}
	} else {
		return "", false
	}
	zoneLabels := len(strings.Split(zone, ".")) - 2 // minus arpa
	if zoneLabels < 0 {
		zoneLabels = 0
	}
	if zoneLabels > len(full) {
		return "", false
	}
	// The address must actually fall under the zone's network.
	zoneParts := strings.Split(zone, ".")
	for i, part := range zoneParts[:zoneLabels] {
		if full[len(full)-zoneLabels+i] != part {
			return "", false
		}
	}
	if zoneLabels == len(full) {
		return "@", true
	}
	return strings.Join(full[:len(full)-zoneLabels], "."), true
}

// joinHost appends the cluster domain to a short name.
func joinHost(name, zone string) string {
	if zone == "" {
		return name
	}
	return name + "." + zone
}

// PTRTargets collects the reverse-lookup names for the cluster addresses
// inside the pool: the control VIP maps to <cluster>.<domain>, each node
// to <node>.<domain>.
func PTRTargets(pool model.NetworkPool, clusters []model.ClusterRecord) []PTRTarget {
	seen := map[string]bool{}
	var out []PTRTarget
	add := func(ip net.IP, host, cluster string) {
		host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
		if ip == nil || host == "" {
			return
		}
		key := ip.String() + "|" + host
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, PTRTarget{Address: ip.String(), Host: host, Cluster: cluster})
	}
	for _, rec := range clusters {
		zone := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
		if ip := net.ParseIP(strings.TrimSpace(rec.Config.Provision.ControlVIP)); ip != nil {
			if ok, err := model.PoolContains(pool, ip); err == nil && ok {
				add(ip, joinHost(clusterHostName(rec.Name), zone), rec.Name)
			}
		}
		for _, n := range rec.Nodes {
			ip := net.ParseIP(strings.TrimSpace(n.IP))
			if ip == nil {
				continue
			}
			if ok, err := model.PoolContains(pool, ip); err != nil || !ok {
				continue
			}
			add(ip, joinHost(strings.Split(n.Name, ".")[0], zone), rec.Name)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := net.ParseIP(out[i].Address), net.ParseIP(out[j].Address)
		if c := bytes.Compare(a, b); c != 0 {
			return c < 0
		}
		return out[i].Host < out[j].Host
	})
	return out
}

// BuildReverseEntries turns PTR targets into zone entries (names relative
// to the reverse zone); targets outside the zone are skipped.
func BuildReverseEntries(zone string, targets []PTRTarget) []Entry {
	entries := []Entry{}
	for _, t := range targets {
		name, ok := ReverseName(zone, net.ParseIP(t.Address))
		if !ok {
			continue
		}
		entries = append(entries, Entry{Name: name, Type: "PTR", Value: t.Host, TTL: 60, Source: "cluster", Cluster: t.Cluster})
	}
	return entries
}

// RenderReverseZone writes the generated reverse zone as a zone file.
func RenderReverseZone(zone string, entries []Entry) string {
	z := model.DNSZone{Domain: zone, Serial: model.InitialSerial(time.Now())}
	return RenderZone(z, entries)
}
