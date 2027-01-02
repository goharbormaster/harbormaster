# Barrelmen (alert notifications)

Barrelmen are HarborMaster's alerting plugins — named for the lookout
in the crow's-nest barrel who watches the horizon and calls out danger.
A barrelman receives alert events from the host and relays them to a
notification channel (Telegram, email, a webhook, …). Like drydocks,
barrelmen are standalone RPC binaries implementing a small interface
(`pkg/plugins.Alerter`), discovered under
`<data-dir>/plugins/barrelmen/<os>/<arch>/<name>.hbp`, with a
schema-driven connection form in the UI. One barrelman is built in:
the **log** sink appends alert JSON lines to a file in the data
directory — no binary needed.

## Enabling

Barrelmen are **off by default**. Enable them in
**Settings → Barrelmen**, with `HARBORMASTER_BARRELMEN_ENABLED=true`,
or in `settings.json`:

```json
{
  "barrelmen": {
    "enabled": true,
    "configs": {
      "telegram": { "botToken": "…", "chatId": "-1001234567890" }
    },
    "rules": [
      { "name": "failures", "events": ["job.failed"], "minSeverity": "critical",
        "targets": ["log", "telegram"] }
    ]
  }
}
```

Disabling stops all dispatch immediately (the test button in
Settings explains this too). Permissions: `barrelmen:read` for
list/info/fields, `barrelmen:write` for scope config/test, and
`barrelmen:manage` for install/remove of plugin binaries
(admin-equivalent, like `drydocks:manage` — install validation
executes the uploaded binary; not in the operator preset, which
holds read+write; viewer holds read). Scoped barrelmen
(see below) have their own permissions — `barrelmen:cluster:read` /
`barrelmen:cluster:write` and `barrelmen:domain:read` /
`barrelmen:domain:write` — with the global pair implying every
scoped pair, a scoped write implying its scoped read, and any
scoped grant implying the barrelman catalog read (`barrelmen:read`,
which lists plugins and their schemas but installs nothing).

## Events

