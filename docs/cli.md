# CLI reference

The `harbormaster` binary is both the server and the CLI — one
executable, no separate client install:

```bash
harbormaster <command> [arguments]
```

| Command | Purpose |
|---|---|
| `serve` | Start the Web UI + REST API server |
| `cluster` | Manage clusters (`list`, `create`, `delete`, `kubeconfig`) |
| `drydock` | Manage drydock plugins (`list`, `info`, `fields`, `install`, `delete`) |
| `barrelman` | Manage barrelman alert plugins (`list`, `info`, `fields`, `install`, `delete`, `test`) |
| `status` | Show background job status and logs |
| `credential get-token` | OIDC exec-credential helper for kubeconfigs (not interactive) |
| `config` | Manage CLI connection contexts (`view`, `set-context`, `use-context`, `get-contexts`, `delete-context`, `current-context`) |
| `completion` | Print a shell completion script (`bash`/`zsh`/`fish`/`powershell`) |
| `version` / `-v` / `--version` | Print the version |
| `help` / `-h` / `--help` | Print usage |

`serve` and `credential get-token` run locally; every other command
is a thin client over the REST API of a **running** server (start one
with `serve`, or point at a remote instance). Each subcommand accepts
`-h` for its own flags.

## Connecting: contexts, `--server` / `--token`

Like `kubectl` + kubeconfig, the CLI keeps named **contexts**
(server URL + bearer token) in a per-user config file —
`$HARBORMASTER_CONFIG`, else `harbormaster/config.yaml` under the
per-user config directory (`%AppData%` on Windows,
`~/Library/Application Support` on macOS, `$XDG_CONFIG_HOME` or
`~/.config` on Linux). The file is written owner-only (0600):

```bash
harbormaster config set-context home \
  --server https://hm.example.com --token <your-api-token> \
  --user admin --current
harbormaster config set-context lab --server http://127.0.0.1:8080
harbormaster config use-context lab
harbormaster cluster list          # talks to the lab server now
harbormaster config get-contexts   # * marks the current context
harbormaster config view           # resolved server + masked token
```

Resolution order for every API command: explicit `--server` /
`--token` flags > `HARBORMASTER_SERVER` / `HARBORMASTER_TOKEN` env >
the current context > built-in defaults. `set-context` merges into
an existing context (omitted fields keep their saved values) and
becomes current with `--current` (or when it is the first context);
`use-context`, `delete-context` and `current-context` manage the
selection. Settings → Server shows a ready-made snippet for the
server you are browsing. `config` is a purely local CLI command —
it is not available in the in-browser console.

All API-backed commands share two flags (env fallbacks in
parentheses):

| Flag | Env | Default | Meaning |
|---|---|---|---|
| `--server` | `HARBORMASTER_SERVER` | current context, else `http://127.0.0.1:8080` | API base URL |
| `--token` | `HARBORMASTER_TOKEN` | current context | Bearer token (the server assigns its group via `HARBORMASTER_TOKEN_GROUP`, default `admin`; that group must hold `api:access`) |

Commands run with the caller's permissions — the server enforces
RBAC per route (see [security.md](security.md)); e.g. `cluster list`
needs `clusters:read`, drydock install/remove needs
`drydocks:manage`. A `401` means unauthenticated (missing/expired
token); a `403` means the identity lacks the permission.

Cluster references everywhere accept a cluster **ID** or a (unique)
**name** — IDs are the primary key and duplicate names are allowed,
so an ambiguous name fails with `409`.

## HarborMaster-as-Code (export/plan/validate/apply)

A `harbor.yaml` file (schema: [`schemas/harbor.schema.json`](../schemas/harbor.schema.json),
editor autocomplete via the `# yaml-language-server: $schema=` comment
`export` stamps on line 1) describes desired fleet state — settings
subset, domains, clusters, apps — with secrets only ever as
`${ENV}` references, expanded client-side:

```bash
harbormaster export -o harbor.yaml   # live state -> file (redacted)
harbormaster validate -f harbor.yaml # schema + reference + secret checks, no server contacted
harbormaster plan -f harbor.yaml     # diff only: create/update/noop/blocked/removed-from-file per object
harbormaster plan -f harbor.yaml --json
harbormaster apply -f harbor.yaml    # reconcile via the API (waits for deploy jobs)
harbormaster apply -f harbor.yaml --check  # plan only, mutate nothing
harbormaster apply -f harbor.yaml --no-wait
```

