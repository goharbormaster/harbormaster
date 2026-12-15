# Architecture

## Target interaction scheme

```mermaid
---
title: Target interaction scheme
---
flowchart TD
    operator["👤 Operator<br/>WebUI · h10r CLI · REST API"]
    idp["External identity<br/>OIDC issuer · LDAP/LDAPS"]
    prom["Prometheus scraper<br/>GET /metrics (when enabled)"]
    clicfg["CLI config contexts<br/>harbormaster/config.yaml<br/>set-context · use-context"]

    subgraph server["HarborMaster server"]
        direction TB
        auth["AuthN/AuthZ<br/>sessions · tokens · RBAC<br/>per-route permissions"]
        mw["HTTP middleware<br/>security headers · panic recovery"]
        handlers["Handlers<br/>clusters · apps · jobs · nodes<br/>domains · bare-metal · docs"]
        jobs["Jobs manager<br/>one running job per cluster<br/>progress · logs · cancel"]
        catalog["Apps manager<br/>builtin + custom + git repos<br/>provisioning-managed guard"]
        barrel["Barrelmen<br/>scoped rules (global/domain/cluster)<br/>templates · one retry"]
        autoscaler["Node autoscaler loop (1 min)<br/>placeholders · scale signals"]
        store[("Unified entity store<br/>JSON files or one SQL pool<br/>settings · clusters · jobs · users")]
        auth --> mw --> handlers
        handlers --> jobs
        handlers --> catalog
        handlers --> store
        jobs -->|"record hook"| store
        jobs -->|"terminal events"| barrel
        autoscaler -->|"add/remove-node jobs"| jobs
    end

    subgraph deploypipe["Deploy pipeline (one job)"]
        direction LR
        s1["Validate +<br/>resolve target"]
        s2["Drydock creates<br/>VMs per pool"]
        s3["Collect node IPs<br/>deconflict"]
        s4["Clean dirty<br/>nodes"]
        s5["Prepare nodes<br/>CRI runtime + kubelet<br/>disks · hosts"]
        s6["kube-vip +<br/>kubeadm init"]
        s7["Install<br/>CNI"]
        s8["Join CPs +<br/>workers"]
        s9["Fetch admin<br/>kubeconfig"]
        s1 --> s2 --> s3 --> s4 --> s5 --> s6 --> s7 --> s8 --> s9
    end

    subgraph plugins["Plugin processes (go-plugin RPC)"]
        direction TB
        dry["Drydocks .hdp<br/>VMware WS · Proxmox · Hetzner<br/>EC2 · OpenStack · Docker · Incus<br/>vSphere · libvirt · mock"]
        alerts["Barrelmen .hbp<br/>Telegram · email · webhook · log"]
    end

    subgraph infra["Infrastructure"]
        direction TB
        hyper["Hypervisors & cloud APIs<br/>VM lifecycle · disks · networks"]
        bmhosts["Bare-metal hosts<br/>SSH inventory, fixed capacity"]
    end

    subgraph cluster["Kubernetes cluster"]
        direction TB
        subgraph cps["Control planes"]
            direction LR
            cp1["CP 1"]
            cp2["CP 2"]
            cp3["CP 3"]
        end
        subgraph workers["Workers"]
            direction LR
            w1["Worker 1"]
            w2["Worker 2"]
            w3["Worker 3"]
        end
        subgraph lbs["Load balancers"]
            direction LR
            lb1["LB 1"]
            lb2["LB 2"]
        end
        runtime["Per-node CRI<br/>containerd builtin · CRI-O catalog<br/>kubeadm --cri-socket (non-default)"]
        net["Cluster CNI<br/>Flannel · Calico · Cilium · custom"]
        apps["Installed apps<br/>Helm · manifests · kustomize"]
        vip["Control-plane VIP<br/>kube-vip (when configured)"]
        cps --> workers --> lbs
        runtime --> workers
        net --> workers
        vip --> cps
    end

    operator -->|"manages via API"| auth
    idp -->|"OIDC / LDAP sign-in"| auth
    prom -->|"scrapes exposition"| handlers
    clicfg -->|"resolved server + token<br/>(flag > env > context)"| auth
    handlers -->|"start deploy job"| jobs
    jobs --> deploypipe
    deploypipe -->|"RPC CreateVM<br/>power · destroy"| dry
    dry --> hyper
    hyper -->|"VMs with SSH"| bmhosts
    bmhosts -->|"prepared + joined nodes"| workers
    deploypipe -->|"SSH steps"| cps
    deploypipe -->|"installs CRI on nodes"| runtime
    deploypipe -->|"installs CNI"| net
    catalog -->|"helm / kubectl"| apps
    catalog -->|"CNI/CRI scripts + fields"| deploypipe
    barrel --> alerts
    alerts -->|"Telegram · SMTP · webhook POST"| operator
```

