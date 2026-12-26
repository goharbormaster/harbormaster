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
  <a href="https://github.com/goharbormaster/harbormaster/actions/workflows/docker.yml"><img src="https://github.com/goharbormaster/harbormaster/actions/workflows/docker.yml/badge.svg" alt="Docker image"></a>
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
Provisioning (drydocks) and alerting (barrelmen) are plugins, so you
can add a platform or a notification channel without forking the
core.

**Status:** v1.1.0 is the latest release on the 1.x “Maiden Voyage”
line (v1.0.0 shipped 2026-12-16, v1.0.1 on 2026-12-17, v1.1.0 on
2026-12-21); v1.2.0 is in development on the tree - see
[RELEASES.md](RELEASES.md) and the [changelog](CHANGELOG.md).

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

<p align="center">
  <img src="assets/screenshots/structure.png" alt="HarborMaster cluster structure" width="900">
</p>

*Structure - app dependency graph, drilling into each app's Kubernetes objects.*

<p align="center">
  <img src="assets/screenshots/networks.png" alt="HarborMaster networks and address pools" width="900">
</p>

*Networks - address pools per domain with gateway, VLAN, allocation range and live usage.*

<p align="center">
  <img src="assets/screenshots/dns.png" alt="HarborMaster DNS zones and records" width="900">
</p>

*DNS - zones with derived and manual records, served by the embedded DNS server.*

<p align="center">
  <img src="assets/screenshots/bundles.png" alt="HarborMaster app bundles" width="900">
</p>

*Bundles - curated app sets with a structure preview and one ordered install.*

<p align="center">
  <img src="assets/screenshots/bilge.png" alt="HarborMaster Bilge garbage collector" width="900">
</p>

*Bilge - stale pods, jobs, orphans, CRDs, PVCs, PVs and namespaces reviewed before cleanup.*

<p align="center">
  <img src="assets/screenshots/vulns.png" alt="HarborMaster vulnerability scans" width="900">
</p>

*Vulnerabilities - persisted Trivy scan results per image, with usage and severity filters.*

<p align="center">
  <img src="assets/screenshots/quartermaster.png" alt="HarborMaster Quartermaster credential vault" width="900">
</p>

*Quartermaster - the credential vault: kinds, references, rotation and expiry.*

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
- **Networks & DNS**: underlay address pools with live usage, an
  authoritative DNS for every managed domain (forward and PTR zones,
  generated and manual records), an embedded DNS listener, an
  ExternalDNS webhook provider, and an ingress relay that makes
  `https://app.example.com/` work in home labs without MetalLB or
  nginx. See [docs/networks.md](docs/networks.md).

### Resources, state, and scans

- Browse every resource kind, edit YAML in place, and stream pod logs.
- **Monitoring view**: fleet-, domain-, and cluster-scoped capacity
  and utilization dashboards (animated KPIs, charts, and live trends)
  over the same cached snapshot as the Prometheus exporter. Trends are
  backed by server-side metric-history samples (per cluster and minute,
  surviving reloads and shared across HA replicas) with a configurable
  retention (`HARBORMASTER_METRICS_HISTORY_DAYS` or Settings →
  Server & Logging; default 7 days, 0 disables, 90-day cap).
- Full job history with live logs for deploys, upgrades, and app
  installs.
- **Bilge garbage collector**: per-cluster tab that scans for stale
  objects — finished pods and jobs, orphans, unused CRDs, PVCs and PVs —
  and deletes only what you confirm (UID-matched). Per-type Safe/Dangerous
  rules and a protection window control what automatic cleanup may remove;
  CRDs and volumes are Dangerous by default. See
  [docs/bilge.md](docs/bilge.md).
- Vulnerability scanning with Trivy (pinned, SHA-256-verified,
  auto-scans on a schedule) and manifest deprecation checks with
  Pluto — shown where the workloads are.

### Application delivery (CD)

- Built-in catalog (generated from `scripts/apps/apps.yaml`, 71 apps:
  ingress, GitOps, storage, observability, databases) deployed as
  Helm charts or raw/kustomize manifests.
