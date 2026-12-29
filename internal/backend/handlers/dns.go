package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/dns"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// DNS zone and record management. Zones are keyed by their domain
// (normalized); records are the manual entries, while the zone view
// also renders what is derived from the fleet (cluster VIPs, node
// addresses, app ingress hosts). Everything works without the DNS
// listener: it only decides whether the zones are also served.

// appLinksTimeout bounds the per-cluster app inventory used to derive
// ingress hosts for a zone.
const appLinksTimeout = 15 * time.Second

// --- stores and zone bookkeeping ---

// AutoZonesEnabled reports whether creating a domain also creates its
// DNS zone (Settings → Networks).
func (s *Server) AutoZonesEnabled() bool { return !s.autoZonesDisabled.Load() }

// PTRRecordsEnabled reports whether reverse (PTR) zones are generated.
func (s *Server) PTRRecordsEnabled() bool { return s.ptrRecords.Load() }

// SetNetworkSettings applies the network-management toggles at runtime
// (startup wiring and settings saves).
func (s *Server) SetNetworkSettings(autoZones, ptrRecords bool) {
	s.autoZonesDisabled.Store(!autoZones)
	s.ptrRecords.Store(ptrRecords)
}

func (s *Server) dnsStoresOrError(w http.ResponseWriter) (storage.DNSZoneStore, storage.DNSRecordStore, bool) {
	if s.dnsZones == nil || s.dnsRecords == nil {
		writeError(w, http.StatusServiceUnavailable, "DNS stores unavailable")
		return nil, nil, false
	}
	return s.dnsZones, s.dnsRecords, true
}

// ensureDNSZone returns the zone for domain, creating it (with SOA
// defaults and a seeded serial) when missing.
func (s *Server) ensureDNSZone(ctx context.Context, domain string) (model.DNSZone, error) {
	domain = model.NormalizeDNSDomain(domain)
	if domain == "" {
		return model.DNSZone{}, fmt.Errorf("domain is required")
	}
	if s.dnsZones == nil {
		return model.DNSZone{}, fmt.Errorf("DNS zone store unavailable")
	}
	zone, err := s.dnsZones.Get(ctx, domain)
	if err == nil {
		if zone.Serial == 0 {
			zone = zone.WithDefaults()
			zone.UpdatedAt = time.Now().UTC()
			err = s.dnsZones.Upsert(ctx, zone)
		}
		return zone, err
	}
	if !errors.Is(err, storage.ErrDNSZoneNotFound) {
		return model.DNSZone{}, err
	}
	now := time.Now().UTC()
	zone = model.DNSZone{Domain: domain, CreatedAt: now, UpdatedAt: now}.WithDefaults()
	if err := s.dnsZones.Upsert(ctx, zone); err != nil {
		return model.DNSZone{}, err
	}
	return zone, nil
}

// bumpDNSZoneSerial advances a zone's SOA serial after a content
// change (secondaries depend on it being monotonic). A missing zone is
// not an error: there is nothing to invalidate.
func (s *Server) bumpDNSZoneSerial(ctx context.Context, domain string) error {
	if s.dnsZones == nil {
		return nil
	}
	domain = model.NormalizeDNSDomain(domain)
	if domain == "" {
		return nil
	}
	zone, err := s.dnsZones.Get(ctx, domain)
	if err != nil {
		if errors.Is(err, storage.ErrDNSZoneNotFound) {
			return nil
		}
		return err
	}
	if zone.Serial == 0 {
		zone = zone.WithDefaults()
	}
	zone.Serial = model.NextSerial(zone.Serial)
	zone.UpdatedAt = time.Now().UTC()
	return s.dnsZones.Upsert(ctx, zone)
}

// ensureClusterZone creates the zone of a cluster's clusterDomain and
// bumps its serial (the cluster's derived records changed). Best
// effort: a DNS bookkeeping failure must never fail a cluster action.
func (s *Server) ensureClusterZone(ctx context.Context, rec model.ClusterRecord) {
	domain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
	if domain == "" || domain == "external" || domain == "default" || s.dnsZones == nil {
		return
	}
	if _, err := s.ensureDNSZone(ctx, domain); err != nil {
		slog.Warn("dns: ensure cluster zone failed", "cluster", rec.Name, "domain", domain, "error", err)
		return
	}
	if err := s.bumpDNSZoneSerial(ctx, domain); err != nil {
		slog.Warn("dns: bump cluster zone serial failed", "cluster", rec.Name, "domain", domain, "error", err)
	}
}

