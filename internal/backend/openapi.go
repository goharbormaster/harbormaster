package backend

import (
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/backend/handlers"
	"github.com/goharbormaster/harbormaster/internal/settings"
)

// OpenAPI spec generation over the route table (see routes.go).
// Beyond the skeleton (paths + path params), operations carry
// query parameters, request-body JSON schemas (reflected from
// the handlers' request types where exported, hand-described
// where unexported), standard error responses, security
// requirements, and the route's RBAC permission as an extension.

var pathParamRegex = regexp.MustCompile(`\{([^}]+)\}`)

// buildOpenAPISpec renders the served /swagger/doc.json.
func (s *Server) buildOpenAPISpec(title, version string, routes []route) []byte {
	paths := make(map[string]map[string]any)

	for _, rt := range routes {
		method, path, ok := parseRoutePattern(rt.pattern)
		if !ok {
			continue
		}

		if paths[path] == nil {
			paths[path] = make(map[string]any)
		}

		op := map[string]any{
			"summary":     rt.pattern,
			"operationId": operationID(method, path),
			"parameters":  operationParameters(method, path),
			"responses":   operationResponses(method, path, rt),
		}
		if tag := extractRouteTag(path); tag != "" {
			op["tags"] = []string{tag}
		}
		if rt.permission != "" {
			op["x-permission"] = string(rt.permission)
		}
		if !rt.public {
			op["security"] = []map[string][]string{
				{"cookieAuth": []string{}},
				{"bearerAuth": []string{}},
			}
		}
		if body, required, ok := operationRequestBody(method, path); ok {
			op["requestBody"] = map[string]any{
				"required": required,
				"content":  body,
			}
		}

		paths[path][method] = op
	}

	spec := map[string]any{
		"openapi": "3.0.0",
		"info": map[string]string{
			"title":       title,
			"version":     version,
			"description": "HarborMaster REST API. Authenticate with the hm_session cookie (Web UI login) or a bearer token (HARBORMASTER_TOKEN / personal API tokens).",
		},
		"paths": paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"cookieAuth": map[string]any{
					"type":        "apiKey",
					"in":          "cookie",
					"name":        sessionCookieName,
					"description": "Web UI session cookie (set by POST /api/auth/login or OIDC callback).",
				},
				"bearerAuth": map[string]any{
					"type":        "http",
					"scheme":      "bearer",
					"description": "API token (HARBORMASTER_TOKEN) or a personal API token.",
				},
			},
		},
	}

	specBytes, err := json.Marshal(spec)
	if err != nil {
		return []byte(`{"openapi":"3.0.0","paths":{}}`)
	}
	return specBytes
}

func parseRoutePattern(pattern string) (method, path string, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(pattern), " ", 2)
	if len(parts) != 2 {
		return "", "", false
	}

	method = strings.ToLower(strings.TrimSpace(parts[0]))
	path = strings.TrimSpace(parts[1])
	path = strings.ReplaceAll(path, "...}", "}")

	return method, path, true
}

func extractPathParams(path string) []map[string]any {
	matches := pathParamRegex.FindAllStringSubmatch(path, -1)
	if len(matches) == 0 {
		return nil
	}

	params := make([]map[string]any, 0, len(matches))
	for _, match := range matches {
		params = append(params, map[string]any{
			"name":     match[1],
			"in":       "path",
			"required": true,
			"schema":   map[string]string{"type": "string"},
		})
	}
	return params
}

func extractRouteTag(path string) string {
	trimmed := strings.TrimPrefix(path, "/api/")
	trimmed = strings.TrimPrefix(trimmed, "/")
	if trimmed == "" {
		return ""
	}
	seg, _, _ := strings.Cut(trimmed, "/")
	if strings.HasPrefix(seg, "{") {
		return ""
	}
	return seg
}

func operationID(method, path string) string {
	var b strings.Builder
	b.WriteString(method)
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, "{") {
			b.WriteString("By")
			seg = strings.Trim(seg, "{}")
		}
		for _, part := range strings.Split(seg, "-") {
			if part == "" {
				continue
			}
			b.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return b.String()
}

func operationResponses(method, path string, rt route) map[string]any {
	resp := map[string]any{
		"200": map[string]any{"description": "OK"},
	}
	if method != "get" {
		resp["400"] = map[string]any{"description": "Bad request (invalid payload or parameters)"}
	}
	if !rt.public {
		resp["401"] = map[string]any{"description": "Authentication required"}
	}
	if rt.permission != "" {
		resp["403"] = map[string]any{"description": "Missing permission: " + string(rt.permission)}
	}
	if strings.Contains(path, "{") {
		resp["404"] = map[string]any{"description": "Not found"}
	}
	if method == "post" || method == "put" || method == "delete" {
		resp["409"] = map[string]any{"description": "Conflict (e.g. another job already running on the cluster)"}
	}
	return resp
}