- Per-app fields (a password generated on first install and reused on
  upgrade, replica counts) are validated before anything runs, and app
  values/manifests support `{{ Quartermaster.<name-or-id> }}` /
  `{{ qm:<id> }}` credential templating. The install dialog previews the
  structure the app will create (graph or grouped list), releases report
  `pending` until their workloads are ready, and installed Helm releases
  can load and edit their current values. Apps tables are sortable and
  multi-select.
- Requirement groups: suggested companions are surfaced, required
  ones installed automatically.
- Custom app repositories from git or local directories, synced into
  the same catalog.
- **App bundles**: curated, ordered app sets (11 built-ins) installed by a
  wizard that runs each app after the previous release is ready, with
  `a|b` alternatives and your own uploads. See
  [docs/bundles.md](docs/bundles.md).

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
  model (groups → permissions) enforced by the API and mirrored in the
  UI — builtin groups `admin`, `operator`, `user`, `network-admin` and
  `developer` (builtin groups are immutable via the API).
- **Quartermaster credential vault**: encrypted entries referenced as
  `qm:<id>` anywhere (plugin configs, settings secrets, webhook secrets,
  app values), a `credential` schema field type with a picker, vault-backed
  OIDC refresh tokens and webhook secrets, and a server-backed
  `credential get-token --server` (with local fallback). See
  [docs/quartermaster.md](docs/quartermaster.md).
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
harbormaster barrelman install goharbormaster/barrelman-telegram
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

