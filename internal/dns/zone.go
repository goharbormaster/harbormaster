// Package dns renders HarborMaster's DNS zones and serves them
// authoritatively (forwarding everything else when allowed).
package dns

import (
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// Entry is one record in a zone - derived from the fleet or entered by hand.
type Entry struct {
	Name    string `json:"name"` // relative to the zone ("@", "api", "*.apps")
	Type    string `json:"type"`
	Value   string `json:"value"`
	TTL     int    `json:"ttl"`
	Source  string `json:"source"` // soa | ns | cluster | app | manual
	Cluster string `json:"cluster,omitempty"`
	// Structured rdata parts (MX/SRV/CAA), copied from manual records.
	Priority int    `json:"priority,omitempty"`
	Weight   int    `json:"weight,omitempty"`
	Port     int    `json:"port,omitempty"`
	Flags    int    `json:"flags,omitempty"`
	Tag      string `json:"tag,omitempty"`
}

// AppHost is one web UI host exposed by an installed app.
type AppHost struct {
	Host    string
	Address string // where the host should resolve (the cluster VIP)
	Cluster string
}

// FQDN returns name.<zone> with the trailing dot ("@"/"" is the apex).
func FQDN(zone, name string) string {
	if name == "" || name == "@" {
		return zone + "."
	}
	return name + "." + zone + "."
}

// txtChunks splits a TXT value into the 255-byte character-strings the DNS
// wire format requires (a single longer string fails to pack).
func txtChunks(value string) []string {
	if len(value) <= 255 {
		return []string{value}
	}
	chunks := make([]string, 0, len(value)/255+1)
	for len(value) > 255 {
		cut := 255
		for cut > 0 && !utf8.RuneStart(value[cut]) {
			cut--
		}
		if cut == 0 {
			cut = 255
		}
		chunks = append(chunks, value[:cut])
		value = value[cut:]
	}
	return append(chunks, value)
}

// SerialFor derives a stable, content-based SOA serial for generated
// zones that have no stored DNSZone record (never 0).
func SerialFor(entries []Entry) uint32 {
	h := fnv.New32a()
	for _, e := range entries {
		fmt.Fprintf(h, "%s|%s|%s|%d|%d|%d|%d|%d|%s\n",
			e.Name, e.Type, e.Value, e.TTL, e.Priority, e.Weight, e.Port, e.Flags, e.Tag)
	}
	if sum := h.Sum32(); sum != 0 {
		return sum
	}
	return 1
}

// clusterHostName is the DNS owner name of a cluster (lowercase,
// trailing dot stripped; names are already validated when stored).
func clusterHostName(name string) string {
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if name == "" {
		return "cluster"
	}
	return name
}

// BuildZone assembles a zone: SOA + NS, cluster-derived A records (the
// control VIP as api.<zone> and every node address), app ingress hosts and
// finally the manual records (which may shadow derived ones by name+type).
func BuildZone(zone model.DNSZone, clusters []model.ClusterRecord, appHosts []AppHost, manual []model.DNSRecord) []Entry {
	zone = zone.WithDefaults()
	entries := []Entry{
		{Name: "@", Type: "SOA", TTL: 60, Source: "soa"},
		{Name: "@", Type: "NS", Value: zone.PrimaryNS, TTL: 60, Source: "ns"},
	}

	seen := map[string]bool{}
	add := func(e Entry) {
		key := strings.Join([]string{e.Name, e.Type, e.Value}, "|")
		if seen[key] {
			return
		}
		seen[key] = true
		entries = append(entries, e)
	}

	for _, rec := range clusters {
		clusterDomain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
		if clusterDomain != zone.Domain {
			continue
		}
		if vip := strings.TrimSpace(rec.Config.Provision.ControlVIP); vip != "" {
			add(Entry{Name: clusterHostName(rec.Name), Type: "A", Value: vip, TTL: 60, Source: "cluster", Cluster: rec.Name})
		}
		for _, n := range rec.Nodes {
			ip := strings.TrimSpace(n.IP)
			if ip == "" {
				continue
			}
			name := strings.Split(n.Name, ".")[0]
			add(Entry{Name: name, Type: "A", Value: ip, TTL: 60, Source: "cluster", Cluster: rec.Name})
		}
	}

	for _, h := range appHosts {
		host := model.NormalizeDNSDomain(h.Host)
		name := ""
		switch {
		case host == zone.Domain:
			name = "@"
		case strings.HasSuffix(host, "."+zone.Domain):
			name = strings.TrimSuffix(host, "."+zone.Domain)
		default:
			continue // another zone owns it
		}
		if strings.TrimSpace(h.Address) == "" {
			continue
		}
		// Never shadow an existing address owner (cluster VIP, manual
		// record): app hosts only add names nothing else claims.
		if slices.ContainsFunc(entries, func(e Entry) bool {
			if !strings.EqualFold(e.Name, name) {
				return false
			}
			return e.Type == "A" || e.Type == "AAAA" || e.Type == "CNAME"
		}) {
			continue
		}
		add(Entry{Name: name, Type: "A", Value: h.Address, TTL: 60, Source: "app", Cluster: h.Cluster})
	}

	manualSeen := map[string]bool{}
	for _, rec := range manual {
		if model.NormalizeDNSDomain(rec.Domain) != zone.Domain {
			continue
		}
		name := strings.TrimSpace(rec.Name)
		if name == "" {
			name = "@"
		}
		kind := strings.ToUpper(strings.TrimSpace(rec.Type))
		ttl := rec.TTL
		if ttl <= 0 {
			ttl = 60
		}
		key := strings.Join([]string{name, kind, rec.Value}, "|")
		if manualSeen[key] {
			continue
		}
		manualSeen[key] = true
		source := "manual"
		if strings.HasPrefix(rec.ClusterID, "app:") {
			source = "app"
		}
		// A manual record shadows derived entries with the same
		// name and type (e.g. an operator override of api.<zone>).
		entries = slices.DeleteFunc(entries, func(e Entry) bool {
			return e.Source != "manual" && e.Name == name && e.Type == kind
		})
		entries = append(entries, Entry{
			Name: name, Type: kind, Value: rec.Value, TTL: ttl, Source: source,
			Cluster:  rec.ClusterID,
			Priority: rec.Priority, Weight: rec.Weight, Port: rec.Port,
			Flags: rec.Flags, Tag: rec.Tag,
		})
	}

	sort.SliceStable(entries[2:], func(i, j int) bool {
		a, b := entries[2:][i], entries[2:][j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Type < b.Type
	})
	return entries
}

func fqdn(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasSuffix(v, ".") {
		return v
	}
	return v + "."
}

// RenderZone writes the zone as a BIND-style zone file.
func RenderZone(zone model.DNSZone, entries []Entry) string {
	zone = zone.WithDefaults()
	var b strings.Builder
	fmt.Fprintf(&b, "; zone %s - generated by HarborMaster (serial %d)\n", zone.Domain, zone.Serial)
	fmt.Fprintf(&b, "$ORIGIN %s.\n$TTL 60\n", zone.Domain)
	fmt.Fprintf(&b, "@ IN SOA %s. %s. (\n", zone.PrimaryNS, zone.AdminEmail)
	fmt.Fprintf(&b, "    %d ; serial\n    %d ; refresh\n    %d ; retry\n    %d ; expire\n    %d ; minimum\n  )\n",
		zone.Serial, zone.Refresh, zone.Retry, zone.Expire, zone.Minimum)
	for _, e := range entries {
		if e.Type == "SOA" {
			continue
		}
		ttl := e.TTL
		if ttl <= 0 {
			ttl = 60
		}
		name := e.Name
		if name == "" {
			name = "@"
		}
		var rdata string
		switch e.Type {
		case "MX":
			rdata = fmt.Sprintf("%d %s", e.Priority, fqdn(e.Value))
		case "SRV":
			rdata = fmt.Sprintf("%d %d %d %s", e.Priority, e.Weight, e.Port, fqdn(e.Value))
		case "CAA":
			rdata = fmt.Sprintf("%d %s %s", e.Flags, e.Tag, strconv.Quote(e.Value))
		case "CNAME", "NS", "PTR":
			rdata = fqdn(e.Value)
		case "TXT":
			parts := txtChunks(e.Value)
			quoted := make([]string, 0, len(parts))
			for _, part := range parts {
				quoted = append(quoted, strconv.Quote(part))
			}
			rdata = strings.Join(quoted, " ")
		default:
			rdata = e.Value
		}
		fmt.Fprintf(&b, "%-24s %d IN %-5s %s\n", name, ttl, e.Type, rdata)
	}
	return b.String()
}