// bumpClusterZoneSerial invalidates a cluster's DNS zone after the
// cluster (or its addresses) goes away.
func (s *Server) bumpClusterZoneSerial(ctx context.Context, rec model.ClusterRecord) {
	domain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
	if domain == "" || domain == "external" || domain == "default" {
		return
	}
	if err := s.bumpDNSZoneSerial(ctx, domain); err != nil {
		slog.Warn("dns: bump cluster zone failed", "cluster", rec.Name, "domain", domain, "error", err)
	}
}

// ensureDomainZone creates a managed domain's zone when automatic zone
// creation is enabled (Settings → Networks).
func (s *Server) ensureDomainZone(ctx context.Context, domain string) {
	if s.dnsZones == nil || !s.AutoZonesEnabled() {
		return
	}
	if _, err := s.ensureDNSZone(ctx, domain); err != nil {
		slog.Warn("dns: ensure domain zone failed", "domain", domain, "error", err)
	}
}

// deleteDNSZoneData removes a zone and its manual records (domain delete).
func (s *Server) deleteDNSZoneData(ctx context.Context, domain string) {
	domain = model.NormalizeDNSDomain(domain)
	if domain == "" {
		return
	}
	if s.dnsRecords != nil {
		records, err := s.dnsRecords.List(ctx)
		if err != nil {
			slog.Warn("dns: list records for zone delete failed", "domain", domain, "error", err)
		}
		for _, rec := range records {
			if model.NormalizeDNSDomain(rec.Domain) != domain {
				continue
			}
			if err := s.dnsRecords.Delete(ctx, rec.ID); err != nil {
				slog.Warn("dns: delete record failed", "record", rec.ID, "error", err)
			}
		}
	}
	if s.dnsZones != nil {
		if err := s.dnsZones.Delete(ctx, domain); err != nil && !errors.Is(err, storage.ErrDNSZoneNotFound) {
			slog.Warn("dns: delete zone failed", "domain", domain, "error", err)
		}
	}
}

// --- zone assembly ---

// dnsSelfAddress extracts a usable address from the DNS listen address
// (used for the zone's ns1 A record; empty when it is not a concrete IP).
func dnsSelfAddress(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}

// appHostsForZone inventories the web hosts of apps installed on the
// zone's clusters and points them at each cluster's VIP. Best effort:
// a cluster that cannot be inspected simply contributes nothing.
func (s *Server) appHostsForZone(ctx context.Context, domain string, clusters []model.ClusterRecord) []dns.AppHost {
	hosts, _ := s.appHostsForZoneResult(ctx, domain, clusters)
	return hosts
}

// appHostsForZoneResult is appHostsForZone plus whether every cluster was
// inspected successfully (callers that prune must not act on a partial set).
func (s *Server) appHostsForZoneResult(ctx context.Context, domain string, clusters []model.ClusterRecord) ([]dns.AppHost, bool) {
	if s.appsMgr == nil {
		return nil, true
	}
	complete := true
	var hosts []dns.AppHost
	for _, rec := range clusters {
		// Zone-first mapping: a cluster's own domain decides, but
		// imported clusters (no deployment domain) may expose hosts in
		// any zone we own.
		if model.NormalizeDNSDomain(rec.Config.ClusterDomain) != domain && rec.Platform != "external" {
			continue
		}
		if strings.TrimSpace(rec.Kubeconfig) == "" {
			continue
		}
		address := strings.TrimSpace(rec.Config.IngressAddress)
		if address == "" && s.appsMgr != nil {
			cctx, cancel := context.WithTimeout(ctx, appLinksTimeout)
			if detected, ok, err := s.appsMgr.IngressAddress(cctx, rec, rec.Kubeconfig); err == nil && ok {
				address = detected
			}
			cancel()
		}
		if address == "" {
			address = strings.TrimSpace(rec.Config.Provision.ControlVIP)
		}
		if address == "" {
			for _, n := range rec.Nodes {
				if n.Role == model.NodeRoleControlPlane && strings.TrimSpace(n.IP) != "" {
					address = n.IP
					break
				}
			}
		}
		if address == "" {
			for _, n := range rec.Nodes {
				if strings.TrimSpace(n.IP) != "" {
					address = n.IP
					break
				}
			}
		}
		if address == "" {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, appLinksTimeout)
		links, err := s.appsMgr.ListAppLinks(cctx, rec, rec.Kubeconfig)
		cancel()
		if err != nil {
			slog.Warn("dns: list app links failed", "cluster", rec.Name, "error", err)
			complete = false
			continue
		}
		for _, link := range links {
			u, err := url.Parse(link.URL)
			if err != nil {
				continue
			}
			host := strings.TrimSpace(u.Hostname())
			if host == "" {
				continue
			}
			hosts = append(hosts, dns.AppHost{Host: host, Address: address, Cluster: rec.Name})
		}
	}
	return hosts, complete
}

