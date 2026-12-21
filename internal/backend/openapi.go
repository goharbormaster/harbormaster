package backend

import (
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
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
			"parameters":  operationParameters(rt, path),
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
		if body, required, ok := operationRequestBody(rt); ok {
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
// operationParameters renders one route's path parameters plus its
// documented query parameters (declared on the route entry).
func operationParameters(rt route, path string) []map[string]any {
	params := extractPathParams(path)
	for _, q := range rt.query {
		params = append(params, queryParam(q.name, q.typ, q.required))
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
// operationRequestBody returns the requestBody content map and whether
// a body is required, from the body spec declared on the route entry.
// Typed specs are reflected from the Go request type; explicit schemas
// are used as written (multipart uploads included).
func operationRequestBody(rt route) (map[string]any, bool, bool) {
	b := rt.body
	if b == nil {
		return nil, false, false
	}
	if b.typ != nil {
		return typeBody(reflect.TypeOf(b.typ), b.required)
	}
	ct := b.contentType
	if ct == "" {
		ct = "application/json"
	}
	return map[string]any{ct: map[string]any{"schema": b.schema}}, b.required, true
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
