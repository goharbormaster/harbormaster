# backend

`github.com/goharbormaster/harbormaster/internal/backend`

HTTP server assembly and cross-cutting endpoints. `NewServer` wires the entity stores, auth service, handlers, barrelman manager, Quartermaster, embedded DNS / ingress relay and background loops (autoscaler, vulnerability auto-scans, Bilge auto cleanup, metric-history sampler, update checks) into one `http.Server`; it also seeds builtin app bundles into the data directory. Owns the route table with per-route permissions, the settings API (`GET|PUT /api/settings` with validation, live-apply of supported sections, and a settings-change audit event), OpenAPI/Swagger generation from the route table, the authenticated Prometheus exporter at `GET /metrics`, theme family discovery (built-ins plus runtime `<data-dir>/themes/` folders), embedded-docs endpoints, the jobs audit export (`GET /api/jobs/export`, JSONL audit log), and the web-console execution endpoint (allowlisted CLI child with hardened environment).

## Exported API

**Types:** `Server`

**Functions:** `IdentityFromContext`, `NewServer`

**Methods:** `Write`, `WriteHeader`, `Close`, `SetShutdownFunc`, `WrapLogger`, `Handler`, `DNSStats`, `SetDNSStats`, `StartDNS`, `StartIngressRelay`

## Notes

- Login sessions persist in the entity store (or Redis); running jobs are in-memory by design (single active instance). Metric-history samples and Quartermaster system records live in the shared store.
- The route table drives OpenAPI generation — new routes appear in the spec automatically; query parameters are hand-enumerated in `openapi.go`.
