package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/dns"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// ExternalDNS webhook provider API
// (https://kubernetes-sigs.github.io/external-dns/latest/docs/tutorials/webhook-provider/).
// ExternalDNS in a cluster is configured with
// --webhook-provider-url=http://<harbormaster>/api/webhook/externaldns/<token>
// and then registers ingress/service hostnames here. Records it creates are
// marked with externalDNSOwner so its view never includes (and it can never
// delete) manual or derived records. The token is a path segment because the
// ExternalDNS webhook client sends no custom headers.
const (
	externalDNSOwner       = "external-dns"
	externalDNSMediaType   = "application/external.dns.webhook+json"
	externalDNSContentType = externalDNSMediaType + ";version=1"
	externalDNSMaxBody     = 32 << 20
)

// externalDNSEndpoint mirrors endpoint.Endpoint of the ExternalDNS webhook
// API (fields not used here are preserved via providerSpecific/targets).
type externalDNSEndpoint struct {
	DNSName          string                        `json:"dnsName"`
	Targets          []string                      `json:"targets"`
	RecordType       string                        `json:"recordType"`
	SetIdentifier    string                        `json:"setIdentifier,omitempty"`
	RecordTTL        int64                         `json:"recordTTL,omitempty"`
	Labels           map[string]string             `json:"labels,omitempty"`
	ProviderSpecific []externalDNSProviderSpecific `json:"providerSpecific,omitempty"`
}

type externalDNSProviderSpecific struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// externalDNSChanges mirrors plan.Changes.
type externalDNSChanges struct {
	Create    []externalDNSEndpoint `json:"create"`
	UpdateOld []externalDNSEndpoint `json:"updateOld"`
	UpdateNew []externalDNSEndpoint `json:"updateNew"`
	Delete    []externalDNSEndpoint `json:"delete"`
}

// externalDNSError carries the HTTP status an apply failure maps to.
type externalDNSError struct {
	status int
	msg    string
}

func (e externalDNSError) Error() string { return e.msg }

func externalDNSFail(status int, format string, args ...any) error {
	return externalDNSError{status: status, msg: fmt.Sprintf(format, args...)}
}

// externalDNSReady authenticates the path token and negotiates the media
// type, writing the failure response itself. An unset token disables the
// endpoint (404, like an unknown route).
func (s *Server) externalDNSReady(w http.ResponseWriter, r *http.Request) bool {
	if s.dnsZones == nil || s.dnsRecords == nil {
		http.NotFound(w, r)
		return false
	}
	want, err := s.externalDNSToken(r.Context())
	if err != nil {
		slog.Warn("dns: ExternalDNS token unavailable", "error", err)
		http.Error(w, "ExternalDNS token unavailable", http.StatusServiceUnavailable)
		return false
	}
	got := r.PathValue("token")
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		http.NotFound(w, r)
		return false
	}
	if !externalDNSAcceptOK(r) {
		w.Header().Set("Accept", externalDNSContentType)
		http.Error(w, "unsupported media type: use "+externalDNSContentType, http.StatusNotAcceptable)
		return false
	}
	return true
}

func externalDNSAcceptOK(r *http.Request) bool {
	accept := strings.TrimSpace(r.Header.Get("Accept"))
	if accept == "" {
		return true
	}
	for _, part := range strings.Split(accept, ",") {
		media := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
		if media == externalDNSMediaType || media == "*/*" || media == "application/json" {
			return true
		}
	}
	return false
}

func writeExternalDNSJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", externalDNSContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HandleExternalDNSNegotiate serves GET <base>: it reports the zones this
// server owns as the DomainFilter, so ExternalDNS only sends records it can
// place.
func (s *Server) HandleExternalDNSNegotiate(w http.ResponseWriter, r *http.Request) {
	if !s.externalDNSReady(w, r) {
		return
	}
	zones, err := s.dnsZones.List(r.Context())
	if err != nil {
		http.Error(w, "failed to list DNS zones: "+err.Error(), http.StatusInternalServerError)
		return
	}
	out := make([]string, 0, len(zones))
	for _, zone := range zones {
		if domain := model.NormalizeDNSDomain(zone.Domain); domain != "" {
			out = append(out, domain)
		}
	}
	sort.Strings(out)
	writeExternalDNSJSON(w, http.StatusOK, out)
}

// fullRecordName is the FQDN (no trailing dot) of a stored record.
func fullRecordName(rec model.DNSRecord) string {
	domain := model.NormalizeDNSDomain(rec.Domain)
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rec.Name)), ".")
	if name == "" || name == "@" {
		return domain
	}
	return name + "." + domain
}

