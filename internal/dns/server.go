package dns

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/miekg/dns"
)

// ZoneData is one authoritative zone with its rendered entries.
type ZoneData struct {
	Zone    model.DNSZone
	Entries []Entry
}

// Provider supplies the current authoritative data. Implementations read
// the shared entity store, so every replica answers identically
// (stateless answers, no leader-only state).
type Provider interface {
	DNSZoneData(ctx context.Context) ([]ZoneData, error)
}

// Stats are the listener's in-process counters (exposed on /metrics).
type Stats struct {
	Queries       uint64
	Authoritative uint64
	Forwarded     uint64
	Refused       uint64
	Transfers     uint64
	Errors        uint64
}

// Options configures the embedded authoritative DNS listener.
type Options struct {
	Addr string // listen address, e.g. "127.0.0.1:53"
	// Upstreams are the resolvers non-authoritative queries are
	// forwarded to (host or host:port; empty = the host resolvers,
	// when they can be read).
	Upstreams []string
	// Allow lists the clients (IPs or CIDRs) allowed to recurse or
	// transfer. Empty = nobody (never an open resolver).
	Allow []string
	// TSIG lists transfer keys as "name:secret[:algorithm]"
	// (algorithm is validated against the supported HMACs).
	TSIG     []string
	Provider Provider
	Logger   *slog.Logger
	// ForwardTimeout bounds one upstream exchange (0 = 3s).
	ForwardTimeout time.Duration
}

// Server is the embedded authoritative DNS listener (UDP and TCP).
type Server struct {
	provider       Provider
	logger         *slog.Logger
	upstreamAddrs  []string
	allowNets      []netip.Prefix
	tsigSecrets    map[string]string
	tsigNames      []string
	forwardTimeout time.Duration

	// Zone snapshot cache: the provider reads the shared entity store, and
	// there is no push invalidation reaching the listener, so a short TTL
	// keeps answers correct-ish while collapsing query floods to one read.
	cacheMu  sync.Mutex
	cached   []ZoneData
	cachedAt time.Time

	queries, authoritative, forwarded, refused, transfers, errors atomic.Uint64
}

// zoneCacheTTL bounds how long one zone snapshot is served before the next
// store read.
const zoneCacheTTL = 2 * time.Second

// zones returns the authoritative zone snapshot, cached for zoneCacheTTL.
func (s *Server) zones(ctx context.Context) ([]ZoneData, error) {
	s.cacheMu.Lock()
	if !s.cachedAt.IsZero() && time.Since(s.cachedAt) < zoneCacheTTL {
		zones := s.cached
		s.cacheMu.Unlock()
		return zones, nil
	}
	s.cacheMu.Unlock()
	zones, err := s.provider.DNSZoneData(ctx)
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	s.cached, s.cachedAt = zones, time.Now()
	s.cacheMu.Unlock()
	return zones, nil
}