| Event | Severity | When |
|---|---|---|
| `job.started` | info | a background job starts (once per job) |
| `job.completed` | info | a job (deploy, app install, upgrade, scan, scale) finishes successfully |
| `job.failed` | critical | a job fails (body carries the job error) |
| `job.cancelled` | warning | a job is cancelled |
| `job.stalled` | warning | a running job made no progress for 30 minutes (once per stall) |
| `backup.completed` / `backup.failed` | info / critical | a Velero backup job finishes or fails (body carries the job error) |
| `restore.completed` / `restore.failed` | info / critical | a Velero restore job finishes or fails (body carries the job error) |
| `autoscaler.scale-up` | info | the node autoscaler launches a worker scale-up (Experimental) |
| `autoscaler.scale-down` | info | the node autoscaler launches a worker scale-down |
| `autoscaler.scale-failed` | warning | the autoscaler could not perform a scale action (once per failure streak; `reason` label) |
| `cluster.imported` | info | an external cluster is imported, or connected via OIDC |
| `cluster.deleted` | warning | a cluster is deleted (external delete, or a finished destroy job) |
| `cluster.degraded` | warning | a cluster transitions to degraded (a node becomes NotReady) |
| `cluster.recovered` | info | a degraded cluster's nodes are all Ready again |
| `cluster.unreachable` | warning | the cluster apiserver cannot be contacted or queried |
| `cluster.reachable` | info | an unreachable cluster answers again |
| `gpu.health-degraded` | critical | the GPU metrics exporter reports an NVIDIA XID error (`reason`/`code` labels), an AMD `gpu_health` failure or an Intel `hw_status` problem (`reason`/`issue` labels) |
| `gpu.health-recovered` | info | the GPU XID error or vendor health problem clears |
| `app.uninstalled` | info | an app is uninstalled (Helm release or manifest app) |
| `node.cordon` / `node.uncordon` / `node.drain` / `node.remove` | info | the corresponding node action succeeds |
| `node.added` | info | a node is added to a cluster (VM created and joined) |
| `dns.zone-created` / `dns.zone-deleted` | info / warning | a DNS zone is created (or deleted together with its records) |
| `dns.zone-updated` / `dns.record-updated` | info | a DNS zone's SOA settings or a manual DNS record are updated |
| `dns.record-created` / `dns.record-deleted` | info | a manual DNS record is created or deleted |
| `network.pool-created` / `network.pool-deleted` | info / warning | an address pool is created or deleted |
| `network.pool-updated` | info | an address pool is updated |
| `pluto.scan-completed` | info (warning when findings > 0) | a Pluto deprecation scan finishes; body counts deprecated resources for the target version |
| `plugin.installed` | info | a drydock or barrelman plugin binary is installed (`kind` label: `drydock` \| `barrelman`) |
| `plugin.removed` | warning | a drydock or barrelman plugin binary is removed |
| `cluster.created` | info | a new cluster record is created by a deploy |
| `cluster.settings-updated` | info | a cluster's settings are saved |
| `vuln.scan-completed` | info / warning / critical by findings | a Trivy vulnerability scan finishes (severity escalates with high/critical counts; counts in body/labels) |
| `auth.login-failed` | warning | a sign-in attempt is rejected (invalid credentials, disabled account, bad token, or unmapped LDAP group; identifier label, no credential material) |
| `baremetal.host-added` | info | a bare-metal host is added to the inventory |
| `baremetal.host-removed` | warning | a bare-metal host is removed from the inventory |
| `domain.created` | info | a managed domain record is created |
| `domain.updated` | info | a managed domain record is updated |
| `domain.deleted` | warning | a managed domain record is deleted |
| `garbage.collected` | info | Bilge deleted stale objects (manual delete or automatic cleanup; body carries the deleted count) |
| `app.installed` | info | an app install finishes successfully |
| `app.install-failed` | critical | an app install fails or is cancelled (body carries the job error) |
| `app.updated` | info | an app update finishes successfully |
| `cluster.power-on` | info | a cluster's VMs are powered on |
| `cluster.power-off` | warning | a cluster's VMs are powered off |
| `auth.locked-out` | warning | a sign-in is locked out after repeated failures (account and ip labels, no credential material) |
| `token.created` | info | a personal API token is created |
| `token.revoked` | warning | a personal API token is revoked (own or by an admin) |
| `user.created` / `user.updated` / `user.deleted` | info / info / warning | a managed user changes |
| `group.created` / `group.updated` / `group.deleted` | info / info / warning | a group (permissions, members) changes |
| `quartermaster.credential-created` / `-rotated` / `-deleted` / `-due` | info / info / warning / warning | the credential vault changes (kind label, never secret material); `-due` fires when a credential is expired, expiring within 14 days or due for rotation |
| `settings.updated` | info | global settings are saved |
| `tls.certificate-expiring` | warning / critical | the served TLS certificate expires soon (at most once a day per severity; `notAfter`/`expiresInDays` labels) |
| `oidc.mapping-updated` | info | the directory group mapping changes |
| `barrelman.delivery-failed` | warning | a barrelman delivery failed (one alert per dispatch; never re-dispatched) |

There is no `test` event: test sends are not routed by rules — use
the **Send test alert** buttons in the scope editors (Settings →
Barrelmen, domain detail, cluster Barrelmen tab),
`POST /api/barrelmen/{name}/test`
(or the scoped test endpoints), or
`harbormaster barrelman test`. They deliver directly through the
chosen scope's barrelman config.

Every alert carries `title`, `body`, `clusterId`/`clusterName`,
`domain` (the cluster's domain), `jobId`, `action` (the job action
as in the Jobs view, e.g. `deploy`, `install`, `autoscaler`),
`error`, `timestamp`, and `labels` (`state` and `action` for job
events, `node`/`reason` for autoscaler events, plus `domain`, and
`scope` — the scope delivering the alert: `global`, `domain`, or
`cluster`).

## Routing rules

Each rule matches on five dimensions (empty = match all):