// HandleExternalDNSRecordsList serves GET <base>/records with the records
// ExternalDNS owns, grouped back into endpoints.
func (s *Server) HandleExternalDNSRecordsList(w http.ResponseWriter, r *http.Request) {
	if !s.externalDNSReady(w, r) {
		return
	}
	records, err := s.dnsRecords.List(r.Context())
	if err != nil {
		http.Error(w, "failed to list DNS records: "+err.Error(), http.StatusInternalServerError)
		return
	}
	grouped := map[string]*externalDNSEndpoint{}
	var order []string
	for _, rec := range records {
		if rec.ClusterID != externalDNSOwner {
			continue
		}
		ttl := rec.TTL
		if ttl <= 0 {
			ttl = 60
		}
		name := fullRecordName(rec)
		key := name + "|" + rec.Type + "|" + strconv.Itoa(ttl)
		ep := grouped[key]
		if ep == nil {
			ep = &externalDNSEndpoint{DNSName: name, RecordType: rec.Type, RecordTTL: int64(ttl)}
			grouped[key] = ep
			order = append(order, key)
		}
		ep.Targets = append(ep.Targets, rec.Value)
	}
	sort.Strings(order)
	out := make([]externalDNSEndpoint, 0, len(order))
	for _, key := range order {
		sort.Strings(grouped[key].Targets)
		out = append(out, *grouped[key])
	}
	writeExternalDNSJSON(w, http.StatusOK, out)
}

// HandleExternalDNSAdjustEndpoints serves POST <base>/adjustendpoints: no
// provider-specific adjustments, the endpoints pass through.
func (s *Server) HandleExternalDNSAdjustEndpoints(w http.ResponseWriter, r *http.Request) {
	if !s.externalDNSReady(w, r) {
		return
	}
	var endpoints []externalDNSEndpoint
	if err := json.NewDecoder(io.LimitReader(r.Body, externalDNSMaxBody)).Decode(&endpoints); err != nil {
		http.Error(w, "invalid endpoints payload: "+err.Error(), http.StatusBadRequest)
		return
	}
	if endpoints == nil {
		endpoints = []externalDNSEndpoint{}
	}
	writeExternalDNSJSON(w, http.StatusOK, endpoints)
}

// HandleExternalDNSRecordsApply serves POST <base>/records: the planned
// changes are applied to the DNS record store (204 on success, 4xx for
// permanent errors, 5xx for retryable store failures).
func (s *Server) HandleExternalDNSRecordsApply(w http.ResponseWriter, r *http.Request) {
	if !s.externalDNSReady(w, r) {
		return
	}
	var changes externalDNSChanges
	if err := json.NewDecoder(io.LimitReader(r.Body, externalDNSMaxBody)).Decode(&changes); err != nil {
		http.Error(w, "invalid changes payload: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.applyExternalDNSChanges(r.Context(), changes); err != nil {
		status := http.StatusBadRequest
		var dnsErr externalDNSError
		if errors.As(err, &dnsErr) {
			status = dnsErr.status
		}
		http.Error(w, err.Error(), status)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleExternalDNSHealth serves GET <base>/healthz (ExternalDNS probes).
func (s *Server) HandleExternalDNSHealth(w http.ResponseWriter, r *http.Request) {
	if !s.externalDNSReady(w, r) {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")
}

// matchDNSZone returns the longest stored zone that owns name.
func matchDNSZone(zoneNames []string, name string) (string, bool) {
	best := ""
	for _, zone := range zoneNames {
		if name != zone && !strings.HasSuffix(name, "."+zone) {
			continue
		}
		if len(zone) > len(best) {
			best = zone
		}
	}
	return best, best != ""
}

// externalDNSEndpointRecords maps one endpoint to stored records (one per
// target) in the zone that owns it.
func (s *Server) externalDNSEndpointRecords(zoneNames []string, ep externalDNSEndpoint) ([]model.DNSRecord, string, error) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(ep.DNSName)), ".")
	zone, ok := matchDNSZone(zoneNames, name)
	if !ok {
		return nil, "", externalDNSFail(http.StatusBadRequest, "no DNS zone manages %q", ep.DNSName)
	}
	rel := "@"
	if name != zone {
		rel = strings.TrimSuffix(name, "."+zone)
	}
	typ := strings.ToUpper(strings.TrimSpace(ep.RecordType))
	if !dns.RecordTypeAllowedInZone(zone, typ) {
		return nil, "", externalDNSFail(http.StatusBadRequest, "%s %s: reverse zones only hold PTR, NS and CNAME records", name, typ)
	}
	ttl := int(ep.RecordTTL)
	if ttl < 0 {
		ttl = 0
	}
	if ttl > model.DNSRecordTTLMax {
		ttl = model.DNSRecordTTLMax
	}
	out := make([]model.DNSRecord, 0, len(ep.Targets))
	for _, target := range ep.Targets {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		rec := model.DNSRecord{Domain: zone, Name: rel, Type: typ, Value: target, TTL: ttl, ClusterID: externalDNSOwner}
		if err := model.ValidateDNSRecord(rec); err != nil {
			return nil, "", externalDNSFail(http.StatusBadRequest, "%s %s: %v", name, typ, err)
		}
		out = append(out, rec)
	}
	return out, zone, nil
}

// externalDNSRecordKey identifies a record by owner name, type and value
// (TTL and ID excluded: updates replace the value set).
func externalDNSRecordKey(rec model.DNSRecord) string {
	return fullRecordName(rec) + "|" + strings.ToUpper(rec.Type) + "|" + rec.Value
}

// externalDNSEndpointKeys is the key set an endpoint's records occupy.
func externalDNSEndpointKeys(ep externalDNSEndpoint) map[string]bool {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(ep.DNSName)), ".")
	typ := strings.ToUpper(strings.TrimSpace(ep.RecordType))
	keys := make(map[string]bool, len(ep.Targets))
	for _, target := range ep.Targets {
		keys[name+"|"+typ+"|"+strings.TrimSpace(target)] = true
	}
	return keys
}