// NewServer validates an Options and builds the listener (not started).
func NewServer(opts Options) (*Server, error) {
	if opts.Provider == nil {
		return nil, fmt.Errorf("dns: a zone provider is required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{provider: opts.Provider, logger: logger, forwardTimeout: opts.ForwardTimeout}
	if s.forwardTimeout <= 0 {
		s.forwardTimeout = 3 * time.Second
	}

	for _, raw := range opts.Allow {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if strings.Contains(part, "/") {
				p, err := netip.ParsePrefix(part)
				if err != nil {
					return nil, fmt.Errorf("dns: invalid allow entry %q: %w", part, err)
				}
				s.allowNets = append(s.allowNets, p.Masked())
				continue
			}
			a, err := netip.ParseAddr(part)
			if err != nil {
				return nil, fmt.Errorf("dns: invalid allow entry %q: %w", part, err)
			}
			a = a.Unmap()
			s.allowNets = append(s.allowNets, netip.PrefixFrom(a, a.BitLen()))
		}
	}

	upstreams := opts.Upstreams
	if len(upstreams) == 0 {
		upstreams = HostResolvers()
	}
	for _, raw := range upstreams {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			s.upstreamAddrs = append(s.upstreamAddrs, normalizeUpstream(part))
		}
	}

	for _, raw := range opts.TSIG {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			fields := strings.Split(part, ":")
			if len(fields) < 2 {
				return nil, fmt.Errorf("dns: invalid TSIG entry (want name:secret[:algorithm])")
			}
			name := dns.Fqdn(strings.ToLower(strings.TrimSpace(fields[0])))
			secret := strings.TrimSpace(fields[1])
			if _, err := base64.StdEncoding.DecodeString(secret); err != nil {
				return nil, fmt.Errorf("dns: TSIG secret for %q is not base64: %w", name, err)
			}
			if len(fields) > 2 {
				alg := dns.Fqdn(strings.ToLower(strings.TrimSpace(fields[2])))
				switch alg {
				case dns.HmacSHA1, dns.HmacSHA224, dns.HmacSHA256, dns.HmacSHA384, dns.HmacSHA512:
				default:
					return nil, fmt.Errorf("dns: unsupported TSIG algorithm %q", fields[2])
				}
			}
			if s.tsigSecrets == nil {
				s.tsigSecrets = map[string]string{}
			}
			s.tsigSecrets[name] = secret
			s.tsigNames = append(s.tsigNames, name)
		}
	}
	return s, nil
}

func normalizeUpstream(addr string) string {
	if ip := net.ParseIP(addr); ip != nil {
		return net.JoinHostPort(addr, "53")
	}
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(addr, "53")
}

// HostResolvers reads the host's configured nameservers (resolv.conf;
// empty on platforms without it - configure upstreams explicitly there).
func HostResolvers() []string {
	data, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		if ip := net.ParseIP(strings.Trim(fields[1], "[]")); ip != nil {
			out = append(out, fields[1])
		}
	}
	return out
}

// Start binds the UDP and TCP listeners and serves until ctx is done.
// It returns the actual listening address (useful with port 0).
func (s *Server) Start(ctx context.Context, addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("dns tcp listen on %s: %w", addr, err)
	}
	bound := ln.Addr().String()
	pc, err := net.ListenPacket("udp", bound)
	if err != nil {
		_ = ln.Close()
		return "", fmt.Errorf("dns udp listen on %s: %w", bound, err)
	}
	handler := dns.HandlerFunc(s.serveDNS)
	tcpSrv := &dns.Server{Listener: ln, Handler: handler, TsigSecret: s.tsigSecrets}
	udpSrv := &dns.Server{PacketConn: pc, Handler: handler, TsigSecret: s.tsigSecrets}
	errCh := make(chan error, 2)
	go func() {
		if err := tcpSrv.ActivateAndServe(); err != nil {
			errCh <- err
		}
	}()
	go func() {
		if err := udpSrv.ActivateAndServe(); err != nil {
			errCh <- err
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tcpSrv.ShutdownContext(shutdownCtx)
		_ = udpSrv.ShutdownContext(shutdownCtx)
	}()
	select {
	case err := <-errCh:
		return bound, err
	default:
		return bound, nil
	}
}

// Stats returns a snapshot of the counters.
func (s *Server) Stats() Stats {
	return Stats{
		Queries:       s.queries.Load(),
		Authoritative: s.authoritative.Load(),
		Forwarded:     s.forwarded.Load(),
		Refused:       s.refused.Load(),
		Transfers:     s.transfers.Load(),
		Errors:        s.errors.Load(),
	}
}