`plan` exits `0` with no drift, `2` on drift (CI-friendly), `1` on
error. Cluster identity is the unique `name` per file (optional `id`
pin for stores with duplicate names); structural changes (platform,
pool sizes, node source) classify as `blocked`, objects missing from
the file as `removed-from-file`. Plaintext values in secret-looking
fields fail `validate`. `apply` executes the plan client-side in
domains → clusters → apps → settings order (blocked entries are
reported, never attempted; nothing is ever deleted), exits `1` when
anything failed or was blocked, and creates clusters with the
provision SSH credentials from `provision.ssh*` spec fields. Full
format and semantics: [as-code.md](as-code.md).

## `serve`

```bash
harbormaster serve [flags]
```

| Flag | Env | Default | Meaning |
|---|---|---|---|
| `--addr` | `HARBORMASTER_ADDR` | `:8080` | Listen address (e.g. `:8080`, `127.0.0.1:8080`); with TLS an address still on port 8080 moves to 8443 |
| `--tls-cert` | `HARBORMASTER_TLS_CERT_FILE` | - | TLS certificate (PEM); with `--tls-key` serves HTTPS, unset serves plain HTTP |
| `--tls-key` | `HARBORMASTER_TLS_KEY_FILE` | - | TLS private key (PEM), paired with `--tls-cert` |
| `--dns-addr` | `HARBORMASTER_DNS_ADDR` | - | Embedded DNS listener address (e.g. `127.0.0.1:53`); unset = off (zones/records still work) |
| `--dns-upstream` | `HARBORMASTER_DNS_UPSTREAM` | host resolvers | Upstream resolvers for non-authoritative queries, comma-separated |
| `--dns-allow` | `HARBORMASTER_DNS_ALLOW` | none | Clients allowed to recurse or AXFR, comma-separated IPs/CIDRs |
| `--dns-tsig` | `HARBORMASTER_DNS_TSIG` | - | AXFR TSIG keys `name:secret[:algorithm]`, comma-separated |
| `--ingress-addr` | `HARBORMASTER_INGRESS_ADDR` | - | App ingress relay listen address (e.g. `0.0.0.0:443`); proxies zone hostnames to the owning cluster's ingress |
| `--ingress-tls-cert` | `HARBORMASTER_INGRESS_TLS_CERT_FILE` | generated | TLS certificate for the ingress relay (self-signed generated for port 443) |
| `--ingress-tls-key` | `HARBORMASTER_INGRESS_TLS_KEY_FILE` | generated | TLS private key for the ingress relay |
| `--external-dns-token` | `HARBORMASTER_EXTERNAL_DNS_TOKEN` | - | Token enabling the ExternalDNS webhook at `/api/webhook/externaldns/<token>` |
| `--detached` | `HARBORMASTER_DETACHED` | `false` | Run in the background: re-execs detached (new session/process group), logs to `<data-dir>/harbormaster.log`, waits for `/healthz`, prints the PID and exits |
| `--store` | `HARBORMASTER_STORE` | `harbormaster.db` | Entity store DSN for **all** stores (settings, clusters, tokens, users, groups, jobs, domains, bare-metal hosts, Quartermaster vault, blueprints, network pools, DNS zones/records, metric samples): file path, `postgres://…`, `mysql://…` |
| `--quartermaster-key` | `HARBORMASTER_QUARTERMASTER_KEY` | — (required) | Quartermaster vault master key (32 bytes, base64 or hex); the server refuses to start without it. `--quartermaster-key-file` / `HARBORMASTER_QUARTERMASTER_KEY_FILE` read it from a file |
| `--data-dir` | `HARBORMASTER_DATA_DIR` | `.` | Base dir for `apps/`, `kubeconfigs/`, `plugins/`, `bundles/`, `credentials/` (legacy), relative store paths |
| `--log-level` | `HARBORMASTER_LOG_LEVEL` | `info` | `debug\|info\|warn\|error` |
| `--auth-token` | `HARBORMASTER_TOKEN` | — | Bearer token for API/CLI auth (prefer env) |
| `--auth-username` | `HARBORMASTER_AUTH_USERNAME` | — | Web UI login username |
| `--auth-password` | `HARBORMASTER_AUTH_PASSWORD` | — | Web UI login password (prefer env) |
| `--insecure-ssh-hostkey` | `HARBORMASTER_SSH_INSECURE_HOSTKEY` | `false` | Skip SSH host-key verification (lab only) |
| `--oidc-issuer-url` | `HARBORMASTER_OIDC_ISSUER_URL` | — | External OIDC issuer (SSO login) |
| `--oidc-client-id` | `HARBORMASTER_OIDC_CLIENT_ID` | — | OIDC client ID (secret via env only: `HARBORMASTER_OIDC_CLIENT_SECRET`) |
| `--oidc-redirect-url` | `HARBORMASTER_OIDC_REDIRECT_URL` | `<scheme>://<host>/auth/callback` | OIDC redirect override |
| `--default-group` | `HARBORMASTER_DEFAULT_GROUP` | `user` | Group for authenticated users without a mapped group |
| `--token-group` | `HARBORMASTER_TOKEN_GROUP` | `admin` | Group granted to the bearer token |

