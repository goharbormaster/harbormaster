# HarborMaster Roadmap

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logos/icons/logo-128-dark.png">
    <img src="assets/logos/icons/logo-128.png" width="72" alt="HarborMaster logo">
  </picture>
</p>

Features planned for future releases, ordered by impact and
dependency. Items ship only when they keep the core promise intact:
one binary, no agent on managed clusters, no required SaaS/account.

Dates are targets, not commitments: a release ships when its items are
done and verified, and anything can slip a quarter. Targets are
re-reviewed after every release and may change. Every major
(`x.0.0`) carries at least one headline change, spaced roughly six
months apart; minors fill in quarterly around them, and patches ship
fixes on the supported lines (see [RELEASES.md](RELEASES.md)).

## Plugin repositories (independent releases)

The `drydock-*` and `barrelmen-*` repositories release on their own
schedule; these items are not tied to a core version. Expanding
platform coverage is the next step.

- **New plugin fleet** — seven reference plugins built from the
  drydock/barrelman templates with the usual fake-server tests,
  SHA-256 repos, CI/release workflows, rulesets, topics,
  plugin-index entries, and cross-repo sync coverage:
  - `drydock-azure` — Azure ARM REST with AAD client-credentials
    tokens, stdlib-only following the EC2 pattern.
  - `drydock-gcp` — GCP Compute Engine REST with service-account
    JWT/OAuth2 exchange, stdlib-only.
  - `drydock-kubevirt` — VMs as pods in an existing cluster:
    watch/power/state operations via the Kubernetes API from the
    first release (create/delete explicitly unsupported).
  - `barrelmen-slack` — Slack incoming webhook/Bot API delivery.
  - `barrelmen-discord` — Discord webhook delivery.
  - `barrelmen-syslog` — RFC 3164/5424 over UDP/TCP.
  - `barrelmen-pagerduty` — PagerDuty Events API v2 incidents.
- **Multi-placement follow-ups** for existing drydocks: libvirt
  multi-URI/hypervisor targeting and Incus cluster-member
  targeting.

## Release plan

| Target | Headline change | Also bundled |
|---|---|---|
| Q1 2027 | Quartermaster coverage: every remaining secret as a credential reference | Signed plugin index, SBOM & provenance |
| Q2 2027 | GPU node pools + K3s edge mode | HarborMaster-as-Code wider surface, GitOps hand-off, blueprint gallery |
| **Q3 2027 (major)** | **Velero scheduling + restore wizard** | Cost & quota views, Terraform/OpenTofu adapter drydock |
| Q4 2027 | Policy pack + observability bundle | Admission-violation visibility, inspection reports |
| **Q1 2028 (major)** | **Managed-cloud drydocks (EKS/AKS/GKE)** | — |
| Q2 2028 | Always-on core: active-passive HA + active-active multi-replica | Fleet view, upgrade waves |
| **Q3 2028 (major)** | **Real bare-metal provisioning (Redfish/IPMI + PXE)** | — |
| Q4 2028 | GitOps continuous sync mode | — |
| Q1 2029 | AI-assisted cluster operations (opt-in, local-first) | — |

## v1.x line

### v1.2.0 (Q1 2027)

- **Extend Quartermaster coverage** — carry encrypted credential
  references beyond SSH passwords/keys to every remaining secret:
  - **Plugin secrets (drydocks and barrelmen alike)**: a
    `credential` schema field type, resolved server-side at
    operation/delivery time, with delete-refusal scanning plugin
    configs too:
    - *Drydocks* — connection, additional and per-node fields.
    - *Barrelmen* — channel configs in all three scopes
      (global/domain/cluster), including test sends.
  - **Settings secrets**: OIDC client secret and LDAP bind
    password as references instead of plaintext in settings.
  - **Generated secrets**: per-cluster webhook secrets and OIDC
    refresh tokens move from the legacy credential files into
    vault system records (signing-key custody already shipped).
  - **Vault ergonomics**: expiry/rotation reminders, and per-user
    vaults if demand shows.
  - **External quartermasters**: reference-only entries resolved
    through external custodians (Vault KV v2 first, then cloud
    secret managers / Kubernetes Secrets), transparently alongside
    internal entries.
- **Signed plugin index** — Ed25519 signing over the static plugin
  index/checksums (`index/plugins.json`), on top of the shipped
  by-name installs, so `drydock install <name>` can verify what it
  downloads end-to-end.