Module-level map generated from this repository with
[gitdiagram](https://gitdiagram.com/goharbormaster/harbormaster);
each node links to its source file. The full interaction scheme
(clients → auth → jobs → provisioner → plugins → cluster) lives in
[`docs/architecture.md`](docs/architecture.md).

```mermaid
%% Generated by https://gitdiagram.com/goharbormaster/harbormaster
flowchart TD

subgraph group_experience["Web and CLI"]
  node_web["React console<br/>[App.tsx]"]
  node_authui["Login and session<br/>[AuthProvider.tsx]"]
  node_cli["HarborMaster CLI<br/>[root.go]"]
end

subgraph group_control["API and identity"]
  node_api["REST API routes<br/>[routes.go]"]
  node_server["Backend server<br/>[server.go]"]
  node_auth["Authentication and RBAC<br/>[directory.go]"]
end

subgraph group_fleet["Cluster operations"]
  node_clusterops["Cluster lifecycle<br/>[clusters.go]"]
  node_k8s["Kubernetes access<br/>[client.go]"]
  node_provision["Node provisioning<br/>[provisioner.go]"]
  node_drydock["VM providers<br/>[main.go]"]
  node_ssh["SSH node access<br/>[ssh.go]"]
  node_autoscale["Node autoscaling"]
  node_ascode["HarborMaster as Code<br/>[ascode.go]"]
  node_dnssrv["Embedded DNS and ingress relay<br/>[internal/dns]"]
end

subgraph group_delivery["Apps and extensions"]
  node_appsui["App catalog UI"]
  node_apps["Application manager<br/>[manager.go]"]
  node_scans["Vulnerability and deprecation scans<br/>[scan.go]"]
  node_barrelmen["Alert routing<br/>[barrelmen.go]"]
  node_bundles["App bundles<br/>[internal/apps/bundles.go]"]
  node_bilge["Bilge garbage collector<br/>[internal/k8s/garbage.go]"]
end

subgraph group_platform["State and telemetry"]
  node_jobs["Job engine<br/>[jobs.go]"]
  node_storage[("Unified persistence<br/>[storage.go]")]
  node_monitoring["Monitoring and metrics<br/>[metrics.go]"]
  node_qm["Quartermaster vault<br/>[internal/quartermaster/vault.go]"]
end

node_operator(("Operator"))
node_cluster{{"Managed Kubernetes cluster"}}
node_plugin["Drydock plugin"]
node_host["VM or bare-metal host"]
node_store[("JSON or SQL store")]
node_scanner["Trivy and Pluto tools"]

node_operator -->|"uses console"| node_web
node_web -->|"checks session"| node_authui
node_web -.->|"calls REST API"| node_api
node_operator -->|"runs commands"| node_cli
node_cli -.->|"uses API"| node_api
node_api -->|"routes requests"| node_server
node_api -->|"checks permissions"| node_auth
node_api -->|"dispatches cluster routes"| node_clusterops
node_clusterops -.->|"operates clusters"| node_k8s
node_clusterops -.->|"starts provisioning"| node_provision
node_provision -->|"requests VMs"| node_drydock
node_drydock -->|"dispatches provider calls"| node_plugin
node_provision -->|"bootstraps nodes"| node_ssh
node_ssh -->|"runs node commands"| node_host
node_k8s -->|"connects directly"| node_cluster
node_autoscale -->|"manages placeholders"| node_cluster
node_appsui -->|"requests catalog actions"| node_api
node_api -->|"dispatches app handlers"| node_apps
node_apps -->|"installs workloads"| node_k8s
node_apps -->|"tracks installs"| node_jobs
node_scans -->|"scans workloads"| node_cluster
node_scans -->|"invokes scan tools"| node_scanner
node_barrelmen -.->|"dispatches alerts"| node_plugin
node_ascode -.->|"exports plans"| node_cluster
node_server -->|"opens backend"| node_storage
node_storage -->|"reads and writes"| node_store
node_monitoring -->|"collects metrics"| node_cluster
node_server -->|"serves monitoring routes"| node_monitoring
node_dnssrv -->|"answers DNS for managed domains"| node_cluster
node_bilge -->|"scans and cleans stale objects"| node_cluster
node_bundles -->|"installs ordered app sets"| node_apps
node_qm -->|"resolves credentials at use time"| node_server

click node_web "https://github.com/goharbormaster/harbormaster/blob/main/frontend/src/App.tsx"
click node_authui "https://github.com/goharbormaster/harbormaster/blob/main/frontend/src/auth/AuthProvider.tsx"
click node_cli "https://github.com/goharbormaster/harbormaster/blob/main/internal/cmd/root.go"
click node_api "https://github.com/goharbormaster/harbormaster/blob/main/internal/backend/routes.go"
click node_server "https://github.com/goharbormaster/harbormaster/blob/main/internal/backend/server.go"
click node_auth "https://github.com/goharbormaster/harbormaster/blob/main/internal/auth/directory.go"
click node_clusterops "https://github.com/goharbormaster/harbormaster/blob/main/internal/backend/handlers/clusters.go"
click node_k8s "https://github.com/goharbormaster/harbormaster/blob/main/internal/k8s/client.go"
click node_provision "https://github.com/goharbormaster/harbormaster/blob/main/internal/provisioner/provisioner.go"
click node_drydock "https://github.com/goharbormaster/harbormaster/blob/main/internal/drydocks/main.go"
click node_ssh "https://github.com/goharbormaster/harbormaster/blob/main/internal/ssh/ssh.go"
click node_autoscale "https://github.com/goharbormaster/harbormaster/blob/main/internal/k8s/node_placeholder.go"
click node_appsui "https://github.com/goharbormaster/harbormaster/blob/main/frontend/src/features/apps/AppsCatalogView.tsx"
click node_apps "https://github.com/goharbormaster/harbormaster/blob/main/internal/apps/manager.go"
click node_jobs "https://github.com/goharbormaster/harbormaster/blob/main/internal/jobs/jobs.go"
click node_scans "https://github.com/goharbormaster/harbormaster/blob/main/internal/trivy/scan.go"
click node_barrelmen "https://github.com/goharbormaster/harbormaster/blob/main/internal/barrelmen/barrelmen.go"
click node_ascode "https://github.com/goharbormaster/harbormaster/blob/main/internal/ascode/ascode.go"
click node_storage "https://github.com/goharbormaster/harbormaster/blob/main/internal/storage/storage.go"
click node_monitoring "https://github.com/goharbormaster/harbormaster/blob/main/internal/backend/handlers/metrics.go"
click node_dnssrv "https://github.com/goharbormaster/harbormaster/blob/main/internal/dns/server.go"
click node_bilge "https://github.com/goharbormaster/harbormaster/blob/main/internal/k8s/garbage.go"
click node_bundles "https://github.com/goharbormaster/harbormaster/blob/main/internal/apps/bundles.go"
click node_qm "https://github.com/goharbormaster/harbormaster/blob/main/internal/quartermaster/vault.go"

classDef toneNeutral fill:#f8fafc,stroke:#334155,stroke-width:1.5px,color:#0f172a
classDef toneBlue fill:#dbeafe,stroke:#2563eb,stroke-width:1.5px,color:#172554
classDef toneAmber fill:#fef3c7,stroke:#d97706,stroke-width:1.5px,color:#78350f
classDef toneMint fill:#dcfce7,stroke:#16a34a,stroke-width:1.5px,color:#14532d
classDef toneRose fill:#ffe4e6,stroke:#e11d48,stroke-width:1.5px,color:#881337
classDef toneIndigo fill:#e0e7ff,stroke:#4f46e5,stroke-width:1.5px,color:#312e81
classDef toneTeal fill:#ccfbf1,stroke:#0f766e,stroke-width:1.5px,color:#134e4a
class node_web,node_authui,node_cli toneBlue
class node_api,node_server,node_auth,node_store toneAmber
class node_clusterops,node_k8s,node_provision,node_drydock,node_ssh,node_autoscale,node_ascode,node_dnssrv toneMint
class node_appsui,node_apps,node_scans,node_barrelmen,node_bundles,node_bilge toneRose
class node_jobs,node_storage,node_monitoring,node_qm,node_operator,node_cluster,node_plugin,node_host,node_scanner toneIndigo
```

State lives in the data directory (JSON-file store by default) or an
external Postgres/MySQL database when `HARBORMASTER_STORE` is set —
every entity, settings included, follows the one selected store —
alongside kubeconfigs, plugin binaries, seeded bundles and legacy
credentials. Jobs (deploy, upgrade, app install, bundle-install,
garbage-collect, scan, scale) run server-side with streamed logs and
are visible to every operator — leave mid-deploy and reattach later
with `status`.

## Requirements

One HarborMaster server instance (running jobs are in-memory and
sessions live in the store; scale the host, not replicas), plus
network reachability to nodes/clusters it manages. Sized from the highload sweep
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
  ghcr.io/goharbormaster/harbormaster:1.1.0 \
  serve --data-dir /data

# UI/API: http://127.0.0.1:8080   (health: /healthz)
curl http://127.0.0.1:8080/healthz
```

Or Helm, inside a cluster (optionally managing that same cluster):

```bash
helm install harbormaster oci://ghcr.io/goharbormaster/charts/harbormaster \
  -n harbormaster --create-namespace \
  --set image.repository=ghcr.io/goharbormaster/harbormaster \
  --set image.tag=1.1.0 \
  --set secrets.authToken="$(openssl rand -hex 24)" \
  --set secrets.quartermasterKey="$(openssl rand -hex 32)" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=harbormaster.example.com
```

Then register your first cluster — import a kubeconfig, connect via
OIDC, or create one with a drydock plugin. Full modes (systemd,
Docker Compose from a checkout, upgrades, troubleshooting):
[`INSTALL.md`](INSTALL.md).

## Try it locally

The [`demos/`](demos/README.md) folder has ready-to-run Docker Compose
installations for trying HarborMaster on your machine: minimal (JSON
store), Postgres, Redis sessions, HTTPS with a generated certificate,
Keycloak SSO, and a full stand with LDAP + OIDC + Postgres + Redis.

```bash
docker compose -f demos/minimal/docker-compose.yml up -d
# open http://127.0.0.1:8080 (admin / harbormaster-admin)
docker compose -f demos/minimal/docker-compose.yml down -v
```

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
security, drydocks, barrelmen, the autoscaler, networks and DNS,
Quartermaster, bundles and the Bilge garbage collector in depth.

HarborMaster is released under the
[Apache License 2.0](LICENSE). No account, subscription, or per-seat
gate stands between you and any core feature — that is a stated
non-goal, not a pricing tier.
