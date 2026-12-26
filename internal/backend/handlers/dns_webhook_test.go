package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

const testExternalDNSToken = "s3cret-token"

func newExternalDNSTestServer(t *testing.T) *Server {
	t.Helper()
	s, _ := newDNSTestServer(t)
	s.SetExternalDNSToken(testExternalDNSToken)
	if _, err := s.ensureDNSZone(t.Context(), "prod.example.com"); err != nil {
		t.Fatal(err)
	}
	return s
}

func externalDNSRequest(t *testing.T, h http.HandlerFunc, method, token, accept, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/webhook/externaldns/"+token, strings.NewReader(body))
	req.SetPathValue("token", token)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestExternalDNSNegotiate(t *testing.T) {
	s := newExternalDNSTestServer(t)
	rec := externalDNSRequest(t, s.HandleExternalDNSNegotiate, http.MethodGet, testExternalDNSToken, externalDNSContentType, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("negotiate = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != externalDNSContentType {
		t.Errorf("content-type = %q", ct)
	}
	var zones []string
	if err := json.Unmarshal(rec.Body.Bytes(), &zones); err != nil {
		t.Fatal(err)
	}
	if len(zones) != 1 || zones[0] != "prod.example.com" {
		t.Fatalf("zones = %v", zones)
	}

	// Unsupported Accept -> 406.
	rec = externalDNSRequest(t, s.HandleExternalDNSNegotiate, http.MethodGet, testExternalDNSToken, "text/html", "")
	if rec.Code != http.StatusNotAcceptable {
		t.Fatalf("bad accept = %d, want 406", rec.Code)
	}
}

func TestExternalDNSAuth(t *testing.T) {
	s := newExternalDNSTestServer(t)
	for name, token := range map[string]string{
		"wrong": "nope",
		"empty": "",
	} {
		rec := externalDNSRequest(t, s.HandleExternalDNSNegotiate, http.MethodGet, token, externalDNSContentType, "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s token: status = %d, want 404", name, rec.Code)
		}
	}
	// No configured token disables the endpoint entirely.
	s.SetExternalDNSToken("")
	rec := externalDNSRequest(t, s.HandleExternalDNSNegotiate, http.MethodGet, "", externalDNSContentType, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("disabled: status = %d, want 404", rec.Code)
	}
}

func TestExternalDNSApplyLifecycle(t *testing.T) {
	s := newExternalDNSTestServer(t)

	// A manual record must never be touched by ExternalDNS.
	manual := model.DNSRecord{ID: "manual1", Domain: "prod.example.com", Name: "keep", Type: "A", Value: "10.0.0.5"}
	if err := s.dnsRecords.Upsert(t.Context(), manual); err != nil {
		t.Fatal(err)
	}
	before, _ := s.dnsZones.Get(t.Context(), "prod.example.com")

	body := `{"create":[
		{"dnsName":"api.prod.example.com","targets":["10.0.0.10"],"recordType":"A","recordTTL":120},
		{"dnsName":"api.prod.example.com","targets":["heritage=external-dns"],"recordType":"TXT","recordTTL":120}
	],"updateOld":[],"updateNew":[],"delete":[]}`
	rec := externalDNSRequest(t, s.HandleExternalDNSRecordsApply, http.MethodPost, testExternalDNSToken, externalDNSContentType, body)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("apply create = %d: %s", rec.Code, rec.Body.String())
	}
	after, _ := s.dnsZones.Get(t.Context(), "prod.example.com")
	if after.Serial <= before.Serial {
		t.Errorf("serial = %d, want > %d after apply", after.Serial, before.Serial)
	}

	// GET /records returns only ExternalDNS-owned endpoints, grouped.
	rec = externalDNSRequest(t, s.HandleExternalDNSRecordsList, http.MethodGet, testExternalDNSToken, externalDNSContentType, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	var endpoints []externalDNSEndpoint
	if err := json.Unmarshal(rec.Body.Bytes(), &endpoints); err != nil {
		t.Fatal(err)
	}
	got := map[string]externalDNSEndpoint{}
	for _, ep := range endpoints {
		got[ep.DNSName+" "+ep.RecordType] = ep
	}
	if ep, ok := got["api.prod.example.com A"]; !ok || len(ep.Targets) != 1 || ep.Targets[0] != "10.0.0.10" || ep.RecordTTL != 120 {
		t.Fatalf("A endpoint = %+v", ep)
	}
	if _, ok := got["api.prod.example.com TXT"]; !ok {
		t.Fatalf("TXT endpoint missing: %+v", endpoints)
	}
	if _, ok := got["keep.prod.example.com A"]; ok {
		t.Fatal("manual record leaked into the ExternalDNS view")
	}

	// Update the A target.
	body = `{"create":[],"updateOld":[{"dnsName":"api.prod.example.com","targets":["10.0.0.10"],"recordType":"A"}],"updateNew":[{"dnsName":"api.prod.example.com","targets":["10.0.0.11"],"recordType":"A"}],"delete":[]}`
	rec = externalDNSRequest(t, s.HandleExternalDNSRecordsApply, http.MethodPost, testExternalDNSToken, externalDNSContentType, body)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("apply update = %d: %s", rec.Code, rec.Body.String())
	}
	records, _ := s.dnsRecords.List(t.Context())
	var targets []string
	for _, r := range records {
		if r.Type == "A" && fullRecordName(r) == "api.prod.example.com" && r.ClusterID == externalDNSOwner {
			targets = append(targets, r.Value)
		}
	}
	if len(targets) != 1 || targets[0] != "10.0.0.11" {
		t.Fatalf("A targets after update = %v", targets)
	}

	// Delete removes only ExternalDNS records.
	body = `{"create":[],"updateOld":[],"updateNew":[],"delete":[
		{"dnsName":"api.prod.example.com","targets":["10.0.0.11"],"recordType":"A"},
		{"dnsName":"api.prod.example.com","targets":["heritage=external-dns"],"recordType":"TXT"}
	]}`
	rec = externalDNSRequest(t, s.HandleExternalDNSRecordsApply, http.MethodPost, testExternalDNSToken, externalDNSContentType, body)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("apply delete = %d: %s", rec.Code, rec.Body.String())
	}
	records, _ = s.dnsRecords.List(t.Context())
	if len(records) != 1 || records[0].ID != "manual1" {
		t.Fatalf("records after delete = %+v, want only the manual one", records)
	}
}