func queryParam(name, typ string, required bool) map[string]any {
	return map[string]any{
		"name":     name,
		"in":       "query",
		"required": required,
		"schema":   map[string]string{"type": typ},
	}
}

// operationParameters returns path params plus the route's known
// query parameters (from the handlers' actual query parsing).
func operationParameters(method, path string) []map[string]any {
	params := extractPathParams(path)

	dynamic := []map[string]any{
		queryParam("group", "string", true),
		queryParam("version", "string", true),
		queryParam("resource", "string", true),
		queryParam("namespace", "string", false),
		queryParam("namespaced", "boolean", false),
	}
	switch {
	case method == "delete" && path == "/api/clusters/{id}/resources":
		params = append(params, dynamic...)
		params = append(params, queryParam("object", "string", true))
	case path == "/api/clusters/{id}/resources":
		params = append(params, dynamic...)
	case path == "/api/clusters/{id}/resources/all":
		params = append(params, queryParam("namespace", "string", false))
	case path == "/api/clusters/{id}/logs":
		params = append(params, dynamic...)
		params = append(params,
			queryParam("object", "string", true),
			queryParam("pod", "string", false),
			queryParam("container", "string", false),
			queryParam("tail", "integer", false),
		)
	case path == "/api/clusters/{id}/pods/{namespace}/{pod}/logs":
		params = append(params,
			queryParam("container", "string", false),
			queryParam("tail", "integer", false),
		)
	case path == "/api/jobs":
		params = append(params,
			queryParam("cluster", "string", false),
			queryParam("user", "string", false),
			queryParam("state", "string", false),
			queryParam("sort", "string", false),
			queryParam("dir", "string", false),
			queryParam("limit", "integer", false),
			queryParam("offset", "integer", false),
			queryParam("from", "string", false),
			queryParam("to", "string", false),
		)
	case path == "/api/jobs/export":
		params = append(params,
			queryParam("format", "string", false),
			queryParam("cluster", "string", false),
			queryParam("user", "string", false),
			queryParam("state", "string", false),
			queryParam("sort", "string", false),
			queryParam("dir", "string", false),
			queryParam("from", "string", false),
			queryParam("to", "string", false),
		)
	case path == "/auth/callback" || path == "/api/auth/oidc/broker/callback":
		params = append(params,
			queryParam("code", "string", true),
			queryParam("state", "string", true),
		)
	}
	return params
}

func jsonBody(schema map[string]any, required bool) (map[string]any, bool, bool) {
	return map[string]any{
		"application/json": map[string]any{"schema": schema},
	}, required, true
}

func typeBody(t reflect.Type, required bool) (map[string]any, bool, bool) {
	return jsonBody(jsonSchemaForType(t), required)
}

func objSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func strProp() map[string]any    { return map[string]any{"type": "string"} }
func intProp() map[string]any    { return map[string]any{"type": "integer"} }
func boolProp() map[string]any   { return map[string]any{"type": "boolean"} }
func binaryProp() map[string]any { return map[string]any{"type": "string", "format": "binary"} }

