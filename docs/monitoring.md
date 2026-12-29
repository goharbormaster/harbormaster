# Monitoring

The **Monitoring** view (header nav, between Jobs and Settings) visualizes
HarborMaster's resource footprint at three scopes — the whole fleet, one
domain, or one cluster — with animated KPI cards, donut/bar charts, and
live utilization trends. It is a read-only dashboard: it never provisions,
changes, or probes anything beyond the same data the rest of the UI uses
(capacity for clusters without VM pools, or GPUs the pools do not report,
comes from a cached nodes probe, see below).

## Scopes

- **Whole HarborMaster** — every registered cluster: totals for clusters,
  nodes, CPU and memory capacity, running jobs, plus clusters by
  status/platform/domain, nodes by role, job history by result, and the
  per-cluster capacity table (click a cluster to jump to its scope).
- **Domain** — the same widgets filtered to one domain's clusters
  (requires `domains:read`; the scope tab is hidden without it).
- **Cluster** - one cluster's configured capacity (nodes by role, CPU/memory
  capacity, platform, domain, autoscaler state) plus *live* utilization
  when the cluster's apiserver is reachable and reporting kubelet stats:
  CPU/memory/pods gauges (pods against the summed kubelet `maxPods`, 110 per
  node by default), a CPU+memory trend, the GPU capacity/trend line when the
  cluster has accelerators, and the live node table (status,
  capacity, kubelet version). Without live data the view shows configured
  capacity only and says so.

Capacity per cluster is the summed VM pool allocation. Clusters with no VM
pools (external/imported or bare-metal) are probed once per minute for the
nodes' allocatable CPU/memory/GPUs (one cheap nodes list, cached per
cluster), so the table shows real hardware capacity and only reads `n/a`
when the apiserver is unreachable. When the pools report CPU/memory but no
GPU (a GPU attached by a device plugin on a node the pools did not
provision, e.g. WSL), only the GPU count comes from that probe - the pool
values still win for CPU/memory. Quick Inspect shows the same live
capacity, labelled as such, when the probe succeeds.

## Data sources and refresh

| Widget group | Endpoint | Refresh |
|---|---|---|
| Fleet/domain aggregates, cluster table | `GET /api/monitoring/overview` | 10s poll (server-cached snapshot, 10s TTL) |
| Cluster live gauges/nodes/trend | `GET /api/clusters/{id}/quick` (live metrics enrichment) | 10s poll in cluster scope |
| Stored trend history | `GET /api/clusters/{id}/metrics/history?range=6h` | 60s poll |
| Capacity trend history | `GET /api/monitoring/history?range=6h[&domain=...]` | 60s poll |

## Metric history

Trends are backed by two layers:

- A **live buffer** in the browser: every poll appends one sample (CPU/memory
  percent), kept for up to two hours and reset when the scope changes.
- A **server-side history** in the entity store: once a minute the server
  samples every reachable cluster (CPU/memory percent, pod count, the
  cluster's capacity and, when a GPU metrics exporter runs, the GPU device
  telemetry) into `metric_samples` (SQL) or `metric-samples.json`.
  It survives page reloads and is shared by every replica, so the long
  ranges (`6h`, `24h`, `7d`) work from any browser.

The time-range combobox on each trend picks the window (`5m`-`2h` from the
live buffer, longer ranges from the store); the stored history is always
the base of the chart and live samples newer than the last stored one are
appended on top. Day ranges (`7d` up to `90d`) are offered according to the
configured retention - raise it to get longer windows. Hovering a chart shows a crosshair with the per-series
values and the time at that point.

Retention is an operator setting: Settings → Server & Logging →
*Monitoring history (days)* or `HARBORMASTER_METRICS_HISTORY_DAYS`
(default 7, `0` disables sampling, 90-day cap). At one sample per cluster
and minute, 90 days is ~130k rows per cluster.

The clusters table links each cluster name to its cluster page and each
domain badge to the Domains view.

The overview endpoint is backed by the same cached snapshot as the
Prometheus exporter (`GET /metrics`, see [settings.md](settings.md));
it reads only local stores and in-memory job state - no live apiserver
probes - so polling stays cheap even with unreachable clusters.

## Permissions

- The nav pill and the view itself require **`clusters:read`** (the
  endpoint enforces it server-side; the header pill and `?view=monitoring`
  access are hidden/blocked without it, mirroring the backend).
- The **Domain** scope additionally requires **`domains:read`**.
- The job-history card in domain scope additionally requires
  **`jobs:read`**; aggregate counts only — no logs are exposed here.

In auth-disabled dev mode (loopback-only) the view is fully visible,
matching the rest of the UI.