- **SBOM & provenance** for release artifacts (core binaries, image,
  Helm chart and plugin index entries) so operators can audit what a
  tag actually contains.

### v1.3.0 (Q2 2027)

- **GPU node pools**: device-plugin catalog bundle + sizing fields
  in the deploy forms; per-node schemas already pass fields
  through.
- **K3s edge mode**: alternate provisioner bootstrap path reusing
  the drydock fleet for small/edge clusters.
- **HarborMaster-as-Code wider surface**: remaining settings
  sections (app repositories + sync, updates/Pluto/Trivy already
  covered in the apply subset, repositories/mirrors), RBAC groups
  export-import with lockout safety rails, bare-metal host records
  (credentials by env ref only), opt-in prune, and per-cluster
  apply locking via the job manager.
- **GitOps hand-off**: export a cluster's app set (and a blueprint's) as
  Argo CD / Flux manifests, so HarborMaster owns the fleet spec while a
  dedicated delivery engine runs the loop.
- **Blueprint gallery**: shareable starter blueprints in the website
  repository, installable by URL or file - an open, file-based catalog
  instead of a proprietary app store.

## v2.0.0 (Q3 2027) — Backup & restore

- **Velero scheduling + restore wizard** — scheduled Velero Backup
  CRs as jobs per cluster, with a restore form fed from listed
  backups and job-history visibility.
- **Cost & quota views**: per-namespace resource requests/limits
  and node-capacity allocation charts from existing inspect data,
  expressed in units, not currency.
- **Terraform/OpenTofu adapter drydock**: one stack per cluster
  behind the drydock contract. Native `apply` remains the
  recommended path.

## v2.x line

### v2.1.0 (Q4 2027)

- **Policy pack**: bundled Gatekeeper/Kubewarden templates shipped
  as catalog bundles, with admission-violation visibility in the
  inspector tabs; Sonobuoy-style inspection reports via the
  pinned-binary job pattern.
- **Observability bundle**: one-click Prometheus/Grafana/Loki stack
  from the catalog wired into the Overview tab (metrics beyond
  sparklines, alert rules for cluster health) — no in-server TSDB.

## v3.0.0 (Q1 2028) — Anywhere

- **Hosted clouds (EKS/AKS/GKE)**: a "managed drydock" contract
  mode (no VMs to create, API-driven control planes), proven by
  demand.

## v3.x line

### v3.1.0 (Q2 2028)

- **Active-passive HA**: leader election via Postgres advisory lock
  (SQL store) / file lock (JSON store) with standby takeover.
- **Active-active multi-replica**: a store-backed running-job
  registry so any replica can answer job control.
- **Fleet view**: cross-cluster posture page (versions, health,
  outdated apps, open criticals) with upgrade waves and bulk
  actions across imported clusters.

## v4.0.0 (Q3 2028) — Bare metal

- **Real bare-metal provisioning** (Redfish/IPMI + PXE) for hosts
  that cannot be virtualized.

## v4.x line

### v4.1.0 (Q4 2028)

- **HarborMaster-as-Code continuous sync (GitOps mode)**: optional
  server-side sync agent polling the Settings → As-Code source
  (interval/branch/path), auto-plan with per-repo apply policy,
  drift badges in the UI, and ApplicationSet-style targeting (one
  app/template across clusters by domain/label) with upgrade waves
  that halt on Degraded health.

### v4.2.0 (Q1 2029)

- **AI-assisted cluster operations** as an opt-in, local-first
  experiment (no data leaves the deployment by default; external
  model endpoints only if the operator configures one, with
  secrets/kubeconfigs redacted first):
  - **Log triage** — summarize failed jobs, point at the likely
    cause and the next diagnostic step.
  - **Cluster creation assist** — preflight help while drafting a
    cluster: check topology/version/CNI/CRI/drydock combinations,
    flag risky choices, suggest sizing from the existing fleet.
  - **Deployment assist** — during deploy/upgrade, explain the
    current step and any failure in plain terms and propose
    remediation for operator approval (never autonomous changes).

## Demand-gated / research (unscheduled)

- **HarborMaster-as-Code research items**: policy-bundle
  visibility and cost/quota hints from spec; Cluster API-backed
  provisioning behind the drydock contract.
- **HarborMaster-as-Code Terraform provider**.
- **Desktop companion** (Tauri shell reusing the web UI) — the web
  UI stays canonical.
- **Terminal UI (TUI) companion** for the CLI, shipped from its own
  `harbormaster-tui` repository, for quick fleet checks over SSH without a
  browser.
