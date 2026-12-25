# Bilge — garbage collector

**Bilge** is the per-cluster garbage collector: the **Bilge** tab of a
cluster's detail view scans for stale and unused objects, shows exactly what
it found (and why), and deletes only what the operator confirms — or, when
automatic cleanup is enabled, only the categories marked **Safe**.

Nothing is ever removed by a scan. Every candidate carries the object's UID,
and deletion is matched on that UID, so a recreated object with the same name
is never removed by a stale plan.

## What it finds

| Type | Candidates |
|---|---|
| Pods | `completed`, `failed`, `evicted` and `pod on a lost node` pods |
| Jobs | finished jobs (a `Succeeded` count, or a true `Failed` condition) |
| Orphans | pods, ReplicaSets and Services whose controller owner (Deployment, StatefulSet, DaemonSet, Job, CronJob, ReplicaSet, Pod) no longer exists |
| CRDs | CustomResourceDefinitions with no instance in any served version; the owning Helm release, if any, is named in the reason |
| PVCs | never-bound (`Pending`) and `Lost` claims, and `Bound` claims no running pod mounts |
| PVs | `Available` (no claim), `Released`, `Failed`, and `Bound` volumes whose claim no longer exists |
| Namespaces | active namespaces that hold no objects (discovery-based; per-namespace boilerplate and Events are ignored; `default` and `kube-*` are never scanned) |

Protected namespaces (`kube-system`, `kube-public`, `kube-node-lease`) and
objects labeled `harbormaster.io/keep` are never scanned. Objects younger
than the protection window are skipped too (see below).

## Risk: safe vs dangerous

Each type has a per-cluster rule: scanned or not, and **Safe** or
**Dangerous**. The defaults are:

- **Safe** — pods, jobs, orphans: automatic cleanup may delete these.
- **Dangerous** - CRDs, PVCs, PVs, empty namespaces: data-bearing or
  structural types that automatic cleanup **never** deletes. They still
  appear in manual scans (tagged `DANGEROUS`) and can be deleted by hand;
  marking a type Safe in the settings card is the explicit opt-in to
  automatic removal.

Rows are tagged with their risk in the table. Category chips above the table
filter by workloads / orphans / CRDs / volumes / namespaces; headers sort;
every row of a fresh scan starts selected - uncheck what to keep.

## Protection window

Objects are only scanned once they are older than the **protection window**
(settings card, per cluster): 15m (default), 1h, 6h, 24h or 7d. This is why a
fresh cluster shows "No stale objects found" — nothing is old enough yet.
For manual scans the window can also be set per request with
`?minAgeMinutes=` (or `?minAgeHours=`).

Automatic cleanup applies a floor of 24h on top of the configured window:
even with a 15m window, the scheduled job only ever removes objects at
least a day old.

## Automatic cleanup

The settings card on the Bilge tab configures, per cluster:

- **Automatic cleanup** on/off;
- **Interval**: 15m, 1h, 6h or 24h — each due cluster runs one
  `garbage-collect` job (visible in job history) that scans and deletes the
  Safe items only;
- **Protection window** (above);
- **Scanned object types**: per type, enabled plus Safe/Dangerous risk.

Runs record `lastRunAt` (shown in the card only after a real run) and emit a
`garbage.collected` event when objects are removed.

## API

| Endpoint | Permission | Purpose |
|---|---|---|
| `GET /api/clusters/{id}/garbage` | `resources:read` | scan; optional `minAgeMinutes` / `minAgeHours` override |
| `POST /api/clusters/{id}/garbage` | `resources:write` | delete the confirmed items (UID-matched) |
| `PUT /api/clusters/{id}/garbage/settings` | `clusters:settings` | `{enabled, intervalMinutes, rules, minAgeMinutes}` |

Settings live on the cluster record
(`garbageCollector: {enabled, intervalMinutes, lastRunAt, rules,
minAgeMinutes}`), so they follow the configured store and work the same in
every topology. Deletion runs detached from the request — a slow cleanup
finishes even if the browser tab closes.
