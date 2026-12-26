package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

func newDNSTestServer(t *testing.T) (*Server, *fakeClusterStore) {
	t.Helper()
	dir := t.TempDir()
	zones, err := stores.NewJSONDNSZoneStore(filepath.Join(dir, "dns-zones.json"))
	if err != nil {
		t.Fatal(err)
	}
	records, err := stores.NewJSONDNSRecordStore(filepath.Join(dir, "dns-records.json"))
	if err != nil {
		t.Fatal(err)
	}
	pools, err := stores.NewJSONNetworkPoolStore(filepath.Join(dir, "networks.json"))
	if err != nil {
		t.Fatal(err)
	}
	clusters := newFakeClusterStore()
	cfg := config.Config{DataDir: ".", DNSAddr: "10.0.0.53:53"}
	cfg.Normalize()
	return &Server{
		cfg:           cfg,
		store:         clusters,
		defaultConfig: model.DefaultClusterConfig(),
		networkPools:  pools,
		dnsRecords:    records,
		dnsZones:      zones,
		dnsRuntime:    dnsRuntime{desired: cfg.DNSAddr},
	}, clusters
}

func doDNS(t *testing.T, h http.HandlerFunc, method, target, body, idName, id string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	if idName != "" {
		req.SetPathValue(idName, id)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestDNSZoneLifecycle(t *testing.T) {
	s, clusters := newDNSTestServer(t)
	s.SetNetworkSettings(true, false)

	clusters.records["c1"] = model.ClusterRecord{
		ID: "c1", Name: "prod-1",
		Config: model.ClusterConfig{
			ClusterDomain: "prod.example.com",
			Provision:     model.ClusterProvisionConfig{ControlVIP: "10.0.0.10"},
		},
		Nodes: []model.Node{{Name: "prod-1-cp-01", Role: model.NodeRoleControlPlane, IP: "10.0.0.11"}},
	}
	s.ensureClusterZone(t.Context(), clusters.records["c1"])

	// The zone exists with a seeded serial, bumped for the cluster.
	zone, err := s.dnsZones.Get(t.Context(), "prod.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if zone.Serial == 0 || zone.PrimaryNS != "ns1.prod.example.com" {
		t.Fatalf("zone = %+v", zone)
	}
	if zone.Serial <= model.InitialSerial(zone.CreatedAt) {
		t.Errorf("serial %d was not bumped after the cluster ensure", zone.Serial)
	}

	// Zone view renders derived + generated records.
	rec := doDNS(t, s.HandleGetDNSZone, http.MethodGet, "/api/dns/zones/prod.example.com", "", "domain", "prod.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("zone = %d: %s", rec.Code, rec.Body.String())
	}
	var detail dnsZoneDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	var vip *string
	for _, e := range detail.Entries {
		if e.Name == "prod-1" && e.Type == "A" {
			v := e.Value
			vip = &v
		}
		if e.Name == "ns1" && e.Type == "A" && e.Value != "10.0.0.53" {
			t.Errorf("ns1 A = %q, want the DNS listen address", e.Value)
		}
	}
	if vip == nil || *vip != "10.0.0.10" {
		t.Fatalf("cluster VIP A missing or wrong: %v (entries %+v)", vip, detail.Entries)
	}

	// Manual record CRUD bumps the serial.
	before := zone.Serial
	rec = doDNS(t, s.HandleCreateDNSRecord, http.MethodPost, "/api/dns/records",
		`{"domain":"prod.example.com","name":"www","type":"CNAME","value":"api.prod.example.com"}`, "", "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create record = %d: %s", rec.Code, rec.Body.String())
	}
	var created model.DNSRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	zone, _ = s.dnsZones.Get(t.Context(), "prod.example.com")
	if zone.Serial != before+1 {
		t.Errorf("serial = %d, want %d after record create", zone.Serial, before+1)
	}

	// Duplicate -> 409.
	rec = doDNS(t, s.HandleCreateDNSRecord, http.MethodPost, "/api/dns/records",
		`{"domain":"prod.example.com","name":"www","type":"CNAME","value":"api.prod.example.com"}`, "", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate record = %d, want 409", rec.Code)
	}

	// Export contains the zone records.
	rec = doDNS(t, s.HandleExportDNSZone, http.MethodGet, "/api/dns/zones/prod.example.com/export", "", "domain", "prod.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d: %s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{"$ORIGIN prod.example.com.", "IN CNAME api.prod.example.com.", "IN A     10.0.0.10"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("export missing %q:\n%s", want, rec.Body.String())
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("content-type = %q", ct)
	}

	// Update the record, moving it to a new zone (both serials bump).
	rec = doDNS(t, s.HandleUpdateDNSRecord, http.MethodPut, "/api/dns/records/"+created.ID,
		`{"domain":"other.example.com","name":"www","type":"A","value":"10.9.0.1"}`, "id", created.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("update record = %d: %s", rec.Code, rec.Body.String())
	}
	old, _ := s.dnsZones.Get(t.Context(), "prod.example.com")
	other, err := s.dnsZones.Get(t.Context(), "other.example.com")
	if err != nil || other.Serial == 0 {
		t.Fatalf("new zone = %+v, %v", other, err)
	}
	if old.Serial != zone.Serial+1 {
		t.Errorf("old zone serial = %d, want %d", old.Serial, zone.Serial+1)
	}

	// Delete the record and the zone (with its records).
	rec = doDNS(t, s.HandleDeleteDNSRecord, http.MethodDelete, "/api/dns/records/"+created.ID, "", "id", created.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete record = %d", rec.Code)
	}
	rec = doDNS(t, s.HandleDeleteDNSZone, http.MethodDelete, "/api/dns/zones/other.example.com", "", "domain", "other.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete zone = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := s.dnsZones.Get(t.Context(), "other.example.com"); err == nil {
		t.Error("zone still present after delete")
	}
}

func TestDNSZoneAutoCreateSetting(t *testing.T) {
	s, _ := newDNSTestServer(t)
	s.SetNetworkSettings(false, false)
	s.ensureDomainZone(t.Context(), "off.example.com")
	if _, err := s.dnsZones.Get(t.Context(), "off.example.com"); err == nil {
		t.Fatal("zone was created while auto-create is off")
	}
	s.SetNetworkSettings(true, false)
	s.ensureDomainZone(t.Context(), "on.example.com")
	if _, err := s.dnsZones.Get(t.Context(), "on.example.com"); err != nil {
		t.Fatalf("zone not created while auto-create is on: %v", err)
	}
}

func TestDNSRecordValidation(t *testing.T) {
	s, _ := newDNSTestServer(t)
	cases := map[string]string{
		"bad domain":   `{"domain":"not a domain","name":"x","type":"A","value":"10.0.0.1"}`,
		"bad ip":       `{"domain":"prod.example.com","name":"x","type":"A","value":"nope"}`,
		"apex cname":   `{"domain":"prod.example.com","name":"@","type":"CNAME","value":"x.example.com"}`,
		"unknown type": `{"domain":"prod.example.com","name":"x","type":"WAT","value":"x"}`,
		"bad mx prty":  `{"domain":"prod.example.com","name":"@","type":"MX","value":"mail.example.com","priority":70000}`,
	}
	for name, body := range cases {
		rec := doDNS(t, s.HandleCreateDNSRecord, http.MethodPost, "/api/dns/records", body, "", "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400 (%s)", name, rec.Code, rec.Body.String())
		}
	}
}

