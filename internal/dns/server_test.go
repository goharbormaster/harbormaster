package dns

import (
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/miekg/dns"
)

type fakeProvider struct {
	zones []ZoneData
	err   error
}

func (p fakeProvider) DNSZoneData(context.Context) ([]ZoneData, error) { return p.zones, p.err }

type recWriter struct {
	msgs       []*dns.Msg
	remote     net.Addr
	local      net.Addr
	tsigStatus error
}

func (w *recWriter) LocalAddr() net.Addr       { return w.local }
func (w *recWriter) RemoteAddr() net.Addr      { return w.remote }
func (w *recWriter) TsigStatus() error         { return w.tsigStatus }
func (w *recWriter) TsigTimersOnly(bool)       {}
func (w *recWriter) Hijack()                   {}
func (w *recWriter) Close() error              { return nil }
func (w *recWriter) WriteMsg(m *dns.Msg) error { w.msgs = append(w.msgs, m); return nil }
func (w *recWriter) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	w.msgs = append(w.msgs, m)
	return len(b), nil
}

func (w *recWriter) last() *dns.Msg {
	if len(w.msgs) == 0 {
		return nil
	}
	return w.msgs[len(w.msgs)-1]
}

func testServer(t *testing.T, opts Options) *Server {
	t.Helper()
	if opts.Provider == nil {
		opts.Provider = fakeProvider{}
	}
	srv, err := NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func queryWriter(t *testing.T, srv *Server, clientIP, qname string, qtype uint16) *recWriter {
	t.Helper()
	w := &recWriter{
		remote: &net.UDPAddr{IP: net.ParseIP(clientIP), Port: 5353},
		local:  &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 53},
	}
	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(qname), qtype)
	srv.serveDNS(w, req)
	return w
}

func testZoneData() ZoneData {
	entries := []Entry{
		{Name: "@", Type: "SOA", TTL: 60, Source: "soa"},
		{Name: "@", Type: "NS", Value: "ns1.prod.example.com", TTL: 60, Source: "ns"},
		{Name: "prod-1", Type: "A", Value: "10.0.0.10", TTL: 60, Source: "cluster"},
		{Name: "www", Type: "CNAME", Value: "prod-1.prod.example.com", TTL: 60, Source: "manual"},
		{Name: "*.apps", Type: "A", Value: "10.0.0.10", TTL: 60, Source: "app"},
		{Name: "@", Type: "MX", Value: "mail.prod.example.com", TTL: 60, Source: "manual", Priority: 10},
	}
	return ZoneData{Zone: model.DNSZone{Domain: "prod.example.com", Serial: 42}, Entries: entries}
}

func TestAuthoritativeAnswers(t *testing.T) {
	srv := testServer(t, Options{
		Provider: fakeProvider{zones: []ZoneData{testZoneData()}},
	})

	// A record.
	w := queryWriter(t, srv, "192.0.2.1", "prod-1.prod.example.com", dns.TypeA)
	m := w.last()
	if m == nil || !m.Authoritative || m.Rcode != dns.RcodeSuccess || len(m.Answer) != 1 {
		t.Fatalf("A answer = %+v", m)
	}
	if a, ok := m.Answer[0].(*dns.A); !ok || a.A.String() != "10.0.0.10" {
		t.Fatalf("A record = %v", m.Answer[0])
	}

	// SOA at the apex carries the stored serial.
	w = queryWriter(t, srv, "192.0.2.1", "prod.example.com", dns.TypeSOA)
	if m := w.last(); m == nil || len(m.Answer) != 1 || m.Answer[0].(*dns.SOA).Serial != 42 {
		t.Fatalf("SOA answer = %+v", w.last())
	}

	// MX keeps its priority.
	w = queryWriter(t, srv, "192.0.2.1", "prod.example.com", dns.TypeMX)
	if m := w.last(); m == nil || len(m.Answer) != 1 || m.Answer[0].(*dns.MX).Preference != 10 {
		t.Fatalf("MX answer = %+v", w.last())
	}

	// Wildcard owner.
	w = queryWriter(t, srv, "192.0.2.1", "grafana.apps.prod.example.com", dns.TypeA)
	if m := w.last(); m == nil || len(m.Answer) != 1 {
		t.Fatalf("wildcard answer = %+v", w.last())
	}

	// CNAME chase inside the zone.
	w = queryWriter(t, srv, "192.0.2.1", "www.prod.example.com", dns.TypeA)
	if m := w.last(); m == nil || len(m.Answer) != 2 {
		t.Fatalf("CNAME chase = %+v", w.last())
	}

	// NXDOMAIN, with the SOA in the authority section.
	w = queryWriter(t, srv, "192.0.2.1", "missing.prod.example.com", dns.TypeA)
	if m := w.last(); m == nil || m.Rcode != dns.RcodeNameError || len(m.Ns) != 1 {
		t.Fatalf("NXDOMAIN = %+v", w.last())
	}

	// NODATA: the name exists, the type does not.
	w = queryWriter(t, srv, "192.0.2.1", "prod-1.prod.example.com", dns.TypeAAAA)
	if m := w.last(); m == nil || m.Rcode != dns.RcodeSuccess || len(m.Answer) != 0 || len(m.Ns) != 1 {
		t.Fatalf("NODATA = %+v", w.last())
	}
}

