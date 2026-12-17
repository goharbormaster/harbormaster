# HarborMaster (h10r)

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logos/logo-with-caption-512-dark.png">
    <img src="assets/logos/logo-with-caption-512.png" width="240" alt="HarborMaster">
  </picture>
</p>

**One helm for your whole fleet: provision, steer, and scale self-managed
Kubernetes clusters — without stitching together a desktop UI, a GitOps
controller, and a separate autoscaler.**

<p align="center">
  <a href="https://github.com/goharbormaster/harbormaster/actions/workflows/ci-go.yml"><img src="https://github.com/goharbormaster/harbormaster/actions/workflows/ci-go.yml/badge.svg" alt="Go CI"></a>
  <a href="https://github.com/goharbormaster/harbormaster/actions/workflows/ci-frontend.yml"><img src="https://github.com/goharbormaster/harbormaster/actions/workflows/ci-frontend.yml/badge.svg" alt="Frontend CI"></a>
  <a href="https://github.com/goharbormaster/harbormaster/actions/workflows/ci-gitleaks.yml"><img src="https://github.com/goharbormaster/harbormaster/actions/workflows/ci-gitleaks.yml/badge.svg" alt="Secret scan"></a>
  <a href="https://github.com/goharbormaster/harbormaster/actions/workflows/helm.yml"><img src="https://github.com/goharbormaster/harbormaster/actions/workflows/helm.yml/badge.svg" alt="Helm chart"></a>
  <a href="https://github.com/goharbormaster/harbormaster/releases"><img src="https://img.shields.io/github/v/release/goharbormaster/harbormaster?sort=semver&color=326ce5" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue.svg" alt="License: Apache 2.0"></a>
  <img src="https://img.shields.io/badge/golang-00ADD8?logo=go&logoColor=white" alt="Golang">
  <img src="https://img.shields.io/badge/kubernetes-326ce5?logo=kubernetes&logoColor=white" alt="Kubernetes">
  <img src="https://img.shields.io/badge/react-61DAFB?logo=react&logoColor=black" alt="React">
  <img src="https://img.shields.io/badge/typescript-3178C6?logo=typescript&logoColor=white" alt="TypeScript">
  <img src="https://img.shields.io/badge/vite-646CFF?logo=vite&logoColor=white" alt="Vite">
  <img src="https://img.shields.io/badge/tailwindcss-06B6D4?logo=tailwindcss&logoColor=white" alt="Tailwind CSS">
  <img src="https://img.shields.io/badge/docker-2496ED?logo=docker&logoColor=white" alt="Docker">
  <img src="https://img.shields.io/badge/helm-0F1689?logo=helm&logoColor=white" alt="Helm">
  <a href="#contributors"><img src="https://img.shields.io/badge/all_contributors-1-orange.svg?style=flat-square" alt="All Contributors"></a>
</p>

HarborMaster is a self-hosted Kubernetes control plane in a single Go
binary — embedded React UI, REST API, CLI, and job engine in one
executable. No agent runs inside your clusters: it talks to them
directly over kubeconfig (client-go) and provisions nodes over SSH
with kubeadm. Drydock plugins (standalone RPC binaries) create the
VMs underneath; HarborMaster handles everything above them.
HarborMaster is built to flex around your stack: provisioning
(drydocks) and alerting (barrelmen) are community-extensible
plugins — add a platform or a notification channel without forking
the core.

**Status:** v1.0.0 “Maiden Voyage” is code-complete and passed
pre-release verification on 2026-12-16 (builds, tests, vulnerability
scans, Helm/Docker smoke tests); freshly tagged and released
privately on 2026-12-16 from current `main` (including the
provisioner package-lock fixes); all repositories are public as
of 2026-12-16 —
see [RELEASES.md](RELEASES.md).

> **Note:** HarborMaster is currently maintained by a single human.
> Fixes and releases are applied as soon as possible on a best-effort
> basis — there is no SLA and no commercial support (see
> [SUPPORT.md](SUPPORT.md)).

## Screenshots

<p align="center">
  <img src="assets/screenshots/clusters.png" alt="HarborMaster clusters view" width="900">
</p>

*Fleet overview — registered clusters with live health status,
domains, node counts, and search/filtering.*

