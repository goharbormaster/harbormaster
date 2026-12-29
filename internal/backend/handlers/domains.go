package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/dns"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Domains group clusters by their domain (ClusterRecord.Domain,
// falling back to the configured cluster domain; imported clusters
// report "external", clusters without any domain report "default").
// The Domains view lists them and inspects one domain: its
// clusters, the apps installed on them, and the users who operate
// them (from persisted job history).

func domainOf(rec model.ClusterRecord) string {
	if d := strings.TrimSpace(rec.Domain); d != "" {
		return d
	}
	if d := strings.TrimSpace(rec.Config.ClusterDomain); d != "" {
		return d
	}
	return "default"
}

type domainClusterSummary struct {
	ID                string              `json:"id"`
	Name              string              `json:"name"`
	Status            model.ClusterStatus `json:"status"`
	Platform          string              `json:"platform"`
	KubernetesVersion string              `json:"kubernetesVersion,omitempty"`
	NodeCount         int                 `json:"nodeCount"`
	Nodes             []string            `json:"nodes,omitempty"`
	Domain            string              `json:"domain"`
}

func summarizeDomainCluster(rec model.ClusterRecord) domainClusterSummary {
	names := make([]string, 0, len(rec.Nodes))
	for _, n := range rec.Nodes {
		names = append(names, n.Name)
	}
	return domainClusterSummary{
		ID:                rec.ID,
		Name:              rec.Name,
		Status:            rec.Status,
		Platform:          rec.Platform,
		KubernetesVersion: rec.Config.Provision.KubernetesVersion,
		NodeCount:         len(rec.Nodes),
		Nodes:             names,
		Domain:            domainOf(rec),
	}
}

type domainSummary struct {
	Domain       string                 `json:"domain"`
	Description  string                 `json:"description,omitempty"`
	Managed      bool                   `json:"managed"` // has a stored domain record
	Users        []string               `json:"users,omitempty"`
	Groups       []string               `json:"groups,omitempty"`
	LocalGroups  []string               `json:"localGroups,omitempty"`
	ClusterCount int                    `json:"clusterCount"`
	NodeCount    int                    `json:"nodeCount"`
	Clusters     []domainClusterSummary `json:"clusters"`
}

func (s *Server) HandleListDomains(w http.ResponseWriter, r *http.Request) {
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	byDomain := make(map[string]*domainSummary)
	var order []string
	ensure := func(name string) *domainSummary {
		key := strings.ToLower(name)
		sum, ok := byDomain[key]
		if !ok {
			sum = &domainSummary{Domain: name, Clusters: []domainClusterSummary{}}
			byDomain[key] = sum
			order = append(order, key)
		}
		return sum
	}
	// Stored (managed) domains appear even with zero clusters.
	if s.domains != nil {
		if stored, serr := s.domains.List(r.Context()); serr == nil {
			for _, d := range stored {
				sum := ensure(d.Name)
				sum.Managed = true
				sum.Description = d.Description
				sum.Users = d.Users
				sum.Groups = d.Groups
				sum.LocalGroups = d.LocalGroups
			}
		}
	}
	for _, rec := range clusters {
		sum := ensure(domainOf(rec))
		sum.ClusterCount++
		sum.NodeCount += len(rec.Nodes)
		sum.Clusters = append(sum.Clusters, summarizeDomainCluster(rec))
	}
	out := make([]domainSummary, 0, len(order))
	for _, key := range order {
		out = append(out, *byDomain[key])
	}
	slices.SortFunc(out, func(a, b domainSummary) int {
		return strings.Compare(strings.ToLower(a.Domain), strings.ToLower(b.Domain))
	})
	if out == nil {
		out = []domainSummary{}
	}
	writeJSON(w, http.StatusOK, out)
}

type domainApp struct {
	ClusterID    string `json:"clusterId"`
	ClusterName  string `json:"clusterName"`
	Kind         string `json:"kind"` // helm | manifest
	Name         string `json:"name"`
	Namespace    string `json:"namespace"`
	Chart        string `json:"chart,omitempty"`
	ChartVersion string `json:"chartVersion,omitempty"`
	AppVersion   string `json:"appVersion,omitempty"`
	Status       string `json:"status,omitempty"`
	URL          string `json:"url,omitempty"`
}