func (s *Server) serveDNS(w dns.ResponseWriter, req *dns.Msg) {
	s.queries.Add(1)
	if req.Opcode != dns.OpcodeQuery || len(req.Question) != 1 {
		s.refuse(w, req, dns.RcodeNotImplemented)
		return
	}
	q := req.Question[0]
	qname := strings.ToLower(q.Name)
	if q.Qtype == dns.TypeAXFR {
		s.handleTransfer(w, req)
		return
	}

	zones, err := s.zones(context.Background())
	if err != nil {
		// Fail open: forward like a non-authoritative name (when allowed).
		s.logger.Warn("dns: zone data unavailable", "error", err)
		s.forwardOrRefuse(w, req)
		return
	}
	zm := matchZone(zones, qname)
	if zm == nil {
		s.forwardOrRefuse(w, req)
		return
	}
	s.authoritative.Add(1)
	s.answerZone(w, req, *zm)
}

func matchZone(zones []ZoneData, qname string) *ZoneData {
	var best *ZoneData
	bestLen := -1
	for i := range zones {
		apex := dns.Fqdn(strings.ToLower(zones[i].Zone.Domain))
		if qname != apex && !strings.HasSuffix(qname, "."+apex) {
			continue
		}
		if len(apex) > bestLen {
			bestLen = len(apex)
			best = &zones[i]
		}
	}
	return best
}