func TestLongTXTRecordIsChunkedAndPacks(t *testing.T) {
	long := strings.Repeat("a", 300)
	entries := []Entry{
		{Name: "@", Type: "SOA", TTL: 60, Source: "soa"},
		{Name: "@", Type: "NS", Value: "ns1.prod.example.com", TTL: 60, Source: "ns"},
		{Name: "txt", Type: "TXT", Value: long, TTL: 60, Source: "manual"},
	}
	srv := testServer(t, Options{
		Provider: fakeProvider{zones: []ZoneData{{Zone: model.DNSZone{Domain: "prod.example.com", Serial: 42}, Entries: entries}}},
	})
	w := queryWriter(t, srv, "192.0.2.1", "txt.prod.example.com", dns.TypeTXT)
	m := w.last()
	if m == nil || len(m.Answer) != 1 {
		t.Fatalf("TXT answer = %+v", m)
	}
	txt, ok := m.Answer[0].(*dns.TXT)
	if !ok {
		t.Fatalf("TXT record = %T", m.Answer[0])
	}
	if got := strings.Join(txt.Txt, ""); got != long {
		t.Fatalf("TXT value = %d bytes, want %d", len(got), len(long))
	}
	if len(txt.Txt) < 2 {
		t.Fatalf("expected the value split into multiple character-strings, got %d", len(txt.Txt))
	}
	if _, err := m.Pack(); err != nil {
		t.Fatalf("TXT answer does not pack: %v", err)
	}
}

func TestForwardingAndAllowList(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	upstream := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(req)
		m.Answer = []dns.RR{&dns.A{
			Hdr: dns.RR_Header{Name: req.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 30},
			A:   net.ParseIP("192.0.2.7").To4(),
		}}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = upstream.ActivateAndServe() }()
	defer func() { _ = upstream.Shutdown() }()

	srv := testServer(t, Options{
		Upstreams:      []string{pc.LocalAddr().String()},
		Allow:          []string{"127.0.0.1/32"},
		ForwardTimeout: 100 * time.Millisecond,
	})

	// Allow-listed client: forwarded answer.
	w := queryWriter(t, srv, "127.0.0.1", "example.org", dns.TypeA)
	if m := w.last(); m == nil || m.Rcode != dns.RcodeSuccess || len(m.Answer) != 1 {
		t.Fatalf("forwarded = %+v", w.last())
	}

	// Everyone else: refused (no open resolver).
	w = queryWriter(t, srv, "10.1.2.3", "example.org", dns.TypeA)
	if m := w.last(); m == nil || m.Rcode != dns.RcodeRefused {
		t.Fatalf("refused = %+v", w.last())
	}

	// No upstream reachable -> SERVFAIL, not a hang.
	srv.upstreamAddrs = []string{"127.0.0.1:1"}
	w = queryWriter(t, srv, "127.0.0.1", "example.org", dns.TypeA)
	if m := w.last(); m == nil || m.Rcode != dns.RcodeServerFailure {
		t.Fatalf("servfail = %+v", w.last())
	}
}

