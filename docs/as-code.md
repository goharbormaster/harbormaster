# HarborMaster-as-Code

Git-versioned YAML (`harbor.yaml`) describes the desired fleet state —
clusters, domains, installed apps, and a settings subset — and the
`harbormaster` CLI diffs it against the live server (`plan`), then
optionally reconciles it (`apply`).

```bash
harbormaster export -o harbor.yaml    # live state -> file (redacted, canonical order)
harbormaster validate -f harbor.yaml  # schema + reference + secret checks, no server contacted
harbormaster plan -f harbor.yaml      # diff only (exit 0 = no drift, 2 = drift, 1 = error)
harbormaster plan -f harbor.yaml --json
harbormaster apply -f harbor.yaml           # reconcile (waits for deploy jobs, streams logs)
harbormaster apply -f harbor.yaml --check   # plan only, no mutations (same exit codes as plan)
harbormaster apply -f harbor.yaml --no-wait # start deploys, do not wait for job completion
```

Example (full schema: [`schemas/harbor.schema.json`](../schemas/harbor.schema.json),
stamped as a `yaml-language-server` comment by `export` for editor
autocomplete):

```yaml
version: 1

settings:
  nodeAutoscaler: { enabled: true, scaleDownEnabled: true }
  appRepositories:
    - { name: team-apps, source: "https://github.com/org/hm-apps.git", path: apps }

domains:
  - name: prod
    description: Production fleet
    users: ["user-id-1"]
    groups: ["prod-admins"]

clusters:
  - name: edge-01                 # unique per file (pin `id:` to disambiguate)
    platform: vmware-workstation  # xor existingNodes: [...] xor kubeconfig: <path>
    domain: prod
    conn:                         # secrets by reference, never values
      baseURL: "http://127.0.0.1:8697"
      password: "${VMWARE_PASSWORD}"
    pools: { controlPlane: { count: 1, cpu: 2, ram: 2048 }, worker: { count: 3, gpu: { count: 1, vendor: nvidia } } }  # gpu (worker only): count per node, vendor, optional type/taint/device
    provision: { kubernetesVersion: "v1.35", cni: calico, cri: containerd, csi: longhorn, gpu: nvidia-gpu-operator, sshUser: admin, sshPassword: "${SSH_PASSWORD}" }  # ssh* used when apply creates the cluster; csiFields/csiValues/gpuFields/gpuValues tune the driver/device plugin
    nodeAutoscaler: { enabled: true, minWorkers: 1, maxWorkers: 6 }
    backup: { intervalMinutes: 60 }  # Velero auto-backup cadence: 0 off, else 30/60/360/1440

apps:
  - { cluster: edge-01, app: grafana, namespace: monitoring, release: grafana }
```

## Semantics

- **Identity:** cluster `name` must be unique in the file; an optional
  `id` pins a specific record when the store has duplicate names.
  Resolution is id first, then unique name; ambiguous matches are
  `blocked` in plan.
- **Matching:** objects are classified `create` / `update` / `noop` /
  `blocked` / `removed-from-file`. Structural cluster changes
  (platform, pool counts/sizes/GPU, node source) are always `blocked`;
  settings-like fields (domain, provision scalars,
  autoscaler, OIDC/webhook toggles, connection settings) classify as
  `update`. Objects present live but absent from the file are
  reported `removed-from-file` — plan never deletes anything.
- **Secrets:** only `${ENV}` references, expanded client-side at
  plan time (missing variables are an error). Plaintext values in
  secret-looking fields (password/token/secret/api-key…) fail
  `validate`. `export` redacts with field-named refs
  (`${PASSWORD}`, `${API_TOKEN}`…); SSH credentials (cluster-global
  `provision.ssh*` and per-node `existingNodes[].ssh*` — passwords
  as `${ENV}` refs only) and webhook secrets are never exported.
  Per-node SSH changes are invisible to plan, like secret rotation
  (both sides compare by ref name). Quartermaster references
  (`qm:<id>` in plugin/settings secrets, `{{ Quartermaster.<name> }}`
  in app values) are not `${ENV}` refs: `validate` treats a
  `qm:` value in a secret-looking field as plaintext and `export`
  rewrites secret-looking values to `${…}` refs, so keep them in
  non-secret-looking fields or resolve via `${ENV}`.
- **Settings subset:** only the sections present in the file are
  compared/applied — global node-autoscaler defaults,
  `appRepositories`, `updates`, `pluto`, `trivy`. Absent sections
  are ignored, not drift.
- **Apps:** plan compares presence (cluster + namespace +
  release) from the installed-apps inventory.

## Apply semantics

`apply` runs entirely client-side with the caller's credentials, so
every step passes the same RBAC as the equivalent UI/CLI action
(`domains:write`, `clusters:deploy`/`clusters:settings`,
`apps:install`, `settings:write`, …). Ordering is fixed:
**domains → clusters → apps → settings**. It executes exactly what
`plan` classified:

- `create` domains/clusters/apps are created (clusters via the
  drydock deploy job, `existingNodes`, or kubeconfig import from a
  runner-local file; deploys are waited on and their job logs
  streamed unless `--no-wait`). New-cluster creates take provision
  SSH credentials from `provision.sshUser/sshPassword/sshKey`
  (`sshPassword` must be a `${ENV}` ref) — export never writes them.
- `update` clusters are reconciled through the cluster-settings
  endpoint (never with apply-now): domain, provision scalars
  (version/CNI/CRI/CSI/VIP/CIDR/interface/SSH), node autoscaler, OIDC,
  webhook auth, and drydock connection/additional values. Only
  fields present in the spec are sent, merged over live values, so
  unspecified live settings (and server-preserved secrets) survive.
- `update` settings sections are written by fetching the full
  settings object, patching only the spec's sections, and putting
  it back (redacted secrets round-trip through the server-side
  sentinel restore).
- Apps present live whose spec entry declares `values` (a
  runner-local Helm values file, path relative to the spec file) or
  `fields` are re-applied through the idempotent install endpoint
  (assumed upgrade — the installed inventory exposes no values to
  diff). `{{ Quartermaster.<name-or-id> }}` / `{{ qm:<id> }}`
  templating in those values/fields is resolved server-side at install
  time like a normal app install. Apps on clusters created by the same
  apply run install right after creation.
- `blocked` entries (structural changes: platform, pool
  counts/sizes, node source, ambiguous identity) are reported and
  never attempted. Objects absent from the file are never deleted
  (no prune). Failures are collected per object —
  apply continues with the rest and exits 1 when anything failed
  or was blocked (0 = clean, 2 = drift for `--check`/`plan`).

Git wins on apply; between applies, UI edits show up as drift in
the next `plan` — by design.
