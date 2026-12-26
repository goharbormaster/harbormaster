# Settings & configuration reference

Configuration resolves from these layers (later wins):

1. Built-in defaults
2. Environment variables (`HARBORMASTER_*`)
3. Persisted settings on the selected store (the `settings.json`
   file in the data directory by default, or the `hm_settings` SQL
   table), edited in the Web UI under **Settings** (`settings:read`
   to view, `settings:write` to change; read without write shows a
   read-only form)
4. `harbormaster serve` flags, for the fields that have flags: explicit
   command-line flags are re-applied last and win over everything,
   including persisted settings

At startup, the persisted settings override env values, then explicit
flags override both. At runtime, saving in the UI validates the whole
candidate config
first — a failed validation changes nothing — then persists and
applies it live. A few fields are restart-required, flagged as
`requiresRestart` in the UI/API: listen address (`server.addr`), the
TLS certificate/key paths (`server.tlsCertFile`/`server.tlsKeyFile`) and
store DSN (`storage.storeDSN`). With a SQL store, the startup DSN
(env/`--store` flag) locates the settings table and stays
authoritative for every store — restart with the new
`HARBORMASTER_STORE` value to relocate them.

![Settings → LDAP tab](../assets/screenshots/settings-ldap.png)

## Environment variables

| Variable | Purpose | Default |
|---|---|---|
| `HARBORMASTER_ADDR` | Listen address | `:8080` (plain HTTP) or `:8443` when TLS is configured |
| `HARBORMASTER_TLS_CERT_FILE` | TLS certificate file (PEM) - set with the key file to serve HTTPS; unset serves plain HTTP | - |
| `HARBORMASTER_TLS_KEY_FILE` | TLS private key file (PEM), paired with the certificate | - |
| `HARBORMASTER_DATA_DIR` | Base dir for store, `settings.json`, kubeconfigs, apps, plugins, themes, credentials | `.` |
| `HARBORMASTER_STORE` | Entity store for **all** stores (settings, clusters, tokens, users, groups, jobs, domains, bare-metal hosts, credentials, Quartermaster vault, blueprints, network pools, DNS zones/records, metric samples): file path, `postgres://…`, `mysql://…` (tables are created automatically) | `harbormaster.db` under the data dir |
| `HARBORMASTER_QUARTERMASTER_KEY` | Quartermaster master key (32 bytes, base64 or hex) — **required** (or `--quartermaster-key` / `--quartermaster-key-file` flags, or `HARBORMASTER_QUARTERMASTER_KEY_FILE`); the server refuses to start without a key. Inject it from your secret manager and back it up together with the Quartermaster data. | — (required) |
| `HARBORMASTER_REDIS_URL` | Optional Redis/Valkey URL (`redis://…`, `rediss://…` for TLS) for **login sessions**; also editable in Settings → User Sessions (restart required). Empty = sessions use the entity store | — |
| `HARBORMASTER_SESSION_TTL` | Login-session lifetime (Go duration); also in Settings → User Sessions (applies to new sessions) | `12h` |
| `HARBORMASTER_REDIS_KEY_PREFIX` | Key prefix for session keys in a shared Redis | `hm:session:` |
| `HARBORMASTER_REDIS_PING_TIMEOUT` | Startup Redis connectivity check timeout | `5s` |
| `HARBORMASTER_STORE_SQL_MAX_OPEN_CONNS` / `_MAX_IDLE_CONNS` | SQL pool sizing (one shared pool for all SQL entity stores) | `15` / `5` |
| `HARBORMASTER_JOBS_RETENTION_DAYS` | Job-history retention in days (older records pruned; also in Settings → Server & Logging); `0` = unlimited | `30` |
| `HARBORMASTER_METRICS_HISTORY_DAYS` | Stored metric-history retention in days (also in Settings → Server & Logging as *Monitoring history*; `0` = disabled, capped at `90`) | `7` |
| `HARBORMASTER_STORE_SQL_CONN_MAX_LIFETIME` / `_PING_TIMEOUT` / `_QUERY_TIMEOUT` | SQL connection max lifetime / startup ping / per-query timeouts (Go durations) | `30m` / `10s` / `15s` |
| `HARBORMASTER_LOG_LEVEL` | `debug\|info\|warn\|error` | `info` |
| `HARBORMASTER_TOKEN` | Bearer token for API/CLI (group: `HARBORMASTER_TOKEN_GROUP`) | — |
| `HARBORMASTER_AUTH_USERNAME` / `_PASSWORD` | Local Web UI login (env-only, never persisted) | — |
| `HARBORMASTER_AUTH_EMAIL` | Email alias for the local login identifier | — |
| `HARBORMASTER_OIDC_ISSUER_URL` / `_CLIENT_ID` / `_CLIENT_SECRET` | External OIDC (discovery-based) | — |
| `HARBORMASTER_OIDC_REDIRECT_URL` / `_SCOPES` / `_GROUPS_CLAIM` / `_USERNAME_CLAIM` / `_PROMPT` / `_REQUIRE_MAPPED_ROLE` | OIDC tuning | derived redirect, `openid profile email`, `groups`, `preferred_username`; prompt unset, require-mapped-group `false` |
| `HARBORMASTER_LDAP_URL` | `ldap://`/`ldaps://` URL(s), comma-separated failover | — |
| `HARBORMASTER_LDAP_BASE_DN` | User search base | — |
| `HARBORMASTER_LDAP_BIND_DN` / `_BIND_PASSWORD` | Optional service account for searches | anonymous |
| `HARBORMASTER_LDAP_USER_FILTER` | Template; `%s` = escaped identifier (username/email) | `(\|(uid=%s)(mail=%s)(sAMAccountName=%s))` |
| `HARBORMASTER_LDAP_USERNAME_ATTR` / `_EMAIL_ATTR` / `_GROUP_ATTR` | Entry attributes for username/email/groups | `uid` / `mail` / `memberOf` |
| `HARBORMASTER_LDAP_GROUP_BASE_DN` / `_GROUP_FILTER` / `_GROUP_NAME_ATTR` | Optional group-object search (`%s` = user DN) | disabled / `(member=%s)` when enabled / `cn` |
| `HARBORMASTER_LDAP_USE_STARTTLS` / `_INSECURE_SKIP_VERIFY` / `_REQUIRE_MAPPED_ROLE` | TLS upgrade / skip verify (lab) / deny unmapped | `false` |
| `HARBORMASTER_GROUP_MAPPINGS_JSON` / `HARBORMASTER_ROLES_JSON` | External group → managed group mapping (JSON list of `{"external":"…","local":"…"}` objects using OIDC groups-claim values or LDAP group names) / custom permission-preset JSON. Mapped users inherit the local group's permissions. Group mappings are also editable in Settings → Authentication & Groups | — |
| `HARBORMASTER_DEFAULT_GROUP` / `HARBORMASTER_TOKEN_GROUP` | Fallback group for unmapped OIDC/LDAP users / group granted to the static bearer token (the group must hold `api:access`) | `user` / `admin` |
| `HARBORMASTER_SSH_INSECURE_HOSTKEY` | Server-wide default: skip SSH host-key verification (lab; startup-only; clusters can override per-cluster in Cluster Settings) | `false` |
| `HARBORMASTER_SSH_KNOWN_HOSTS` | `known_hosts` file for SSH host-key verification (TOFU) | `~/.ssh/known_hosts` |
| `HARBORMASTER_UPDATE_CHECK_INTERVAL_MINUTES` | GitHub release-check cadence; only `0` (off), `30`, `60` are valid | `30` |
| `HARBORMASTER_PLUTO_BIN` | Explicit path to the Pluto binary for deprecation scans | — |
| `HARBORMASTER_PLUTO_NO_DOWNLOAD` | Kill-switch: never auto-download Pluto (any value except `0`/`false`/`no` disables) | download allowed |
| `HARBORMASTER_TRIVY_BIN` | Explicit path to the Trivy binary for vulnerability scans | — |
| `HARBORMASTER_TRIVY_NO_DOWNLOAD` | Kill-switch: never auto-download Trivy (any value except `0`/`false`/`no` disables) | download allowed |
| `HARBORMASTER_NODE_AUTOSCALER_ENABLED` / `_SCALE_DOWN_ENABLED` | Global autoscaler defaults for new clusters (experimental; min/max workers are per-cluster only) | `false` |
| `HARBORMASTER_NODE_AUTOSCALER_PENDING_THRESHOLD_MINUTES` / `_COOLDOWN_MINUTES` | Autoscaler fallback thresholds | `2` / `5` |
| `HARBORMASTER_NODE_AUTOSCALER_SCALE_UP_UTIL_PERCENT` / `_SCALE_DOWN_UTIL_PERCENT` | Autoscaler utilization thresholds | `85` / `30` |
| `HARBORMASTER_APP_REPOSITORIES_JSON` | App repositories: `[{"name":"x","source":"https://…","path":"apps","branch":"main"}]` (see [app-repositories.md](app-repositories.md)) | — |
| `HARBORMASTER_HELM_REPOS_JSON` | Helm repo URL overrides by repo name | — |
| `HARBORMASTER_IMAGE_REGISTRY_MIRROR` | Injected as `global.imageRegistry` on Helm installs | — |
| `HARBORMASTER_DEFAULT_KUBEVIP_IMAGE` | Default kube-vip image for new deploys | — |
| `HARBORMASTER_SERVER` | API URL for CLI commands (CLI only, not the server) | `http://127.0.0.1:8080` |