Notes:

- **Auth rule:** with no credentials configured the server only
  accepts loopback binds (and logs a warning); binding `:8080` or a
  LAN IP unauthenticated is refused. Configure at least one of
  token / username+password / OIDC / LDAP before exposing it.
- Persisted settings (on the selected store — `<data-dir>/settings.json`
  by default, or the `hm_settings` SQL table — managed in the
  Settings UI) override env/flags at startup for every section
  they set, address and store DSN included
  (`settings.ApplyServerStorage`, non-empty wins). With a SQL store
  the startup DSN itself is authoritative: restart with the new
  `HARBORMASTER_STORE`/`--store` value to relocate settings (an
  existing `settings.json` is imported once on the first SQL start).
  Address/store changes only take effect on restart; most other
  sections apply live on save.
- Graceful shutdown on `SIGINT`/`SIGTERM` (and via
  `POST /api/shutdown`, drained). Liveness: `GET /healthz`.
- Full deployment modes (systemd, Docker Compose, Helm): [`../INSTALL.md`](../INSTALL.md).
- Metric-history retention is env-only on the CLI:
  `HARBORMASTER_METRICS_HISTORY_DAYS` (default `7`, `0` disables, max `90`),
  also editable in Settings → Server & Logging.

## `cluster`

### `cluster list`

```bash
harbormaster cluster list [--server URL] [--token T]
```

Prints a table: `ID NAME DOMAIN PLATFORM NODES VIP STATUS`
(`VIP` = control-plane virtual IP from the provision config).

### `cluster create`

```bash
harbormaster cluster create -f <cluster.yaml> [--platform NAME]
    [--conn key=value ...] [--additional key=value ...]
    [--force] [--wait=false]
```

Registers **and deploys** a cluster from a bare `ClusterConfig`
file (`-f`, required; JSON or YAML, parsed strictly by
`model.LoadClusterConfig`): `clusterName`, `clusterDomain`,
`controlPlane`/`worker`/`lb` pools (CPU/RAM/disks/networks),
`provision` (`ControlVIP`, `PodCIDR`, `KubernetesVersion`, `CNI`,
`CRI` + `criFields`, `CSI` + `csiFields`, `GPU` + `gpuFields`, `SSHConfig`), plus optional
top-level `ingressAddress`, `garbageCollector` (Bilge settings),
`nodeAutoscaler`, `oidc` and `webhookAuth` sections mirroring the create
dialog. Start from
[`../examples/cluster.example.yaml`](../examples/cluster.example.yaml), a complete
bare-`ClusterConfig` example (it replaced a `ClusterRecord` JSON
dump that was never a valid `-f` input).

| Flag | Default | Meaning |
|---|---|---|
| `-f` | *(required)* | Cluster config file |
| `--platform` | `vmware-workstation` | Drydock plugin name |
| `--conn` | — | Plugin connection `key=value` (repeatable; schema via `drydock info`) |
| `--additional` | — | Plugin additional config `key=value` (repeatable) |
| `--force` | `false` | Force-recreate existing VMs |
| `--wait` | `true` | Stream job logs until the deployment finishes |

With `--wait` (default) the command follows the deploy job (2s
poll): output streams live, exit code is non-zero on job failure,
and `Ctrl+C` detaches — the job keeps running server-side (watch it
again with `status`). `--wait=false` returns immediately after
starting. Permission: `clusters:deploy` (the client posts to
`POST /api/deploy`).

### `cluster delete`

```bash
harbormaster cluster delete --name <id-or-name> [--wait=true]
```

Deletes the cluster record and its VMs through the drydock
(permission `clusters:delete`). `--wait=false` starts and returns.

### `cluster kubeconfig`

```bash
harbormaster cluster kubeconfig --name <id-or-name> [--out <path>]
```

Downloads the cluster kubeconfig to `--out` (default
`<name>.yaml` in the current directory). Requires
`clusters:kubeconfig` — for webhook-auth clusters use the UI's
"Webhook kubeconfig (24h token)" button instead (see
[oidc-clusters.md](oidc-clusters.md)).

