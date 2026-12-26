# Installation

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logos/icons/logo-128-dark.png">
    <img src="assets/logos/icons/logo-128.png" width="72" alt="HarborMaster logo">
  </picture>
</p>

Three server deployment shapes, one binary and config model: Linux
binary + systemd, standalone Docker Compose, or Helm in Kubernetes
(optionally managing its own cluster) — plus native macOS/Windows
workstation binaries for local setups (below). Configuration: flags
+ `HARBORMASTER_*` env;
persisted settings (on the selected store — `<data-dir>/settings.json`
by default, or SQL) override sections they set at startup. Token and
local password stay env-only. Most settings changes
apply live except listen address and store DSN (restart-required).
See [docs/settings.md](docs/settings.md).

| Mode | Best for | Assets |
|---|---|---|
| Linux binary + systemd | Bare-metal/VM hosts you administer | [`deploy/systemd/`](deploy/systemd/) |
| Docker Compose | Quick standalone instance on one host | [`deploy/standalone/`](deploy/standalone/), [`Dockerfile`](deploy/docker/Dockerfile) |
| Helm chart | Inside Kubernetes, incl. managing its own cluster | [`deploy/helm/harbormaster/`](deploy/helm/harbormaster/) |
| macOS / Windows binary | Local workstation / development instance | Release binaries (below); or Docker Desktop with the image above |

Distribution packages (`.deb`/`.rpm`/`.apk`, Homebrew formula, winget
manifests) are built for every release — see
[`deploy/packages/`](deploy/packages/) for the install commands.

## macOS and Windows (workstation setups)

Release binaries are published for `darwin`/`windows` × `amd64`/`arm64`,
and drydock/barrelman plugin releases build `windows/arm64` assets too
(Windows ARM hosts run the server and plugins natively). The binaries are not
code-signed/notarized: macOS Gatekeeper may block the download
(quarantine attribute — remove with
`xattr -d com.apple.quarantine ./harbormaster`, or Control-click → Open
once), and Windows SmartScreen may warn about an unknown publisher
(“More info” → “Run anyway”). Verify downloads against `checksums.txt`
first (`shasum -a 256 -c checksums.txt` on macOS, `Get-FileHash` on
Windows).

```bash
# macOS (zsh/bash)
chmod +x harbormaster-darwin-arm64
export HARBORMASTER_AUTH_USERNAME=admin
export HARBORMASTER_AUTH_PASSWORD='choose-a-long-password'
export HARBORMASTER_QUARTERMASTER_KEY="$(openssl rand -hex 32)"
./harbormaster-darwin-arm64 serve --addr 127.0.0.1:8080 --data-dir ~/harbormaster-data
# add --detached to run in the background (logs: <data-dir>/harbormaster.log)
```

```powershell
# Windows (PowerShell 7)
$env:HARBORMASTER_AUTH_USERNAME = "admin"
$env:HARBORMASTER_AUTH_PASSWORD = "choose-a-long-password"
$env:HARBORMASTER_QUARTERMASTER_KEY = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLower()
.\harbormaster-windows-amd64.exe serve --addr 127.0.0.1:8080 --data-dir C:\harbormaster-data
# add --detached to run in the background (logs: <data-dir>\harbormaster.log)
```

Notes that apply to both:

- **Loopback bind + auth anyway**: bind `127.0.0.1:8080` as above for a
  workstation instance; the same auth rules apply (the Quartermaster
  key above is always required — see
  [docs/settings.md](docs/settings.md)).
- **Host tools**: native binaries shell out to `helm`/`kubectl`/`git`
  from `PATH` (macOS: `brew install helm kubectl git`; Windows:
  `winget install Kubernetes.helm Kubernetes.kubectl Git.Git`). If you
  would rather not install them, run the Docker image via Docker
  Desktop instead — it bundles them (README Quickstart).
- **Env lifetime**: exported variables live in that terminal session;
  a `--detached` child inherits them at launch. For a persistent
  service, use `launchd` (macOS) / Task Scheduler or a Windows service
  wrapper with the env set, or pass `--quartermaster-key-file` pointing
  at a `0600` key file (macOS/Linux) / user-acl-protected file (Windows).