type domainUser struct {
	Username   string   `json:"username"`
	Subject    string   `json:"subject,omitempty"`
	Provider   string   `json:"provider,omitempty"`
	Groups     []string `json:"groups,omitempty"`
	Jobs       int      `json:"jobs"`
	LastActive string   `json:"lastActiveAt,omitempty"`
}

type domainError struct {
	ClusterID   string `json:"clusterId"`
	ClusterName string `json:"clusterName"`
	Error       string `json:"error"`
}

// domainNetwork is one address pool applying to a domain (scoped to it
// or global).
type domainNetwork struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	CIDR    string `json:"cidr"`
	Gateway string `json:"gateway,omitempty"`
	VLAN    int    `json:"vlan,omitempty"`
	Global  bool   `json:"global"`
}

// domainDNSZone is one DNS zone belonging to a domain (its own, a
// cluster's clusterDomain, or a PTR zone generated from an address pool).
type domainDNSZone struct {
	Domain           string `json:"domain"`
	Kind             string `json:"kind"` // forward | reverse
	Serial           uint32 `json:"serial"`
	PrimaryNS        string `json:"primaryNs,omitempty"`
	PTREnabled       bool   `json:"ptrEnabled,omitempty"`
	Clusters         int    `json:"clusters"`
	ManualRecords    int    `json:"manualRecords"`
	GeneratedRecords int    `json:"generatedRecords"`
}

type domainDetail struct {
	Domain        string                 `json:"domain"`
	Description   string                 `json:"description,omitempty"`
	Managed       bool                   `json:"managed"`
	AssignedUsers []string               `json:"assignedUsers,omitempty"` // explicitly assigned managed-user IDs (Domain.Users)
	Members       []string               `json:"members,omitempty"`       // resolved member user IDs (explicit + group-matched)
	Groups        []string               `json:"groups,omitempty"`        // IdP group names bound to the domain
	LocalGroups   []string               `json:"localGroups,omitempty"`
	Clusters      []domainClusterSummary `json:"clusters"`
	Apps          []domainApp            `json:"apps"`
	Users         []domainUser           `json:"users"`
	Networks      []domainNetwork        `json:"networks"`
	DNSZones      []domainDNSZone        `json:"dnsZones"`
	Errors        []domainError          `json:"errors,omitempty"`
}

func (s *Server) HandleGetDomain(w http.ResponseWriter, r *http.Request) {
	want := strings.TrimSpace(r.PathValue("domain"))
	if want == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	all, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	var recs []model.ClusterRecord
	for _, rec := range all {
		if strings.EqualFold(domainOf(rec), want) {
			recs = append(recs, rec)
		}
	}
	var stored *model.Domain
	if s.domains != nil {
		if d, derr := s.domains.GetByName(r.Context(), want); derr == nil {
			stored = &d
		}
	}
	if len(recs) == 0 && stored == nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("domain %q not found", want))
		return
	}

	detail := domainDetail{
		Domain:   want,
		Clusters: []domainClusterSummary{},
		Apps:     []domainApp{},
		Users:    []domainUser{},
		Networks: []domainNetwork{},
		DNSZones: []domainDNSZone{},
	}
	if len(recs) > 0 {
		detail.Domain = domainOf(recs[0])
	}
	if stored != nil {
		detail.Managed = true
		detail.Description = stored.Description
		detail.Domain = stored.Name
		detail.AssignedUsers = stored.Users
		detail.Members = s.resolveDomainMembers(r.Context(), *stored)
		detail.Groups = stored.Groups
		detail.LocalGroups = stored.LocalGroups
	}
	ids := make(map[string]bool, len(recs))
	names := make(map[string]bool, len(recs))
	for _, rec := range recs {
		detail.Clusters = append(detail.Clusters, summarizeDomainCluster(rec))
		ids[rec.ID] = true
		names[rec.Name] = true
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	for _, rec := range recs {
		if strings.TrimSpace(rec.Kubeconfig) == "" {
			continue
		}
		detail.Apps = append(detail.Apps, s.domainAppsForCluster(ctx, rec, &detail.Errors)...)
	}

	detail.Users = s.domainUsers(ctx, ids, names)
	detail.Networks = s.domainNetworks(ctx, detail.Domain)
	detail.DNSZones = s.domainDNSZones(ctx, detail.Domain, recs)
	writeJSON(w, http.StatusOK, detail)
}