### Store scaling

JSON stores load the dataset into memory and filter/sort
in-process per request. Measured with the highload sweep
(`go test -tags highload ./internal/backend/ -run TestHighload`) —
automated tests on synthetic data, not production measurements:
at 1,000 clusters / 10k job records, lists answer in ~10 ms and
mixed concurrent load sustains ~1,280 req/s; at 10,000 clusters /
100k records, lists take ~110 ms with heap under 80 MB. Beyond
roughly 1,000 clusters or 50k job records, prefer Postgres/MySQL
via `HARBORMASTER_STORE` — filtering moves to SQL indexes and all
entity stores share one pool.

## TLS / HTTPS

`serve` speaks HTTPS when a certificate and key are configured, and plain
HTTP otherwise:

```bash
harbormaster serve --tls-cert /etc/harbormaster/server.crt \
                   --tls-key /etc/harbormaster/server.key
# equivalently: HARBORMASTER_TLS_CERT_FILE / HARBORMASTER_TLS_KEY_FILE
```

- Both files are required together; setting only one refuses to start.
- The default port follows the scheme: `:8080` for plain HTTP, `:8443`
  with TLS (an address still on port 8080 is moved to 8443). Any other
  explicit port is kept.
- Minimum TLS version is 1.2, and the session cookie is marked `Secure`
  automatically on HTTPS.
