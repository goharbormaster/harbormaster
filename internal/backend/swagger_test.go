package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// The Swagger UI bootstrap is an inline <script> in the served
// index page; the /swagger CSP must allow it or the UI stays
// blank. The strict app CSP (all other paths) must not.
func TestSecurityHeadersSwaggerInlineScript(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Errorf("swagger CSP missing inline-script allowance: %s", csp)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/apps", nil))
	csp = rec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "'unsafe-inline'") && strings.Contains(csp, "script-src") {
		// style-src legitimately carries 'unsafe-inline'; script-src must not.
		scriptDir := csp[strings.Index(csp, "script-src"):]
		if semi := strings.Index(scriptDir, ";"); semi >= 0 {
			scriptDir = scriptDir[:semi]
		}
		if strings.Contains(scriptDir, "'unsafe-inline'") {
			t.Errorf("app CSP must not allow inline scripts: %s", csp)
		}
	}
}

func dig(t *testing.T, m map[string]any, keys ...string) any {
	t.Helper()
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("dig %v: not an object at %q (got %T)", keys, k, cur)
		}
		cur = mm[k]
	}
	return cur
}

func TestOpenAPISpecEnrichment(t *testing.T) {
	s := &Server{}
	routes := []route{
		{pattern: "POST /api/apps/install", permission: auth.PermAppsInstall, body: jsonBodyOf(apps.InstallRequest{})},
		{pattern: "GET /api/clusters/{id}/resources", permission: auth.PermResourcesRead, query: dynamicResourceQuery},
		{pattern: "GET /api/jobs", permission: auth.PermJobsRead, query: []querySpec{{"domain", "string", false}}},
		{pattern: "POST /api/blueprints", permission: auth.PermBlueprintsWrite, body: jsonBodyOf(model.ClusterBlueprint{})},
		{pattern: "POST /api/auth/login", public: true, body: jsonBodyOf(loginRequest{})},
	}
	var spec map[string]any
	if err := json.Unmarshal(s.buildOpenAPISpec("t", "1", routes), &spec); err != nil {
		t.Fatal(err)
	}

	// Security schemes exist; cookie scheme names the session cookie.
	cookie := dig(t, spec, "components", "securitySchemes", "cookieAuth").(map[string]any)
	if cookie["name"] != sessionCookieName {
		t.Errorf("cookieAuth name = %v, want %s", cookie["name"], sessionCookieName)
	}

	paths := spec["paths"].(map[string]any)
	install := dig(t, paths, "/api/apps/install", "post").(map[string]any)

	// Reflected request-body schema (apps.InstallRequest fields).
	props := dig(t, install, "requestBody", "content", "application/json", "schema", "properties").(map[string]any)
	for _, want := range []string{"appId", "cluster", "valuesYaml", "fields"} {
		if _, ok := props[want]; !ok {
			t.Errorf("install schema missing %q (have %v)", want, props)
		}
	}
	// Protected operation: security + x-permission + error responses.
	if _, ok := install["security"]; !ok {
		t.Error("protected op missing security requirement")
	}
	if install["x-permission"] != "apps:install" {
		t.Errorf("x-permission = %v", install["x-permission"])
	}
	resps := install["responses"].(map[string]any)
	for _, code := range []string{"400", "401", "403", "409"} {
		if _, ok := resps[code]; !ok {
			t.Errorf("install responses missing %s", code)
		}
	}
	if install["operationId"] == "" {
		t.Error("operationId missing")
	}

	// Resources listing: dynamic query params present.
	resOp := dig(t, paths, "/api/clusters/{id}/resources", "get").(map[string]any)
	paramNames := map[string]bool{}
	for _, p := range resOp["parameters"].([]any) {
		paramNames[p.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"id", "group", "version", "resource", "namespace", "namespaced"} {
		if !paramNames[want] {
			t.Errorf("resources params missing %q (have %v)", want, paramNames)
		}
	}

	// Jobs listing documents the domain filter alongside the others.
	jobsOp := dig(t, paths, "/api/jobs", "get").(map[string]any)
	jobsParams := map[string]bool{}
	for _, p := range jobsOp["parameters"].([]any) {
		jobsParams[p.(map[string]any)["name"].(string)] = true
	}
	if !jobsParams["domain"] {
		t.Errorf("jobs params missing domain (have %v)", jobsParams)
	}

	// Blueprint create/update bodies are reflected from model.ClusterBlueprint.
	bpOp := dig(t, paths, "/api/blueprints", "post").(map[string]any)
	bpProps := dig(t, bpOp, "requestBody", "content", "application/json", "schema", "properties").(map[string]any)
	for _, want := range []string{"name", "cluster", "platform"} {
		if _, ok := bpProps[want]; !ok {
			t.Errorf("blueprint schema missing %q (have %v)", want, bpProps)
		}
	}

	// Public login: no security requirement, no 401 response.
	login := dig(t, paths, "/api/auth/login", "post").(map[string]any)
	if _, ok := login["security"]; ok {
		t.Error("public op must not carry security requirement")
	}
	if _, ok := login["responses"].(map[string]any)["401"]; ok {
		t.Error("public op must not list 401")
	}
	// But its body schema is still reflected (loginRequest).
	loginProps := dig(t, login, "requestBody", "content", "application/json", "schema", "properties").(map[string]any)
	if _, ok := loginProps["password"]; !ok {
		t.Errorf("login schema missing password: %v", loginProps)
	}
}
