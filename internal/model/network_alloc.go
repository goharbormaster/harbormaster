package model

import (
	"fmt"
	"net"
	"strings"
)

// PoolAddressUse is one address taken from a pool, with who took it.
type PoolAddressUse struct {
	Address   string `json:"address"`
	ClusterID string `json:"clusterId,omitempty"`
	Cluster   string `json:"cluster"`
	Purpose   string `json:"purpose"` // control-vip | node
}

// PoolUsage is the computed usage of one NetworkPool. Capacity/Free are
// exact for IPv4; for IPv6 they are -1 (unbounded, only Used matters).
type PoolUsage struct {
	PoolID   string           `json:"poolId"`
	CIDR     string           `json:"cidr"`
	Capacity int              `json:"capacity"`
	Used     int              `json:"used"`
	Free     int              `json:"free"`
	Next     string           `json:"next,omitempty"`
	UsedBy   []PoolAddressUse `json:"usedBy"`
}

// ValidateNetworkPool checks a pool before storing it.
func ValidateNetworkPool(pool NetworkPool) error {
	if strings.TrimSpace(pool.Name) == "" {
		return fmt.Errorf("name is required")
	}
	_, ipnet, err := net.ParseCIDR(strings.TrimSpace(pool.CIDR))
	if err != nil {
		return fmt.Errorf("invalid CIDR %q: %w", pool.CIDR, err)
	}
	if pool.Gateway != "" {
		ip := net.ParseIP(strings.TrimSpace(pool.Gateway))
		if ip == nil || !ipnet.Contains(ip) {
			return fmt.Errorf("gateway %q is not an address in %s", pool.Gateway, pool.CIDR)
		}
	}
	for _, ex := range pool.Excluded {
		ip := net.ParseIP(strings.TrimSpace(ex))
		if ip == nil || !ipnet.Contains(ip) {
			return fmt.Errorf("excluded address %q is not in %s", ex, pool.CIDR)
		}
	}
	if pool.Range != "" {
		r := strings.TrimSpace(pool.Range)
		if a, b, ok := strings.Cut(r, "-"); ok {
			start, end := net.ParseIP(strings.TrimSpace(a)), net.ParseIP(strings.TrimSpace(b))
			if start == nil || end == nil || !ipnet.Contains(start) || !ipnet.Contains(end) {
				return fmt.Errorf("range %q must be two addresses inside %s", pool.Range, pool.CIDR)
			}
		} else if ip := net.ParseIP(r); ip == nil || !ipnet.Contains(ip) {
			return fmt.Errorf("range %q is not an address in %s", pool.Range, pool.CIDR)
		}
	}
	if pool.VLAN < 0 || pool.VLAN > 4094 {
		return fmt.Errorf("vlan must be between 0 and 4094")
	}
	for _, d := range pool.DNS {
		if net.ParseIP(strings.TrimSpace(d)) == nil {
			return fmt.Errorf("dns entry %q is not an IP address", d)
		}
	}
	return nil
}

// PoolsOverlap reports whether two pools' CIDRs intersect.
func PoolsOverlap(a, b NetworkPool) bool {
	_, an, errA := net.ParseCIDR(strings.TrimSpace(a.CIDR))
	_, bn, errB := net.ParseCIDR(strings.TrimSpace(b.CIDR))
	if errA != nil || errB != nil {
		return false
	}
	return an.Contains(bn.IP) || bn.Contains(an.IP)
}

// poolSet returns the allocatable address predicate for a pool: inside the
// CIDR (or its range), not the network/broadcast address (IPv4), not the
// gateway, not excluded.
func poolSet(pool NetworkPool) (func(net.IP) bool, error) {
	_, ipnet, err := net.ParseCIDR(strings.TrimSpace(pool.CIDR))
	if err != nil {
		return nil, fmt.Errorf("invalid CIDR %q: %w", pool.CIDR, err)
	}
	var rangeStart, rangeEnd net.IP
	if r := strings.TrimSpace(pool.Range); r != "" {
		if a, b, ok := strings.Cut(r, "-"); ok {
			rangeStart, rangeEnd = net.ParseIP(strings.TrimSpace(a)), net.ParseIP(strings.TrimSpace(b))
		} else if ip := net.ParseIP(r); ip != nil {
			rangeStart, rangeEnd = ip, ip
		}
	}
	excluded := make(map[string]bool, len(pool.Excluded))
	for _, ex := range pool.Excluded {
		if ip := net.ParseIP(strings.TrimSpace(ex)); ip != nil {
			excluded[ip.String()] = true
		}
	}
	gateway := ""
	if pool.Gateway != "" {
		if ip := net.ParseIP(strings.TrimSpace(pool.Gateway)); ip != nil {
			gateway = ip.String()
		}
	}
	return func(ip net.IP) bool {
		if !ipnet.Contains(ip) {
			return false
		}
		if rangeStart != nil && (bytesLess(ip, rangeStart) || bytesLess(rangeEnd, ip)) {
			return false
		}
		if gateway != "" && ip.String() == gateway {
			return false
		}
		if excluded[ip.String()] {
			return false
		}
		if ip.To4() != nil {
			// Skip the network and broadcast addresses of the pool CIDR.
			if ip.Equal(ipnet.IP) || ip.Equal(broadcastOf(ipnet)) {
				return false
			}
		}
		return true
	}, nil
}

