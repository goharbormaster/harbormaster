package handlers

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/goharbormaster/harbormaster/internal/dns"
)

// dnsRuntime owns the embedded DNS listener so Settings → Networks can
// start/stop it without a server restart, plus the ExternalDNS webhook
// token (a literal or a Quartermaster reference) applied live on saves.
type dnsRuntime struct {
	mu      sync.Mutex
	srv     *dns.Server
	cancel  context.CancelFunc
	addr    string // actual bound address while running
	desired string // last requested listen address ("" = off)
	totals  dns.Stats
	token   string
}

// StartDNS (re)starts the embedded DNS listener on addr ("" = stop).
// The new listener binds before the old one stops, so a failed start
// leaves the running listener untouched.
func (s *Server) StartDNS(addr string, upstreams, allow, tsig []string) error {
	addr = strings.TrimSpace(addr)
	rt := &s.dnsRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.desired == addr && (rt.srv != nil) == (addr != "") {
		return nil // already running on (or off for "") this address
	}
	var newSrv *dns.Server
	var newCancel context.CancelFunc
	var bound string
	if addr != "" {
		srv, err := dns.NewServer(dns.Options{Upstreams: upstreams, Allow: allow, TSIG: tsig, Provider: s})
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		bound, err = srv.Start(ctx, addr)
		if err != nil {
			cancel()
			return err
		}
		newSrv, newCancel = srv, cancel
	}
	s.stopDNSLocked()
	rt.srv, rt.cancel, rt.addr, rt.desired = newSrv, newCancel, bound, addr
	return nil
}

// StopDNS stops the embedded DNS listener (no-op when it is off).
func (s *Server) StopDNS() {
	rt := &s.dnsRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	s.stopDNSLocked()
}

// stopDNSLocked stops the listener and folds its counters into the
// cumulative totals (rt.mu held).
func (s *Server) stopDNSLocked() {
	rt := &s.dnsRuntime
	if rt.srv != nil {
		st := rt.srv.Stats()
		rt.totals.Queries += st.Queries
		rt.totals.Authoritative += st.Authoritative
		rt.totals.Forwarded += st.Forwarded
		rt.totals.Refused += st.Refused
		rt.totals.Transfers += st.Transfers
		rt.totals.Errors += st.Errors
		if rt.cancel != nil {
			rt.cancel()
		}
	}
	rt.srv, rt.cancel, rt.addr = nil, nil, ""
}

// DNSStatus reports the bound address (when running) and whether the
// embedded listener is up.
func (s *Server) DNSStatus() (string, bool) {
	rt := &s.dnsRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.addr, rt.srv != nil
}

// DNSDesiredAddr returns the last requested listen address ("" = off),
// including when the listener is currently stopped.
func (s *Server) DNSDesiredAddr() string {
	rt := &s.dnsRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.desired
}

// dnsNSHost is the address the zone's ns1 record points at: the bound
// listener address when running, else the configured one.
func (s *Server) dnsNSHost() string {
	addr, running := s.DNSStatus()
	if !running {
		addr = s.DNSDesiredAddr()
	}
	return dnsSelfAddress(addr)
}

// DNSStats returns the listener counters (cumulative across restarts).
func (s *Server) DNSStats() dns.Stats {
	rt := &s.dnsRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := rt.totals
	if rt.srv != nil {
		st := rt.srv.Stats()
		out.Queries += st.Queries
		out.Authoritative += st.Authoritative
		out.Forwarded += st.Forwarded
		out.Refused += st.Refused
		out.Transfers += st.Transfers
		out.Errors += st.Errors
	}
	return out
}

// SetExternalDNSToken replaces the webhook token (literal or "qm:<id>";
// settings saves call it live, "" disables the webhook).
func (s *Server) SetExternalDNSToken(token string) {
	rt := &s.dnsRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.token = strings.TrimSpace(token)
}

// externalDNSToken resolves the configured token, fetching the secret
// from Quartermaster for a "qm:<id>" reference.
func (s *Server) externalDNSToken(ctx context.Context) (string, error) {
	rt := &s.dnsRuntime
	rt.mu.Lock()
	token := rt.token
	rt.mu.Unlock()
	id, isRef := strings.CutPrefix(token, "qm:")
	if !isRef {
		return token, nil
	}
	if s.quartermaster == nil {
		return "", fmt.Errorf("no Quartermaster available to resolve %q", token)
	}
	secret, err := s.quartermaster.Resolve(ctx, strings.TrimSpace(id))
	if err != nil {
		return "", fmt.Errorf("resolve ExternalDNS token from Quartermaster: %w", err)
	}
	return strings.TrimSpace(secret), nil
}