// zoneEntries assembles a zone's full record set (SOA/NS, fleet-derived,
// app hosts, manual records, plus ns1 when a DNS address is configured).
// Reverse zones additionally carry the PTR entries generated from the pools.
func (s *Server) zoneEntries(ctx context.Context, zone model.DNSZone, clusters []model.ClusterRecord, manual []model.DNSRecord) []dns.Entry {
	var appHosts []dns.AppHost
	if !dns.IsReverseZone(zone.Domain) {
		appHosts = s.appHostsForZone(ctx, zone.Domain, clusters)
	}
	entries := dns.BuildZone(zone, clusters, appHosts, manual)
	if dns.IsReverseZone(zone.Domain) {
		entries = append(entries, s.reverseZoneEntries(ctx, clusters)[zone.Domain]...)
	}
	return s.withNSAddress(zone.Domain, filterReverseZoneEntries(zone.Domain, entries))
}

// manualRecordsFor returns the stored manual records of one zone.
func (s *Server) manualRecordsFor(ctx context.Context, domain string) ([]model.DNSRecord, error) {
	if s.dnsRecords == nil {
		return nil, nil
	}
	all, err := s.dnsRecords.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []model.DNSRecord{}
	domain = model.NormalizeDNSDomain(domain)
	for _, rec := range all {
		if model.NormalizeDNSDomain(rec.Domain) == domain {
			out = append(out, rec)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].Value < out[j].Value
	})
	return out, nil
}

// --- zone handlers ---

type dnsZoneSummary struct {
	model.DNSZone
	// Kind is "forward" or "reverse" (PTR zone, from an in-addr.arpa /
	// ip6.arpa domain).
	Kind string `json:"kind"`
	// Stored is false for reverse zones that only exist because a pool
	// generates them (opening one stores it).
	Stored           bool `json:"stored"`
	Clusters         int  `json:"clusters"`
	ManualRecords    int  `json:"manualRecords"`
	GeneratedRecords int  `json:"generatedRecords"`
}

// zoneKind classifies a zone by its domain.
func zoneKind(domain string) string {
	if dns.IsReverseZone(domain) {
		return "reverse"
	}
	return "forward"
}

type dnsOverview struct {
	Zones           []dnsZoneSummary `json:"zones"`
	ServerAddr      string           `json:"serverAddr,omitempty"`
	ServerRunning   bool             `json:"serverRunning"`
	IngressAddr     string           `json:"ingressAddr,omitempty"`
	IngressRunning  bool             `json:"ingressRunning"`
	AutoCreateZones bool             `json:"autoCreateZones"`
	PTRRecords      bool             `json:"ptrRecords"`
}