- **Data dir**: keep it somewhere durable and backed up (it holds the
  store, kubeconfigs, apps and plugins) — `~/harbormaster-data` /
  `C:\harbormaster-data` in the examples above. The Windows
  `liveness` checks and health endpoint are identical:
  `http://127.0.0.1:8080/healthz`.

## Before you start

- **Authentication is required for non-loopback binds.** Configure at
  least one: bearer token (`HARBORMASTER_TOKEN`), local login
  (`HARBORMASTER_AUTH_USERNAME`/`_PASSWORD`), LDAP, or external OIDC.
  Without any credential, `serve` refuses non-loopback binds; a
  loopback bind runs unauthenticated, with a warning. See
  [docs/security.md](docs/security.md).
- **Host tools on `PATH`:** app installs shell out to `helm` and
  `kubectl`. Syncing git app repositories also needs `git`. The Docker
  image bundles `helm`, `kubectl`, `git`, Pluto, and Trivy (Pluto/Trivy
  SHA-256-verified; `helm`/`kubectl` pinned-version downloads), plus
  `kubelogin` and `aws-iam-authenticator` exec plugins for imported
  OIDC/IAM clusters. On systemd hosts, install what you use. Drydock
  plugins may need additional hypervisor tooling (see
  [docs/drydocks.md](docs/drydocks.md)).
- **Drydock plugin binaries** live under
  `<data-dir>/plugins/drydocks/<os>/<arch>/` (`<name>.hdp`, optional
  `<name>.md`) in every mode, or are uploaded via the Drydocks UI /
  `harbormaster drydock install`. Drydock plugins live in their own
  repositories; clone one into `src/plugins/drydocks/<name>/` locally
  (gitignored here) and `buildplugins` builds it per-platform.
- **Network reachability:** SSH (22) to nodes of clusters it
  provisions/joins; Kubernetes API (6443) of every managed/imported
  cluster. Optional listeners: the embedded DNS server (`--dns-addr`,
  UDP/TCP 53 by default) and the app ingress relay (`--ingress-addr`,
  HTTP/HTTPS 80/443 by default) — both off unless configured.
- **Builtin app catalog and bundles are generated.** `apps/` and
  `bundles/` are gitignored, produced from
  [`scripts/apps/apps.yaml`](scripts/apps/apps.yaml) and
  [`scripts/bundles/bundles.yaml`](scripts/bundles/bundles.yaml) (git
  submodules - clone with `--recurse-submodules` or run
  `git submodule update --init`) by
  `go run ./cmd/tools/makebuiltinapps` (`make apps`) into
  `apps/builtin/` and `go run ./cmd/tools/makebuiltinbundles`
  (`make bundles`) into `bundles/builtin/`. Docker builds generate
  them in-image. Source/systemd installs must run the generators and
  install the trees under `<data-dir>/apps/` and `<data-dir>/bundles/`.
  See [docs/apps-structure.md](docs/apps-structure.md) and
  [docs/bundles.md](docs/bundles.md).

### Sizing

One server instance (running jobs are in-memory; sessions persist in the store).
Guidance measured with the highload sweep (JSON store; re-runnable
via `go test -tags highload ./internal/backend/ -run TestHighload`).
These are automated-test measurements on synthetic data, not
production benchmarks:

| Clusters (job records) | CPU | RAM | Notes |
|---|---|---|---|
| ≤ 100 (≤ 5k) | 1 | 512 MB | JSON default store is plenty |
| ≤ 1,000 (≤ 10k) | 1–2 | 1 GB | Lists ~10 ms, overview ~3 ms, >1,000 req/s mixed load |
| ≤ 5,000 (≤ 100k) | 2–4 | 2 GB | Job lists ~50–115 ms; consider SQL |
| ≤ 10,000 (≤ 100k) | 4 | 4 GB | Cluster list ~112 ms, heap < 80 MB; SQL recommended |

JSON stores load datasets into memory and filter/sort per request,
so latency grows with cluster/job counts; the SQL store
(`postgres://`/`mysql://`) pushes filtering to the database and is
the right choice past ~1,000 clusters. Disk: ~250 bytes per job
record in JSON (~25 MB per 100k records), plus kubeconfigs, app
packages, and plugin binaries under the data dir.