<p align="center">
  <img src="assets/screenshots/create-cluster.png" alt="HarborMaster create cluster" width="900">
</p>

*Create cluster — drydock platform, per-node disks and networks,
CNI/CRI selection, and OIDC options rendered from plugin schemas.*

<p align="center">
  <img src="assets/screenshots/apps.png" alt="HarborMaster app catalog" width="900">
</p>

*App catalog — built-in Helm, Kustomize, and manifest apps with
dependency-aware installs and one-click updates.*

<p align="center">
  <img src="assets/screenshots/monitoring.png" alt="HarborMaster monitoring dashboards" width="900">
</p>

*Monitoring — fleet, domain, and cluster dashboards with capacity
and health breakdowns.*

<p align="center">
  <img src="assets/screenshots/barrelmen.png" alt="HarborMaster barrelmen alert routing" width="900">
</p>

*Barrelmen — alert routing per global/domain/cluster scope with
templates, rules, and reminder intervals.*

<p align="center">
  <img src="assets/screenshots/theme-neongrid-dark.png" alt="HarborMaster Neon Grid dark theme" width="900">
</p>

*Themes — four built-in families × dark/light (Neon Grid shown),
plus runtime-pluggable themes and language packs.*

## The problem

Running a small fleet means stitching together four or five tools,
each with its own credentials, upgrades, and concepts:

- A desktop UI per machine, per cluster — nothing shared.
- Provisioning scripts or a heavyweight fleet manager to build nodes.
- A separate GitOps/app-delivery system with its own RBAC and secrets.
- A cluster autoscaler that only targets cloud node pools, not the
  self-managed VM and bare-metal nodes you actually have.
- Vulnerability scanning, upgrade checks, and job logs scattered
  across more dashboards.

HarborMaster consolidates the daily work — cluster lifecycle,
resource operations, application delivery, and node autoscaling —
behind one binary, one store, one RBAC model, and one job engine
with live logs.

## Key features

### The helm: multi-cluster lifecycle

- **Register any cluster**: import a kubeconfig, connect external
  clusters (including OIDC with brokered refresh tokens and
  exec-plugin kubeconfigs for `kubelogin` / cloud authenticators), or
  create new ones end to end.
- **Provision**: drydock plugins create VMs (hypervisor, cloud, or
  bare metal); HarborMaster joins them over SSH with kubeadm,
  kube-vip control-plane VIP, a selectable CNI, and a selectable
  container runtime (CRI catalog apps — containerd by default,
  CRI-O and friends via their catalog install scripts). Per-disk
  layouts (LVM or parted, idempotent scripts) and per-node
  network/disk parameters come from each plugin's schema. No
  hypervisor handy? Deploy onto existing VMs you already have —
  same bootstrap, no drydock creation. Destroying can optionally
  kubeadm-reset the nodes first (checkbox in the confirm dialog)
  before the cluster unregisters.
- **Operate**: start/stop/reboot/destroy, stepwise kubeadm upgrades
  with Pluto manifest compatibility checks, effective status
  (a cluster with NotReady nodes reads *Degraded*), and domains to
  group the fleet.
- **Bare-metal inventory**: fixed-capacity hosts tracked per cluster,
  added manually over SSH with per-host credentials — never invented
  or removed by automation.

### Resources, state, and scans

- Browse every resource kind, edit YAML in place, and stream pod logs.
- **Monitoring view**: fleet-, domain-, and cluster-scoped capacity
  and utilization dashboards (animated KPIs, charts, and live trends)
  over the same cached snapshot as the Prometheus exporter.
- Full job history with live logs for deploys, upgrades, and app
  installs.
- Vulnerability scanning with Trivy (pinned, SHA-256-verified,
  auto-scans on a schedule) and manifest deprecation checks with
  Pluto — shown where the workloads are.

### Application delivery (CD)

- Built-in catalog (generated from `scripts/apps.yaml`, 50+ apps:
  ingress, GitOps, storage, observability, databases) deployed as
  Helm charts or raw/kustomize manifests.
- Declared per-app fields (passwords, passwords generated on first
  install and reused on upgrade, replica counts) validated before
  anything runs.
- Requirement groups: suggested companions are surfaced, required
  ones installed automatically.