// applyExternalDNSChanges validates the whole change set, then applies
// removals (delete, updateOld) and additions (create, updateNew), bumping the
// serial of every affected zone.
func (s *Server) applyExternalDNSChanges(ctx context.Context, changes externalDNSChanges) error {
	existing, err := s.dnsRecords.List(ctx)
	if err != nil {
		return externalDNSFail(http.StatusInternalServerError, "list DNS records: %v", err)
	}
	zones, err := s.dnsZones.List(ctx)
	if err != nil {
		return externalDNSFail(http.StatusInternalServerError, "list DNS zones: %v", err)
	}
	zoneNames := make([]string, 0, len(zones))
	for _, zone := range zones {
		zoneNames = append(zoneNames, model.NormalizeDNSDomain(zone.Domain))
	}

	remove := append(append([]externalDNSEndpoint{}, changes.Delete...), changes.UpdateOld...)
	add := append(append([]externalDNSEndpoint{}, changes.Create...), changes.UpdateNew...)

	affected := map[string]bool{}
	for _, ep := range add {
		_, zone, err := s.externalDNSEndpointRecords(zoneNames, ep)
		if err != nil {
			return err
		}
		affected[zone] = true
	}
	for _, ep := range remove {
		_, zone, err := s.externalDNSEndpointRecords(zoneNames, ep)
		if err != nil {
			return err
		}
		affected[zone] = true
	}

	// Removals: only records ExternalDNS owns are touched.
	deleted := map[string]bool{}
	for _, ep := range remove {
		keys := externalDNSEndpointKeys(ep)
		for _, rec := range existing {
			if rec.ClusterID != externalDNSOwner || deleted[rec.ID] || !keys[externalDNSRecordKey(rec)] {
				continue
			}
			if err := s.dnsRecords.Delete(ctx, rec.ID); err != nil {
				return externalDNSFail(http.StatusInternalServerError, "delete DNS record: %v", err)
			}
			deleted[rec.ID] = true
		}
	}

	// Additions: skip records that already exist (same owner/type/value).
	remaining, err := s.dnsRecords.List(ctx)
	if err != nil {
		return externalDNSFail(http.StatusInternalServerError, "list DNS records: %v", err)
	}
	have := make(map[string]bool, len(remaining))
	for _, rec := range remaining {
		have[externalDNSRecordKey(rec)] = true
	}
	now := time.Now().UTC()
	for _, ep := range add {
		recs, _, err := s.externalDNSEndpointRecords(zoneNames, ep)
		if err != nil {
			return err
		}
		for _, rec := range recs {
			key := externalDNSRecordKey(rec)
			if have[key] {
				continue
			}
			id, err := model.GenerateClusterID()
			if err != nil {
				return externalDNSFail(http.StatusInternalServerError, "create DNS record: %v", err)
			}
			have[key] = true
			rec.ID = id
			rec.CreatedAt, rec.UpdatedAt = now, now
			if err := s.dnsRecords.Upsert(ctx, rec); err != nil {
				return externalDNSFail(http.StatusInternalServerError, "save DNS record: %v", err)
			}
		}
	}

	for zone := range affected {
		if err := s.bumpDNSZoneSerial(ctx, zone); err != nil {
			slog.Warn("dns: bump zone serial after ExternalDNS change failed", "zone", zone, "error", err)
		}
	}
	return nil
}