## First sign-in

With auth configured, opening the UI shows the login screen:

![Login screen](assets/screenshots/login.png)

- **Local login**: username/password from env. `HARBORMASTER_AUTH_EMAIL`
  (or the profile email in user settings) is accepted as an alias.
- **LDAP**: directory username or email.
- **SSO button**: shown when an OIDC provider is configured.

## Mode 1: Linux binary + systemd

### Get the artifacts

**From a release** (see [RELEASES.md](RELEASES.md)): loose binaries
`harbormaster-<os>-<arch>` for linux/darwin/windows × amd64/arm64 (no
archives), one `harbormaster-plugins.tar.gz` (the `drydocks/` tree for
linux/amd64, linux/arm64, windows/amd64, windows/arm64, darwin/amd64,
darwin/arm64), and SHA-256 `checksums.txt`. Release
binaries embed the frontend. No catalog asset is published — generate
`apps/` from a checkout (`make apps`) for the Install step below, or
upload apps in the UI.

```bash
sha256sum -c checksums.txt   # verify before installing anything
mv harbormaster-<os>-<arch> harbormaster
mkdir plugins && tar xzf harbormaster-plugins.tar.gz -C plugins   # -> plugins/drydocks/<os>/<arch>/
```

**Or build from source** (Go 1.27+, Node 22; drydock plugins are
separate repositories — clone any you want into
`src/plugins/drydocks/<name>/` first). Build the frontend *first* — it is embedded in
the Go binary; skipping this yields a binary whose Web UI returns 503:

```bash
cd frontend && npm ci && npm run build && cd ..
go build -trimpath -o harbormaster ./cmd/harbormaster
go run ./cmd/tools/buildplugins        # -> plugins/drydocks/<os>/<arch>/*.hdp
make apps                              # generate the apps/ catalog tree
make bundles                           # generate the bundles/ tree
```

### Install

```bash
# Layout: binary under /opt; writable data (incl. apps/ catalog and plugins)
# under /var/lib/harbormaster (`HARBORMASTER_DATA_DIR` in the unit).
sudo useradd --system --home-dir /var/lib/harbormaster harbormaster
sudo install -d -o harbormaster -g harbormaster /opt/harbormaster /var/lib/harbormaster/apps /var/lib/harbormaster/plugins /etc/harbormaster
sudo cp harbormaster /opt/harbormaster/
sudo cp -r apps/. /var/lib/harbormaster/apps/
sudo cp -r plugins/drydocks /var/lib/harbormaster/plugins/
sudo chown -R harbormaster:harbormaster /var/lib/harbormaster/apps /var/lib/harbormaster/plugins
sudo cp deploy/systemd/harbormaster.env.example /etc/harbormaster/harbormaster.env
sudoedit /etc/harbormaster/harbormaster.env     # set secrets
sudo chmod 0600 /etc/harbormaster/harbormaster.env
sudo cp deploy/systemd/harbormaster.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now harbormaster
```

Unit binds `127.0.0.1:8080` — put a TLS reverse proxy in front beyond
loopback, or serve HTTPS directly with `--tls-cert`/`--tls-key` (Settings →
Server & Logging shows and imports the certificate). Logs:
`journalctl -u harbormaster`. Health:
`curl -fs http://127.0.0.1:8080/healthz`.

**Upgrade:** replace binary and plugins (and `apps/` catalog under the
data dir if regenerated), then `sudo systemctl restart harbormaster`.
State files in `/var/lib/harbormaster` are untouched.

## Mode 2: Docker Compose (standalone)

```bash
cd deploy/standalone
cp .env.example .env        # fill in secrets (token and/or login)
docker compose up -d --build
```

- UI: `http://127.0.0.1:8080` (loopback-only port mapping).
- State in the `harbormaster-data` volume at `/data`.
- Stage drydock binaries under `./plugins/drydocks/<os>/<arch>/`
  (bind-mounted read-write at `/data/plugins`). The image bundles
  `kubectl`, `helm`, `git`, Pluto, Trivy, `virsh` (libvirt drydock),
  `kubelogin`, and `aws-iam-authenticator`.
