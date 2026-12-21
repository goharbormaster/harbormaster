# Monitoring

The **Monitoring** view (header nav, between Jobs and Settings) visualizes
HarborMaster's resource footprint at three scopes — the whole fleet, one
domain, or one cluster — with animated KPI cards, donut/bar charts, and
live utilization trends. It is a read-only dashboard: it never provisions,
changes, or probes anything beyond the same data the rest of the UI uses
(capacity for clusters without VM pools comes from a cached nodes probe,
see below).

## Scopes

- **Whole HarborMaster** — every registered cluster: totals for clusters,
  nodes, CPU and memory capacity, running jobs, plus clusters by
  status/platform/domain, nodes by role, job history by result, and the
  per-cluster capacity table (click a cluster to jump to its scope).
- **Domain** — the same widgets filtered to one domain's clusters
  (requires `domains:read`; the scope tab is hidden without it).
- **Cluster** — one cluster's configured capacity (nodes by role, CPU/memory
  capacity, platform, domain, autoscaler state) plus *live* utilization
  when the cluster's apiserver is reachable and reporting kubelet stats:
  CPU/memory gauges, running/total pods, a CPU+memory trend, and the live
  node table (status, capacity, kubelet version). Without live data the
  view shows configured capacity only and says so.

Capacity per cluster is the summed VM pool allocation. Clusters with no VM
pools (external/imported or bare-metal) are probed once per minute for the
nodes' allocatable CPU/memory (one cheap nodes list, cached per cluster), so
the table shows real hardware capacity and only reads `n/a` when the
apiserver is unreachable. Quick Inspect shows the same live capacity,
labelled as such, when the probe succeeds.

## Data sources and refresh

| Widget group | Endpoint | Refresh |
|---|---|---|
| Fleet/domain aggregates, cluster table | `GET /api/monitoring/overview` | 10s poll (server-cached snapshot, 10s TTL) |
| Cluster live gauges/nodes/trend | `GET /api/clusters/{id}/quick` (live metrics enrichment) | 10s poll in cluster scope |

Trends are client-side: each poll appends a sample (up to 60), so charts
fill in as the page stays open and reset when the scope selection changes.
The overview endpoint is backed by the same cached snapshot as the
Prometheus exporter (`GET /metrics`, see [settings.md](settings.md));
it reads only local stores and in-memory job state — no live apiserver
probes — so polling stays cheap even with unreachable clusters.

## Permissions

- The nav pill and the view itself require **`clusters:read`** (the
  endpoint enforces it server-side; the header pill and `?view=monitoring`
  access are hidden/blocked without it, mirroring the backend).
- The **Domain** scope additionally requires **`domains:read`**.
- The job-history card in domain scope additionally requires
  **`jobs:read`**; aggregate counts only — no logs are exposed here.

In auth-disabled dev mode (loopback-only) the view is fully visible,
matching the rest of the UI.