// HandleListDNSZones serves GET /api/dns/zones. Cluster domains are
// ensured on the way (a cluster must never point at a missing zone).
func (s *Server) HandleListDNSZones(w http.ResponseWriter, r *http.Request) {
	zones, _, ok := s.dnsStoresOrError(w)
	if !ok {
		return
	}
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	for _, rec := range clusters {
		domain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
		if domain == "" || domain == "external" || domain == "default" {
			continue
		}
		if _, err := s.ensureDNSZone(r.Context(), domain); err != nil {
			slog.Warn("dns: ensure cluster zone failed", "cluster", rec.Name, "error", err)
		}
	}
	list, err := zones.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list DNS zones: "+err.Error())
		return
	}
	clusterCount := map[string]int{}
	for _, rec := range clusters {
		clusterCount[model.NormalizeDNSDomain(rec.Config.ClusterDomain)]++
	}
	manualCount := map[string]int{}
	if s.dnsRecords != nil {
		if records, err := s.dnsRecords.List(r.Context()); err == nil {
			for _, rec := range records {
				manualCount[model.NormalizeDNSDomain(rec.Domain)]++
			}
		}
	}
	out := make([]dnsZoneSummary, 0, len(list))
	reverse := s.reverseZoneEntries(r.Context(), clusters)
	stored := map[string]bool{}
	for _, zone := range list {
		stored[zone.Domain] = true
		out = append(out, dnsZoneSummary{
			DNSZone:          zone,
			Kind:             zoneKind(zone.Domain),
			Stored:           true,
			Clusters:         clusterCount[zone.Domain],
			ManualRecords:    manualCount[zone.Domain],
			GeneratedRecords: len(reverse[zone.Domain]),
		})
	}
	// Generated reverse zones are zones too (type PTR), even before anyone
	// opens them: their PTR entries come from the pools.
	for zoneName, entries := range reverse {
		if stored[zoneName] {
			continue
		}
		out = append(out, dnsZoneSummary{
			DNSZone:          model.DNSZone{Domain: zoneName, Serial: dns.SerialFor(entries)},
			Kind:             "reverse",
			GeneratedRecords: len(entries),
			ManualRecords:    manualCount[zoneName],
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	addr, running := s.DNSStatus()
	if !running {
		addr = s.DNSDesiredAddr()
	}
	ingressAddr, ingressRunning := s.IngressStatus()
	writeJSON(w, http.StatusOK, dnsOverview{
		Zones:           out,
		ServerAddr:      addr,
		ServerRunning:   running,
		IngressAddr:     ingressAddr,
		IngressRunning:  ingressRunning,
		AutoCreateZones: s.AutoZonesEnabled(),
		PTRRecords:      s.PTRRecordsEnabled(),
	})
}

type dnsZoneDetail struct {
	Zone          model.DNSZone     `json:"zone"`
	Entries       []dns.Entry       `json:"entries"`
	Records       []model.DNSRecord `json:"records"`
	ServerAddr    string            `json:"serverAddr,omitempty"`
	ServerRunning bool              `json:"serverRunning"`
}

// HandleGetDNSZone serves GET /api/dns/zones/{domain}; the zone is
// created lazily on first access.
func (s *Server) HandleGetDNSZone(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.dnsStoresOrError(w); !ok {
		return
	}
	domain := model.NormalizeDNSDomain(r.PathValue("domain"))
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	zone, err := s.ensureDNSZone(r.Context(), domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load DNS zone: "+err.Error())
		return
	}
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	records, err := s.manualRecordsFor(r.Context(), domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list DNS records: "+err.Error())
		return
	}
	addr, running := s.DNSStatus()
	if !running {
		addr = s.DNSDesiredAddr()
	}
	writeJSON(w, http.StatusOK, dnsZoneDetail{
		Zone:          zone,
		Entries:       s.zoneEntries(r.Context(), zone, clusters, records),
		Records:       records,
		ServerAddr:    addr,
		ServerRunning: running,
	})
}

// HandleCreateDNSZone serves POST /api/dns/zones (explicit creation
// when automatic zones are off).
func (s *Server) HandleCreateDNSZone(w http.ResponseWriter, r *http.Request) {
	zones, _, ok := s.dnsStoresOrError(w)
	if !ok {
		return
	}
	var req struct {
		Domain     string `json:"domain"`
		PrimaryNS  string `json:"primaryNs"`
		AdminEmail string `json:"adminEmail"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	domain, err := normalizeDomainName(req.Domain)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := zones.Get(r.Context(), domain); err == nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("zone %q already exists", domain))
		return
	} else if !errors.Is(err, storage.ErrDNSZoneNotFound) {
		writeError(w, http.StatusInternalServerError, "Failed to check DNS zone: "+err.Error())
		return
	}
	now := time.Now().UTC()
	zone := model.DNSZone{
		Domain:     domain,
		PrimaryNS:  strings.TrimSpace(req.PrimaryNS),
		AdminEmail: strings.TrimSpace(req.AdminEmail),
		CreatedAt:  now,
		UpdatedAt:  now,
	}.WithDefaults()
	if msg := validateZoneSOA(zone); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := zones.Upsert(r.Context(), zone); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save DNS zone: "+err.Error())
		return
	}
	s.dispatchEvent("dns.zone-created", "info", fmt.Sprintf("DNS zone %q created", zone.Domain), "", "create", nil,
		map[string]string{"domain": zone.Domain})
	writeJSON(w, http.StatusCreated, zone)
}

func validateZoneSOA(zone model.DNSZone) string {
	if zone.PrimaryNS != "" {
		if err := model.ValidateDNSRecord(model.DNSRecord{Name: "@", Type: "NS", Value: zone.PrimaryNS}); err != nil {
			return "primaryNs: " + err.Error()
		}
	}
	if zone.AdminEmail != "" {
		if err := model.ValidateDNSRecord(model.DNSRecord{Name: "@", Type: "NS", Value: zone.AdminEmail}); err != nil {
			return "adminEmail: " + err.Error()
		}
	}
	if zone.Refresh < 1 || zone.Refresh > 86400 {
		return "refresh must be between 1 and 86400 seconds"
	}
	if zone.Retry < 1 || zone.Retry > 86400 {
		return "retry must be between 1 and 86400 seconds"
	}
	if zone.Expire < 1 || zone.Expire > 2419200 {
		return "expire must be between 1 and 2419200 seconds"
	}
	if zone.Minimum < 0 || zone.Minimum > model.DNSRecordTTLMax {
		return fmt.Sprintf("minimum must be between 0 and %d seconds", model.DNSRecordTTLMax)
	}
	return ""
}

// HandleUpdateDNSZone serves PUT /api/dns/zones/{domain} (SOA settings
// and the PTR toggle; the serial is bumped, never set by hand).
func (s *Server) HandleUpdateDNSZone(w http.ResponseWriter, r *http.Request) {
	zones, _, ok := s.dnsStoresOrError(w)
	if !ok {
		return
	}
	domain := model.NormalizeDNSDomain(r.PathValue("domain"))
	zone, err := zones.Get(r.Context(), domain)
	if err != nil {
		if errors.Is(err, storage.ErrDNSZoneNotFound) {
			writeError(w, http.StatusNotFound, "DNS zone not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load DNS zone: "+err.Error())
		return
	}
	var req struct {
		PrimaryNS  *string `json:"primaryNs"`
		AdminEmail *string `json:"adminEmail"`
		Refresh    *int    `json:"refresh"`
		Retry      *int    `json:"retry"`
		Expire     *int    `json:"expire"`
		Minimum    *int    `json:"minimum"`
		PTREnabled *bool   `json:"ptrEnabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if req.PrimaryNS != nil {
		zone.PrimaryNS = model.NormalizeDNSDomain(*req.PrimaryNS)
	}
	if req.AdminEmail != nil {
		zone.AdminEmail = model.NormalizeDNSDomain(*req.AdminEmail)
	}
	if req.Refresh != nil {
		zone.Refresh = *req.Refresh
	}
	if req.Retry != nil {
		zone.Retry = *req.Retry
	}
	if req.Expire != nil {
		zone.Expire = *req.Expire
	}
	if req.Minimum != nil {
		zone.Minimum = *req.Minimum
	}
	if req.PTREnabled != nil {
		zone.PTREnabled = *req.PTREnabled
	}
	zone = zone.WithDefaults()
	if msg := validateZoneSOA(zone); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	zone.Serial = model.NextSerial(zone.Serial)
	zone.UpdatedAt = time.Now().UTC()
	if err := zones.Upsert(r.Context(), zone); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save DNS zone: "+err.Error())
		return
	}
	s.dispatchEvent("dns.zone-updated", "info", fmt.Sprintf("DNS zone %q updated", domain), "", "update", nil,
		map[string]string{"domain": domain})
	writeJSON(w, http.StatusOK, zone)
}

// HandleDeleteDNSZone serves DELETE /api/dns/zones/{domain} (the zone
// and its manual records).
func (s *Server) HandleDeleteDNSZone(w http.ResponseWriter, r *http.Request) {
	zones, _, ok := s.dnsStoresOrError(w)
	if !ok {
		return
	}
	domain := model.NormalizeDNSDomain(r.PathValue("domain"))
	if _, err := zones.Get(r.Context(), domain); err != nil {
		if errors.Is(err, storage.ErrDNSZoneNotFound) {
			writeError(w, http.StatusNotFound, "DNS zone not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load DNS zone: "+err.Error())
		return
	}
	s.deleteDNSZoneData(r.Context(), domain)
	s.dispatchEvent("dns.zone-deleted", "warning", fmt.Sprintf("DNS zone %q deleted", domain), "", "delete", nil,
		map[string]string{"domain": domain})
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// HandleExportDNSZone serves GET /api/dns/zones/{domain}/export as a
// BIND-style zone file (the zone is created lazily).
func (s *Server) HandleExportDNSZone(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.dnsStoresOrError(w); !ok {
		return
	}
	domain := model.NormalizeDNSDomain(r.PathValue("domain"))
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	zone, err := s.ensureDNSZone(r.Context(), domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load DNS zone: "+err.Error())
		return
	}
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	records, err := s.manualRecordsFor(r.Context(), domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list DNS records: "+err.Error())
		return
	}
	body := dns.RenderZone(zone, s.zoneEntries(r.Context(), zone, clusters, records))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", domain+".zone"))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// HandleSyncDNSAppHosts serves POST /api/dns/zones/{domain}/sync-app-hosts:
// it inspects the zone's clusters for ingress/service hosts and stores the
// missing ones as A records, so the live DNS server answers them (the zone
// view alone only displays inspected hosts). App installs run the same sync
// automatically; the endpoint remains for on-demand refreshes.
func (s *Server) HandleSyncDNSAppHosts(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.dnsStoresOrError(w); !ok {
		return
	}
	domain := model.NormalizeDNSDomain(r.PathValue("domain"))
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	hosts, created, removed, err := s.syncDNSAppHosts(r.Context(), domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"hosts": hosts, "created": created, "removed": removed})
}

// syncDNSAppHosts materializes the inspected ingress hosts of a zone's
// clusters as stored A records (attributed app:<cluster>), skipping names
// other records already claim. Returns the inspected host count and how
// many records were created.
func (s *Server) syncDNSAppHosts(ctx context.Context, domain string) (int, int, int, error) {
	zone, err := s.ensureDNSZone(ctx, domain)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("ensure DNS zone: %w", err)
	}
	clusters, err := s.store.List(ctx)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("list clusters: %w", err)
	}
	records, err := s.manualRecordsFor(ctx, domain)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("list DNS records: %w", err)
	}
	existing := map[string]bool{}
	names := map[string]string{} // owner name -> type of an existing A/AAAA/CNAME
	for _, rec := range records {
		existing[rec.Name+"|"+rec.Type+"|"+rec.Value] = true
		if rec.Type == "A" || rec.Type == "AAAA" || rec.Type == "CNAME" {
			names[strings.ToLower(rec.Name)] = rec.Type
		}
	}
	hosts, complete := s.appHostsForZoneResult(ctx, domain, clusters)
	created := 0
	now := time.Now().UTC()
	for _, h := range hosts {
		if strings.TrimSpace(h.Address) == "" {
			continue
		}
		host := model.NormalizeDNSDomain(h.Host)
		name := "@"
		if host != zone.Domain {
			if !strings.HasSuffix(host, "."+zone.Domain) {
				continue
			}
			name = strings.TrimSuffix(host, "."+zone.Domain)
		}
		key := name + "|A|" + h.Address
		if existing[key] {
			continue
		}
		// Do not shadow an existing owner (cluster VIP/manual CNAME):
		// syncing adds only names nothing else claims.
		if kind, taken := names[strings.ToLower(name)]; taken {
			if kind == "CNAME" || kind == "A" {
				continue
			}
		}
		id, err := model.GenerateClusterID()
		if err != nil {
			return len(hosts), created, 0, fmt.Errorf("create DNS record: %w", err)
		}
		rec := model.DNSRecord{
			ID: id, Domain: zone.Domain, Name: name, Type: "A", Value: h.Address,
			TTL: 60, ClusterID: "app:" + h.Cluster, CreatedAt: now, UpdatedAt: now,
		}
		if err := model.ValidateDNSRecord(rec); err != nil {
			slog.Warn("dns: skip app host", "host", h.Host, "address", h.Address, "error", err)
			continue
		}
		if err := s.dnsRecords.Upsert(ctx, rec); err != nil {
			return len(hosts), created, 0, fmt.Errorf("save DNS record: %w", err)
		}
		existing[key] = true
		names[strings.ToLower(name)] = "A"
		created++
	}
	// Prune app-owned records whose host no longer exists (app uninstalled
	// or its ingress removed). Only when every cluster was inspected - a
	// down cluster must never wipe its records.
	removed := 0
	if complete {
		wanted := make(map[string]bool, len(hosts))
		for _, h := range hosts {
			host := model.NormalizeDNSDomain(h.Host)
			name := "@"
			if host != zone.Domain && strings.HasSuffix(host, "."+zone.Domain) {
				name = strings.TrimSuffix(host, "."+zone.Domain)
			}
			wanted[name+"|A|"+h.Address] = true
		}
		for _, rec := range records {
			if !strings.HasPrefix(rec.ClusterID, "app:") {
				continue
			}
			if wanted[rec.Name+"|"+rec.Type+"|"+rec.Value] {
				continue
			}
			if err := s.dnsRecords.Delete(ctx, rec.ID); err != nil {
				slog.Warn("dns: prune app record failed", "record", rec.ID, "error", err)
				continue
			}
			removed++
		}
	}
	if created > 0 || removed > 0 {
		if err := s.bumpDNSZoneSerial(ctx, zone.Domain); err != nil {
			slog.Warn("dns: bump zone serial failed", "domain", zone.Domain, "error", err)
		}
	}
	return len(hosts), created, removed, nil
}