- Published image instead of building: point `image:` at
  `ghcr.io/goharbormaster/harbormaster:<version>`, drop the `build:` block,
  then `docker compose up -d`.
- Update: `docker compose pull` (published image), or pull sources and
  `docker compose up -d --build`.

## Mode 3: Helm chart (in Kubernetes)

```bash
# Published image + chart (multi-arch), or build/push your own image first
helm install harbormaster oci://ghcr.io/goharbormaster/charts/harbormaster \
  -n harbormaster --create-namespace \
  --set image.repository=ghcr.io/goharbormaster/harbormaster \
  --set image.tag=<version> \
  --set secrets.authToken="$(openssl rand -hex 24)" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=harbormaster.example.com
```

Own image instead: `docker build -t <registry>/harbormaster:<tag> .`,
then install the chart from `deploy/helm/harbormaster`.

**First admin login:** set `secrets.authPassword`, or the chart
generates a password on first install (`admin.username`, default
`admin`) into `<release>-initial-admin-secret`, reused across upgrades:

```bash
kubectl -n harbormaster get secret harbormaster-initial-admin-secret \
  -o jsonpath='{.data.password}' | base64 -d
```

Key values: `config.*` (non-secret env config incl. OIDC, LDAP,
repositories), `secrets.*` / `existingSecret` (incl.
`ldapBindPassword`), `admin.*` (initial-admin generation),
`settings` (raw `settings.json` map, incl. `plugins.<name>`),
`persistence` (data PVC), `pluginsHostPath` (drydock binaries at
`<dataDir>/plugins`), `ingress.*`, `rbac.manageOwnCluster`, `dex.*`
(optional bundled Dex). Full annotated list:
[deploy/README.md](deploy/README.md). Cluster-side identity (apiserver
OIDC at provision, brokered exec credentials, webhook token auth,
bundled Dex): [docs/oidc-clusters.md](docs/oidc-clusters.md).

### Managing the cluster it runs in (in-cluster mode)

With `rbac.manageOwnCluster=true` (default), the chart grants the
ServiceAccount broad ClusterRole rights — **effectively cluster-admin;
enable only if HarborMaster should manage its host cluster.** Register
the host cluster with kubeconfig value `incluster` (pod ServiceAccount
token; no file needed):

```bash
TOKEN=...  # bearer token with clusters:create (default token group: admin)
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"incluster","kubeconfig":"incluster"}' \
  http://<harbormaster-host>/api/clusters/import
```

UI/API can then inspect the host cluster and install/uninstall apps
into it. External clusters keep working via pasted kubeconfigs.

```bash
helm upgrade harbormaster oci://ghcr.io/goharbormaster/charts/harbormaster -n harbormaster
helm uninstall harbormaster -n harbormaster   # deletes chart PVC too — back up /data first, or use persistence.existingClaim
```

## Development quickstart (from source)

Prerequisites: Go 1.27+, Node 22. Drydock plugins live in their own
repositories — clone any you want into `src/plugins/drydocks/<name>/`
(gitignored here) to build them locally. Build the frontend first — the binary embeds it;
without it the UI returns 503:

```bash
cd frontend && npm ci && npm run build && cd ..   # embedded UI
make apps                                               # generate apps/builtin catalog
make bundles                                            # generate bundles/builtin
./scripts/build_plugins.sh   # or scripts\build_plugins.ps1 on Windows
HARBORMASTER_TOKEN=dev-token \
HARBORMASTER_AUTH_USERNAME=admin HARBORMASTER_AUTH_PASSWORD=dev-pass \
HARBORMASTER_QUARTERMASTER_KEY="$(openssl rand -hex 32)" \
  go run ./cmd/harbormaster serve --addr 127.0.0.1:8080
```

Without credentials, `serve` refuses non-loopback binds. CLI talks to
the same server (`harbormaster cluster list`,
`harbormaster drydock list|install|delete`, …) via a saved connection
context (`harbormaster config set-context home --server … --token …
--current`, kubectl-style), `--server`/`--token` flags, or
`HARBORMASTER_SERVER`/`HARBORMASTER_TOKEN` env — see
[docs/cli.md](docs/cli.md). Useful `make` targets: `build`, `run`,
`test`, `vet`, `typecheck`, `apps`, `plugins`, `docker`, `helm-lint`,
`helm-template`. Rules: [CONTRIBUTING.md](CONTRIBUTING.md).

