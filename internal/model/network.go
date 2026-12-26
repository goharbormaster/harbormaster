package model

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// NetworkPool is a shared underlay address pool ("Anchorage"): a CIDR an
// operator carves cluster VIPs and node addresses from. Domain scopes a pool
// to one Domains-view entry ("" = global).
type NetworkPool struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Domain    string            `json:"domain,omitempty"`
	CIDR      string            `json:"cidr"`
	Gateway   string            `json:"gateway,omitempty"`
	VLAN      int               `json:"vlan,omitempty"`
	Range     string            `json:"range,omitempty"` // allocatable subset ("" = whole CIDR)
	Excluded  []string          `json:"excluded,omitempty"`
	DNS       []string          `json:"dns,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

// DNSRecord is one entry in a DNS zone. Name is relative to the zone
// ("@" for the apex, "api" for api.<domain>); ClusterID marks records
// derived from a cluster ("" = manual).
// DNSRecordTypes are the records an operator can create by hand (SOA and
// the apex NS are generated; DNSSEC types are out of scope).
var DNSRecordTypes = []string{"A", "AAAA", "CNAME", "TXT", "PTR", "MX", "SRV", "CAA", "NS"}

type DNSRecord struct {
	ID     string `json:"id"`
	Domain string `json:"domain"`
	Name   string `json:"name"` // relative to the zone ("@", "api", "*.apps")
	Type   string `json:"type"` // one of DNSRecordTypes
	Value  string `json:"value"`
	TTL    int    `json:"ttl,omitempty"`
	// Structured fields for MX/SRV/CAA (rendered per type).
	Priority  int       `json:"priority,omitempty"` // MX, SRV
	Weight    int       `json:"weight,omitempty"`   // SRV
	Port      int       `json:"port,omitempty"`     // SRV
	Flags     int       `json:"flags,omitempty"`    // CAA
	Tag       string    `json:"tag,omitempty"`      // CAA (issue, issuewild, iodef)
	ClusterID string    `json:"clusterId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DNSRecordTTLMax bounds a record's TTL; 0 means the default (60).
const DNSRecordTTLMax = 86400

// ValidateDNSRecord applies the type-specific rules to a record
// (normalized name/domain are assumed to be set by the caller's normalizer).
func ValidateDNSRecord(rec DNSRecord) error {
	name := strings.TrimSpace(rec.Name)
	value := strings.TrimSpace(rec.Value)
	kind := strings.ToUpper(strings.TrimSpace(rec.Type))
	if kind == "SOA" || kind == "DS" || kind == "DNSKEY" || kind == "RRSIG" {
		return fmt.Errorf("record type %q is generated or unsupported", kind)
	}
	valid := false
	for _, allowed := range DNSRecordTypes {
		if kind == allowed {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("unsupported record type %q", kind)
	}
	if value == "" {
		return fmt.Errorf("record value is required")
	}
	if rec.TTL < 0 || rec.TTL > DNSRecordTTLMax {
		return fmt.Errorf("ttl must be between 0 and %d", DNSRecordTTLMax)
	}
	apex := name == "" || name == "@"
	switch kind {
	case "A":
		if ip := net.ParseIP(value); ip == nil || ip.To4() == nil {
			return fmt.Errorf("A record value %q is not an IPv4 address", value)
		}
	case "AAAA":
		if ip := net.ParseIP(value); ip == nil || ip.To4() != nil {
			return fmt.Errorf("AAAA record value %q is not an IPv6 address", value)
		}
	case "CNAME":
		if apex {
			return fmt.Errorf("a CNAME cannot live at the zone apex")
		}
		if !validDNSName(value) {
			return fmt.Errorf("CNAME target %q is not a hostname", value)
		}
	case "PTR", "NS":
		if !validDNSName(value) {
			return fmt.Errorf("%s target %q is not a hostname", kind, value)
		}
	case "MX":
		if rec.Priority < 0 || rec.Priority > 65535 {
			return fmt.Errorf("MX priority must be between 0 and 65535")
		}
		if !validDNSName(value) {
			return fmt.Errorf("MX exchange %q is not a hostname", value)
		}
	case "SRV":
		if rec.Priority < 0 || rec.Weight < 0 || rec.Port < 1 || rec.Port > 65535 {
			return fmt.Errorf("SRV needs priority/weight >= 0 and port 1-65535")
		}
		if !validDNSName(value) {
			return fmt.Errorf("SRV target %q is not a hostname", value)
		}
	case "CAA":
		switch rec.Tag {
		case "issue", "issuewild", "iodef":
		default:
			return fmt.Errorf("CAA tag must be issue, issuewild or iodef")
		}
		if rec.Flags < 0 || rec.Flags > 255 {
			return fmt.Errorf("CAA flags must be between 0 and 255")
		}
	}
	return nil
}

// validDNSName is a light hostname check (labels of letters, digits and
// hyphens, at most 253 characters).
func validDNSName(name string) bool {
	n := strings.TrimSuffix(strings.TrimSpace(name), ".")
	if n == "" || len(n) > 253 {
		return false
	}
	for _, label := range strings.Split(n, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// DNSZone is the per-domain zone bookkeeping: SOA parameters and the
// serial, which must grow monotonically for secondaries (AXFR).
type DNSZone struct {
	Domain     string    `json:"domain"` // normalized: lowercase, no trailing dot
	PrimaryNS  string    `json:"primaryNs,omitempty"`
	AdminEmail string    `json:"adminEmail,omitempty"`
	Serial     uint32    `json:"serial"`
	Refresh    int       `json:"refresh,omitempty"`
	Retry      int       `json:"retry,omitempty"`
	Expire     int       `json:"expire,omitempty"`
	Minimum    int       `json:"minimum,omitempty"`
	PTREnabled bool      `json:"ptrEnabled,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Default SOA timers (seconds) for a new zone.
const (
	DefaultSOARefresh = 3600
	DefaultSOARetry   = 600
	DefaultSOAExpire  = 86400
	DefaultSOAMinimum = 60
)

// NormalizeDNSDomain lowercases a domain and strips the trailing dot, so
// zone keys compare and store consistently.
func NormalizeDNSDomain(domain string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
}

// WithDefaults returns the zone with SOA defaults filled in.
func (z DNSZone) WithDefaults() DNSZone {
	z.Domain = NormalizeDNSDomain(z.Domain)
	if z.PrimaryNS == "" {
		z.PrimaryNS = "ns1." + z.Domain
	}
	if z.AdminEmail == "" {
		z.AdminEmail = "hostmaster." + z.Domain
	}
	if z.Refresh <= 0 {
		z.Refresh = DefaultSOARefresh
	}
	if z.Retry <= 0 {
		z.Retry = DefaultSOARetry
	}
	if z.Expire <= 0 {
		z.Expire = DefaultSOAExpire
	}
	if z.Minimum <= 0 {
		z.Minimum = DefaultSOAMinimum
	}
	if z.Serial == 0 {
		z.Serial = InitialSerial(time.Now())
	}
	return z
}

// InitialSerial seeds a zone's serial from the date (YYYYMMDD01), the DNS
// convention, so a fresh zone starts high and monotonic.
func InitialSerial(now time.Time) uint32 {
	return uint32(now.UTC().Year())*1000000 + uint32(now.UTC().Month())*10000 + uint32(now.UTC().Day())*100 + 1
}

// NextSerial bumps a zone serial by one, wrapping just below 2^32 (RFC
// 1982 serial arithmetic: a smaller value still means "newer").
func NextSerial(current uint32) uint32 {
	if current >= 4294967295 {
		return 1
	}
	return current + 1
}