- Custom app repositories from git or local directories, synced into
  the same catalog.

### Node autoscaling (Experimental)

- Each node is represented by a pinned placeholder Pod; unschedulable
  demand, node pressure, and sustained CPU/memory utilization are the
  signals — the same consolidation idea cloud autoscalers use, aimed
  at self-managed nodes instead of cloud instance types.
- Per-cluster min/max workers, cooldowns, and one action per tick;
  scale-up reuses the normal Add Node job (drydock VM → disk prep →
  kubeadm join), scale-down drains and removes the last VM worker.
- Bare-metal hosts are capacity, not inventory to manage: the
  autoscaler never touches them.

### Security and extensibility

- Local users and tokens, OIDC SSO, native LDAP/LDAPS sign-in (plus
  an optional bundled Dex OIDC provider via Helm), per-cluster
  webhook authentication with short-lived kubeconfigs, and one RBAC
  model (roles → groups → permissions) enforced by the API and
  mirrored in the UI.
- **In-browser console + Prometheus exporter**: hover the bottom
  edge for a terminal that runs `harbormaster` commands with your
  permissions (Tab completion included); `GET /metrics` serves
  Prometheus text exposition when enabled in Settings → Metrics;
  barrelman alert plugins (log, Telegram, email, webhook) notify on
  job and cluster events with per-barrelman message templates.
  Barrelmen are community-writable plugins on the same SDK
  ([docs/barrelmen.md](docs/barrelmen.md)); the log sink, Telegram,
  email and webhook barrelmen ship ready-made.
- Drydock plugin SDK over RPC with schema-driven forms (connection,
  additional, per-node network/disk) — the bundled VMware Workstation
  plugin is the reference implementation. HarborMaster ships with a
  fleet of ready-made drydocks, and drydocks are written by the
  community against the public SDK; see
  [docs/drydocks.md](docs/drydocks.md) to build your own.

### Installing drydocks and barrelmen

Drydocks (provisioning) and barrelmen (alerting) install from their
GitHub releases — SHA-256-verified — with one CLI command each (needs
the `drydocks:manage` / `barrelmen:manage` permission):

```bash
# Drydock by repo slug, or by bare name via the plugin index:
harbormaster drydock install goharbormaster/drydock-vmware-workstation
harbormaster drydock install proxmox
harbormaster drydock list

# Barrelman by repo slug, or by bare name via the plugin index:
harbormaster barrelman install goharbormaster/barrelmen-telegram
harbormaster barrelman install email
harbormaster barrelman list
```