- `events` — event names/states: `job.started`, `job.completed`,
  `job.failed`, `job.cancelled`, the `autoscaler.scale-up` /
  `autoscaler.scale-down` events, or patterns — `job.*` (every job
  state) and action-qualified forms like `deploy.failed` or
  `install.*` (the job's action + state)
- `actions` — job actions as in the Jobs view: `deploy`, `destroy`,
  `clean`, `reconfigure`, `add-node`, `remove-node`, `start`,
  `stop`, `install`, `update`, `k8s-upgrade`, `vuln-scan`,
  `bundle-install`, `garbage-collect`.
  Combine with `events`: `job.failed` + `deploy` = failed deploys only.
  (Operational events above are selected directly via `events`;
  their own action values — `autoscaler`, `uninstall`, `pluto-scan`,
  `login`, `plugin`, `bilge`, … — still match here when named via the
  API.)
- `minSeverity` — `info` < `warning` < `critical`
- `clusters` — cluster IDs or names
- `domains` — domain names

Matching rules deliver the alert to every barrelman in `targets`
(one retry on plugin failure; delivery failures are logged with the
rule/target and never fail the job that produced the alert).

## Scopes: global, domain, cluster

Barrelmen can be set up in three scopes, each with its **own
unique settings** — enabled flag, per-barrelman connection configs,
message templates, and routing rules:

| Scope | Covers | Configured in | Stored in |
|---|---|---|---|
| HarborMaster (global) | every cluster | Settings → Barrelmen | settings store (`barrelmen` section; `settings.json` or `hm_settings` table) |
| Domain | every cluster in one domain | Domains view → domain detail → *Domain barrelmen* | the managed domain record (selected store); configuring an implicit domain makes it managed |
| Cluster | one cluster only | Cluster → *Barrelmen* tab | the cluster record |

**Scopes never inherit from each other.** There is no fallback
chain: a scope delivers only through barrelmen that scope itself
added and configured. To send a cluster's failures to its own
Telegram chat, enable the cluster scope, *Add to this scope* →
`telegram`, fill in that chat's token/ID, and add a rule targeting
it — the domain/global Telegram settings are neither read nor
rewritten by this. Different scopes may point the same barrelman
plugin at completely different endpoints; configuring the domain
scope never rewrites a cluster scope's settings, and vice versa.

Each scope also has its own triggers: cluster-scope rules only see
that cluster's events, domain-scope rules only events from
clusters in the domain, and global rules see everything (narrowed
further by their `clusters`/`domains` filters). Several scopes may
deliver the same event independently — e.g. a cluster chat, a
domain chat, and the global log each get the alerts their own
rules match.

**Reminders.** Each scope has its own *Reminder interval
(minutes)* (0 = off, max 10080). When set, warning/critical alerts
the scope delivers are re-delivered to the same rule targets on
that interval until a clearing info alert for the same cluster
and event family arrives (`job.completed` clears a job failure
for that action, `cluster.recovered` clears a degradation, …).
Reminders carry `reminder=true` / `reminderCount=N` labels for
templates. Pending reminders are kept in memory only — a restart
drops them, and the underlying condition re-alerts when it next
fires. Disabling a scope or zeroing its interval prunes its
pending reminders.

API (secrets are write-only here, exactly like the global
section — GET returns the `********` sentinel, PUT keeps the
stored value for empty/sentinel secret fields):

- `GET|PUT /api/clusters/{id}/barrelmen` — `barrelmen:cluster:read` / `:write`
- `POST /api/clusters/{id}/barrelmen/{name}/test` — test through the cluster scope
- `GET|PUT /api/domains/{domain}/barrelmen` — `barrelmen:domain:read` / `:write`
- `POST /api/domains/{domain}/barrelmen/{name}/test` — test through the domain scope

The Barrelmen view (header nav, next to Drydocks) is the plugin
catalog — installed barrelmen with the scopes each is configured
in, install/remove, fields and README viewers. It holds no
settings and no test buttons: configure each scope where it lives
(Settings, the domain detail, the cluster's Barrelmen tab — each
scope editor can add a specified barrelman to the scope and send
test alerts through it).

## Message templates

Each barrelman instance can define a Go `text/template` in its
connection config under the reserved key `template` (Settings →
Barrelmen → per-barrelman editor, with syntax highlighting). The
template renders against the alert **before** delivery and its
output replaces the alert body; titles (e.g. email subjects) stay
as generated. Templates are validated when settings are saved.

All available template values (the full `Alert` struct):

| Variable | Meaning |
|---|---|
| `.ID` | alert/job ID |
| `.Event` | event name (see the Events table above) |
| `.Severity` | `info` \| `warning` \| `critical` |
| `.Title` | generated alert title |
| `.Body` | alert body (the job error for failures; replaced by the rendered template) |
| `.ClusterID` | cluster primary key (empty for non-cluster alerts) |
| `.ClusterName` | cluster display name |
| `.Domain` | the cluster's domain |
| `.JobID` | originating job ID (empty for test alerts) |
| `.Action` | job action (deploy, install, …) |
| `.Error` | job error text (empty on success) |
| `.Timestamp` | alert time (Go `time.Time`; format with `printf`/`date`-style patterns, e.g. `{{ .Timestamp.Format "2006-01-02 15:04" }}`) |
| `.Labels` | string map: `state`, `action` (job events), `node`, `reason` (autoscaler events), `domain`, and `scope` (`global` \| `domain` \| `cluster` - set per delivering scope) |

Functions: `upper`, `lower`, `title`, `trim`, `quote`, `join`,
`default` (e.g. `{{ .Error | default "no error" }}`), plus the
standard `text/template` builtins (`printf`, `if`, `range`, …).

```gotemplate
[{{ .Severity | upper }}] {{ .Title }}
Cluster: {{ .ClusterName }} ({{ .ClusterID }}) in domain {{ .Domain }}
Scope: {{ .Labels.scope }} · Action: {{ .Action }}
{{ .Body }}
```

Rendered output is capped at 1 MiB. Templates do not receive the
connection config (no secrets in templates), and `template` itself
is a host-side reserved key — it is not passed to the plugin's
`Init`.

## Bundled barrelmen

| Barrelman | Channel | Connection fields |
|---|---|---|
| `log` (built-in) | JSON lines file in the data dir | `path` (optional, default `alerts.log`, must stay inside the data dir) |
| `telegram` | Telegram Bot API | `botToken` (required), `chatId` (required), `parseMode` (optional: `HTML` / `MarkdownV2`) |
| `email` | SMTP / STARTTLS | `host`, `port` (default 587), `username`, `password`, `from`, `to` (comma-separated), `useTLS` (default true) |
| `webhook` | HTTP POST/PUT JSON | `url`, `method` (POST/PUT), `headers` (JSON object string), `secret` (optional HMAC-SHA256 signing → `X-HarborMaster-Signature`) |

Each barrelman lives in its **own repository**
(`goharbormaster/barrelmen-<name>`; the email plugin's
repository is `goharbormaster/barrelman-email`); clone it into
`src/plugins/barrelmen/<name>/` locally (gitignored here, like the
drydock checkouts) and `buildplugins` builds it per-platform, or
start from the sibling `barrelmen-template/` repository. Install
more via the CLI/UI like drydocks
(`harbormaster barrelman install <file>`, file upload to
`POST /api/barrelmen`, or the UI console — all gated by
`barrelmen:manage`). A bare name (`harbormaster barrelman install
telegram`) resolves through the signed plugin index (see
[Drydocks](drydocks.md), "By name (index)") and downloads the
checksum-verified release binary instead; an existing local file
path still uploads directly. Plugin binaries are validated at install by
launching them and querying their schema. Each barrelman repository
carries a `release` workflow: a `v*` tag (or manual dispatch)
cross-builds `.hbp` binaries for the five default platforms and
publishes a GitHub Release with `checksums.txt` — see
[drydocks.md](drydocks.md#4-building--installing-your-plugin).

## Writing a barrelman plugin

Implement `pkg/plugins.Alerter` and serve it exactly like a drydock,
with `pkgplugins.AlerterPlugin` under the `alerter` service name:

```go
type MyBarrelman struct{ token string }

func (m *MyBarrelman) GetSchema() ([]pkgplugins.ConnFieldSchema, error) {
    return []pkgplugins.ConnFieldSchema{
        {Key: "token", Label: "API token", Type: "password", Required: true},
    }, nil
}

func (m *MyBarrelman) Init(config map[string]string) error {
    m.token = config["token"]
    return nil
}

func (m *MyBarrelman) Notify(alert pkgplugins.Alert) error {
    // deliver alert.Title/Body through your channel
    return nil
}

func main() {
    goplugin.Serve(&goplugin.ServeConfig{
        HandshakeConfig: pkgplugins.Handshake,
        Plugins: map[string]goplugin.Plugin{
            pkgplugins.AlerterPluginName: &pkgplugins.AlerterPlugin{Impl: &MyBarrelman{}},
        },
    })
}
```

Build it into `plugins/barrelmen/<os>/<arch>/<name>.hbp` (the
`buildplugins` tool picks up every module under
`src/plugins/barrelmen/`), upload it, configure its connection
fields in Settings → Barrelmen, route events to it, and hit
**Send test alert**.

## Security notes

- Connection values (bot tokens, SMTP passwords, webhook secrets)
  live in the settings store (`settings.json` `0600`, or the
  `hm_settings` table in SQL) for the global scope, in the
  domain record for a domain scope, and in the cluster record for
  a cluster scope. They are redacted as `********` in every API
  response (settings, cluster list/detail, scoped endpoints), and
  empty/sentinel submissions keep the stored value — same
  write-only semantics as plugin settings. Configuring one scope
  never reads or rewrites another scope's secrets. Secret fields also
  accept `qm:<credential-id>` (or use a schema `credential` field, which
  renders a Quartermaster picker): the reference is stored and resolved
  from Quartermaster only when the barrelman is invoked, in every scope.
- Dispatch failures never fail the underlying job; they are logged
  with rule/target context.
- The template engine is `text/template` with a fixed function set;
  templates receive only the alert data (no config, no secrets, no
  environment access).
