# Security model

HarborMaster is a control plane for real infrastructure: it can create
VMs, SSH into nodes as root, download kubeconfigs, and run uploaded
drydock plugins as subprocesses. Treat the server as Tier-0.

## Authentication

When auth is enabled, every non-public route requires authentication
(session cookie or bearer token); see the public-surface list below
for the exceptions. Login methods, in the order `POST /api/auth/login`
tries them (token first, then local password, managed users, LDAP):

- **Web UI login (local user)** — username/password
  (`HARBORMASTER_AUTH_USERNAME` + `HARBORMASTER_AUTH_PASSWORD`, also
  available as `serve` flags). The password is bcrypt-hashed in memory
  at startup and never stored. The identifier may be the username or,
  when `HARBORMASTER_AUTH_EMAIL` is set (or an email is saved in the
  local user's profile), that email, case-insensitive. The local
  display profile (first/last/display name, email alias, job title,
  bio, edited from the header profile menu) persists in
  `settings.json` (`localUser`) and applies live; username/password
  stay env-only. Login sets an `HttpOnly`, `SameSite=Lax` session
  cookie (12 h; sessions persist in the selected entity store, or
  in Redis when `HARBORMASTER_REDIS_URL` is configured, so a restart
  keeps users signed in). The login screen is shown when
  `GET /api/auth/me` returns `401`.
- **Managed users** — database users administered in
  **Settings → Users & Groups** (`/api/users` + `/api/groups`): own
  username/email + bcrypt password (login accepts either identifier,
  passwords ≥ 8 characters), profile fields, optional *disabled* flag,
  group memberships. Groups carry per-permission grants
  (`*` = full access); the builtin groups also ship with preset
  permission bundles. Administration needs
  `users:read` / `users:write` (grantable to any group; the `admin`
  group holds both via `*`, the operator/user presets do not). Users,
  groups and tokens share the cluster store backend (`users`/`groups`/
  `api_tokens` tables, or `users.json`/`groups.json`/`api-tokens.json`
  files). A managed user edits their own display profile via
  `PUT /api/auth/me`; username, password, groups and the disabled flag
  stay administrator-controlled. Deleting a user revokes their tokens;
  deleting a group strips its memberships. Sessions keep the
  groups from login time (permissions are re-expanded from
  current group definitions), while personal tokens re-resolve from the
  user record on every use — disabling an account or removing a group
  kills token access immediately.
- **Bearer token** — `HARBORMASTER_TOKEN` for the CLI/API client
  (`--token` flag or env), compared by SHA-256 hash in constant time.
  It can also be exchanged for a session via
  `POST /api/auth/login {"token": "..."}`. Its group is
  `HARBORMASTER_TOKEN_GROUP` (default `admin`); the group must hold the
  `api:access` permission, so a non-admin group can be allowed to use
  the token without being granted everything.
- **Personal API tokens (PATs)** — per-user bearer credentials minted
  via `POST /api/auth/tokens` (API; the current React UI has no
  self-service mint form — admins can inspect/revoke a managed user's
  tokens in Settings → Users & Groups). Shown once at creation; only
  SHA-256 hashes are stored, in the same backend as the clusters
  (`api_tokens` table, or `api-tokens.json` next to the JSON store —
  separate from `settings.json`), revocable anytime, max 20 active per
  user. Managed-user tokens link to the user record (`userId`) and
  re-resolve identity from it (including the disabled flag); other
  tokens re-resolve permissions from the group snapshot taken at mint time.
  A PAT authenticates as its minting identity and can be exchanged for
  a session via `POST /api/auth/login {"token": "..."}`. Present it as
  `Authorization: Bearer <token>` or the CLI `--token` flag.
- **External OIDC** — any discovery-document provider (Keycloak,
  Authentik, Dex, Zitadel, Google, …), authorization-code flow with
  PKCE: `GET /auth/login` → IdP → `GET /auth/callback`. Configure with
  `HARBORMASTER_OIDC_ISSUER_URL` + `HARBORMASTER_OIDC_CLIENT_ID` (the
  client secret comes from `HARBORMASTER_OIDC_CLIENT_SECRET` or the
  Settings UI, where it is stored write-only in `settings.json`,
  `0600`), optional `HARBORMASTER_OIDC_REDIRECT_URL` (default derives
  `<scheme>://<host>/auth/callback` — register that exact URI),
  `HARBORMASTER_OIDC_SCOPES` (default `openid profile email`),
  `HARBORMASTER_OIDC_GROUPS_CLAIM` (default `groups`),
  `HARBORMASTER_OIDC_PROMPT` (e.g. `select_account`),
  `HARBORMASTER_OIDC_USERNAME_CLAIM` (default `preferred_username`), and
  `HARBORMASTER_OIDC_REQUIRE_MAPPED_ROLE=true` to deny logins whose
  groups map to no local group (and no default group). The Settings OIDC
  tab has per-provider presets with registration guidance, and the
  login page shows an SSO button when OIDC is on
  (`GET /api/auth/providers` is public). ID tokens are verified against
  the IdP's JWKS (signature, issuer, audience, expiry); the nonce is
  checked against the login cookie. Userinfo claims fill in keys
  missing from the ID token (providers that put groups only there).
  Keycloak quickstart: confidential client, register
  `<scheme>://<host>/auth/callback` as a Valid Redirect URI, add a
  `groups` claim mapper (ID token and/or userinfo) to the client.
- **LDAP/LDAPS** — direct directory bind (Active Directory, OpenLDAP,
  …): the identifier (username **or email**) is located by search
  filter (`HARBORMASTER_LDAP_USER_FILTER`, default matches
  `uid`/`mail`/`sAMAccountName`; ambiguous multiple matches are
  rejected), groups come from the user entry's group attribute
  (`HARBORMASTER_LDAP_GROUP_ATTR`, default `memberOf`) and optionally a
  group-object search (`HARBORMASTER_LDAP_GROUP_BASE_DN` +
  `HARBORMASTER_LDAP_GROUP_FILTER`), and the password is verified with
  a user bind. Configure with `HARBORMASTER_LDAP_URL`
  (`ldap://`/`ldaps://`, comma-separated failover) +
  `HARBORMASTER_LDAP_BASE_DN`, optional service account
  `HARBORMASTER_LDAP_BIND_DN`/`_BIND_PASSWORD` (anonymous search when
  unset), `HARBORMASTER_LDAP_USE_STARTTLS=true`, and
  `HARBORMASTER_LDAP_REQUIRE_MAPPED_ROLE=true` to deny logins whose
  groups map to no local group. Group values may be DNs or plain names —
  both the full DN and its CN (e.g. `hm-admins`) feed the group mapping. The
  Settings LDAP tab manages the same fields and checks reachability
  before saving. An empty password never reaches the directory (some
  servers treat it as an anonymous bind).
- **OIDC broker credentials (cluster exec login)** — a signed-in user
  can complete a second OIDC round-trip (`offline_access`;
  `GET /api/auth/oidc/broker/callback`, always derived from the
  request host — register that URI too) so HarborMaster stores the
  refresh token for connecting to clusters that trust the same issuer.
  The normal UI login also captures the refresh token when the
  provider issues one. Refresh tokens and brokered credentials are
  custodied in Quartermaster as system records (`oidc-refresh-token`
  kind, `system/oidc-credential/<hash>` names - hash of subject, issuer and client ID; the legacy
  `<data-dir>/credentials/oidc.json` file is imported once at startup
  and renamed `.migrated`). The exec helper `harbormaster credential
  get-token` refreshes them and emits an `ExecCredential`; with
  `--server`/`--token` (or `HARBORMASTER_SERVER`) it asks the running
  server through `POST /api/auth/exec-token` (`quartermaster:use`), and
  falls back to the vault/local file offline. The OIDC client secret is
  never stored there — the helper reads `HARBORMASTER_OIDC_CLIENT_SECRET`
  from the environment at runtime, or resolves a `qm:<id>` reference
  configured in settings.

Public surface (no session/bearer required): `POST /api/auth/login`,
`GET /api/auth/providers`, the OIDC start/callback endpoints,
`POST /api/webhook/tokenreview` (authenticated instead by the
per-cluster webhook secret — see below), `GET /healthz`, the static UI
shell (`/`, `/cluster`, `/login`, `/v2/`, `/assets/`, favicons),
`GET /api/themes`, `GET /api/i18n/languages`, `GET /js/i18n/`, and
`GET /themes/{folder}/theme.css`. Swagger UI and `/swagger/doc.json`
require an authenticated identity (any group; no specific permission).
Barrelman management additionally requires `barrelmen:read`
(list/info/fields), `barrelmen:write` (scope config/test), or
`barrelmen:manage` (install/remove plugin binaries — executing
uploaded code, admin-equivalent like `drydocks:manage`);
alert dispatch itself is internal (job hooks) and delivers only to
operator-configured endpoints, with connection secrets kept
write-only in `settings.json` like plugin settings.

**Authenticated-only extras:** `GET /metrics` (Prometheus exporter;
404 unless enabled in Settings → Metrics) and
`POST /api/console/exec` (UI console: runs CLI subcommands
server-side with the caller's credentials; per-subcommand RBAC
enforced, `serve`/`credential` blocked) require a session/bearer
identity and no specific permission of their own.

**Monitoring view:** `GET /api/monitoring/overview` requires
`clusters:read` (enforced server-side, mirroring the header nav pill
and `?view=monitoring` gating in the UI). It serves aggregate counts
and configured capacities from the same cached snapshot as the
exporter — no live logs, secrets, or per-cluster probe data. The
per-cluster live gauges in the view come from the existing
`GET /api/clusters/{id}/quick` endpoint (also `clusters:read`), and the
stored metric history comes from `GET /api/clusters/{id}/metrics/history`
and `GET /api/monitoring/history` (same permission; one sample per
cluster per minute: CPU/memory/pods plus capacity, retained
`historyRetentionDays` days — default 7,
`HARBORMASTER_METRICS_HISTORY_DAYS` or Settings → Server & Logging,
0 disables, 90-day cap). The Domain scope tab additionally requires
`domains:read`, and the job-history card `jobs:read`. See
[monitoring.md](monitoring.md).

**Fail-safe bind rule:** `serve` refuses a non-loopback bind
(`:8080`, LAN IPs) when `config.AuthEnabled()` is false — no env/flag
token, local user, OIDC or LDAP configured; managed database users
alone do not satisfy this check. Loopback binds log a loud warning and
run unauthenticated — local development only.

## Cluster webhook tokens

For apiserver TokenReview webhook auth, HarborMaster mints short-lived
(24 h) HS256 cluster JWTs scoped to one cluster. The signing key is
generated on first use and custodied in Quartermaster as the system
record `system/webhook-signing-key` (`webhook-signing-key` kind); the
legacy `<data-dir>/credentials/webhook-signing.key` file is imported
once at startup (the file stays on disk but is no longer read). Rotating (replacing) it
invalidates outstanding cluster tokens, personal API tokens keep
working. Per-cluster webhook secrets are Quartermaster
`webhook-secret` system records (`system/cluster/<id>/webhook-secret`)
and the cluster record keeps only the `qm:` reference. Minting a webhook
kubeconfig requires `clusters:kubeconfig`. The TokenReview endpoint
(`POST /api/webhook/tokenreview`) is a public route: the apiserver
authenticates with the per-cluster webhook secret in the bearer
header, and presents the user token (cluster JWT or PAT) in the
request body; any failure answers `authenticated: false` with HTTP 200
per the TokenReview protocol.

## Authorization: groups and permissions (RBAC)

Authentication answers *who*; RBAC answers *what*. Every protected
route declares a **permission**; insufficient permission yields `403`
(unauthenticated yields `401`). `GET /api/auth/me` returns the caller's
provider, groups and concrete permissions. The canonical list
lives in `internal/auth/rbac.go` (`AllPermissions`); `GET /api/permissions`
(needs `users:read`) serves it to the UI pickers.

**Groups are the unit of authorization**: a principal's local groups
(from managed-group membership or external group mapping) each
contribute their permission grants, expanded at authentication time.
The builtin groups ship with preset permission bundles: `admin` (`*`), `operator` (day-2 operations), `user` (read-only), `network-admin` (address pools, DNS and domain records) and `developer` (app installs and cluster inspection).

Current permissions:

| Permission | Covers |
|---|---|
| `clusters:read` | cluster list/detail/inspect/power-status, defaults-adjacent reads |
| `clusters:create` | register + import clusters |
| `clusters:deploy` | deploy/re-deploy (incl. clean: `kubeadm reset` was merged from the retired `clusters:clean`), Kubernetes upgrades |
| `clusters:delete` | destroy/unregister clusters |
| `clusters:settings` | per-cluster settings tab (incl. autoscaler + apply-now, Bilge settings `PUT /api/clusters/{id}/garbage/settings`) |
| `clusters:power` | start/stop/reboot VMs |
| `clusters:kubeconfig` | kubeconfig download and webhook kubeconfig mint (admin credential material) |
| `nodes:manage` | add/remove/cordon/drain nodes, manual bare-metal node add — all node lifecycle |
| `domains:read` | Domains view: list + inspection (clusters, installed apps, operating users) |
| `domains:write` | create/update/delete managed domain records (update = description + membership settings) |
| `baremetal:read` / `baremetal:write` | bare-metal host inventory CRUD (hosts are fixed capacity, never autoscaled) |
| `resources:read` / `resources:write` | dynamic K8s resources, pod/cluster logs, vulnerability scans (start = write), Bilge scan (`GET /api/clusters/{id}/garbage`) / delete (`POST .../garbage`) |
| `apps:read` | catalog + installed apps, update overview, Pluto scan, bundles list (`GET /api/bundles`) |
| `apps:install` / `apps:uninstall` | install/update apps; uninstall releases/manifest apps |
| `apps:catalog` | upload/delete catalog packages, sync app repositories, upload/delete bundles (`POST /api/bundles`) |
| `drydocks:read` / `drydocks:manage` | plugin list; install/remove plugins **and** Pluto/Trivy binary downloads (fetched code needs the same bar as plugins) |
| `jobs:read` | job history list/detail incl. logs |
| `jobs:cancel` | cancel one running job by ID (`POST /api/jobs/{id}/cancel`; cluster + app jobs, job-visibility scoped) |
| `settings:read` / `settings:write` | global Settings page/API |
| `users:read` / `users:write` | managed users/groups/tokens administration (`GET /api/permissions` included) |
| `server:shutdown` | graceful server shutdown endpoint |
| `barrelmen:cluster:read` / `barrelmen:cluster:write` | a cluster's own barrelman scope: read its config / edit it and send test alerts |
| `barrelmen:domain:read` / `barrelmen:domain:write` | a domain's barrelman scope: read / edit + test |
| `blueprints:read` / `blueprints:write` | cluster blueprints: list/detail; create/update/delete |
| `networks:read` / `networks:write` | Networks view: address pools, DNS zones and records, exports, ExternalDNS webhook records; write = create/update/delete pools/zones/records and sync app hosts |
| `quartermaster:read` | quartermaster metadata list/get (secrets are never returned, for any group) |
| `quartermaster:write` | create/rotate/delete Quartermaster entries |
| `quartermaster:use` | attach Quartermaster entries in forms (`credential` fields, SSH pickers) and mint OIDC exec tokens (`POST /api/auth/exec-token`); resolution itself is server-internal during operations |
| `api:access` | authenticate over the CLI/API with the static bearer token (`HARBORMASTER_TOKEN`) — the token group must hold it; grant it to a non-admin group to allow token access without full admin |

Retired permission names (`clusters:clean`, `deployers:*`) are not
aliased: they are unknown permissions, grant nothing, and are rejected
when validating group definitions. Update stored grants that use
them to the current names (`clusters:deploy`, `drydocks:read`,
`drydocks:manage`).

Builtin permission presets (seeded as managed groups at startup when
missing; existing groups are never overwritten, and builtin groups are
flagged `builtin: true` by the API — they cannot be deleted, and their
permissions are read-only in the UI; extend them via custom groups):

| Group | Grants |
|---|---|
| `admin` | everything (`*`) - local password user and (by default) the bearer token |
| `operator` | `clusters:read/create/deploy/delete/settings/power`, `nodes:manage`, `domains:read/write`, `baremetal:read/write`, `resources:read/write`, `apps:read/install/uninstall`, `drydocks:read`, `barrelmen:read/write` (+ cluster/domain read/write), `jobs:read/cancel`, `quartermaster:read/write/use`, `networks:read/write` - **not** kubeconfig download, catalog upload, plugin/binary management, global settings, user administration, or shutdown |
| `user` | read-only: `clusters:read`, `domains:read`, `resources:read`, `apps:read`, `drydocks:read`, `barrelmen:read` (+ cluster/domain read), `jobs:read`, `networks:read` (no `baremetal:read`) |
| `network-admin` | `clusters:read`, `domains:read/write`, `networks:read/write`, `resources:read`, `jobs:read`, `quartermaster:read/use` - address pools, DNS zones and domain records |
| `developer` | `clusters:read`, `domains:read`, `apps:read/install/uninstall`, `resources:read`, `jobs:read`, `networks:read`, `quartermaster:read/use` - app installs and cluster inspection without lifecycle or settings changes |

Assign managed users to them in Settings → Users & Groups, or extend
them with direct grants. The group form shows a builtin group's
effective permissions as read-only marked checkboxes.

External **groups → local groups** mapping (OIDC groups claim / LDAP groups).
**Settings → Authentication & Groups** manages all of it (the tab opens
with a summary of how groups resolve: the builtin groups, group
mapping, the bearer-token group, and the default group):

- group mapping: `HARBORMASTER_GROUP_MAPPINGS_JSON=[{"external":"hm-admins","local":"admin"}]`
  (one row per pair in the Authentication & Groups tab) — the mapped
  local group's permissions apply to the user;
- custom permission presets: `HARBORMASTER_ROLES_JSON={"auditor":["clusters:read"]}`
  (unknown permissions are rejected at startup);
- `HARBORMASTER_DEFAULT_GROUP` — group for authenticated users with no
  mapped group (default: builtin `user`, i.e. read-only). For managed
  users it applies only when the user has groups but no mapped
  permissions and no direct grants.

Example (Keycloak): create groups `hm-admins`/`hm-ops`/`hm-viewers`, add a
`groups` claim mapper to the client's ID token/userinfo, create the local
groups in **Users & Groups**, then map them under
`HARBORMASTER_GROUP_MAPPINGS_JSON` (or in the Authentication & Groups tab).

## Settings UI & persisted settings

The Settings page (menu → **Settings**; tabs: Server & Logging,
Authentication & Groups, OIDC, LDAP, Users & Groups, Repositories,
Drydocks, Apps, Updates, Pluto, Trivy, Metrics, Networks, Barrelmen,
Node Autoscaler) edits the
global configuration and persists it via the settings store —
`<data-dir>/settings.json` (`0600`, atomic writes) by default, or the
`hm_settings` table when a SQL store is selected (`storage.storeDSN` /
`HARBORMASTER_STORE`) — overriding env/flag values at startup. With
SQL, the startup DSN locates the settings and selects the backend for
every entity store (clusters, users, groups, jobs, tokens, domains,
bare-metal hosts) on one shared pool; treat that database as
secret-bearing (settings secrets, password/token hashes, and
bare-metal SSH passwords live in its payloads) and restrict access
accordingly.
Saves are validated first (OIDC discovery must succeed, LDAP must
answer a connection/bind check, RBAC JSON must parse) and applied
live: auth/RBAC rebuild (existing sessions carried over), OIDC, LDAP,
log level, job retention, metric-history retention, repositories, app
repositories, plugin settings, Updates/Pluto/Trivy, Networks (DNS
toggles, ExternalDNS token), autoscaler defaults. settings secrets
(OIDC client secret, LDAP bind password, Redis URL, ExternalDNS token)
may be `qm:<id>` references resolved from Quartermaster at use time.
Listen address
and store DSN are flagged `requiresRestart` and take effect on the
next start. SSH host-key mode is **not** a global setting — the global
default is env/flag `HARBORMASTER_SSH_INSECURE_HOSTKEY` at startup, and
clusters override it per-cluster (see SSH host keys). The local login
password and bearer token stay env-only and are never written to the
settings store; the OIDC client secret and LDAP bind password are
stored in the settings store, write-only over the API (responses carry a
`********` sentinel; submitting the sentinel or empty keeps the stored
value). Per-plugin settings follow the same rule for credential-like
keys (`password`/`secret`/`token` in the key name). Contextual
settings stay local: plugin connection/additional fields are
per-deployment (cluster deploy dialog), app values per-install, and
per-cluster provisioning options in the cluster inspector's Settings
tab. Full reference: [settings.md](settings.md).

## In-cluster deployment

The Helm chart (`deploy/helm/harbormaster`) can run HarborMaster as a pod
managing its own cluster: register the host cluster with kubeconfig
value `incluster` (import API), and all cluster operations use the
pod's ServiceAccount. Note the chart defaults: `rbac.create: true` and
`rbac.manageOwnCluster: true`, so the broad ClusterRole (workloads,
nodes patch for cordon/drain, CRDs, RBAC objects, evictions, plus a
`*/*` fallback for app resources — effectively cluster-admin) is
granted by default; set `rbac.manageOwnCluster: false` if HarborMaster
must not manage its host cluster. Keep the UI behind authenticated
ingress, and prefer the token/OIDC groups above for day-2 access. See
`deploy/README.md`.

## Secrets in responses (write-only)

Stored cluster records contain SSH passwords/keys and plugin passwords.
API responses **redact** them (`handlers/redact.go`): SSH credentials
are blanked and plugin-config keys matching
`*password*/*secret*/*token*/*credential*/*api_key*/*apikey*/*api-key*`
are dropped. Bare-metal host SSH password/key are replaced with the
`********` sentinel instead (a value is set, but not shown). Updates
treat an empty password field (or the sentinel, for bare-metal hosts)
as "keep the existing value", so the settings UI round-trips safely.
Downloading a kubeconfig — admin or webhook — requires
`clusters:kubeconfig`.

## Quartermaster

The top-level **Quartermaster** view manages HarborMaster's encrypted Quartermaster entries
(`quartermaster:read` lists metadata, `quartermaster:write`
creates/rotates/deletes, `quartermaster:use` attaches entries in forms
and mints exec tokens). Quartermaster entries are envelope-encrypted at
rest (AES-256-GCM, per-entry data key wrapped by the Quartermaster key)
and stored in the selected entity store (`quartermaster.json` or the
`quartermasters` table). User entry kinds: `ssh-password`,
`ssh-private-key`, `generic-secret` and `api-token`. System entry kinds
(read-only, never created/rotated/deleted via the API):
`webhook-signing-key`, `webhook-secret` and `oidc-refresh-token`.
Secrets are write-only: create/rotate send the value, and it can never
be read back through the API — list/get return metadata only (including
expiry/rotation metadata with barrelman reminders), for every group
including admins. Deleting an entry that is still referenced (cluster
SSH config, a node, a bare-metal host, plugin configs, settings
secrets, webhook secrets, app values) is refused (409) until the
reference is removed.

SSH forms can either type a secret inline (stored plaintext as
before — see the limitation below) or pick a Quartermaster entry
(password and private-key pickers are filtered by entry kind). The
SSH pickers appear in exactly these places:

- **Create cluster** dialog — the cluster-global SSH password/key,
  and per-node SSH on existing-node rows set to *SSH: node*
- **Cluster Settings** tab — the cluster-global SSH password/key
  (add-node and other VM operations inherit the cluster SSH config,
  including its references; there is no separate picker in the
  add-node dialog)
- **Nodes → Bare metal** panel — per-host SSH password/key when
  adding a host with host SSH credentials, and when editing a
  host's saved credentials

The server decrypts only at operation time and never persists the
resolved plaintext. Every other consumer resolves `qm:<id>` the same
way:

- plugin configs — drydock connection/additional/per-node fields,
  barrelman channel configs in every scope, plugin settings;
- settings secrets — OIDC client secret, LDAP bind password, Redis URL,
  ExternalDNS webhook token;
- schema-driven forms with a `credential` field type (Quartermaster
  picker, stored as the reference);
- app values and manifests — `{{ Quartermaster.<name-or-id> }}` and
  `{{ qm:<id> }}` templating;
- webhook signing key and per-cluster webhook secrets (system records,
  see above), and brokered OIDC refresh tokens (`oidc-refresh-token`).

System records cannot be rotated or deleted via the API.

The Quartermaster key (KEK) must be supplied by the operator — HarborMaster
never generates or stores it: `serve --quartermaster-key` /
`--quartermaster-key-file` flags (visible in the process list — prefer
env on shared hosts), `HARBORMASTER_QUARTERMASTER_KEY` env (32 bytes,
base64 or hex), or `HARBORMASTER_QUARTERMASTER_KEY_FILE` pointing at a
key file. Flags win over env. The server refuses to start without
one (fail closed).
**Back up the Quartermaster ciphertext together with the key**: losing the
key means losing every Quartermaster secret and the webhook signing key,
while ciphertext without the key is useless to anyone who steals
the store alone. Quartermaster protects against store/database
disclosure; it does not protect against a compromised server host
or process (anyone who can read the key file or call the API as an
operator can resolve secrets). Create/rotate/delete/resolve events
are written to the audit log (`audit.jsonl`) without secret material.

## Secrets at rest — known limitation

Cluster records store SSH passwords/keys and plugin connection values
**in plaintext** in the cluster store (JSON files `0600`, atomic
writes, or the SQL `payload` column) when entered inline — use
Quartermaster references (above) to avoid plaintext SSH secrets
at rest. Bare-metal host SSH credentials are stored the same way
when typed inline, as are the OIDC client secret and LDAP bind
password in `settings.json` (`0600`) when typed inline instead of a
`qm:<id>` reference. Brokered OIDC refresh tokens, webhook secrets and
the signing key live in Quartermaster (`quartermaster.json` / the
`quartermasters` table) — losing the legacy `credentials/` files no
longer loses them, but losing the store or the Quartermaster key does.
Not plaintext: managed and local
passwords (bcrypt hashes), personal API tokens and the static bearer
token (SHA-256 hashes). The predecessor file format included plaintext
credentials in `cluster.json`; that file was removed before the first
git commit and the credentials in it must be considered compromised —
rotate them. The store is not encrypted at rest (no envelope/KMS
encryption is provided); protect the
data directory accordingly (`--data-dir`) and keep
`HARBORMASTER_QUARTERMASTER_KEY` (or its key file) safe.

## SSH host keys

Provisioning SSH verifies host keys against `known_hosts`
(`HARBORMASTER_SSH_KNOWN_HOSTS` or `~/.ssh/known_hosts`) with
trust-on-first-use: a host key with no entry yet is recorded (parent
dir `0700`, file `0600`, created if needed, warning logged with its
fingerprint) and accepted, so freshly cloned lab VMs — whose keys and
DHCP addresses routinely differ from any pre-seeded entries — can be
provisioned on first contact. A *changed* key for a known host is
rejected strictly (as is a revoked key). Insecure mode (no
verification, no recording) is set by the per-cluster
`InsecureHostKey` cluster setting, or server-wide at startup by
`--insecure-ssh-hostkey` / `HARBORMASTER_SSH_INSECURE_HOSTKEY=1`. Edge
case: if no home directory can be located for the default
`known_hosts` path, verification is disabled with a one-time warning.
For anything beyond a lab, prefer pre-populating `known_hosts`
(`ssh-keyscan`) and reviewing recorded fingerprints — TOFU trusts the
first presenter of each key.

## Update checks

When enabled (Settings → Updates; default every 30 minutes; only
off/30/60 are valid), `GET /api/update-check` (`clusters:read`)
queries the GitHub releases API for this repository on request and
caches the result server-side for 15 minutes; it reports whether a
newer release exists. The request carries only the HarborMaster version
in the User-Agent (`HarborMaster/<version>`); no cluster data leaves
the server, and nothing is downloaded or applied automatically. Set
the interval to **Off** to disable checks entirely.

## HTTP hardening

All responses carry a strict CSP (`default-src 'self'`,
`script-src 'self'`, `style-src 'self' 'unsafe-inline'`,
`img-src 'self' data:`, `connect-src 'self'`, `frame-ancestors 'none'`,
`base-uri 'self'`; Swagger UI under `/swagger` additionally allows
cdnjs for scripts/styles/images), `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY`, and `Referrer-Policy: same-origin`. Handler
panics are recovered to `500`s.

## Operational recommendations

- Terminate TLS in front of the server; sessions use `Secure` cookies
  on HTTPS (direct, or `X-Forwarded-Proto: https` — only trust that
  header from a proxy that overwrites it).
- Prefer bearer tokens for automation; scope PATs like passwords,
  revoke on departure, and rotate the static token by changing env.
- Drydock plugin upload is code execution by design (plugins run as
  subprocesses with the server's privileges) — it requires the
  `drydocks:manage` permission (admin by default). Pluto/Trivy binary
  downloads require the same permission.
- Keep `kubeconfigs/`, the JSON store files, `settings.json` and
  `credentials/` out of version control (see `.gitignore`), scan with
  gitleaks in CI, and restrict access to the SQL database the same
  way (it holds settings secrets and credential hashes in payloads).