// onAppChanged re-syncs a cluster's app ingress hosts into its DNS zone
// after an app install/update, so the live DNS server answers them without
// a manual sync.
func (s *Server) onAppChanged(rec model.ClusterRecord) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		domain := model.NormalizeDNSDomain(rec.Config.ClusterDomain)
		if domain == "" || domain == "external" || domain == "default" || s.dnsZones == nil {
			return
		}
		if _, err := s.dnsZones.Get(ctx, domain); err != nil {
			return // no zone for this cluster domain
		}
		if _, _, _, err := s.syncDNSAppHosts(ctx, domain); err != nil {
			slog.Warn("dns: app host sync failed", "domain", domain, "error", err)
		}
	}()
}

// --- record handlers ---

func normalizeDNSRecord(rec *model.DNSRecord) {
	rec.Domain = model.NormalizeDNSDomain(rec.Domain)
	rec.Name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rec.Name)), ".")
	if rec.Name == "" {
		rec.Name = "@"
	}
	rec.Type = strings.ToUpper(strings.TrimSpace(rec.Type))
	rec.Value = strings.TrimSpace(rec.Value)
	rec.Tag = strings.ToLower(strings.TrimSpace(rec.Tag))
}

// HandleListDNSRecords serves GET /api/dns/records[?domain=].
func (s *Server) HandleListDNSRecords(w http.ResponseWriter, r *http.Request) {
	if s.dnsRecords == nil {
		writeError(w, http.StatusServiceUnavailable, "DNS stores unavailable")
		return
	}
	records, err := s.dnsRecords.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list DNS records: "+err.Error())
		return
	}
	want := model.NormalizeDNSDomain(r.URL.Query().Get("domain"))
	out := make([]model.DNSRecord, 0, len(records))
	for _, rec := range records {
		if want != "" && model.NormalizeDNSDomain(rec.Domain) != want {
			continue
		}
		out = append(out, rec)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].Value < out[j].Value
	})
	writeJSON(w, http.StatusOK, out)
}

