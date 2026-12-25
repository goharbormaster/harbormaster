# Node Autoscaling (Experimental)

> **Experimental.** Opt-in per cluster. Behavior and settings may
> change between releases without a major-version bump. The global
> Settings tab, cluster Cluster Settings tab, and create-cluster
> form all carry an Experimental badge. Do not use it for production
> capacity planning.

## Idea: nodes as Pods

Each node of an autoscaler-enabled cluster is represented in the
target cluster by a placeholder Pod:

- Namespace `harbormaster-<shortClusterID>` (one per cluster;
  `harbormaster-system` when the cluster ID is empty). Node/VM names
  never contain the cluster ID.
- `spec.nodeName` pinned to the represented node, e.g.
  `demo-worker-03.k8s.local`. Container: `registry.k8s.io/pause:3.9`
  with 1m CPU / 1Mi memory / 1Mi ephemeral-storage requests.
  Annotations `harbormaster.io/target-cpu` and
  `harbormaster.io/target-memory-mb` record the pool VM size
  (defaults 1 CPU / 512 MB when the pool sets none).
- Labels: `harbormaster.io/managed-by=harbormaster-node`,
  `harbormaster.io/cluster-id`, `harbormaster.io/node-role`.

Until the VM joins under exactly that node name, the Pod stays
Pending — the visible demand signal for a future node. Once joined,
kubelet runs it on that node. Placeholders are synced at deploy
completion, on add-node/bare-metal join, and on every reconciler
tick, and deleted when their node is deleted.

## When does it scale?

A reconciler runs every minute (`node_autoscaler.go`). A tick runs
only for clusters that are enabled, not `external`, have a
kubeconfig, are inspectable, and have no job already running. It
syncs placeholders, collects signals (`CollectScaleSignals`), records
a utilization sample, then launches at most one action. Cooldown
(default 5m) gates the next action.

**Scale up** — add one worker VM (placeholder first, then the manual
add-node job: drydock `CreateVM` + kubeadm join, using the cluster
worker-pool defaults). Any of:

1. VM worker count below `minWorkers`.
2. Pending workload demand > 0: a Pending Pod (placeholders never
   count) with `PodScheduled=False` and an *Insufficient* message at
   any age, or any other Pending workload Pod at least
   `pendingThresholdMinutes` old (default 2m).
3. A node reporting `MemoryPressure` or `DiskPressure`.
4. Sustained load: average CPU or memory over the last 10 minutes of
   1-minute samples (at least 3 samples) reaches
   `scaleUpUtilizationPercent` (default 85%).
5. Pod-capacity fill: running workload Pods reach
   `scaleUpUtilizationPercent` of the aggregate Pod capacity of
   non-control-plane nodes.

Capped by `maxWorkers` (0 = unlimited). If the placeholder or pool
defaults cannot be resolved, the tick aborts and retries next tick;
no cooldown is consumed.

**Scale down** — only with `scaleDownEnabled`. Removes the last
(highest-index) VM worker in the stored node list, above the
`minWorkers` floor, via the usual remove-node job (drain, delete
Kubernetes node, delete VM), when pending demand and pressure are
both zero, average CPU **and** memory over the same 10m window are
below `scaleDownUtilizationPercent` (default 30%), and pod-capacity
fill is below it (0/unknown counts as idle). There is no minimum
sample count for scale-down; the ≥3-sample gate applies only to
sustained-load scale-up.

Utilization comes from `collectClusterMetrics`: metrics-server,
falling back to kubelet `stats/summary`, then Pod requests.
Samples and cooldown timestamps are in memory; a restart clears
them.

## Settings: global defaults + per-cluster overrides

- **Global Settings → Node Autoscaler**: `settings.json`
  `nodeAutoscaler` section, seeded at startup by
  `HARBORMASTER_NODE_AUTOSCALER_*` env vars. Served from
  `GET /api/defaults` to prefill new clusters, and used as threshold
  fallbacks.
- **Cluster Settings tab / create-cluster form**: per-cluster values
  on the cluster record. `enabled`, `scaleDownEnabled`,
  `minWorkers`, and `maxWorkers` are per-cluster only (there is no
  global min/max). Thresholds (`pendingThresholdMinutes`,
  `cooldownMinutes`, `scaleUpUtilizationPercent`,
  `scaleDownUtilizationPercent`) fall back: per-cluster value if
  non-zero, else global, else built-in (2m / 5m / 85% / 30%).

Toggling a cluster's autoscaler off deletes its placeholder Pods
(best-effort) and stops reconciliation immediately.

## Bare-metal hosts (not autoscaled)

Bare-metal hosts are fixed physical capacity. The autoscaler counts
and acts on drydock VM workers only (`countVMWorkers`): bounds
apply to VM workers, and scale-down never picks a bare-metal node.

Bare-metal support is manual, through the host inventory:

- The **host inventory panel is on the cluster Nodes tab, below the
  node table**. The pool itself is global, stored on the selected
  store (`baremetal-hosts.json` next to the cluster store file, or
  the `baremetal_hosts` SQL table; JSON files are `0600`). A host
  record holds the inventory hostname (= planned Kubernetes node
  name), SSH address, labels/notes, and optional per-host SSH user,
  password, and PEM key. Per-host values override the cluster SSH
  config for join/cleanup of that host. Password and key are
  write-only over the API: responses carry the `********` sentinel,
  and submitting empty or the sentinel on update keeps the stored
  secret (no API path clears one — delete and re-add the host).
  Per-host credentials can also be Quartermaster-backed:
  `sshPasswordQuartermasterId` / `sshKeyQuartermasterId` store a vault
  reference instead of the secret; setting or clearing the Quartermaster
  ID replaces/clears the typed password or key.
  States: `free` → `reserved` (join pending) → `in-use`, plus
  operator-set `maintenance` and system-set `error` (join or cleanup
  failure). Maintenance is reachable from `free`/`error` only;
  return to `free` is allowed from `maintenance`/`error` only, and
  `reserved`/`in-use` hosts cannot be deleted from inventory.
- **Nodes tab → Add bare-metal host** joins a chosen `free` host:
  it is reserved, renamed to its inventory hostname via
  `hostnamectl` in the standard join preparation, and kubeadm-joined
  over SSH. The node is recorded with `origin: baremetal` and a
  `bare-metal` badge. Join failure sets the host to `error` and
  deletes its placeholder.
- **Deleting** a bare-metal node drains it, runs standard Kubernetes
  cleanup on the host over SSH, and returns the host to `free` (or
  `error` when cleanup fails — node removal still proceeds).

## Permissions

Managed clusters use their admin kubeconfig, so placeholder
creation works out of the box. In-cluster mode needs Pod and
Namespace create/list/delete on the ServiceAccount. The bundled
Helm `manageOwnCluster` ClusterRole (default on) grants this and
more. Bare-metal inventory CRUD requires `baremetal:read` /
`baremetal:write`; joining or deleting a bare-metal node requires
`nodes:manage`.

## Limitations (why it's Experimental)

- One node per action, one action per cooldown — no proportional
  scaling, no scheduling simulation, and pending-Pod detection is
  heuristic outside the explicit *Insufficient* case.
- Scale-down is conservative: whole-cluster average utilization,
  last VM worker only, above the floor.
- VM workers only. No control-plane or LB scaling; bare-metal is
  manual-only (see above).
- A placeholder whose node vanished outside HarborMaster stays
  orphaned until its namespace is cleaned up; the delete path only
  removes placeholders for nodes deleted through HarborMaster.
- Utilization samples and cooldowns are in-memory only.

See also: [settings.md](settings.md) for where settings live.
