# backend

`github.com/goharbormaster/harbormaster/internal/backend`

HTTP server assembly and cross-cutting endpoints. `NewServer` wires the entity stores, auth service, handlers, barrelman manager and background loops (autoscaler, vulnerability auto-scans, update checks) into one `http.Server`. Owns the route table with per-route permissions, the settings API (`GET|PUT /api/settings` with validation, live-apply of supported sections, and a settings-change audit event), OpenAPI/Swagger generation from the route table, the authenticated Prometheus exporter at `GET /metrics`, theme family discovery (built-ins plus runtime `<data-dir>/themes/` folders), embedded-docs endpoints, the jobs audit export (`GET /api/jobs/export`, JSONL audit log), and the web-console execution endpoint (allowlisted CLI child with hardened environment).

## Exported API

**Types:** `Server`

**Functions:** `IdentityFromContext`, `NewServer`

**Methods:** `Write`, `WriteHeader`, `Close`, `SetShutdownFunc`, `WrapLogger`, `Handler`

## Notes

- Sessions and running jobs are in-memory by design (single active instance).
- The route table drives OpenAPI generation — new routes appear in the spec automatically; query parameters are hand-enumerated in `openapi.go`.