## Implementation map

| Area | Location | Notes |
|---|---|---|
| Binary | `cmd/harbormaster` | Thin `main` → `internal/cmd.Execute` dispatch: `serve`, `cluster`, `drydock`, `barrelman`, `status`, `credential`, `config`, `completion`, `version` (stdlib `flag` parsing). API commands resolve their connection flag > env > kubectl-style context file (`~/.config/harbormaster/config.yaml`, `HARBORMASTER_CONFIG` override) > defaults; the UI-console child skips the file (cookie auth) and `config` is blocked there. |
| Config | `internal/config`, `internal/settings` | One resolved `Config` from flags+env (`config.FromEnv`); `Normalize` derives `AppsDir`/`KubeconfigsDir`/`DrydocksDir` under the data dir. Persisted settings (settings store selected by the store DSN) are applied over it at `serve` startup (`st.ApplyToConfig` + `Normalize` again). |
| HTTP routing | `internal/backend` (`server.go`, `routes.go`) | `backend.Server` owns the single `[]route` table (`routes.go`) that drives mux registration, OpenAPI generation and per-route authz (`public` / `permission`). `middleware.go` (security headers, panic recovery, auth), `auth.go` (login/sessions/me/tokens/avatar/providers), `oidc.go` + `oidc_broker.go` (external IdP flow, brokered exec credentials), `settings.go` (settings API + live apply), `webhook.go` (TokenReview apiserver webhook), `users.go`/`tokens.go`/`themes.go`/`updatecheck.go`. |
| Handlers | `internal/backend/handlers` | `handlers.Server`: HTTP adapters over services (clusters, apps, drydocks, jobs, k8s resources, nodes, bare-metal, domains). Owns the background loops started in `NewServer` — `nodeAutoscaleLoop` (1-minute ticker) and `vulnAutoScanLoop` — and the cached long-lived drydock used for power-state polls (`withPowerDrydock`). DTOs shared with the client live in `internal/api`. |
| Jobs | `internal/jobs` | Single `jobs.Manager` for cluster workflows and app installs: at most one running job per cluster (keyed by cluster ID via `TryBeginForCluster`, name fallback for legacy jobs), state/progress/capped log buffer (1000 lines)/timeout/cancel, `Status` snapshots (`= api.JobStatus`). Cancel cancels the job context and runs the registered closer (plugin kill) asynchronously. A record hook persists every transition to the job-history store (same backend as clusters, retention-pruned). Log wiring is bidirectional: the manager's log hook mirrors job lines into server `slog`, and `handlers/logs.go` (`multiHandler.WrapLogger`) routes `slog` lines carrying a `cluster` attribute into the job buffer (`AppendExternalLog`). |
| Auth/RBAC | `internal/auth` | Env local user (bcrypt, username-or-email), managed directory users (bcrypt, `directory.go`), static bearer token + per-user personal tokens, external OIDC, LDAP/LDAPS (profile fields included). Roles + direct group permissions expand to permissions per request; sessions are in-memory and carry the resolved identity (settings rebuilds adopt live sessions). See [security.md](security.md). |
| Storage | `internal/storage` (+`stores`) | `ClusterStore` interface (ctx + errors, `ErrNotFound`/`ErrAmbiguousCluster`), keyed by cluster **ID** assigned at creation — display names need not be unique (`GetByName` returns all matches). JSON file store and SQL store (Postgres/MySQL via `database/sql`). All entity stores (tokens, users, groups, jobs, domains, bare-metal hosts) share the one selected backend via `storage.OpenBackend` — adjunct JSON files, or SQL tables on one shared pool (domains/bare-metal import their JSON files once on first SQL start). Persisted settings follow the same DSN via `settings.OpenStore` (`settings.json` file or `hm_settings` table). |
| K8s | `internal/k8s` | Typed + dynamic clients, inspection, resources, logs, metrics, node cordon/uncordon/drain, plus node placeholder Pods and scale signals for the node autoscaler (`node_placeholder.go`). |
| Provisioning | `internal/provisioner`, `internal/ssh` | kubeadm bootstrap over SSH through the `sshExecutor` seam (`executor.go`). Steps: clean dirty nodes → prepare (hostname/hosts, package install, selected container runtime + kubelet, additional disks) → kube-vip (static then HA) + kubeadm init → CNI → joins → fetch kubeconfig. CNI is a builtin catalog `installScript` (`{{.PodCIDR}}` substituted) or a custom manifest/URL. CRI is likewise a catalog app (`type: cri`): `containerd` uses the provisioner's built-in installer; other runtimes (e.g. CRI-O) run their catalog `installScript` on every node during preparation with `criFields` substituted as `{{.Fields.<key>}}`, and kubeadm gets `--cri-socket` (init + joins). Also kubeadm reset (`clean.go`) and in-place upgrade (`upgrade.go`). |
| Plugins | `internal/drydocks`, `pkg/plugins` | `go-plugin` (net/rpc) host. `loader.go`: binaries at `<base>/<GOOS>/<GOARCH>/<name>.hdp`; `LoadPluginSchema` launches the plugin once (no `Init`) to fetch connection + additional + per-node + settings schemas, cached by path/mtime/size (per-node/settings degrade to empty for older binaries); `LoadPlugin` migrates legacy flat configs — keys declared in the additional schema are moved from `Conn` to `Additional` before `Init`. `handlers.newDrydock` injects operator plugin settings (`PluginConfig.Settings`, persisted in `settings.json`) at `Init`. `drydocks/main.go` orchestrates cluster VM lifecycle (sequential per node) and DHCP/machine-id deconfliction (`EnsureUniqueNodeIPs`). The public SDK (`PluginProvider`, handshake, RPC) lives in `pkg/plugins` so community plugins can be separate Go modules; `internal/model` re-exports it via type aliases. Contract in [drydocks.md](drydocks.md). |
| Reference plugin | `src/plugins/drydocks/vmware-workstation` | Own-repo checkout (gitignored in the superproject; `replace` back to the local harbormaster checkout). VMware Workstation (vmrest) drydock: clone/template, shared-folder relocation, MAC/UUID regeneration, disk attach. Reference/example for local development only — core is hypervisor-agnostic; production clusters run anywhere via community plugins implementing `PluginProvider` (see [drydocks.md](drydocks.md)). Each drydock under `src/plugins/drydocks/` (vmware-workstation, proxmox, hetzner, mock, incus, docker, vsphere, libvirt, openstack, ec2) is its own git repository with its own CI; barrelman plugins (telegram, email, webhook) likewise live in their own repositories as gitignored local checkouts under `src/plugins/barrelmen/`. Template repositories for both kinds live beside the project as `drydock-template/` and `barrelmen-template/`. |
| Monitoring | `internal/backend/handlers/metrics.go` (`HandleMonitoringOverview`), `frontend-react/src/features/monitoring/` | `GET /api/monitoring/overview` (perm `clusters:read`) reshapes the cached metrics snapshot for the Monitoring view; per-cluster live gauges/trend come from the quick summary's kubelet-stats enrichment (`ClusterMetrics` on `QuickClusterSummary`). See [monitoring.md](monitoring.md). |
| Apps | `internal/apps` | Catalog: builtin (generated), custom uploads, and synced app repositories (deduped by ID — builtin/custom first, then repositories in configured order), 5s TTL cache. Installs (sync + streaming into the shared jobs manager): provisioning-managed guard, namespace/release validation, declared-field validation, `requires` auto-install; remote Helm installs run with a per-install isolated `HELM_CONFIG_HOME`/`HELM_CACHE_HOME`. Layout in [apps-structure.md](apps-structure.md); repositories in [app-repositories.md](app-repositories.md). |
| Node autoscaler | `internal/backend/handlers/node_autoscaler.go` | `nodeAutoscaleLoop` (1-minute ticker, started in `handlers.NewServer`, stopped on `Server.Close`). Per tick and per enabled, non-external, inspectable, non-busy cluster: effective config (per-cluster values win; zero thresholds inherit global defaults), placeholder-Pod sync, scale-signal collection, 10-minute utilization sampling, `decideNodeScale`, then at most one add/remove-node job. Only drydock-provisioned VM workers scale; bare-metal nodes are fixed capacity. |
| Client | `internal/api` | REST client used by the CLI; also owns the shared DTOs (`DeployRequest`, `JobStatus`). |
| Frontend | `frontend-react/` | React 19 + TypeScript + Tailwind v4; built with `npm ci && npm run build` (typecheck via `npm run typecheck`) and embedded via `frontendreact.FS` (`//go:embed all:dist` etc. in `frontend-react/assets.go`), served by `handlers/static.go`. Themes: legacy-variable palettes in `frontend-react/src/index.css` (family × dark/light; runtime-pluggable from `<data-dir>/themes/`) — see [themes.md](themes.md). |
| Tools | `cmd/tools/makebuiltinapps`, `cmd/tools/buildplugins` | Single Go implementations behind the `scripts/*.sh` / `scripts/*.ps1` wrappers. |