## Configuration

Resolved by `internal/config` from flags + env (`harbormaster serve -h`
lists flags); persisted settings (selected store, see below) override
sections they set at startup. Most settings changes apply live; listen
address and store
DSN are restart-required. Full env-var table and every settings
section: [docs/settings.md](docs/settings.md). Auth/RBAC:
[docs/security.md](docs/security.md). Supported single-instance
topology, backup/restore and upgrade notes: [docs/ha.md](docs/ha.md).

SSH host-key skipping is not a global Settings tab: toggle it per
cluster in **Cluster Settings**. `HARBORMASTER_SSH_INSECURE_HOSTKEY` /
`--insecure-ssh-hostkey` sets only the server-wide startup default.

## Verifying the installation

```bash
curl -fs http://127.0.0.1:8080/healthz            # liveness
curl -fs -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/clusters
HARBORMASTER_TOKEN=$TOKEN harbormaster cluster list
```

Sign in (see *First sign-in*), import or create a cluster, and check
Drydocks view lists binaries for your platform.

## Data directory layout

Paths are relative to `--data-dir` (default `.`). With a file store
outside the data dir, auxiliary JSON stores sit next to the cluster
store file. With a SQL store (`postgres://`/`mysql://` via
`HARBORMASTER_STORE`), **every** entity — settings, clusters, tokens,
users, groups, jobs, domains, bare-metal hosts, Quartermaster vault,
blueprints, network pools, DNS zones and records, metric samples —
lives in tables on the one selected database; the first SQL start
imports existing JSON files once and renames them to `*.migrated`.

| Path | Contents |
|---|---|
| `harbormaster.db` (default DSN) / `clusters.json` (empty-DSN fallback) | Cluster store, JSON content for file DSNs (or `postgres://`/`mysql://` via `HARBORMASTER_STORE`) |
| `settings.json` (0600, JSON store only) | Persisted settings (see [docs/settings.md](docs/settings.md)); SQL store: `hm_settings` table |
| `api-tokens.json` (0600, JSON store only) | Personal API-token hashes (plaintext shown once at generation); SQL store: `api_tokens` table |
| `users.json` / `groups.json` (0600, JSON store only) | Managed users (bcrypt hashes) and groups; SQL store: `users`/`groups` tables |
| `jobs.json` (0600, JSON store only) | Job-history records; SQL store: `jobs`/`job_groups` tables. Retention: `HARBORMASTER_JOBS_RETENTION_DAYS` |
| `domains.json` (0600, JSON store only) | Managed domain records (see [docs/domains.md](docs/domains.md)); SQL store: `domains` table |
| `baremetal-hosts.json` (0600, JSON store only) | Bare-metal inventory with per-host SSH user/password/key (write-only over API); managed from a cluster's Nodes tab — see [docs/node-autoscaling.md](docs/node-autoscaling.md#bare-metal-hosts-not-autoscaled); SQL store: `baremetal_hosts` table |
| `quartermaster.json` (0600, JSON store only) | Encrypted Quartermaster vault — SSH secrets, generic secrets, API tokens, and system records (OIDC refresh tokens, per-cluster webhook secrets, webhook signing key); SQL store: `quartermasters` table. Requires `HARBORMASTER_QUARTERMASTER_KEY`/`--quartermaster-key` (or key file) |
| `networks.json`, `dns-zones.json`, `dns-records.json` (0600, JSON store only) | Address pools and DNS zones/records (see [docs/networks.md](docs/networks.md)); SQL store: network pools, DNS zones and records tables |
| `metric-samples.json` (0600, JSON store only) | Stored metric-history samples (one per cluster per minute; retention `HARBORMASTER_METRICS_HISTORY_DAYS`, default 7, 0 disables, max 90); SQL store: metric samples table |
| `credentials/` (dir 0700) | Legacy only since 1.2: `oidc.json` is imported once into Quartermaster system records at startup and renamed `oidc.json.migrated`; `webhook-signing.key` is imported once and then ignored - see [docs/oidc-clusters.md](docs/oidc-clusters.md). Never commit |
| `avatars/` | Per-user avatar images (named by subject hash) |
| `kubeconfigs/` | Imported/provisioned kubeconfig files (0600) |
| `apps/builtin/` | Generated builtin catalog (from `scripts/apps/apps.yaml`; `make apps`) |
| `bundles/builtin/` | Generated builtin bundles (from `scripts/bundles/bundles.yaml`; `make bundles`) |
| `bundles/<id>/` | Uploaded bundles (`<id>.yaml` + `README.md`) |
| `bundles/repos/<slug>/<id>/` | Bundles synced from app repositories (`<id>.yaml` + `README.md`) |
| `apps/` | Custom uploaded app packages (dirs and `.tgz`/`.tar.gz`) |
| `app-repos/<slug>/` | Clones of git app repositories configured in Settings → Apps |
| `plugins/drydocks/<os>/<arch>/` | Drydock plugin binaries (`<name>.hdp`) + optional `<name>.md` |
| `tools/pluto/`, `tools/trivy/` | Downloaded Pluto/Trivy scanner binaries (when not found on `PATH` and download allowed) |
| `themes/<name>/` | Runtime-pluggable frontend themes (see [docs/themes.md](docs/themes.md)) |