// dnsRecordConflict reports a clashing record at the same owner name:
// a CNAME cannot coexist with anything (and vice versa).
func dnsRecordConflict(records []model.DNSRecord, candidate model.DNSRecord) string {
	for _, other := range records {
		if other.ID == candidate.ID {
			continue
		}
		if model.NormalizeDNSDomain(other.Domain) != candidate.Domain || strings.TrimSpace(other.Name) != candidate.Name {
			continue
		}
		if other.Type == candidate.Type && other.Value == candidate.Value {
			return fmt.Sprintf("%s record %q already exists", candidate.Type, candidate.Value)
		}
		if other.Type == "CNAME" || candidate.Type == "CNAME" {
			return "a CNAME cannot coexist with other records at the same name"
		}
	}
	return ""
}

// HandleCreateDNSRecord serves POST /api/dns/records.
func (s *Server) HandleCreateDNSRecord(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.dnsStoresOrError(w); !ok {
		return
	}
	var rec model.DNSRecord
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	normalizeDNSRecord(&rec)
	if _, err := normalizeDomainName(rec.Domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := model.ValidateDNSRecord(rec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !dns.RecordTypeAllowedInZone(rec.Domain, rec.Type) {
		writeError(w, http.StatusBadRequest, "reverse (PTR) zones only hold PTR, NS and CNAME records")
		return
	}
	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create DNS record: "+err.Error())
		return
	}
	existing, err := s.manualRecordsFor(r.Context(), rec.Domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list DNS records: "+err.Error())
		return
	}
	now := time.Now().UTC()
	rec.ID = id
	rec.ClusterID = ""
	rec.CreatedAt, rec.UpdatedAt = now, now
	if msg := dnsRecordConflict(existing, rec); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if _, err := s.ensureDNSZone(r.Context(), rec.Domain); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to ensure DNS zone: "+err.Error())
		return
	}
	if err := s.dnsRecords.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save DNS record: "+err.Error())
		return
	}
	if err := s.bumpDNSZoneSerial(r.Context(), rec.Domain); err != nil {
		slog.Warn("dns: bump zone serial failed", "domain", rec.Domain, "error", err)
	}
	s.dispatchEvent("dns.record-created", "info", fmt.Sprintf("DNS record %s %s created", rec.Type, rec.Name), rec.Domain, "create", nil,
		map[string]string{"domain": rec.Domain, "record": rec.ID, "type": rec.Type})
	writeJSON(w, http.StatusCreated, rec)
}