## `drydock`

Drydock plugins are managed with the `drydock` command.

### `drydock list`

Prints `NAME OS/ARCH SIZE PATH` for plugins installed on the server.
(Requires `drydocks:read`.)

### `drydock info <name>`

Prints name, platform (`OS/Arch`), path, size, the first line of
the description, and every declared schema field group —
**connection**, **additional**, **per-node**, and **settings**
(key, type, required, label, target/default/placeholder/options
where present): the exact keys accepted by
`cluster create --conn/--additional`, the per-disk/per-network
params, and the Settings → Drydocks values.
Requires `drydocks:read` (it reads the plugin list).

### `drydock fields <name>`

Prints only the grouped field listing described above (all four
schema groups with type/required/target/default/placeholder/
options) without the binary metadata — handy in scripts.
Requires `drydocks:read`.

### `drydock install <name>|<author>/<repo>[@<version>]`

```bash
harbormaster drydock install vmware-workstation   # by name, via the plugin index
harbormaster drydock install goharbormaster/drydock-vmware-workstation@v1.2.0
harbormaster drydock install https://github.com/goharbormaster/drydock-vmware-workstation
harbormaster drydock install --from-source goharbormaster/drydock-vmware-workstation
```

Installs a community drydock plugin **onto the server**. The CLI
runs on *your* machine: it downloads (or builds) the binary locally,
verifies it, and uploads it through the server API — the server
never downloads or builds code itself.

- Spec forms: bare plugin `<name>` (resolved via the signed plugin
  index at `goharbormaster.github.io/index/plugins.json`, override
  `HARBORMASTER_PLUGIN_INDEX_URL`; a re-signing mirror also sets
  `HARBORMASTER_PLUGIN_INDEX_PUBKEY`), `<author>/<repo>`,
  `<author>/<repo>@<version>`, or a GitHub repo URL (version from
  `@…` or `--version`, default latest release; with `--from-source`,
  default `HEAD`).
- Release mode: picks the asset named
  `<repo>-<os>-<arch>[.hdp|.exe|.tar.gz|.tgz]` (bare name and
  `<repo>.tar.gz` fallbacks included) for the CLI host's platform
  (runtime GOOS/GOARCH) — run the CLI on the same OS/arch as the
  server, or use `--from-source` on the server host itself.
  SHA-256 verification against the release `checksums.txt`
  (or `sha256sums.txt`) is **required** unless
  `--allow-unverified` is passed.
- `--from-source`: shallow-clones the repo, finds the `package main`
  module (root preferred), and `go build`s it locally (needs `git`
  + Go toolchain).
- Requires `drydocks:manage` on the server.

### `drydock delete <name>`

Prompts for confirmation (`--yes` skips), then removes the plugin
from the server. (`remove` is an alias.) Requires
`drydocks:manage`.

## `barrelman`

Barrelmen are alerting plugins (RPC binaries under
`plugins/barrelmen/<os>/<arch>/`, plus the built-in `log` sink):
they receive job/cluster events matched by routing rules in
Settings → Barrelmen and deliver them to channels (Telegram,
email, webhook, …). See [barrelmen.md](barrelmen.md).

```bash
harbormaster barrelman list
harbormaster barrelman info telegram
harbormaster barrelman fields telegram      # connection fields to configure
harbormaster barrelman install ./telegram.hbp --name telegram
harbormaster barrelman install telegram   # by name via plugin index (release download)
harbormaster barrelman test telegram --severity warning --title "hello"
harbormaster barrelman test telegram --cluster edge-01   # cluster scope
harbormaster barrelman test telegram --domain prod       # domain scope
harbormaster barrelman delete telegram --yes
```