// PoolContains reports whether ip is an allocatable address of the pool
// (inside the CIDR/range, not the gateway or an exclusion).
func PoolContains(pool NetworkPool, ip net.IP) (bool, error) {
	if ip == nil {
		return false, nil
	}
	in, err := poolSet(pool)
	if err != nil {
		return false, err
	}
	return in(ip), nil
}

func bytesLess(a, b net.IP) bool {
	a4, b4 := a.To16(), b.To16()
	if a4 == nil || b4 == nil {
		return false
	}
	for i := 0; i < len(a4) && i < len(b4); i++ {
		if a4[i] != b4[i] {
			return a4[i] < b4[i]
		}
	}
	return false
}

func broadcastOf(n *net.IPNet) net.IP {
	out := make(net.IP, len(n.IP))
	copy(out, n.IP)
	for i := range out {
		out[i] |= ^n.Mask[i]
	}
	return out
}

// PoolCapacity counts allocatable addresses (exact for IPv4; -1 for IPv6,
// where the space is unbounded in practice).
func PoolCapacity(pool NetworkPool) (int, error) {
	in, err := poolSet(pool)
	if err != nil {
		return 0, err
	}
	_, ipnet, _ := net.ParseCIDR(strings.TrimSpace(pool.CIDR))
	if ipnet.IP.To4() == nil {
		return -1, nil
	}
	ones, bits := ipnet.Mask.Size()
	count := 1 << (bits - ones)
	n := 0
	ip := make(net.IP, len(ipnet.IP))
	copy(ip, ipnet.IP)
	for i := 0; i < count; i++ {
		if in(ip) {
			n++
		}
		incrementIP(ip)
	}
	return n, nil
}

func incrementIP(ip net.IP) {
	for i := len(ip) - 1; i >= 0; i-- {
		ip[i]++
		if ip[i] != 0 {
			return
		}
	}
}

// UsedPoolAddresses collects the addresses clusters took from a pool
// (control-plane VIP and node IPs).
func UsedPoolAddresses(pool NetworkPool, clusters []ClusterRecord) []PoolAddressUse {
	in, err := poolSet(pool)
	if err != nil {
		return nil
	}
	var out []PoolAddressUse
	for _, rec := range clusters {
		if ip := net.ParseIP(strings.TrimSpace(rec.Config.Provision.ControlVIP)); ip != nil && in(ip) {
			out = append(out, PoolAddressUse{Address: ip.String(), ClusterID: rec.ID, Cluster: rec.Name, Purpose: "control-vip"})
		}
		for _, n := range rec.Nodes {
			if ip := net.ParseIP(strings.TrimSpace(n.IP)); ip != nil && in(ip) {
				out = append(out, PoolAddressUse{Address: ip.String(), ClusterID: rec.ID, Cluster: rec.Name, Purpose: "node"})
			}
		}
	}
	return out
}

// ComputePoolUsage summarises a pool against the current clusters.
func ComputePoolUsage(pool NetworkPool, clusters []ClusterRecord) (PoolUsage, error) {
	capacity, err := PoolCapacity(pool)
	if err != nil {
		return PoolUsage{}, err
	}
	used := UsedPoolAddresses(pool, clusters)
	// Attribution may list one address twice (two clusters claiming it);
	// the used count is per distinct address.
	distinct := make(map[string]bool, len(used))
	for _, u := range used {
		distinct[u.Address] = true
	}
	usage := PoolUsage{
		PoolID:   pool.ID,
		CIDR:     pool.CIDR,
		Capacity: capacity,
		Used:     len(distinct),
		UsedBy:   used,
	}
	if capacity >= 0 {
		usage.Free = capacity - len(used)
		if usage.Free < 0 {
			usage.Free = 0
		}
	} else {
		usage.Free = -1
	}
	if next, err := NextFreeAddress(pool, used); err == nil {
		usage.Next = next
	}
	return usage, nil
}

// NextFreeAddress returns the lowest allocatable address not in use.
func NextFreeAddress(pool NetworkPool, used []PoolAddressUse) (string, error) {
	in, err := poolSet(pool)
	if err != nil {
		return "", err
	}
	taken := make(map[string]bool, len(used))
	for _, u := range used {
		taken[u.Address] = true
	}
	_, ipnet, _ := net.ParseCIDR(strings.TrimSpace(pool.CIDR))
	ip := make(net.IP, len(ipnet.IP))
	copy(ip, ipnet.IP)
	limit := 1 << 20 // bounded walk; IPv6 pools never reach it
	for i := 0; i < limit; i++ {
		if in(ip) && !taken[ip.String()] {
			return ip.String(), nil
		}
		incrementIP(ip)
		if !ipnet.Contains(ip) {
			break
		}
	}
	return "", fmt.Errorf("pool %s has no free address", pool.Name)
}