## Key flows

- **Deploy**: route permission (`routes.go`) → `model.ValidateForProvision`
  → target resolution (`resolveDeployTarget`: by cluster ID, else unique
  name, else ambiguous-name error; new clusters get an ID before any VM
  creation) → `jobs.Manager.TryBeginForCluster` (409 if a job already
  runs) → drydock `Init` (settings injected, closer registered for
  cancellation) → drydock `CreateCluster` (per-node plugin
  `CreateVM`) → `CollectNodes` (plugin
  `GetVMIP` per node + `EnsureUniqueNodeIPs` deconfliction) →
  `provisioner.DeployCluster` (clean → prepare with the selected CRI
  runtime → kube-vip/kubeadm init → CNI → joins → fetch kubeconfig) →
  store `ready` (or `failed`). With `existingNodes` on the deploy
  request the drydock step is skipped entirely: the record's platform
  is `existing`, supplied nodes (name/IP/role) are bootstrapped
  directly, and power/add-VM drydock operations no longer apply.
  Destroy (`DELETE /api/clusters/{id}`, optional `{"cleanNodes":true}`
  body) kubeadm-resets every node over SSH before deleting VMs (or,
  for `existing` clusters, before simply unregistering) and aborts
  when a node cannot be cleaned.
  Exception: redeploying a `cleaned` cluster that still has nodes
  without `force` reuses the existing VMs and skips plugin creation
  (`deployOntoExistingNodes`). Progress/logs poll via
  `GET /api/status?cluster=<id-or-name>`; job history via `GET /api/jobs`,
  cancel one job via `POST /api/jobs/{id}/cancel` (`jobs:cancel`, visibility-scoped).