Installed plugins appear in the Drydocks and Barrelmen views. Drydock
connection settings are filled in per cluster (create form / Cluster
Settings); barrelmen are configured per scope (Settings → Barrelmen,
domain detail, or a cluster's Barrelmen tab). You can also upload a
plugin binary from either view, or build your own with the templates
in [`drydock-template`](https://github.com/goharbormaster/drydock-template)
and [`barrelmen-template`](https://github.com/goharbormaster/barrelmen-template)
— see [docs/drydocks.md](docs/drydocks.md) and
[docs/barrelmen.md](docs/barrelmen.md).

## Architecture

```mermaid
flowchart TD
  subgraph clients["Clients"]
    ui["Web UI<br/>React SPA · themes · i18n packs"]
    cli["h10r CLI<br/>contexts · completion · console in the UI"]
    api["REST API<br/>Swagger / OpenAPI"]
  end

  subgraph hm["HarborMaster server (single binary)"]
    auth["Auth & RBAC<br/>local users · tokens · OIDC · LDAP<br/>domains · groups · roles"]
    jobs["Jobs engine<br/>deploy · upgrade · install · scan · scale<br/>live logs · per-job cancel"]
    prov["Provisioner step 1: prepare<br/>hostname · hosts · CRI runtime · kubelet<br/>disk layouts"]
    prov2["Provisioner step 2: bootstrap<br/>kube-vip · kubeadm init · joins<br/>CNI install · kubeconfig fetch"]
    catalog["App catalog<br/>builtin + git repositories<br/>Helm / manifest / kustomize"]
    pcni["Provisioning apps<br/>CNI · CRI · LB · OIDC providers"]
    barrel["Barrelmen dispatch<br/>global / domain / cluster scopes<br/>rules · templates · retries"]
    obs["Monitoring + exporter<br/>cached snapshots · GET /metrics"]
    store[("Unified store<br/>JSON files or Postgres/MySQL<br/>settings included")]
  end

  subgraph plugins["Plugins (go-plugin RPC .hdp / .hbp)"]
    dry["Drydocks<br/>VMware · Proxmox · Hetzner · EC2<br/>Docker · Incus · libvirt · vSphere"]
    alerts["Barrelmen<br/>Telegram · email · webhook · log"]
  end

  subgraph infra["Infrastructure"]
    hv["Hypervisors & cloud APIs"]
    bm["Bare-metal hosts<br/>fixed capacity, SSH inventory"]
  end

  subgraph cluster["Target Kubernetes cluster"]
    cps["Control planes<br/>etcd · apiserver · kube-vip VIP"]
    wks["Workers"]
    runtime["Container runtime per node<br/>containerd (builtin) or CRI-O (catalog)"]
    net["CNI per cluster<br/>Flannel · Calico · Cilium · custom"]
    apps["Apps + workloads<br/>scans: Pluto + Trivy"]
  end

  clients -->|"HTTPS"| auth
  auth --> jobs
  jobs --> prov
  prov --> prov2
  prov -->|"go-plugin RPC:<br/>CreateVM / power / destroy"| dry
  dry --> hv
  hv -->|"nodes come up with SSH"| bm
  bm -->|"SSH prepare + kubeadm join"| wks
  prov -->|"installs selected CRI<br/>on every node"| runtime
  prov2 -->|"SSH: kube-vip · init · join"| cps
  prov2 -->|"installs selected CNI"| net
  cps --> wks
  jobs --> catalog
  catalog -->|"helm / kubectl subprocesses"| apps
  catalog --> pcni
  pcni -->|"CNI + CRI install scripts"| prov
  jobs -->|"job / cluster events"| barrel
  barrel --> alerts
  obs -->|"snapshot reads + probes"| cps
  obs -.->|"scraped by Prometheus"| clients
  auth --> store
  jobs --> store
  catalog --> store
```

State lives in the data directory (JSON-file store by default) or an
external Postgres/MySQL database when `HARBORMASTER_STORE` is set —
every entity, settings included, follows the one selected store —
alongside kubeconfigs, plugin binaries, and credentials. Jobs (deploy, upgrade, app install, scan,
scale) run server-side with streamed logs and are visible to every
operator — leave mid-deploy and reattach later with `status`.

## Requirements

One HarborMaster server instance (sessions and running jobs are
in-memory; scale the host, not replicas), plus network reachability
to nodes/clusters it manages. Sized from the highload sweep
(`go test -tags highload ./internal/backend/ -run TestHighload`, JSON
store, 16-core host) — automated tests on synthetic data, not
production measurements:

| Scale | Clusters | Job records | CPU | RAM | Store |
|---|---|---|---|---|---|
| Small | ≤ 100 | ≤ 5k | 1 | 512 MB | JSON default |
| Medium | ≤ 1,000 | ≤ 10k | 1–2 | 1 GB | JSON default |
| Large | ≤ 5,000 | ≤ 100k | 2–4 | 2 GB | SQL recommended |
| Very large | ≤ 10,000 | ≤ 100k | 4 | 4 GB | SQL recommended |

At 1,000 clusters / 10k jobs, lists answer in ~10 ms and a mixed
16-worker load sustains ~1,280 req/s (p95 ~30 ms). At 10,000
clusters / 100k jobs, lists take ~110 ms, the overview ~35 ms, and
heap stays under 80 MB — comfortable, but JSON filtering runs
in-process per request, so prefer Postgres/MySQL beyond ~1,000
clusters. Disk is dominated by the data directory: job records run
~250 bytes each in JSON (~25 MB per 100k), plus kubeconfigs, app
packages, and plugin binaries.

## Quickstart

Fastest path — the published Docker image (UI, API, `helm`/`kubectl`/
`git`, Pluto, Trivy, and cloud exec authenticators bundled):

```bash
docker run -d --name harbormaster -p 127.0.0.1:8080:8080 \
  -v harbormaster-data:/data \
  -e HARBORMASTER_AUTH_USERNAME=admin \
  -e HARBORMASTER_AUTH_PASSWORD='choose-a-password' \
  -e HARBORMASTER_QUARTERMASTER_KEY="$(openssl rand -hex 32)" \
  ghcr.io/goharbormaster/harbormaster:1.0.1 \
  serve --data-dir /data

# UI/API: http://127.0.0.1:8080   (health: /healthz)
curl http://127.0.0.1:8080/healthz
```

Or Helm, inside a cluster (optionally managing that same cluster):

```bash
helm install harbormaster oci://ghcr.io/goharbormaster/charts/harbormaster \
  -n harbormaster --create-namespace \
  --set image.repository=ghcr.io/goharbormaster/harbormaster \
  --set image.tag=1.0.1 \
  --set secrets.authToken="$(openssl rand -hex 24)" \
  --set secrets.quartermasterKey="$(openssl rand -hex 32)" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=harbormaster.example.com
```

Then register your first cluster — import a kubeconfig, connect via
OIDC, or create one with a drydock plugin. Full modes (systemd,
Docker Compose from a checkout, upgrades, troubleshooting):
[`INSTALL.md`](INSTALL.md).

## CLI: `harbormaster` (h10r)

One binary is both server and client — no separate install. Like
`kubectl`, the CLI keeps named connection **contexts** (server +
token) in a per-user config file and switches between them with a
command:

```bash
harbormaster config set-context home --server http://127.0.0.1:8080 --token <your-api-token> --current

harbormaster serve --detached        # optional background server (logs: <data-dir>/harbormaster.log)
harbormaster completion bash >> ~/.bashrc   # optional shell Tab completion

harbormaster cluster list
harbormaster cluster create -f cluster.yaml --conn baseURL=http://127.0.0.1:8697
harbormaster status --cluster demo        # follow a detached deploy job
harbormaster cluster kubeconfig --name demo --out demo.kubeconfig
KUBECONFIG=demo.kubeconfig kubectl get nodes

harbormaster drydock info vmware-workstation
harbormaster drydock install goharbormaster/drydock-vmware-workstation
```

Autoscaler state and scale events live in the UI (Cluster Settings →
Node Autoscaler) and in job history — `harbormaster status` streams
the scale job's logs in the terminal. Full reference:
[`docs/cli.md`](docs/cli.md).

## Contributors

<!-- ALL-CONTRIBUTORS-LIST:START - Do not remove or modify this section -->
<!-- prettier-ignore-start -->
<!-- markdownlint-disable -->
<table>
  <tbody>
    <tr>
      <td align="center" valign="top" width="14.28%"><a href="https://github.com/JoePeach88"><img src="https://avatars.githubusercontent.com/u/37154508?v=4&size=100" width="100px" height="100px" alt="Egor"/><br /><sub><b>Egor</b></sub></a><br /><a href="https://github.com/goharbormaster/harbormaster/commits?author=JoePeach88" title="Code">💻</a> <a href="https://github.com/goharbormaster/harbormaster/commits?author=JoePeach88" title="Documentation">📖</a> <a href="#infra-JoePeach88" title="Infrastructure (Hosting, Build-Tools, etc)">🚇</a> <a href="#maintenance-JoePeach88" title="Maintenance">🚧</a></td>
    </tr>
  </tbody>
</table>

<!-- markdownlint-restore -->
<!-- prettier-ignore-end -->

<!-- ALL-CONTRIBUTORS-LIST:END -->

This project follows the [all-contributors](https://github.com/all-contributors/all-contributors) specification. Contributions of any kind welcome!

## Roadmap

See [`ROADMAP.md`](ROADMAP.md) for what's planned next, and
where the product goes from here.

## Contributing and license

Contributions are welcome — bug reports, feature requests, drydock
plugins, catalog apps, and docs. Start with
[`CONTRIBUTING.md`](CONTRIBUTING.md); the
[documentation index](docs/README.md) covers installation, settings,
security, drydocks, barrelmen, and the autoscaler in depth.

HarborMaster is released under the
[Apache License 2.0](LICENSE). No account, subscription, or per-seat
gate stands between you and any core feature — that is a stated
non-goal, not a pricing tier.