// deleteDomainPools removes the address pools scoped to a domain
// (global pools are shared and stay).
func (s *Server) deleteDomainPools(ctx context.Context, domain string) {
	if s.networkPools == nil {
		return
	}
	pools, err := s.networkPools.List(ctx)
	if err != nil {
		slog.Warn("domain delete: list pools failed", "domain", domain, "error", err)
		return
	}
	domain = model.NormalizeDNSDomain(domain)
	for _, pool := range pools {
		if model.NormalizeDNSDomain(pool.Domain) != domain {
			continue
		}
		if err := s.networkPools.Delete(ctx, pool.ID); err != nil {
			slog.Warn("domain delete: pool delete failed", "pool", pool.Name, "error", err)
		}
	}
}

// domainNetworks lists the address pools that apply to a domain
// (scoped to it, plus global pools).
func (s *Server) domainNetworks(ctx context.Context, domain string) []domainNetwork {
	out := []domainNetwork{}
	if s.networkPools == nil {
		return out
	}
	pools, err := s.networkPools.List(ctx)
	if err != nil {
		slog.Warn("domain networks: list pools failed", "domain", domain, "error", err)
		return out
	}
	domain = model.NormalizeDNSDomain(domain)
	for _, pool := range pools {
		poolDomain := model.NormalizeDNSDomain(pool.Domain)
		if poolDomain != "" && poolDomain != domain {
			continue
		}
		out = append(out, domainNetwork{
			ID: pool.ID, Name: pool.Name, CIDR: pool.CIDR,
			Gateway: pool.Gateway, VLAN: pool.VLAN, Global: poolDomain == "",
		})
	}
	slices.SortFunc(out, func(a, b domainNetwork) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// domainDNSZones lists the zones belonging to a domain: the zone of the
// domain itself and the clusterDomain zones of its clusters.
func (s *Server) domainDNSZones(ctx context.Context, domain string, clusters []model.ClusterRecord) []domainDNSZone {
	out := []domainDNSZone{}
	if s.dnsZones == nil {
		return out
	}
	manual := map[string]int{}
	if s.dnsRecords != nil {
		if records, err := s.dnsRecords.List(ctx); err == nil {
			for _, rec := range records {
				manual[model.NormalizeDNSDomain(rec.Domain)]++
			}
		}
	}
	// Forward zones: the domain itself and its clusters' clusterDomains.
	names := map[string]bool{}
	real := func(d string) bool { return d != "" && d != "external" && d != "default" }
	if d := model.NormalizeDNSDomain(domain); real(d) {
		names[d] = true
	}
	for _, rec := range clusters {
		if d := model.NormalizeDNSDomain(rec.Config.ClusterDomain); real(d) {
			names[d] = true
		}
	}
	for name := range names {
		if dns.IsReverseZone(name) {
			continue // reverse zones come from the pools below
		}
		zone, err := s.dnsZones.Get(ctx, name)
		if err != nil {
			continue // no zone for this name
		}
		zone = zone.WithDefaults()
		count := 0
		for _, rec := range clusters {
			if model.NormalizeDNSDomain(rec.Config.ClusterDomain) == name {
				count++
			}
		}
		out = append(out, domainDNSZone{
			Domain: name, Kind: "forward", Serial: zone.Serial, PrimaryNS: zone.PrimaryNS,
			PTREnabled: zone.PTREnabled, Clusters: count, ManualRecords: manual[name],
		})
	}
	// PTR zones: the reverse zone of every pool applying to the domain.
	if s.PTRRecordsEnabled() && s.networkPools != nil {
		if pools, err := s.networkPools.List(ctx); err == nil {
			domainName := model.NormalizeDNSDomain(domain)
			seen := map[string]bool{}
			for _, pool := range pools {
				poolDomain := model.NormalizeDNSDomain(pool.Domain)
				if poolDomain != "" && poolDomain != domainName {
					continue
				}
				zoneName, err := dns.ReverseZoneName(pool.CIDR)
				if err != nil || seen[zoneName] {
					continue
				}
				seen[zoneName] = true
				generated := dns.BuildReverseEntries(zoneName, dns.PTRTargets(pool, clusters))
				zone := model.DNSZone{Domain: zoneName}.WithDefaults()
				if stored, err := s.dnsZones.Get(ctx, zoneName); err == nil {
					zone = stored.WithDefaults()
				} else {
					zone.Serial = dns.SerialFor(generated)
				}
				out = append(out, domainDNSZone{
					Domain: zoneName, Kind: "reverse", Serial: zone.Serial,
					PrimaryNS: zone.PrimaryNS, ManualRecords: manual[zoneName],
					GeneratedRecords: len(generated),
				})
			}
		}
	}
	slices.SortFunc(out, func(a, b domainDNSZone) int { return strings.Compare(a.Domain, b.Domain) })
	return out
}

// domainAppsForCluster aggregates Helm releases and manifest-app
// instances installed on one cluster; per-cluster failures are
// recorded in errs instead of failing the whole inspection.
func (s *Server) domainAppsForCluster(ctx context.Context, rec model.ClusterRecord, errs *[]domainError) []domainApp {
	var apps []domainApp

	rctx, cancel := context.WithTimeout(ctx, listReleasesTimeout)
	releases, err := s.appsMgr.ListInstalledHelmReleases(rctx, rec, rec.Kubeconfig)
	cancel()
	if err != nil {
		*errs = append(*errs, domainError{ClusterID: rec.ID, ClusterName: rec.Name, Error: "helm releases: " + err.Error()})
	} else {
		for _, rel := range releases {
			apps = append(apps, domainApp{
				ClusterID: rec.ID, ClusterName: rec.Name, Kind: "helm",
				Name: rel.Name, Namespace: rel.Namespace, Chart: rel.Chart,
				ChartVersion: rel.ChartVersion, AppVersion: rel.AppVersion,
				Status: rel.Status, URL: rel.URL,
			})
		}
	}

	mctx, mcancel := context.WithTimeout(ctx, listReleasesTimeout)
	objects, err := s.appsMgr.ListInstalledManifestApps(mctx, rec, rec.Kubeconfig)
	mcancel()
	if err != nil {
		*errs = append(*errs, domainError{ClusterID: rec.ID, ClusterName: rec.Name, Error: "manifest apps: " + err.Error()})
	} else {
		// Group labeled objects into app instances.
		type instanceKey struct{ appID, release, namespace string }
		seen := make(map[instanceKey]int)
		for _, obj := range objects {
			key := instanceKey{obj.AppID, obj.Release, obj.Namespace}
			if idx, ok := seen[key]; ok {
				if apps[idx].URL == "" && obj.URL != "" {
					apps[idx].URL = obj.URL
				}
				continue
			}
			name := obj.Release
			if name == "" {
				name = obj.AppID
			}
			seen[key] = len(apps)
			apps = append(apps, domainApp{
				ClusterID: rec.ID, ClusterName: rec.Name, Kind: "manifest",
				Name: name, Namespace: obj.Namespace, AppVersion: obj.AppVersion, URL: obj.URL,
			})
		}
	}
	return apps
}

// domainUsers aggregates distinct operators of the domain's
// clusters from persisted job history (by subject; legacy records
// without a cluster ID match by cluster name).
func (s *Server) domainUsers(ctx context.Context, clusterIDs, clusterNames map[string]bool) []domainUser {
	if s.jobStore == nil {
		return []domainUser{}
	}
	recs, _, err := s.jobStore.List(ctx, model.JobFilter{}, 1000, 0)
	if err != nil {
		return []domainUser{}
	}
	type agg struct {
		user       domainUser
		groups     map[string]bool
		lastActive time.Time
	}
	byKey := make(map[string]*agg)
	for _, rec := range recs {
		inDomain := clusterIDs[rec.ClusterID]
		if rec.ClusterID == "" {
			inDomain = clusterNames[rec.Cluster]
		}
		if !inDomain {
			continue
		}
		key := rec.Subject
		if key == "" {
			key = rec.User
		}
		if key == "" {
			key = "unknown"
		}
		a, ok := byKey[key]
		if !ok {
			a = &agg{
				user: domainUser{
					Username: rec.User, Subject: rec.Subject, Provider: rec.Provider,
				},
				groups: make(map[string]bool),
			}
			if a.user.Username == "" {
				a.user.Username = rec.Subject
			}
			if a.user.Username == "" {
				a.user.Username = "unknown"
			}
			byKey[key] = a
		}
		a.user.Jobs++
		for _, g := range rec.Groups {
			a.groups[g] = true
		}
		if rec.StartedAt.After(a.lastActive) {
			a.lastActive = rec.StartedAt
		}
	}
	out := make([]domainUser, 0, len(byKey))
	for _, a := range byKey {
		for g := range a.groups {
			a.user.Groups = append(a.user.Groups, g)
		}
		slices.Sort(a.user.Groups)
		if !a.lastActive.IsZero() {
			a.user.LastActive = a.lastActive.Format(time.RFC3339)
		}
		out = append(out, a.user)
	}
	slices.SortFunc(out, func(a, b domainUser) int {
		if a.Jobs != b.Jobs {
			return b.Jobs - a.Jobs
		}
		return strings.Compare(a.Username, b.Username)
	})
	if out == nil {
		out = []domainUser{}
	}
	return out
}

// --- Managed domain records (create/delete) ---

var domainNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// normalizeUserIDs trims, drops empties, and de-duplicates user IDs
// preserving order (nil when empty).
func normalizeUserIDs(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// SyncUserDomains makes the managed-domain membership of userID
// exactly domainNames (managed records only; unknown names are
// ignored). Used when a managed user is created, updated, or
// deleted (nil names = remove everywhere).
func (s *Server) SyncUserDomains(ctx context.Context, userID string, domainNames []string) error {
	if s.domains == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	want := map[string]bool{}
	for _, n := range domainNames {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			want[n] = true
		}
	}
	stored, err := s.domains.List(ctx)
	if err != nil {
		return fmt.Errorf("list domains: %w", err)
	}
	now := time.Now()
	for _, d := range stored {
		has := slices.Contains(d.Users, userID)
		member := want[strings.ToLower(d.Name)]
		if member == has {
			continue
		}
		if member {
			d.Users = append(d.Users, userID)
		} else {
			d.Users = slices.DeleteFunc(d.Users, func(x string) bool { return x == userID })
			if len(d.Users) == 0 {
				d.Users = nil
			}
		}
		d.UpdatedAt = now
		if err := s.domains.Upsert(ctx, d); err != nil {
			return fmt.Errorf("sync user %q in domain %q: %w", userID, d.Name, err)
		}
	}
	return nil
}

// resolveDomainMembers returns the managed-user IDs that are
// domain members: explicit assignments (Domain.Users) plus managed
// users whose LOCAL groups match the domain's bound LocalGroups
// (case-insensitive). IdP-bound Groups intentionally do not match
// managed users — their groups are HarborMaster group names, a
// separate namespace. Without a user store it falls back to the
// explicit assignments only.
func (s *Server) resolveDomainMembers(ctx context.Context, d model.Domain) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range d.Users {
		add(id)
	}
	if s.userStore == nil || (len(d.Groups) == 0 && len(d.LocalGroups) == 0) {
		return out
	}
	bound := map[string]bool{}
	for _, g := range d.LocalGroups {
		bound[strings.ToLower(g)] = true
	}
	users, err := s.userStore.List(ctx)
	if err != nil {
		slog.Warn("resolve domain members: list users failed", "domain", d.Name, "error", err)
		return out
	}
	for _, u := range users {
		for _, g := range u.Groups {
			if bound[strings.ToLower(g)] {
				add(u.ID)
				break
			}
		}
	}
	return out
}

// normalizeDomainName lowercases and validates a domain name for
// managed records (DNS-labels style, e.g. "k8s.local", "prod").
func normalizeDomainName(name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || len(name) > 253 || !domainNameRe.MatchString(name) {
		return "", fmt.Errorf("invalid domain name %q: use lowercase letters, digits, dashes and dots", name)
	}
	return name, nil
}

func (s *Server) HandleCreateDomain(w http.ResponseWriter, r *http.Request) {
	if s.domains == nil {
		writeError(w, http.StatusInternalServerError, "domain store is not available")
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Users       []string `json:"users"`
		Groups      []string `json:"groups"`
		LocalGroups []string `json:"localGroups"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	name, err := normalizeDomainName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.domains.GetByName(r.Context(), name); err == nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("domain %q already exists", name))
		return
	} else if !errors.Is(err, storage.ErrDomainNotFound) {
		writeError(w, http.StatusInternalServerError, "Failed to check domain: "+err.Error())
		return
	}
	now := time.Now()
	domain := model.Domain{
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Users:       normalizeUserIDs(req.Users),
		Groups:      normalizeUserIDs(req.Groups),
		LocalGroups: normalizeUserIDs(req.LocalGroups),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.domains.Upsert(r.Context(), domain); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save domain: "+err.Error())
		return
	}
	s.ensureDomainZone(r.Context(), name)
	s.dispatchEvent("domain.created", "info", fmt.Sprintf("Domain %q created", name), domain.Description, "domain", nil,
		map[string]string{"domain": name})
	writeJSON(w, http.StatusCreated, domain)
}

// UpdateDomainRequest is the payload for PUT /api/domains/{domain}.
// Pointer fields distinguish omitted (leave unchanged) from an
// explicitly empty value (clear the field).
type UpdateDomainRequest struct {
	Description *string   `json:"description,omitempty"`
	Users       *[]string `json:"users,omitempty"`
	Groups      *[]string `json:"groups,omitempty"`
	LocalGroups *[]string `json:"localGroups,omitempty"`
}

func (s *Server) HandleUpdateDomain(w http.ResponseWriter, r *http.Request) {
	if s.domains == nil {
		writeError(w, http.StatusInternalServerError, "domain store is not available")
		return
	}
	name, err := normalizeDomainName(r.PathValue("domain"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req UpdateDomainRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	stored, err := s.domains.GetByName(r.Context(), name)
	if err != nil {
		if errors.Is(err, storage.ErrDomainNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("managed domain %q not found", name))
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load domain: "+err.Error())
		return
	}
	if req.Description != nil {
		stored.Description = strings.TrimSpace(*req.Description)
	}
	if req.Users != nil {
		stored.Users = normalizeUserIDs(*req.Users)
	}
	if req.Groups != nil {
		stored.Groups = normalizeUserIDs(*req.Groups)
	}
	if req.LocalGroups != nil {
		stored.LocalGroups = normalizeUserIDs(*req.LocalGroups)
	}
	stored.UpdatedAt = time.Now()
	if err := s.domains.Upsert(r.Context(), stored); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save domain: "+err.Error())
		return
	}
	s.dispatchEvent("domain.updated", "info", fmt.Sprintf("Domain %q updated", name), stored.Description, "domain", nil,
		map[string]string{"domain": name})
	writeJSON(w, http.StatusOK, stored)
}

func (s *Server) HandleDeleteDomain(w http.ResponseWriter, r *http.Request) {
	if s.domains == nil {
		writeError(w, http.StatusInternalServerError, "domain store is not available")
		return
	}
	want := strings.TrimSpace(r.PathValue("domain"))
	name, err := normalizeDomainName(want)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.domains.GetByName(r.Context(), name); err != nil {
		if errors.Is(err, storage.ErrDomainNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("managed domain %q not found", name))
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load domain: "+err.Error())
		return
	}
	// A domain with clusters cannot be deleted: clusters reference
	// it, and the derived domain would reappear anyway.
	clusters, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list clusters: "+err.Error())
		return
	}
	count := 0
	for _, rec := range clusters {
		if strings.EqualFold(domainOf(rec), name) {
			count++
		}
	}
	if count > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("domain %q still has %d cluster(s); move or delete them first", name, count))
		return
	}
	if err := s.domains.Delete(r.Context(), name); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete domain: "+err.Error())
		return
	}
	// Deleting a domain deletes its DNS zone, manual records and the
	// address pools scoped to it (global pools are shared and stay).
	s.deleteDNSZoneData(r.Context(), name)
	s.deleteDomainPools(r.Context(), name)
	if s.barrelmen != nil {
		s.barrelmen.SetDomainScope(name, model.BarrelmanScopeConfig{})
	}
	s.dispatchEvent("domain.deleted", "warning", fmt.Sprintf("Domain %q deleted", name), "", "domain", nil,
		map[string]string{"domain": name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}