- **App install**: catalog lookup (TTL-cached) → provisioning-managed
  guard (`cni`/`cri`/`lb`/`oidc` rejected) → namespace/release defaults +
  DNS-1123 validation → declared-field validation → async job in the
  shared jobs manager → `requires` auto-installed first (unless
  `force`; `suggests` only logged) → `helm upgrade --install` (remote
  repo with isolated `HELM_CONFIG_HOME`/`HELM_CACHE_HOME`, or local
  chart) / rendered manifest apply for `manifest`/`kustomize`
  (`kubectl kustomize` output or raw YAML, tracking-labelled), streamed
  into the job log.
- **Power/node ops**: start/stop run as jobs (dedicated drydock
  instance per job; the power-state poll path uses the cached
  `withPowerDrydock`). Add/remove-node run as jobs. Cordon/uncordon/
  drain act directly on the target cluster (`internal/k8s` node
  methods), not via jobs.
- **`effectiveStatus`**: display-only, computed per request in
  `GET /api/clusters` (`handlers.effectiveClusterStatuses`), merged
  into each record's JSON as `effectiveStatus` and never persisted.
  For stored `ready`/`running`/`degraded` clusters with a kubeconfig it
  probes `AllNodesReady` (bounded concurrency 4): probe failure keeps
  the stored status; any NotReady node → `degraded`; stored `degraded`
  with all nodes Ready → `ready`. A running lifecycle job then
  overrides the result for every cluster via `jobActionStatus`
  (`deploy`→`provisioning`, `reconfigure`/`k8s-upgrade`→
  `reconfiguring`, `destroy`/`clean`/`remove-node`→`destroying`,
  `add-node`→`provisioning`, `start`/`stop`/`update`/`vuln-scan`→
  `running`). The frontend displays `effectiveStatus || status`.