## Troubleshooting

- **Refuses to start on `:8080`/LAN IP** — no credentials configured.
  Set a token and/or login, or bind loopback.
- **Web UI 503 ("React frontend not built")** — binary built without
  the frontend. Run `npm run build` in `frontend/` *before*
  `go build` (UI is embedded at build time).
- **App catalog empty** — check `<data-dir>/apps/builtin/` exists. On a
  fresh checkout, `apps/` is generated and gitignored: run `make apps`
  (`go run ./cmd/tools/makebuiltinapps`), then restart (dev) or copy
  the tree to `<data-dir>/apps/` (systemd). Docker builds generate
  `apps/builtin` in-image (`deploy/docker/Dockerfile`). The same
  applies to builtin bundles: `make bundles`
  (`go run ./cmd/tools/makebuiltinbundles`) → `<data-dir>/bundles/builtin/`.
- **Drydock missing in UI** — binary absent, wrong OS/arch folder, or
  not executable. Check `<data-dir>/plugins/drydocks/<os>/<arch>/`
  and server logs; `harbormaster drydock list` shows what the server sees.
- **App installs / repo sync fail** — `helm`/`kubectl` missing from
  `PATH` (bundled in Docker image; install on systemd hosts). Git
  app-repository sync also needs `git` on `PATH`.
- **Settings change ignored** — listen address and store DSN are
  restart-required; most other sections apply live (see
  [docs/settings.md](docs/settings.md)).
- **OIDC secret / LDAP bind password not saving** — write-only fields:
  responses carry `********`; submitting it or an empty value keeps
  the stored secret. Same rule for secret-looking plugin settings.

## See also

- [Documentation index](docs/README.md) — every guide in one place
- [Settings](docs/settings.md) · [Security & RBAC](docs/security.md) ·
  [CLI reference](docs/cli.md) · [Architecture](docs/architecture.md)
- [Drydocks](docs/drydocks.md) — writing drydock plugins ·
  [App catalog](docs/apps-structure.md) ·
  [App repositories](docs/app-repositories.md)
- [OIDC cluster connections](docs/oidc-clusters.md) — brokered OIDC,
  apiserver OIDC at provision time, webhook authentication, Helm Dex
- [Networks and DNS](docs/networks.md) · [DNS server setup](docs/dns-server.md) ·
  [Quartermaster](docs/quartermaster.md) · [App bundles](docs/bundles.md) ·
  [Bilge](docs/bilge.md)
- [Node autoscaling (Experimental)](docs/node-autoscaling.md) ·
  [Domains](docs/domains.md) · [Themes](docs/themes.md)
- [Deployment assets](deploy/README.md) — annotated Helm values and
  standalone/systemd asset notes
- [CONTRIBUTING.md](CONTRIBUTING.md) · [RELEASES.md](RELEASES.md) ·
  [CHANGELOG.md](CHANGELOG.md) / [`changelogs/`](changelogs/)