`list`/`info`/`fields` require `barrelmen:read`;
`install`/`delete` require `barrelmen:manage` (admin-equivalent:
installing executes the uploaded binary), `test` requires
`barrelmen:write`. The plural
`barrelmen` works as an alias for the command. Enabling and
per-barrelman connection/template configuration live in
Settings → Barrelmen (`barrelmen` section of `settings.json`,
env bootstrap `HARBORMASTER_BARRELMEN_ENABLED`). Barrelmen also
exist in per-domain and per-cluster scopes — each scope unique,
with its own settings and permissions
(`barrelmen:domain:read|write`, `barrelmen:cluster:read|write`);
test sends pick a scope with `--cluster`/`--domain`. See
[barrelmen.md](barrelmen.md#scopes-global-domain-cluster).

## `status`

```bash
harbormaster status [--cluster <id-or-name>]
```

Prints `State: … | Progress: N% | Stage: …` followed by the job log
lines. With `--cluster`, that cluster's current/last job; without,
any currently running job. Handy in scripts and right after a
detached (`--wait=false`) create/deploy. Requires `clusters:read`.

## `credential get-token`

```bash
harbormaster credential get-token --issuer <url>
    [--server URL] [--token TOKEN]
    [--data-dir DIR] [--subject SUB] [--client-id ID]
```

The **exec credential plugin** that HarborMaster-generated OIDC
kubeconfigs invoke: prints exactly one `ExecCredential` JSON
document to stdout (diagnostics go to stderr) so `kubectl` can
authenticate to clusters trusting the configured issuer. Refresh
tokens live in Quartermaster as `oidc-refresh-token` system records
(captured via the broker flow — see
[oidc-clusters.md](oidc-clusters.md)); the legacy
`<data-dir>/credentials/oidc.json` file is imported once. With
`--server`/`--token` (or `HARBORMASTER_SERVER` / `HARBORMASTER_TOKEN`)
the helper resolves the credential through the running server's
`POST /api/auth/exec-token` endpoint (`quartermaster:use`, works across
HA replicas); without it, it reads the vault/data dir locally (offline
fallback). The client secret is read from
`HARBORMASTER_OIDC_CLIENT_SECRET` at runtime and never persisted.
`--subject`/`--client-id` default to
the most recently stored credential for the issuer. This command
is meant to be called by client-go, not interactively.

## `version` / `help`

`harbormaster version` (aliases `-v`, `--version`) prints the binary
version (kept in sync with the Helm chart and frontend package —
see [RELEASES.md](../RELEASES.md)). `help` (aliases `-h`, `--help`)
prints top-level usage; every subcommand accepts `-h` for its flags.

## Examples

```bash
# Server (loopback dev instance, token-authenticated)
HARBORMASTER_TOKEN=s3cret harbormaster serve --addr 127.0.0.1:8080

# Detached background server (logs: <data-dir>/harbormaster.log)
HARBORMASTER_TOKEN=s3cret harbormaster serve --detached --addr 127.0.0.1:8080

# …elsewhere:
export HARBORMASTER_SERVER=http://127.0.0.1:8080
export HARBORMASTER_TOKEN=s3cret

harbormaster cluster list
harbormaster drydock info vmware-workstation
harbormaster cluster create -f cluster.yaml --conn baseURL=http://127.0.0.1:8697
harbormaster status --cluster demo          # after a detached create
harbormaster cluster kubeconfig --name demo --out demo.kubeconfig
KUBECONFIG=demo.kubeconfig kubectl get nodes

harbormaster drydock install SomeAuthor/harbormaster-proxmox
harbormaster drydock delete harbormaster-proxmox
```

## Shell completion

`harbormaster completion <shell>` prints a completion script with
all commands, subcommands, and flags — install once for Tab
completion in your terminal:

```bash
harbormaster completion bash >> ~/.bashrc   # bash
harbormaster completion zsh > "${fpath[1]}/_harbormaster"  # zsh (or source it from .zshrc)
harbormaster completion fish > ~/.config/fish/completions/harbormaster.fish  # fish
harbormaster completion powershell >> $PROFILE  # PowerShell
```

The scripts are also registered for the `h10r` name where the shell
supports it, so a symlinked/renamed binary completes the same way.

## UI console

The web UI carries a hidden console at the bottom of the window:
hover (or tap) the bottom edge to slide it up. Type a `harbormaster`
command and press Enter — it runs server-side as a child CLI process
with your credentials forwarded (session cookie, or bearer token if
you authenticated the browser that way), so the same per-command
RBAC permissions apply as in a terminal (`cluster list` needs
`clusters:read`, `cluster delete` needs `clusters:delete`,
`drydock install` needs `drydocks:manage`, and so on). Tab
completes commands, subcommands, flags, and — where a name is
expected — cluster/drydocks names; ↑/↓ moves through suggestions and
command history. `serve` and `credential` are blocked (a nested
server and token printing don't belong in a web page); output is
capped and commands time out after 2 minutes.

## See also

- [Installation](../INSTALL.md) — server deployment modes
- [Settings](settings.md) — every env var and `settings.json` section
- [Security](security.md) — authentication and RBAC permissions
- [OIDC cluster connections](oidc-clusters.md) — brokered credentials and the exec plugin wiring
- [Drydocks](drydocks.md) — writing drydock plugins against the SDK