// operationRequestBody returns the requestBody content map and
// whether a body is required, for routes that accept one.
// Schemas are reflected from the handlers' request types where
// exported; small unexported request structs are described
// literally (kept in sync by swagger_test.go spot checks).
func operationRequestBody(method, path string) (map[string]any, bool, bool) {
	key := strings.ToUpper(method) + " " + path

	switch key {
	case "POST /api/apps/install":
		return typeBody(reflect.TypeOf(apps.InstallRequest{}), true)
	case "POST /api/clusters/{id}/apps/uninstall":
		return typeBody(reflect.TypeOf(apps.UninstallRequest{}), true)
	case "POST /api/clusters", "POST /api/deploy":
		return typeBody(reflect.TypeOf(api.DeployRequest{}), true)
	case "POST /api/clusters/import":
		return typeBody(reflect.TypeOf(handlers.ImportClusterRequest{}), true)
	case "PUT /api/clusters/{id}/settings":
		return typeBody(reflect.TypeOf(handlers.UpdateClusterSettingsRequest{}), true)
	case "POST /api/clusters/{id}/nodes":
		return typeBody(reflect.TypeOf(handlers.AddNodeRequest{}), true)
	case "PUT /api/settings":
		return typeBody(reflect.TypeOf(settings.Settings{}), true)
	case "POST /api/auth/login":
		return typeBody(reflect.TypeOf(loginRequest{}), true)
	case "POST /api/users", "PUT /api/users/{id}":
		return typeBody(reflect.TypeOf(userRequest{}), true)
	case "POST /api/groups", "PUT /api/groups/{name}":
		return typeBody(reflect.TypeOf(groupRequest{}), true)
	case "POST /api/clusters/{id}/nodes/bulk-delete":
		return jsonBody(objSchema(map[string]any{
			"nodes": map[string]any{"type": "array", "items": strProp()},
		}, "nodes"), true)
	case "POST /api/clusters/{id}/updates/app":
		return jsonBody(objSchema(map[string]any{
			"appId": strProp(), "release": strProp(), "namespace": strProp(),
		}, "appId"), true)
	case "POST /api/clusters/{id}/updates/kubernetes":
		return jsonBody(objSchema(map[string]any{
			"targetVersion": strProp(),
		}, "targetVersion"), true)
	case "POST /api/clusters/{id}/updates/pluto-scan":
		return jsonBody(objSchema(map[string]any{
			"targetVersion": strProp(),
		}, "targetVersion"), true)
	case "POST /api/clusters/{id}/vulnerabilities/auto-scan":
		return jsonBody(objSchema(map[string]any{
			"intervalMinutes": intProp(),
		}, "intervalMinutes"), true)
	case "POST /api/clusters/{id}/deploy":
		return jsonBody(objSchema(map[string]any{
			"force": boolProp(),
		}), false)
	case "POST /api/domains":
		return jsonBody(objSchema(map[string]any{
			"name": strProp(), "description": strProp(),
			"users":       map[string]any{"type": "array", "items": strProp()},
			"groups":      map[string]any{"type": "array", "items": strProp()},
			"localGroups": map[string]any{"type": "array", "items": strProp()},
		}, "name"), true)
	case "PUT /api/domains/{domain}":
		return typeBody(reflect.TypeOf(handlers.UpdateDomainRequest{}), true)
	case "POST /api/baremetal-hosts":
		return jsonBody(objSchema(map[string]any{
			"hostname": strProp(), "address": strProp(), "sshUser": strProp(),
			"sshPassword": strProp(), "sshKey": strProp(),
			"labels": map[string]any{"type": "object", "additionalProperties": strProp()},
			"notes":  strProp(),
		}, "hostname", "address"), true)
	case "PUT /api/baremetal-hosts/{id}":
		return jsonBody(objSchema(map[string]any{
			"state": strProp(), "address": strProp(), "sshUser": strProp(),
			"sshPassword": strProp(), "sshKey": strProp(),
			"labels": map[string]any{"type": "object", "additionalProperties": strProp()},
			"notes":  strProp(),
		}), true)
	case "POST /api/clusters/oidc/connect":
		return jsonBody(objSchema(map[string]any{
			"name": strProp(), "server": strProp(), "issuer": strProp(),
			"clientId": strProp(), "domain": strProp(),
			"certificateAuthorityData": strProp(), "insecureSkipTlsVerify": boolProp(),
		}, "name", "issuer"), true)
	case "POST /api/clusters/{id}/webhook-kubeconfig":
		return jsonBody(objSchema(map[string]any{
			"server": strProp(),
		}), false)
	case "PUT /api/clusters/{id}/resources":
		// Raw manifest object (free-form).
		return jsonBody(map[string]any{"type": "object", "additionalProperties": true}, true)
	case "POST /api/apps/upload":
		return map[string]any{
			"multipart/form-data": map[string]any{"schema": objSchema(map[string]any{
				"file": binaryProp(), "name": strProp(),
				"readme": binaryProp(), "icon": binaryProp(),
			}, "file")},
		}, true, true
	case "POST /api/drydocks":
		return map[string]any{
			"multipart/form-data": map[string]any{"schema": objSchema(map[string]any{
				"binary": binaryProp(), "name": strProp(),
			}, "binary")},
		}, true, true
	}
	return nil, false, false
}

var timeType = reflect.TypeOf(time.Time{})

// jsonSchemaForType renders a JSON Schema for a Go type from its
// json tags (embedded structs flatten; fields without omitempty
// are required; time.Time is date-time; []byte is a byte string;
// maps/any/interface are free-form objects).
func jsonSchemaForType(t reflect.Type) map[string]any {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return map[string]any{}
	}
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}
	}

	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "format": "byte"}
		}
		return map[string]any{"type": "array", "items": jsonSchemaForType(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": jsonSchemaForType(t.Elem())}
	case reflect.Struct:
		props := make(map[string]any)
		var required []string
		addFields(t, props, &required)
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			sort.Strings(required)
			schema["required"] = required
		}
		return schema
	default:
		return map[string]any{}
	}
}

func addFields(t reflect.Type, props map[string]any, required *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" { // unexported
			continue
		}
		tag := f.Tag.Get("json")
		name, opts := "", ""
		if tag != "" {
			name, opts, _ = strings.Cut(tag, ",")
		}
		if name == "-" {
			continue
		}
		// Embedded struct without a json name flattens (inline).
		if f.Anonymous && name == "" {
			et := f.Type
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct && et != timeType {
				addFields(et, props, required)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		props[name] = jsonSchemaForType(f.Type)
		if !strings.Contains(opts, "omitempty") {
			*required = append(*required, name)
		}
	}
}