// HandleUpdateDNSRecord serves PUT /api/dns/records/{id}.
func (s *Server) HandleUpdateDNSRecord(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.dnsStoresOrError(w); !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	existing, err := s.dnsRecords.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrDNSRecordNotFound) {
			writeError(w, http.StatusNotFound, "DNS record not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load DNS record: "+err.Error())
		return
	}
	var rec model.DNSRecord
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	normalizeDNSRecord(&rec)
	if _, err := normalizeDomainName(rec.Domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := model.ValidateDNSRecord(rec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !dns.RecordTypeAllowedInZone(rec.Domain, rec.Type) {
		writeError(w, http.StatusBadRequest, "reverse (PTR) zones only hold PTR, NS and CNAME records")
		return
	}
	records, err := s.manualRecordsFor(r.Context(), rec.Domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list DNS records: "+err.Error())
		return
	}
	rec.ID = existing.ID
	rec.ClusterID = existing.ClusterID
	rec.CreatedAt = existing.CreatedAt
	rec.UpdatedAt = time.Now().UTC()
	if msg := dnsRecordConflict(records, rec); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if _, err := s.ensureDNSZone(r.Context(), rec.Domain); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to ensure DNS zone: "+err.Error())
		return
	}
	if err := s.dnsRecords.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save DNS record: "+err.Error())
		return
	}
	oldDomain := model.NormalizeDNSDomain(existing.Domain)
	if oldDomain != rec.Domain {
		if err := s.bumpDNSZoneSerial(r.Context(), oldDomain); err != nil {
			slog.Warn("dns: bump zone serial failed", "domain", oldDomain, "error", err)
		}
	}
	if err := s.bumpDNSZoneSerial(r.Context(), rec.Domain); err != nil {
		slog.Warn("dns: bump zone serial failed", "domain", rec.Domain, "error", err)
	}
	s.dispatchEvent("dns.record-updated", "info", fmt.Sprintf("DNS record %s %s updated", rec.Type, rec.Name), rec.Domain, "update", nil,
		map[string]string{"domain": rec.Domain, "record": rec.ID, "type": rec.Type})
	writeJSON(w, http.StatusOK, rec)
}