// entriesAt returns the entries at qname (exact owner, else the closest
// wildcard owner).
func entriesAt(entries []Entry, zone, qname string) []Entry {
	var exact []Entry
	for _, e := range entries {
		if strings.EqualFold(FQDN(zone, e.Name), qname) {
			exact = append(exact, e)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	// Wildcard synthesis: try *.suffix for every parent suffix.
	rest := qname
	for {
		i := strings.Index(rest, ".")
		if i < 0 || i == len(rest)-1 {
			return nil
		}
		rest = rest[i+1:]
		wildcard := "*." + rest
		var matches []Entry
		for _, e := range entries {
			if strings.EqualFold(FQDN(zone, e.Name), wildcard) {
				matches = append(matches, e)
			}
		}
		if len(matches) > 0 {
			return matches
		}
	}
}

func soaRR(zone model.DNSZone) *dns.SOA {
	z := zone.WithDefaults()
	return &dns.SOA{
		Hdr:     dns.RR_Header{Name: dns.Fqdn(z.Domain), Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 60},
		Ns:      dns.Fqdn(z.PrimaryNS),
		Mbox:    dns.Fqdn(z.AdminEmail),
		Serial:  z.Serial,
		Refresh: uint32(z.Refresh),
		Retry:   uint32(z.Retry),
		Expire:  uint32(z.Expire),
		Minttl:  uint32(z.Minimum),
	}
}

// entryRR converts one rendered entry to a resource record (nil when the
// value does not parse - a bad manual record never breaks the zone).
func entryRR(e Entry, zone string) dns.RR {
	ttl := e.TTL
	if ttl <= 0 {
		ttl = 60
	}
	hdr := dns.RR_Header{Name: FQDN(zone, e.Name), Class: dns.ClassINET, Ttl: uint32(ttl)}
	value := strings.TrimSpace(e.Value)
	switch e.Type {
	case "A":
		ip := net.ParseIP(value)
		if ip == nil || ip.To4() == nil {
			return nil
		}
		hdr.Rrtype = dns.TypeA
		return &dns.A{Hdr: hdr, A: ip.To4()}
	case "AAAA":
		ip := net.ParseIP(value)
		if ip == nil || ip.To4() != nil {
			return nil
		}
		hdr.Rrtype = dns.TypeAAAA
		return &dns.AAAA{Hdr: hdr, AAAA: ip.To16()}
	case "CNAME":
		hdr.Rrtype = dns.TypeCNAME
		return &dns.CNAME{Hdr: hdr, Target: dns.Fqdn(value)}
	case "TXT":
		hdr.Rrtype = dns.TypeTXT
		return &dns.TXT{Hdr: hdr, Txt: txtChunks(e.Value)}
	case "PTR":
		hdr.Rrtype = dns.TypePTR
		return &dns.PTR{Hdr: hdr, Ptr: dns.Fqdn(value)}
	case "NS":
		hdr.Rrtype = dns.TypeNS
		return &dns.NS{Hdr: hdr, Ns: dns.Fqdn(value)}
	case "MX":
		hdr.Rrtype = dns.TypeMX
		return &dns.MX{Hdr: hdr, Preference: uint16(e.Priority), Mx: dns.Fqdn(value)}
	case "SRV":
		hdr.Rrtype = dns.TypeSRV
		return &dns.SRV{Hdr: hdr, Priority: uint16(e.Priority), Weight: uint16(e.Weight), Port: uint16(e.Port), Target: dns.Fqdn(value)}
	case "CAA":
		hdr.Rrtype = dns.TypeCAA
		return &dns.CAA{Hdr: hdr, Flag: uint8(e.Flags), Tag: e.Tag, Value: e.Value}
	}
	return nil
}

func (s *Server) answerZone(w dns.ResponseWriter, req *dns.Msg, zm ZoneData) {
	q := req.Question[0]
	qname := strings.ToLower(q.Name)
	zone := zm.Zone.WithDefaults()
	apex := dns.Fqdn(zone.Domain)
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = true
	soa := soaRR(zone)

	owners := entriesAt(zm.Entries, zone.Domain, qname)
	if len(owners) == 0 {
		m.Rcode = dns.RcodeNameError
		m.Ns = append(m.Ns, soa)
		s.writeReply(w, req, m)
		return
	}

	var answers []dns.RR
	if q.Qtype == dns.TypeSOA || q.Qtype == dns.TypeANY {
		if qname == apex {
			answers = append(answers, soa)
		}
	}
	var cname *Entry
	for i := range owners {
		if owners[i].Type == "CNAME" {
			cname = &owners[i]
			break
		}
	}
	if cname != nil && q.Qtype != dns.TypeCNAME && q.Qtype != dns.TypeANY {
		if rr := entryRR(*cname, zone.Domain); rr != nil {
			answers = append(answers, rr)
		}
		// Chase the target inside the zone (bounded; loops stop early).
		target := strings.ToLower(dns.Fqdn(cname.Value))
		for hops := 0; hops < 8 && strings.HasSuffix(target, "."+apex); hops++ {
			next := entriesAt(zm.Entries, zone.Domain, target)
			var nextCNAME *Entry
			for i := range next {
				if next[i].Type == "CNAME" {
					nextCNAME = &next[i]
					break
				}
			}
			if nextCNAME != nil {
				if rr := entryRR(*nextCNAME, zone.Domain); rr != nil {
					answers = append(answers, rr)
				}
				target = strings.ToLower(dns.Fqdn(nextCNAME.Value))
				continue
			}
			for _, e := range next {
				if dns.StringToType[e.Type] == q.Qtype {
					if rr := entryRR(e, zone.Domain); rr != nil {
						answers = append(answers, rr)
					}
				}
			}
			break
		}
	} else {
		for _, e := range owners {
			if e.Type == "SOA" {
				continue
			}
			if q.Qtype == dns.TypeANY || dns.StringToType[e.Type] == q.Qtype {
				if rr := entryRR(e, zone.Domain); rr != nil {
					answers = append(answers, rr)
				}
			}
		}
	}

	if len(answers) == 0 {
		// NODATA: the name exists, the type does not.
		m.Ns = append(m.Ns, soa)
	} else {
		m.Answer = answers
	}
	s.writeReply(w, req, m)
}

func (s *Server) writeReply(w dns.ResponseWriter, req *dns.Msg, m *dns.Msg) {
	if opt := req.IsEdns0(); opt != nil {
		m.SetEdns0(opt.UDPSize(), false)
	}
	if isUDP(w) {
		size := dns.MinMsgSize
		if opt := req.IsEdns0(); opt != nil && int(opt.UDPSize()) > size {
			size = int(opt.UDPSize())
		}
		m.Truncate(size)
	}
	if err := w.WriteMsg(m); err != nil {
		s.errors.Add(1)
		s.logger.Debug("dns: write reply failed", "error", err)
	}
}

func (s *Server) forwardOrRefuse(w dns.ResponseWriter, req *dns.Msg) {
	if !s.clientAllowed(remoteIP(w)) {
		s.refused.Add(1)
		s.refuse(w, req, dns.RcodeRefused)
		return
	}
	if len(s.upstreamAddrs) == 0 {
		s.errors.Add(1)
		s.refuse(w, req, dns.RcodeServerFailure)
		return
	}
	network := "udp"
	if !isUDP(w) {
		network = "tcp"
	}
	client := &dns.Client{Net: network, Timeout: s.forwardTimeout}
	for _, addr := range s.upstreamAddrs {
		resp, _, err := client.Exchange(req.Copy(), addr)
		if err != nil || resp == nil {
			continue
		}
		resp.Id = req.Id
		s.forwarded.Add(1)
		if err := w.WriteMsg(resp); err != nil {
			s.errors.Add(1)
		}
		return
	}
	s.errors.Add(1)
	s.refuse(w, req, dns.RcodeServerFailure)
}

// handleTransfer serves AXFR: TCP only, allow-listed clients, and a valid
// TSIG when keys are configured.
func (s *Server) handleTransfer(w dns.ResponseWriter, req *dns.Msg) {
	q := req.Question[0]
	if isUDP(w) {
		s.refuse(w, req, dns.RcodeRefused)
		return
	}
	client := remoteIP(w)
	signed := req.IsTsig() != nil && w.TsigStatus() == nil
	if !s.clientAllowed(client) && !signed {
		s.refused.Add(1)
		s.refuse(w, req, dns.RcodeRefused)
		return
	}
	if len(s.tsigSecrets) > 0 && !signed {
		s.refused.Add(1)
		s.refuse(w, req, dns.RcodeNotAuth)
		return
	}
	zones, err := s.zones(context.Background())
	if err != nil {
		s.errors.Add(1)
		s.refuse(w, req, dns.RcodeServerFailure)
		return
	}
	want := strings.TrimSuffix(strings.ToLower(q.Name), ".")
	var zm *ZoneData
	for i := range zones {
		if strings.EqualFold(strings.TrimSuffix(zones[i].Zone.Domain, "."), want) {
			zm = &zones[i]
			break
		}
	}
	if zm == nil {
		s.refuse(w, req, dns.RcodeNotAuth)
		return
	}
	zone := zm.Zone.WithDefaults()
	soa := soaRR(zone)
	envelope := []dns.RR{soa}
	for _, e := range zm.Entries {
		if e.Type == "SOA" {
			continue
		}
		if rr := entryRR(e, zone.Domain); rr != nil {
			envelope = append(envelope, rr)
		}
	}
	envelope = append(envelope, soa)

	tr := &dns.Transfer{}
	ch := make(chan *dns.Envelope, 1)
	go func() {
		defer close(ch)
		ch <- &dns.Envelope{RR: envelope}
	}()
	if err := tr.Out(w, req, ch); err != nil {
		s.errors.Add(1)
		s.logger.Debug("dns: transfer failed", "zone", zone.Domain, "error", err)
		return
	}
	s.transfers.Add(1)
}

func (s *Server) refuse(w dns.ResponseWriter, req *dns.Msg, rcode int) {
	m := new(dns.Msg)
	m.SetRcode(req, rcode)
	_ = w.WriteMsg(m)
}

func (s *Server) clientAllowed(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	for _, p := range s.allowNets {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func remoteIP(w dns.ResponseWriter) netip.Addr {
	addr := w.RemoteAddr()
	if addr == nil {
		return netip.Addr{}
	}
	ap, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap()
}

func isUDP(w dns.ResponseWriter) bool {
	addr := w.LocalAddr()
	return addr != nil && strings.HasPrefix(addr.Network(), "udp")
}