- **Node autoscaler**: `nodeAutoscaleLoop` (see table) evaluates each
  enabled cluster once per minute: cooldown → below `minWorkers` →
  unschedulable Pods / node pressure / sustained utilization (10-min
  average, ≥3 samples) / pod-capacity fill → scale up; idle above the
  floor → scale down. Launches the existing add-node/delete-nodes job
  machinery (at most one action per tick) and records the action time
  for the per-cluster cooldown.
- **Additional disks**: the drydock plugin only creates/attaches the
  configured VMDKs; guest-side layout runs in the provisioner disk-prep
  script (`provisioner/disks.go`, POSIX `sh`, idempotent on re-run).
  `default` layout joins the disk to the root filesystem (LVM PV into
  the root VG, LV grown, filesystem resized; requires root on LVM).
  `custom` layout dedicates it to one or more mount points: `lvm`
  (default; one LV per mount on the root VG or a new `datavg`, space
  split evenly with the remainder to the last mount) or `parted` (one
  GPT partition per mount), formatted (xfs when the root filesystem is
  xfs, else ext4), mounted, and persisted in `/etc/fstab`. Tools
  (`lvm2`/`parted`/`xfsprogs`) are installed per distro family
  (Debian/apt, RHEL/dnf|yum, SUSE/zypper; other distros error). Disk
  specs live on `plugins.Disk` (`Layout`, `DiskManager`, `MountPoints`)
  and are validated in `model.ClusterConfig.Validate`.
- **Settings save**: the candidate config is validated first (role/RBAC
  parsing via `auth.New`, OIDC discovery, LDAP ping, local-user
  profile shape, updates/Pluto/Trivy/autoscaler/app-repositories
  sections, jobs retention ≥ 0) and only then persisted
  (`settings.Save`, 0600). Live apply after save: auth service swapped
  atomically (sessions adopted from the old service), OIDC provider
  rediscovered, log level, plugin settings, Helm repo overrides +
  image mirror, app-repository list (catalog cache invalidated; no
  sync is triggered by a save), Pluto/Trivy settings, node-autoscaler
  defaults, job-history pruning. Listen address (`server.addr`) and
  store DSN (`storage.storeDSN`) are persisted but reported
  `requiresRestart` and not applied live.