// HandleDeleteDNSRecord serves DELETE /api/dns/records/{id}.
func (s *Server) HandleDeleteDNSRecord(w http.ResponseWriter, r *http.Request) {
	if s.dnsRecords == nil {
		writeError(w, http.StatusServiceUnavailable, "DNS stores unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	rec, err := s.dnsRecords.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrDNSRecordNotFound) {
			writeError(w, http.StatusNotFound, "DNS record not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load DNS record: "+err.Error())
		return
	}
	if err := s.dnsRecords.Delete(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete DNS record: "+err.Error())
		return
	}
	if err := s.bumpDNSZoneSerial(r.Context(), rec.Domain); err != nil {
		slog.Warn("dns: bump zone serial failed", "domain", rec.Domain, "error", err)
	}
	s.dispatchEvent("dns.record-deleted", "info", fmt.Sprintf("DNS record %s %s deleted", rec.Type, rec.Name), rec.Domain, "delete", nil,
		map[string]string{"domain": rec.Domain, "record": rec.ID, "type": rec.Type})
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// --- reverse zone handlers ---

// reverseZoneInput resolves a pool and its PTR targets, enforcing the
// PTR setting. It writes the error response itself on failure.
func (s *Server) reverseZoneInput(w http.ResponseWriter, r *http.Request) (string, []dns.PTRTarget, []dns.Entry, bool) {
	if s.networkPools == nil {
		writeError(w, http.StatusServiceUnavailable, "network pool store unavailable")
		return "", nil, nil, false
	}
	if !s.PTRRecordsEnabled() {
		writeError(w, http.StatusConflict, "PTR records are disabled (Settings -> Networks -> Create PTR records)")
		return "", nil, nil, false
	}
	pool, err := s.networkPools.GetByID(r.Context(), strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		if errors.Is(err, storage.ErrNetworkPoolNotFound) {
			writeError(w, http.StatusNotFound, "Network pool not found")
			return "", nil, nil, false
		}
		writeError(w, http.StatusInternalServerError, "Failed to read network pool: "+err.Error())
		return "", nil, nil, false
	}
	zone, err := dns.ReverseZoneName(pool.CIDR)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", nil, nil, false
	}
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return "", nil, nil, false
	}
	targets := dns.PTRTargets(pool, clusters)
	return zone, targets, dns.BuildReverseEntries(zone, targets), true
}

// HandleGetReverseZone serves GET /api/dns/reverse/{id} (PTR preview).
func (s *Server) HandleGetReverseZone(w http.ResponseWriter, r *http.Request) {
	zone, targets, entries, ok := s.reverseZoneInput(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"zone": zone, "targets": targets, "entries": entries})
}

// HandleExportReverseZone serves GET /api/dns/reverse/{id}/export.
func (s *Server) HandleExportReverseZone(w http.ResponseWriter, r *http.Request) {
	zone, _, entries, ok := s.reverseZoneInput(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", zone+".zone"))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, dns.RenderReverseZone(zone, entries))
}