func TestExternalDNSApplyUnknownZone(t *testing.T) {
	s := newExternalDNSTestServer(t)
	body := `{"create":[{"dnsName":"api.other.example.com","targets":["10.0.0.10"],"recordType":"A"}],"updateOld":[],"updateNew":[],"delete":[]}`
	rec := externalDNSRequest(t, s.HandleExternalDNSRecordsApply, http.MethodPost, testExternalDNSToken, externalDNSContentType, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown zone = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	records, _ := s.dnsRecords.List(t.Context())
	if len(records) != 0 {
		t.Fatalf("partial apply: %+v", records)
	}
}

func TestExternalDNSAdjustEndpoints(t *testing.T) {
	s := newExternalDNSTestServer(t)
	body := `[{"dnsName":"api.prod.example.com","targets":["10.0.0.10"],"recordType":"A","recordTTL":60}]`
	rec := externalDNSRequest(t, s.HandleExternalDNSAdjustEndpoints, http.MethodPost, testExternalDNSToken, externalDNSContentType, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("adjust = %d: %s", rec.Code, rec.Body.String())
	}
	var endpoints []externalDNSEndpoint
	if err := json.Unmarshal(rec.Body.Bytes(), &endpoints); err != nil {
		t.Fatal(err)
	}
	if len(endpoints) != 1 || endpoints[0].DNSName != "api.prod.example.com" {
		t.Fatalf("endpoints = %+v", endpoints)
	}
}