- Settings → Server & Logging shows the served certificate (subject,
  issuer, expiry) and can import a replacement pair. Imported files are
  written to `<data-dir>/tls/` (`server.key` is 0600) and apply on the
  next start.
- Global barrelmen are alerted as the certificate nears expiry: warning
  below the warn window (default 30 days), critical below the critical
  window (default 14 days). Both are editable in the same card.

## Persisted settings sections

Stored atomically whenever settings are saved (`0600` JSON file by
default, or one `hm_settings` row in SQL). On the first SQL start an
existing `settings.json` is imported once and renamed to
`settings.json.migrated`. Each section mirrors the env layer. Empty
string/list fields
keep the env value; the booleans in `oidc`/`ldap` (and the
authoritative sections `updates`, `pluto`, `trivy`, `nodeAutoscaler`,
`metrics`, `appRepositories`) replace the env value when the file is applied.

| Section | Contents | Applies |
|---|---|---|
| `server` | `addr` *(restart)*, `logLevel` | addr: restart; log: live |
| `storage` | `storeDSN` *(restart)*, `jobsRetentionDays` | DSN: restart; retention: live |
| `auth` | `tokenGroup`, `defaultGroup`, `groupMappings` (`[{external, local}]`), `rolesJSON` | live (auth rebuilt, sessions carried over) |
| `oidc` | issuer, client ID/**secret (write-only)**, redirect, scopes, groups/username claims, prompt, require-mapped-group | live (discovery validated before save) |
| `ldap` | URL(s), bind DN/**password (write-only)**, base DN, filters, attributes, StartTLS, skip-verify, require-mapped-group | live (reachability checked before save) |
| `updates` | `checkIntervalMinutes` (GitHub release-check cadence) | live |
| `pluto` | `binPath`, `allowDownload` (Pluto binary for Update-tab scans; see [updates.md](updates.md)) | live |
| `trivy` | `binPath`, `allowDownload` (Trivy binary for vulnerability scans; see [vulnerabilities.md](vulnerabilities.md)) | live |
| `nodeAutoscaler` | Global autoscaler defaults: `enabled`, `scaleDownEnabled`, `pendingThresholdMinutes`, `cooldownMinutes`, `scaleUpUtilizationPercent`, `scaleDownUtilizationPercent` (min/max workers are per-cluster only; see [node-autoscaling.md](node-autoscaling.md)) | live |
| `metrics` | Prometheus exporter toggle (`enabled`) for `GET /metrics` (env `HARBORMASTER_PROMETHEUS_ENABLED`) and the Monitoring history retention (`historyRetentionDays`, env `HARBORMASTER_METRICS_HISTORY_DAYS`) | live |
| `barrelmen` | Alert routing: `enabled`, per-barrelman `configs` (secret-looking values write-only), `rules` (see [barrelmen.md](barrelmen.md)) | live |
| `repositories` | Helm repo overrides, image registry mirror, default kube-vip image | live |
| `appRepositories` | External app catalog sources (git/local) synced into the catalog (see [app-repositories.md](app-repositories.md)) | live (sync via Settings → Apps) |
| `plugins` | Per-plugin settings: `plugins.<name>.<key> = value` (see [drydocks.md](drydocks.md)) | live (delivered at next plugin `Init`) |
| `networks` | `autoCreateZones`, `ptrRecords`, `dnsAddr` (embedded DNS listener), `externalDnsToken` (write-only; literal or `qm:<id>` Quartermaster reference) - see [networks.md](networks.md) | live (listener restarts when the address changes) |
| `localUser` | Local login profile display fields (below) | live |

### Secrets handling

- **Write-only** (redacted as `********` in API responses; submitting
  the sentinel or an empty value keeps the stored secret): OIDC
  client secret, LDAP bind password, plugin settings whose key looks
  credential-like (`password`/`secret`/`token` in the key name).
- **Quartermaster references**: secret fields accept `qm:<credential-id>`
  (vault reference, resolved in memory at startup and on save - the file
  keeps the reference). See [quartermaster.md](quartermaster.md).
- **Env-only, never in the file**: local username/password and the
  bearer token. Changing the local password means changing env and
  restarting. The settings file must never become a credential store
  beyond the write-only provider secrets above (OIDC client secret,
  LDAP bind password), the networks `externalDnsToken` and secret-like
  barrelman channel configs.

## Job history & audit export

The Jobs view's **Export JSON / Export CSV** buttons download the
filtered job history (same filters as the list; capped at 10,000
records with a `truncated` flag in JSON). The JSON format also
embeds settings-change audit events (`settingsEvents`, recorded
from settings saves and exports themselves). Admin/SIEM pipelines
can use the same endpoint directly, authenticated like the rest of
the API: `GET /api/jobs/export?format=json|csv` with the usual
`cluster`/`user`/`state`/`from`/`to` filters (visibility-scoped
like the list endpoint). Audit events are append-only JSONL in the
data directory (`audit.jsonl`, owner-only) — back it up with the
data directory (see [ha.md](ha.md)).

## Settings UI tabs

- **Server & Logging** — listen address, log level, store DSN,
  job-history retention days, monitoring history retention days (stored
  metric samples; default 7, `0` disables, max 90), the Prometheus
  exporter toggle for `GET /metrics`, and a CLI connection card with a
  ready-made `harbormaster config set-context` snippet for this server
  (see [cli.md](cli.md#connecting-contexts---server--token)).
- **Authentication & Groups** — bearer token group, default group for
  unmapped users, OIDC/LDAP → local group mapping.
  Connection guides: [auth.md](auth.md).
- **OIDC Provider (SSO)** — provider presets (Keycloak, Authentik,
  Dex, Zitadel, Google), issuer/client, claims, redirect URI.
- **LDAP (Directory)** — see screenshot above; URL(s), bind account,
  user/group filters and attributes, StartTLS/skip-verify toggles.
- **Users & Groups** — managed (database) users and groups as
  multi-select tables (bulk remove with a confirmation): create/
  edit/disable/delete users, assign group memberships and direct
  per-permission grants (grouped checklist, `*` = full access; legacy
  stored grants remain honored), reset passwords, and inspect/revoke
  each user's personal API tokens. The builtin groups `admin`,
  `operator`, `user`, `network-admin` and `developer` are seeded at
  startup when missing (never overwritten) and are flagged
  `builtin: true`: they cannot be deleted, and their permissions are
  read-only in the UI (extend them via custom groups). Visible with
  `users:read`; changes need `users:write`
  (grantable to any group; applied immediately, no Save button).
- **Repositories** — Helm repository URL overrides, image registry
  mirror, default kube-vip image.
- **Drydocks** — installed drydocks plus their dynamically rendered
  plugin settings (below).
- **Apps** — catalog overview plus the **App repositories** editor
  (multiple git/local sources with in-repo paths) and sync status.
- **Updates** — automatic GitHub release-check cadence (off / 30 min /
  1 hour), applied live. It gates `GET /api/update-check`
  (`clusters:read`), which queries GitHub on request and caches the
  result server-side for 15 minutes. Nothing is downloaded or applied
  automatically.
- **Pluto** — binary path override and auto-download toggle for the
  apiVersion deprecation scanner used by the cluster Update tab,
  the currently resolved binary (version/source/path), and a
  **Download latest Pluto** button (applies live; the download itself
  requires `drydocks:manage`; see
  [updates.md](updates.md#pluto-binary-provisioning)).
- **Trivy** — the same binary settings for the Trivy vulnerability
  scanner used by the cluster Vulnerabilities tab (applies live;
  download requires `drydocks:manage`; see
  [vulnerabilities.md](vulnerabilities.md#trivy-binary-provisioning)).
- **Networks** — DNS zone auto-creation with domains, PTR generation,
  the embedded DNS listener address (runtime toggle) and the
  ExternalDNS webhook token (literal or a Quartermaster reference); see
  [networks.md](networks.md).
- **Metrics** (toggle in Server & Logging) — Prometheus exporter for
  `GET /metrics` (off by default, applies live). When enabled it serves
  Prometheus
  text exposition: build info, uptime and Go/process runtime
  stats (goroutines, heap, GC), cluster counts by status/platform/
  domain, per-cluster info/nodes (by role and VM/bare-metal
  origin), CPU/memory capacity and creation time, domain totals,
  running jobs by action, persisted job history by state and
  action plus per-action duration histograms, installed
  drydock/barrelman plugin info, barrelman scope configuration
  and delivery counters by scope/target/result, and HTTP request
  counters/histograms by route. The endpoint requires authentication (session cookie or
  `HARBORMASTER_TOKEN` bearer), so scrape it like the API:

  ```yaml
  - job_name: harbormaster
    metrics_path: /metrics
    authorization: {type: Bearer, credentials: "<HARBORMASTER_TOKEN>"}
    static_configs: [{targets: ["harbormaster.example.com"]}]
  ```

- **Quartermaster** credentials are managed from the top-level
  **Quartermaster** view (header nav), not a Settings tab: create SSH
  password/private-key, generic-secret or api-token entries once, then
  pick them by name in SSH forms or `credential` fields, or reference
  them as `qm:<id>` in plugin configs, settings secrets (OIDC client
  secret, LDAP bind password, Redis URL, ExternalDNS token), app values
  (`{{ Quartermaster.<name-or-id> }}`) and webhook secrets — resolved
  server-side at use time (values are write-only and can never be read
  back). generic-secret is the default kind and the only kind accepted
  for the ExternalDNS token. See
  [security.md](security.md#quartermaster) and
  [quartermaster.md](quartermaster.md).
- **Barrelmen** — alerting plugins (built-in log sink plus RPC
  barrelmen): enable toggle, per-barrelman connection fields and
  Go-template message customization, event/severity/cluster routing
  rules, and per-barrelman test sends. See
  [barrelmen.md](barrelmen.md).
- **Node Autoscaler** *(Experimental)* — global autoscaler defaults
  for new clusters and fallback thresholds; per-cluster bounds
  (min/max workers) live on the cluster page. See
  [node-autoscaling.md](node-autoscaling.md). Experimental settings
  tabs always sort last in the tab bar.
- **Bare-metal hosts** are managed from a cluster's Nodes tab, not
  here — the physical-host inventory (with per-host SSH
  credentials) lives below the node table on any managed cluster
  (`baremetal:read`/`baremetal:write`). See
  [node-autoscaling.md](node-autoscaling.md#bare-metal-hosts-not-autoscaled).

![Drydock settings in Settings → Drydocks](../assets/screenshots/plugin-settings.png)

App cards and install dialogs render an app's `requires`/`suggests`
as a clickable icon+name list (clicking opens that app's details;
missing hard requirements auto-install, `a|b` entries are any-of):

![App requirements list](../assets/screenshots/apps-requirements.png)

## User settings (header profile menu)

Clicking your name/avatar in the header opens **Profile** (identity
summary), **User Settings** (your personal preferences and profile
fields — *not* server settings), and, when authenticated, **Logout**:

![Profile dropdown](../assets/screenshots/profile-dropdown.png)

- **Preferences** (stored in your browser, like the theme): theme
  family and mode (below), language, and *default page* — where you
  land after sign-in when the URL has no `?view=`.
- **Profile fields**: for the **local** login user these are editable
  and persisted server-side in the `localUser` section — first name,
  last name, display name (shown in the header instead of the
  username), email (also the login alias), job title, bio. **Managed
  (database) users** edit the same fields against their own user record
  (`PUT /api/auth/me`); username, password, groups and the disabled
  flag stay administrator-controlled (Settings → Users & Groups). For
  OIDC/LDAP users the same fields are **read-only**, populated from
  the identity provider (OIDC `name`/`given_name`/`family_name`
  claims; LDAP `displayName`/`givenName`/`sn`/`title` attributes).

![User settings dialog](../assets/screenshots/user-settings.png)

## Themes (pluggable)

Themes are a **family × mode** phosphor. The header toggle (far right)
flips only the mode — dark ⇄ bright — within the current family.
The family is chosen from the **Theme** combobox in user settings
(mode preserved); a separate **Mode** dropdown there picks
dark/light:

| Family | Dark | Light |
|---|---|---|
| Default | `default-dark` (Kubernetes blue/cyan on navy) | `default-light` (Kubernetes blue/cyan on slate) |
| Phosphor | `phosphor-dark` (phosphor green on black, digital rain, terminal mono) | `phosphor-light` (pale green, dark-green text) |
| Neon Grid | `neongrid-dark` (signal yellow on black, neon pink + hologram cyan) | `neongrid-light` (warm grey-yellow, black text) |

Each variant sets its own palette variables — colors, radii, font
stack, scrollbars — and component styling follows from the shared
design tokens derived from them.

![Default light](../assets/screenshots/theme-default-light.png)
![Phosphor dark](../assets/screenshots/theme-phosphor-dark.png)
![Phosphor light](../assets/screenshots/theme-phosphor-light.png)
![Neon Grid dark](../assets/screenshots/theme-neongrid-dark.png)
![Neon Grid light](../assets/screenshots/theme-neongrid-light.png)

### Adding your own theme (no rebuild)

Drop a folder into the data directory:

```
<data-dir>/themes/neon/theme.css      # :root[data-theme="neon-dark"] { ... } and/or [data-theme="neon-light"]
<data-dir>/themes/neon/theme.json     # optional metadata: {"label": "Neon Nights", "icon": "🌃", "author": "Jane Dev", "version": "2.1.0", "description": "…"}
```

The server discovers it via `GET /api/themes` (modes are detected
from the selectors present; a bare `:root { ... }` block counts as
the dark variant), injects its stylesheet, and it immediately appears
in the theme combobox. A folder named like a built-in family
(`default`, `phosphor`, `neongrid`) overrides that family's
stylesheet. Built-in family palettes live in
`frontend/src/index.css` (legacy-variable blocks per
`data-theme` variant; shadcn tokens derive from them), with
metadata in `frontend/themes/<family>/theme.json`. Full creation guide — variable contract, mode detection,
built-in family anatomy, troubleshooting: [themes.md](themes.md).

![Runtime-pluggable Neon theme](../assets/screenshots/theme-neon-dark.png)

Frontend and documentation translations are pluggable per language — see [translations](translations.md).