func startTestListener(t *testing.T, opts Options) (string, context.CancelFunc) {
	t.Helper()
	if opts.Provider == nil {
		opts.Provider = fakeProvider{zones: []ZoneData{testZoneData()}}
	}
	srv, err := NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	addr, err := srv.Start(ctx, "127.0.0.1:0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	return addr, cancel
}

func collectTransfer(t *testing.T, tr *dns.Transfer, req *dns.Msg, addr string) []dns.RR {
	t.Helper()
	envs, err := tr.In(req, addr)
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	var out []dns.RR
	for env := range envs {
		if env.Error != nil {
			t.Fatalf("transfer envelope: %v", env.Error)
		}
		out = append(out, env.RR...)
	}
	return out
}

func TestAXFR(t *testing.T) {
	addr, _ := startTestListener(t, Options{Allow: []string{"127.0.0.1/32"}})

	req := new(dns.Msg)
	req.SetAxfr("prod.example.com.")
	rrs := collectTransfer(t, &dns.Transfer{}, req, addr)

	if len(rrs) == 0 || rrs[0].Header().Rrtype != dns.TypeSOA {
		t.Fatalf("transfer did not start with SOA: %v", rrs)
	}
	if last := rrs[len(rrs)-1]; last.Header().Rrtype != dns.TypeSOA {
		t.Fatalf("transfer did not end with SOA: %v", last)
	}
	var names []string
	for _, rr := range rrs {
		names = append(names, rr.Header().Name+" "+dns.TypeToString[rr.Header().Rrtype])
	}
	joined := strings.Join(names, "\n")
	for _, want := range []string{"prod-1.prod.example.com. A", "www.prod.example.com. CNAME", "prod.example.com. MX"} {
		if !strings.Contains(joined, want) {
			t.Errorf("transfer missing %q:\n%s", want, joined)
		}
	}
}

func TestAXFRRefusedOutsideAllowList(t *testing.T) {
	// Allow list covers only this host's loopback /32; connecting from
	// 127.0.0.1 is allowed, so use a non-matching list instead.
	addr, _ := startTestListener(t, Options{Allow: []string{"192.0.2.0/24"}})
	req := new(dns.Msg)
	req.SetAxfr("prod.example.com.")
	envs, err := (&dns.Transfer{}).In(req, addr)
	if err != nil {
		return // refused outright
	}
	for env := range envs {
		if env.Error != nil {
			return
		}
		if len(env.RR) > 0 {
			t.Fatalf("transfer leaked records: %v", env.RR)
		}
	}
}

func TestAXFRTSIG(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	key := "transfer-key."
	addr, _ := startTestListener(t, Options{
		Allow: []string{"127.0.0.1/32"},
		TSIG:  []string{key + ":" + secret + ":hmac-sha256"},
	})

	// Unsigned transfer is refused when TSIG keys are configured.
	req := new(dns.Msg)
	req.SetAxfr("prod.example.com.")
	envs, err := (&dns.Transfer{}).In(req, addr)
	if err == nil {
		for env := range envs {
			if env.Error != nil {
				err = env.Error
			}
			if len(env.RR) > 0 {
				t.Fatalf("unsigned transfer got records: %v", env.RR)
			}
		}
	}
	if err == nil {
		t.Fatal("unsigned transfer was not refused")
	}

	// Signed transfer succeeds.
	tr := &dns.Transfer{TsigSecret: map[string]string{key: secret}}
	req = new(dns.Msg)
	req.SetAxfr("prod.example.com.")
	req.SetTsig(key, dns.HmacSHA256, 300, time.Now().Unix())
	if rrs := collectTransfer(t, tr, req, addr); len(rrs) < 3 {
		t.Fatalf("signed transfer = %v", rrs)
	}
}

func TestFailOpenWhenProviderFails(t *testing.T) {
	srv := testServer(t, Options{
		Provider:       fakeProvider{err: context.DeadlineExceeded},
		Upstreams:      []string{"127.0.0.1:1"},
		Allow:          []string{"127.0.0.1/32"},
		ForwardTimeout: 100 * time.Millisecond,
	})
	w := queryWriter(t, srv, "127.0.0.1", "example.org", dns.TypeA)
	if m := w.last(); m == nil || m.Rcode != dns.RcodeServerFailure {
		t.Fatalf("fail-open reply = %+v", w.last())
	}
}

func TestNewServerValidation(t *testing.T) {
	if _, err := NewServer(Options{}); err == nil {
		t.Error("missing provider must fail")
	}
	if _, err := NewServer(Options{Provider: fakeProvider{}, Allow: []string{"not-an-ip"}}); err == nil {
		t.Error("bad allow entry must fail")
	}
	if _, err := NewServer(Options{Provider: fakeProvider{}, TSIG: []string{"key:not-base64"}}); err == nil {
		t.Error("bad TSIG secret must fail")
	}
	if _, err := NewServer(Options{Provider: fakeProvider{}, TSIG: []string{"key:AA==:md5"}}); err == nil {
		t.Error("bad TSIG algorithm must fail")
	}
}