func TestDNSZoneUpdateSOA(t *testing.T) {
	s, _ := newDNSTestServer(t)
	zone, err := s.ensureDNSZone(t.Context(), "prod.example.com")
	if err != nil {
		t.Fatal(err)
	}
	rec := doDNS(t, s.HandleUpdateDNSZone, http.MethodPut, "/api/dns/zones/prod.example.com",
		`{"refresh":7200,"retry":300,"ptrEnabled":true}`, "domain", "prod.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("update zone = %d: %s", rec.Code, rec.Body.String())
	}
	var updated model.DNSZone
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Refresh != 7200 || updated.Retry != 300 || !updated.PTREnabled {
		t.Errorf("updated = %+v", updated)
	}
	if updated.Serial != zone.Serial+1 {
		t.Errorf("serial = %d, want %d", updated.Serial, zone.Serial+1)
	}
	// Bad timer -> 400, nothing stored.
	rec = doDNS(t, s.HandleUpdateDNSZone, http.MethodPut, "/api/dns/zones/prod.example.com",
		`{"expire":99999999}`, "domain", "prod.example.com")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad expire = %d, want 400", rec.Code)
	}
}

func TestReverseZone(t *testing.T) {
	s, clusters := newDNSTestServer(t)
	pool := model.NetworkPool{ID: "p1", Name: "prod", CIDR: "10.0.0.0/24"}
	if err := s.networkPools.Upsert(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	clusters.records["c1"] = model.ClusterRecord{
		ID: "c1", Name: "prod-1",
		Config: model.ClusterConfig{
			ClusterDomain: "prod.example.com",
			Provision:     model.ClusterProvisionConfig{ControlVIP: "10.0.0.10"},
		},
		Nodes: []model.Node{{Name: "prod-1-cp-01", IP: "10.0.0.11"}},
	}

	// Off by default -> 409.
	rec := doDNS(t, s.HandleGetReverseZone, http.MethodGet, "/api/dns/reverse/p1", "", "id", "p1")
	if rec.Code != http.StatusConflict {
		t.Fatalf("reverse while off = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}

	s.SetNetworkSettings(true, true)
	rec = doDNS(t, s.HandleGetReverseZone, http.MethodGet, "/api/dns/reverse/p1", "", "id", "p1")
	if rec.Code != http.StatusOK {
		t.Fatalf("reverse = %d: %s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Zone    string `json:"zone"`
		Entries []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Zone != "0.0.10.in-addr.arpa" || len(preview.Entries) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	rec = doDNS(t, s.HandleExportReverseZone, http.MethodGet, "/api/dns/reverse/p1/export", "", "id", "p1")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PTR   prod-1.prod.example.com.") {
		t.Fatalf("reverse export = %d:\n%s", rec.Code, rec.Body.String())
	}

	// Unknown pool -> 404.
	rec = doDNS(t, s.HandleGetReverseZone, http.MethodGet, "/api/dns/reverse/nope", "", "id", "nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown pool = %d, want 404", rec.Code)
	}
}

func TestDomainZoneLifecycle(t *testing.T) {
	s, _ := newDNSTestServer(t)
	domains, err := stores.NewJSONDomainStore(filepath.Join(t.TempDir(), "domains.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.domains = domains
	s.SetNetworkSettings(true, false)

	rec := doDNS(t, s.HandleCreateDomain, http.MethodPost, "/api/domains", `{"name":"prod.example.com"}`, "", "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create domain = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := s.dnsZones.Get(t.Context(), "prod.example.com"); err != nil {
		t.Fatalf("zone was not created with the domain: %v", err)
	}
	rec = doDNS(t, s.HandleCreateDNSRecord, http.MethodPost, "/api/dns/records",
		`{"domain":"prod.example.com","name":"www","type":"A","value":"10.0.0.1"}`, "", "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create record = %d: %s", rec.Code, rec.Body.String())
	}
	if err := s.networkPools.Upsert(t.Context(), model.NetworkPool{ID: "p1", Name: "prod", Domain: "prod.example.com", CIDR: "10.0.0.0/24"}); err != nil {
		t.Fatal(err)
	}

	rec = doDNS(t, s.HandleDeleteDomain, http.MethodDelete, "/api/domains/prod.example.com", "", "domain", "prod.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete domain = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := s.dnsZones.Get(t.Context(), "prod.example.com"); err == nil {
		t.Error("zone still present after domain delete")
	}
	if records, err := s.dnsRecords.List(t.Context()); err != nil || len(records) != 0 {
		t.Errorf("records after domain delete = %+v, %v", records, err)
	}
	if pools, err := s.networkPools.List(t.Context()); err != nil || len(pools) != 0 {
		t.Errorf("pools after domain delete = %+v, %v", pools, err)
	}
}

func TestDNSZoneData(t *testing.T) {
	s, clusters := newDNSTestServer(t)
	s.SetNetworkSettings(true, true)
	clusters.records["c1"] = model.ClusterRecord{
		ID: "c1", Name: "prod-1",
		Config: model.ClusterConfig{
			ClusterDomain: "prod.example.com",
			Provision:     model.ClusterProvisionConfig{ControlVIP: "10.0.0.10"},
		},
		Nodes: []model.Node{{Name: "prod-1-cp-01", IP: "10.0.0.11"}},
	}
	if _, err := s.ensureDNSZone(t.Context(), "prod.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.networkPools.Upsert(t.Context(), model.NetworkPool{ID: "p1", Name: "prod", CIDR: "10.0.0.0/24"}); err != nil {
		t.Fatal(err)
	}

	data, err := s.DNSZoneData(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byDomain := map[string]int{}
	for _, zd := range data {
		byDomain[zd.Zone.Domain] = len(zd.Entries)
	}
	if byDomain["prod.example.com"] == 0 {
		t.Fatalf("forward zone missing: %+v", byDomain)
	}
	if byDomain["0.0.10.in-addr.arpa"] != 3 { // NS + VIP PTR + node PTR
		t.Fatalf("reverse zone entries = %d, want 3 (%+v)", byDomain["0.0.10.in-addr.arpa"], byDomain)
	}

	// A cluster domain without a stored zone still resolves (in-memory).
	clusters.records["c2"] = model.ClusterRecord{
		ID: "c2", Name: "other",
		Config: model.ClusterConfig{ClusterDomain: "other.example.com"},
	}
	data, err = s.DNSZoneData(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, zd := range data {
		if zd.Zone.Domain == "other.example.com" && zd.Zone.Serial != 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("cluster domain zone not synthesized: %+v", data)
	}
}

func TestDNSRuntimeStartStop(t *testing.T) {
	s, _ := newDNSTestServer(t)
	if _, err := s.ensureDNSZone(t.Context(), "prod.example.com"); err != nil {
		t.Fatal(err)
	}

	// Off by default in the literal server.
	if _, running := s.DNSStatus(); running {
		t.Fatal("listener already running")
	}

	if err := s.StartDNS("127.0.0.1:0", nil, []string{"127.0.0.1/32"}, nil); err != nil {
		t.Fatal(err)
	}
	addr, running := s.DNSStatus()
	if !running || addr == "" {
		t.Fatalf("status = %q, %v", addr, running)
	}

	// The live listener answers the stored zone.
	c := &mdns.Client{Timeout: 3 * time.Second}
	m := new(mdns.Msg)
	m.SetQuestion("prod.example.com.", mdns.TypeSOA)
	resp, _, err := c.Exchange(m, addr)
	if err != nil {
		t.Fatalf("query live listener: %v", err)
	}
	if len(resp.Answer) != 1 || resp.Answer[0].Header().Rrtype != mdns.TypeSOA {
		t.Fatalf("SOA answer = %v", resp.Answer)
	}

	// Start with the same address is a no-op; stop turns it off but the
	// counters survive.
	if err := s.StartDNS("127.0.0.1:0", nil, nil, nil); err != nil {
		t.Fatalf("no-op restart: %v", err)
	}
	s.StopDNS()
	if _, running := s.DNSStatus(); running {
		t.Fatal("listener still running after stop")
	}
	if st := s.DNSStats(); st.Queries == 0 {
		t.Error("query counters were lost on stop")
	}
}

func TestDomainDetailNetworksAndZones(t *testing.T) {
	s, clusters := newDNSTestServer(t)
	domains, err := stores.NewJSONDomainStore(filepath.Join(t.TempDir(), "domains.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.domains = domains
	if err := domains.Upsert(t.Context(), model.Domain{Name: "prod.example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, pool := range []model.NetworkPool{
		{ID: "p1", Name: "prod", Domain: "prod.example.com", CIDR: "10.0.0.0/24"},
		{ID: "p2", Name: "global", CIDR: "192.168.0.0/24"},
		{ID: "p3", Name: "other", Domain: "other.example.com", CIDR: "172.16.0.0/24"},
	} {
		if err := s.networkPools.Upsert(t.Context(), pool); err != nil {
			t.Fatal(err)
		}
	}
	clusters.records["c1"] = model.ClusterRecord{
		ID: "c1", Name: "prod-1",
		Config: model.ClusterConfig{ClusterDomain: "prod.example.com", Provision: model.ClusterProvisionConfig{ControlVIP: "10.0.0.10"}},
	}
	if _, err := s.ensureDNSZone(t.Context(), "prod.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.dnsRecords.Upsert(t.Context(), model.DNSRecord{ID: "r1", Domain: "prod.example.com", Name: "www", Type: "A", Value: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/domains/prod.example.com", nil)
	req.SetPathValue("domain", "prod.example.com")
	rec := httptest.NewRecorder()
	s.HandleGetDomain(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("domain detail = %d: %s", rec.Code, rec.Body.String())
	}
	var detail domainDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Networks) != 2 {
		t.Fatalf("networks = %+v, want the scoped + global pools", detail.Networks)
	}
	if detail.Networks[0].Name != "global" || !detail.Networks[0].Global {
		t.Errorf("global pool first (sorted): %+v", detail.Networks[0])
	}
	if len(detail.DNSZones) != 1 {
		t.Fatalf("dns zones = %+v", detail.DNSZones)
	}
	zone := detail.DNSZones[0]
	if zone.Domain != "prod.example.com" || zone.Kind != "forward" || zone.Clusters != 1 || zone.ManualRecords != 1 || zone.Serial == 0 {
		t.Errorf("zone = %+v", zone)
	}

	// With PTR records enabled the pools add their reverse zones.
	s.SetNetworkSettings(true, true)
	req = httptest.NewRequest(http.MethodGet, "/api/domains/prod.example.com", nil)
	req.SetPathValue("domain", "prod.example.com")
	rec = httptest.NewRecorder()
	s.HandleGetDomain(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("domain detail with PTR = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, z := range detail.DNSZones {
		kinds[z.Domain] = z.Kind
	}
	if len(detail.DNSZones) != 3 || kinds["prod.example.com"] != "forward" ||
		kinds["0.0.10.in-addr.arpa"] != "reverse" || kinds["0.168.192.in-addr.arpa"] != "reverse" {
		t.Fatalf("dns zones with PTR = %+v", detail.DNSZones)
	}
}

func TestReverseZoneRecordTypes(t *testing.T) {
	s, _ := newDNSTestServer(t)
	if _, err := s.ensureDNSZone(t.Context(), "0.10.10.in-addr.arpa"); err != nil {
		t.Fatal(err)
	}
	rec := doDNS(t, s.HandleCreateDNSRecord, http.MethodPost, "/api/dns/records",
		`{"domain":"0.10.10.in-addr.arpa","name":"5","type":"PTR","value":"prod-1.prod.example.com"}`, "", "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("PTR create = %d: %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{
		`{"domain":"0.10.10.in-addr.arpa","name":"5","type":"A","value":"10.0.0.5"}`,
		`{"domain":"0.10.10.in-addr.arpa","name":"5","type":"TXT","value":"heritage=external-dns"}`,
		`{"domain":"0.10.10.in-addr.arpa","name":"5","type":"MX","value":"mail.prod.example.com","priority":10}`,
	} {
		rec := doDNS(t, s.HandleCreateDNSRecord, http.MethodPost, "/api/dns/records", bad, "", "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("create %s in reverse zone = %d, want 400", bad, rec.Code)
		}
	}
	// The rendered zone holds only SOA/NS/PTR/CNAME.
	z := doDNS(t, s.HandleGetDNSZone, http.MethodGet, "/api/dns/zones/0.10.10.in-addr.arpa", "", "domain", "0.10.10.in-addr.arpa")
	if z.Code != http.StatusOK {
		t.Fatalf("zone = %d: %s", z.Code, z.Body.String())
	}
	var detail dnsZoneDetail
	if err := json.Unmarshal(z.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	for _, e := range detail.Entries {
		switch e.Type {
		case "SOA", "NS", "PTR", "CNAME":
		default:
			t.Errorf("unexpected %s entry in reverse zone: %+v", e.Type, e)
		}
	}
}

func TestUpdateClusterDNS(t *testing.T) {
	s, clusters := newDNSTestServer(t)
	clusters.records["c1"] = model.ClusterRecord{
		ID: "c1", Name: "ext", Platform: "external", Domain: "external",
		Config: model.ClusterConfig{ClusterName: "ext", ClusterDomain: "external"},
	}
	req := httptest.NewRequest(http.MethodPut, "/api/clusters/c1/dns", strings.NewReader(`{"domain":"prod.example.com","ingressAddress":"10.0.0.10"}`))
	req.SetPathValue("id", "c1")
	rec := httptest.NewRecorder()
	s.HandleUpdateClusterDNS(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update dns = %d: %s", rec.Code, rec.Body.String())
	}
	stored := clusters.records["c1"]
	if stored.Config.ClusterDomain != "prod.example.com" || stored.Domain != "prod.example.com" || stored.Config.IngressAddress != "10.0.0.10" {
		t.Fatalf("stored = %+v", stored)
	}
	if _, err := s.dnsZones.Get(t.Context(), "prod.example.com"); err != nil {
		t.Fatalf("zone not ensured: %v", err)
	}

	for name, body := range map[string]string{
		"invalid domain":  `{"domain":"not a domain"}`,
		"invalid ingress": `{"domain":"prod.example.com","ingressAddress":"nope"}`,
	} {
		req = httptest.NewRequest(http.MethodPut, "/api/clusters/c1/dns", strings.NewReader(body))
		req.SetPathValue("id", "c1")
		rec = httptest.NewRecorder()
		s.HandleUpdateClusterDNS(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, rec.Code)
		}
	}
}

func TestIngressRelayResolution(t *testing.T) {
	s, clusters := newDNSTestServer(t)
	if _, err := s.ensureDNSZone(t.Context(), "prod.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ingressBackend(t.Context(), "nope.example.org"); err == nil {
		t.Error("host outside the managed zones must fail")
	}
	clusters.records["c1"] = model.ClusterRecord{ID: "c1", Name: "a", Kubeconfig: "x", Config: model.ClusterConfig{ClusterDomain: "prod.example.com"}}
	clusters.records["c2"] = model.ClusterRecord{ID: "c2", Name: "b", Kubeconfig: "y", Config: model.ClusterConfig{ClusterDomain: "prod.example.com"}}
	if _, _, err := s.ingressBackend(t.Context(), "app.prod.example.com"); err == nil || !strings.Contains(err.Error(), "clusters own") {
		t.Errorf("ambiguous zone error = %v", err)
	}
	// A record attribution resolves the owner even with several clusters.
	if err := s.dnsRecords.Upsert(t.Context(), model.DNSRecord{ID: "r1", Domain: "prod.example.com", Name: "app", Type: "A", Value: "10.0.0.1", ClusterID: "app:a"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ingressBackend(t.Context(), "app.prod.example.com"); err == nil {
		t.Error("expected the port-forward to fail for the fake kubeconfig")
	}
}

func TestDNSHandlersWithoutStores(t *testing.T) {
	s := &Server{}
	for name, h := range map[string]http.HandlerFunc{
		"zones":   s.HandleListDNSZones,
		"records": s.HandleListDNSRecords,
	} {
		rec := doDNS(t, h, http.MethodGet, "/api/dns/", "", "", "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", name, rec.Code)
		}
	}
}
