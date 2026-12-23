import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type ComponentType,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  Cloud,
  Cpu,
  Globe2,
  History,
  Layers,
  MemoryStick,
  Network,
  RefreshCw,
  Server,
  TrendingUp,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import type { MetricSample, MonitoringCluster, MonitoringHistoryPoint, MonitoringOverview, QuickClusterSummary } from "@/lib/monitoring";
import { METRIC_RANGES } from "@/lib/monitoring";
import { statusLabelKey } from "@/lib/cluster";
import { formatK8sMemory } from "@/lib/inspect";
import { StatusBadge } from "@/components/StatusBadge";
import { DomainBadge } from "@/components/DomainBadge";
import { ClusterBadge } from "@/components/ClusterBadge";
import { openCluster, openDomain } from "@/lib/navigation";
import { UnderlineTabs } from "@/components/UnderlineTabs";
import { MetricRangeSelect } from "@/components/MetricRangeSelect";
import {
  BarList,
  CLUSTER_STATUS_COLORS,
  DonutChart,
  Gauge,
  TrendChart,
  CHART_COLORS,
  JOB_STATUS_COLORS,
  useAnimatedNumber,
} from "@/components/charts";
import { cn } from "@/lib/utils";
import { QUERY_KEYS } from "@/lib/queryKeys";

type Scope = "whole" | "domain" | "cluster";

const REFRESH_MS = 10000;
const HISTORY_MAX = 720;

/** Donut colors per node role (other keys fall back to the palette). */
const ROLE_COLORS: Record<string, string> = {
  "control-plane": CHART_COLORS[0],
  worker: CHART_COLORS[1],
  lb: CHART_COLORS[3],
};

function fmtGB(mb: number): string {
  return `${(mb / 1024).toFixed(1)} GB`;
}

function sumByRole(clusters: MonitoringCluster[]): Record<string, number> {
  const out: Record<string, number> = {};
  for (const c of clusters) {
    for (const [role, n] of Object.entries(c.nodesByRole || {})) {
      out[role] = (out[role] || 0) + n;
    }
  }
  return out;
}

const ROLE_ABBR: Record<string, string> = {
  "control-plane": "CP",
  worker: "W",
  lb: "LB",
};

function nodeBreakdownText(c: MonitoringCluster): string {
  return Object.entries(c.nodesByRole || {})
    .filter(([, n]) => n > 0)
    .map(([role, n]) => `${n} ${ROLE_ABBR[role] || role}`)
    .join(" · ");
}

function countByStatus(clusters: MonitoringCluster[]): Record<string, number> {
  const out: Record<string, number> = {};
  for (const c of clusters) out[c.status] = (out[c.status] || 0) + 1;
  return out;
}

function MiniSpark({ values, color }: { values: number[]; color: string }) {
  if (values.length < 2) return null;
  const w = 64;
  const h = 24;
  const min = Math.min(...values);
  const max = Math.max(...values);
  const span = max - min || 1;
  const pts = values
    .map((v, i) => `${((i / (values.length - 1)) * w).toFixed(1)},${(h - 2 - ((v - min) / span) * (h - 4)).toFixed(1)}`)
    .join(" ");
  return (
    <svg width={w} height={h} className="shrink-0 opacity-80" aria-hidden="true">
      <polyline
        points={pts}
        fill="none"
        stroke={color}
        strokeWidth="1.8"
        strokeLinejoin="round"
        strokeLinecap="round"
      />
    </svg>
  );
}

function KpiCard({
  icon: Icon,
  label,
  value,
  format,
  sub,
  accent,
  delay,
  spark,
}: {
  icon: ComponentType<{ className?: string }>;
  label: string;
  value: number;
  format?: (n: number) => string;
  sub?: string;
  accent: string;
  delay: number;
  spark?: number[];
}) {
  const animated = useAnimatedNumber(value);
  return (
    <Card
      className="hm-fade-up transition-all duration-300 hover:-translate-y-0.5 hover:shadow-md"
      style={{ animationDelay: `${delay}ms`, borderTop: `3px solid ${accent}` }}
    >
      <CardContent className="flex items-center gap-3 px-4 py-3.5">
        <span
          className="flex size-10 shrink-0 items-center justify-center rounded-xl"
          style={{ background: `${accent}1f`, color: accent }}
        >
          <Icon className="size-5" />
        </span>
        <span className="min-w-0">
          <span className="block text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
            {label}
          </span>
          <span className="block truncate text-xl leading-tight font-semibold tabular-nums">
            {format ? format(animated) : Math.round(animated).toLocaleString()}
          </span>
          {sub ? <span className="block truncate text-xs text-muted-foreground">{sub}</span> : null}
        </span>
        {spark && spark.length > 1 ? (
          <span className="ml-auto hidden shrink-0 sm:block">
            <MiniSpark values={spark} color={accent} />
          </span>
        ) : null}
      </CardContent>
    </Card>
  );
}

function SectionCard({
  title,
  icon,
  children,
  className,
  delay = 0,
}: {
  title: string;
  icon?: ReactNode;
  children: ReactNode;
  className?: string;
  delay?: number;
}) {
  return (
    <Card
      className={cn("hm-fade-up transition-shadow duration-300 hover:shadow-md", className)}
      style={{ animationDelay: `${delay}ms` } as CSSProperties}
    >
      <CardHeader className="flex flex-row items-center gap-2 px-4 pt-3.5 pb-2">
        {icon ? (
          <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted/70 text-muted-foreground">
            {icon}
          </span>
        ) : null}
        <CardTitle className="text-sm font-semibold">{title}</CardTitle>
      </CardHeader>
      <CardContent className="px-4 pb-4">{children}</CardContent>
    </Card>
  );
}

export function MonitoringView() {
  const { t } = useT();
  const canDomains = usePermission(PERMS.domainsRead);
  const canJobs = usePermission(PERMS.jobsRead);
  const [scope, setScope] = useState<Scope>("whole");
  const [domain, setDomain] = useState<string>("");
  const [clusterId, setClusterId] = useState<string>("");

  const overviewQuery = useQuery<MonitoringOverview>({
    queryKey: ["monitoring-overview"],
    queryFn: () => api.get<MonitoringOverview>("/api/monitoring/overview"),
    refetchInterval: REFRESH_MS,
  });
  const overview = overviewQuery.data;
  const allClusters = useMemo(() => overview?.clusters ?? [], [overview]);

  const domainNames = useMemo(() => {
    const names = new Set<string>();
    for (const d of Object.keys(overview?.byDomain ?? {})) if (d) names.add(d);
    for (const c of allClusters) if (c.domain) names.add(c.domain);
    return [...names].sort((a, b) => a.localeCompare(b));
  }, [overview, allClusters]);

  // Default selections once data lands.
  useEffect(() => {
    if (!domain && domainNames.length > 0) setDomain(domainNames[0]);
  }, [domain, domainNames]);
  useEffect(() => {
    if (!clusterId && allClusters.length > 0) setClusterId(allClusters[0].id);
  }, [clusterId, allClusters]);

  const scopedClusters = useMemo(() => {
    if (scope === "domain") return allClusters.filter((c) => c.domain === domain);
    if (scope === "cluster") return allClusters.filter((c) => c.id === clusterId);
    return allClusters;
  }, [allClusters, scope, domain, clusterId]);

  const scoped = useMemo(() => {
    const nodes = scopedClusters.reduce((s, c) => s + c.nodes, 0);
    // Live apiserver capacity wins over the static VM-pool allocation
    // (external clusters have no pools).
    const cpu = scopedClusters.reduce((s, c) => s + (c.liveCpu || c.cpu), 0);
    const memMB = scopedClusters.reduce((s, c) => s + (c.liveMemoryMB || c.memoryMB), 0);
    return { nodes, cpu, memMB };
  }, [scopedClusters]);

  // Capacity trend history (whole/domain scopes), keyed by scope selection.
  const scopeKey = `${scope}|${domain}|${clusterId}`;
  const [capacityHistory, setCapacityHistory] = useState<{ cpu: number; mem: number; ts: number }[]>([]);
  const [capacityRange, setCapacityRange] = useState("15m");
  const lastScopeKey = useRef(scopeKey);
  const lastOverviewTick = useRef(0);
  useEffect(() => {
    if (lastScopeKey.current !== scopeKey) {
      lastScopeKey.current = scopeKey;
      lastOverviewTick.current = 0;
      setCapacityHistory([]);
      return;
    }
    const tick = overviewQuery.dataUpdatedAt;
    if (!tick || tick === lastOverviewTick.current || scope === "cluster") return;
    lastOverviewTick.current = tick;
    setCapacityHistory((prev) =>
      [...prev, { cpu: scoped.cpu, mem: Math.round(scoped.memMB / 1024), ts: Date.now() }].slice(-HISTORY_MAX),
    );
  }, [overviewQuery.dataUpdatedAt, scopeKey, scope, scoped.cpu, scoped.memMB]);

  // Live per-cluster metrics (cluster scope).
  const quickQuery = useQuery<QuickClusterSummary>({
    queryKey: QUERY_KEYS.monitoringQuick(clusterId),
    queryFn: () =>
      api.get<QuickClusterSummary>(`/api/clusters/${encodeURIComponent(clusterId)}/quick`),
    enabled: scope === "cluster" && !!clusterId,
    refetchInterval: REFRESH_MS,
  });
  const liveMetrics = quickQuery.data?.metrics;
  const liveAvailable = !!liveMetrics?.source;
  const [liveHistory, setLiveHistory] = useState<{ cpu: number; mem: number; ts: number }[]>([]);
  const [trendRange, setTrendRange] = useState("15m");
  const lastLiveTick = useRef(0);
  const lastLiveCluster = useRef(clusterId);
  useEffect(() => {
    if (lastLiveCluster.current !== clusterId) {
      lastLiveCluster.current = clusterId;
      lastLiveTick.current = 0;
      setLiveHistory([]);
      return;
    }
    const tick = quickQuery.dataUpdatedAt;
    if (!tick || tick === lastLiveTick.current || !liveAvailable) return;
    lastLiveTick.current = tick;
    setLiveHistory((prev) =>
      [
        ...prev,
        {
          cpu: Math.round((liveMetrics?.cpuPercent ?? 0) * 10) / 10,
          mem: Math.round((liveMetrics?.memPercent ?? 0) * 10) / 10,
          ts: Date.now(),
        },
      ].slice(-HISTORY_MAX),
    );
  }, [quickQuery.dataUpdatedAt, clusterId, liveAvailable, liveMetrics?.cpuPercent, liveMetrics?.memPercent]);

  // Capacity trend (whole/domain scopes): stored history is the base for
  // every range, live samples newer than the last stored one are appended.
  const activeCapacityRange =
    METRIC_RANGES.find((r) => r.id === capacityRange) ?? METRIC_RANGES[1];
  const capacityHistoryQuery = useQuery<MonitoringHistoryPoint[]>({
    queryKey: ["monitoring-history", scope, domain, capacityRange],
    queryFn: () =>
      api.get<MonitoringHistoryPoint[]>(
        `/api/monitoring/history?range=${encodeURIComponent(capacityRange)}${
          scope === "domain" && domain ? `&domain=${encodeURIComponent(domain)}` : ""
        }`,
      ),
    enabled: scope !== "cluster",
    refetchInterval: 60_000,
  });
  const serverCapacity = (capacityHistoryQuery.data ?? []).map((p) => ({
    cpu: Math.round(p.cpu),
    mem: Math.round(p.memMB / 1024),
    ts: new Date(p.timestamp).getTime(),
  }));
  const lastCapacityStored =
    serverCapacity.length > 0 ? serverCapacity[serverCapacity.length - 1].ts : 0;
  const capacityWindowMs = activeCapacityRange.minutes * 60_000;
  const capacityTrend = [
    ...serverCapacity,
    ...capacityHistory.filter((p) => p.ts > lastCapacityStored && p.ts >= Date.now() - capacityWindowMs),
  ];
  const capacityLabels = capacityTrend.map((p) => {
    const d = new Date(p.ts);
    return activeCapacityRange.minutes >= 1440
      ? `${d.toLocaleDateString([], { month: "short", day: "numeric" })} ${d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`
      : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  });

  const selectedCluster = allClusters.find((c) => c.id === clusterId);
  // Trend range: short windows read the live buffer, long ones the stored
  // server history (survives page refreshes and is shared by HA replicas).
  const activeRange = METRIC_RANGES.find((r) => r.id === trendRange) ?? METRIC_RANGES[1];
  const historyQuery = useQuery<MetricSample[]>({
    queryKey: ["metric-history", clusterId, trendRange],
    queryFn: () =>
      api.get<MetricSample[]>(
        `/api/clusters/${encodeURIComponent(clusterId)}/metrics/history?range=${encodeURIComponent(trendRange)}`,
      ),
    enabled: scope === "cluster" && !!clusterId,
    refetchInterval: 60_000,
  });
  const trendMs = activeRange.minutes * 60_000;
  const serverTrend = (historyQuery.data ?? []).map((sm) => ({
    cpu: Math.round(sm.cpuPercent * 10) / 10,
    mem: Math.round(sm.memPercent * 10) / 10,
    ts: new Date(sm.timestamp).getTime(),
  }));
  // The stored history is the base for every range (survives reloads, same
  // on every HA replica); live samples newer than the last stored one are
  // appended for a smooth within-the-minute update.
  const lastStored = serverTrend.length > 0 ? serverTrend[serverTrend.length - 1].ts : 0;
  const liveTail = liveHistory.filter((p) => p.ts > lastStored && p.ts >= Date.now() - trendMs);
  const trendHistory = [...serverTrend, ...liveTail];
  const trendLabels = trendHistory.map((p) => {
    const d = new Date(p.ts);
    return activeRange.minutes >= 1440
      ? `${d.toLocaleDateString([], { month: "short", day: "numeric" })} ${d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`
      : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  });
  const byStatus = countByStatus(scopedClusters);
  const byRole = sumByRole(scopedClusters);

  const scopeOptions: { value: Scope; label: string }[] = [
    { value: "whole", label: t("monitoring.scope.whole") },
    ...(canDomains ? [{ value: "domain" as Scope, label: t("monitoring.scope.domain") }] : []),
    { value: "cluster", label: t("monitoring.scope.cluster") },
  ];

  return (
    // Same page frame as Jobs/ClusterDetail: content starts and ends
    // aligned with the header (logo edge ↔ avatar edge).
    <main className="mx-auto w-full max-w-[1600px] space-y-3.5 px-4 py-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2.5 text-lg font-semibold">
            {t("monitoring.title")}
            <span className="inline-flex items-center gap-1.5 rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
              <span className="relative flex size-2">
                <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-[var(--success)] opacity-60" />
                <span className="relative inline-flex size-2 rounded-full bg-[var(--success)]" />
              </span>
              {t("monitoring.live")}
            </span>
          </h1>
          <p className="text-sm text-muted-foreground">{t("monitoring.subtitle")}</p>
        </div>
        <Button
          variant="outline"
          size="sm"
          className="gap-1.5 transition-transform active:scale-95"
          onClick={() => {
            void overviewQuery.refetch();
            if (scope === "cluster") void quickQuery.refetch();
          }}
        >
          <RefreshCw className={cn("size-3.5", overviewQuery.isFetching && "animate-spin")} />
          {t("jobs.refresh")}
        </Button>
      </div>

      {/* Same tab header treatment as Settings: full-width block
          tablist with the underline spanning the page; the scope
          selects sit on their own row below it. */}
      <UnderlineTabs
        ariaLabel={t("monitoring.title")}
        value={scope}
        onChange={setScope}
        options={scopeOptions}
      />
      {scope === "domain" ? (
        <div>
          <Select value={domain} onValueChange={(v) => v !== null && setDomain(v)}>
            <SelectTrigger className="h-9 w-56" aria-label={t("monitoring.select.domain")}>
              <SelectValue placeholder={t("monitoring.select.domain")} />
            </SelectTrigger>
            <SelectContent>
              {domainNames.map((d) => (
                <SelectItem key={d} value={d}>
                  {d}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      ) : null}
      {scope === "cluster" ? (
        <div>
          <Select
            value={clusterId}
            items={allClusters.map((c) => ({ value: c.id, label: c.name }))}
            onValueChange={(v) => v !== null && setClusterId(v)}
          >
            <SelectTrigger className="h-9 w-64" aria-label={t("monitoring.select.cluster")}>
              <SelectValue placeholder={t("monitoring.select.cluster")} />
            </SelectTrigger>
            <SelectContent>
              {allClusters.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      ) : null}

      {overviewQuery.isPending ? (
        <div className="grid grid-cols-2 gap-2.5 md:grid-cols-3 xl:grid-cols-5" aria-hidden="true">
          {[...Array(5)].map((_, i) => (
            <div key={i} className="h-[76px] animate-pulse rounded-xl border bg-muted/40" />
          ))}
        </div>
      ) : overviewQuery.isError ? (
        <p className="text-sm text-destructive">
          {overviewQuery.error instanceof Error ? overviewQuery.error.message : t("monitoring.failed")}
        </p>
      ) : (
        <div key={scopeKey} className="space-y-3.5">
          <div className="grid grid-cols-2 gap-2.5 md:grid-cols-3 xl:grid-cols-5">
            <KpiCard
              icon={Server}
              accent={CHART_COLORS[2]}
              delay={0}
              label={t("monitoring.kpi.clusters")}
              value={scopedClusters.length}
            />
            <KpiCard
              icon={Network}
              accent={CHART_COLORS[5]}
              delay={60}
              label={t("monitoring.kpi.nodes")}
              value={scoped.nodes}
            />
            <KpiCard
              icon={Cpu}
              accent={CHART_COLORS[0]}
              delay={120}
              label={t("monitoring.kpi.cpu")}
              value={scope === "cluster" && liveAvailable ? (liveMetrics?.cpuTotalCores ?? 0) : scoped.cpu}
              format={(n) => `${Math.round(n)} vCPU`}
              spark={
                scope === "cluster"
                  ? liveHistory.map((p) => p.cpu)
                  : capacityHistory.map((p) => p.cpu)
              }
            />
            <KpiCard
              icon={MemoryStick}
              accent={CHART_COLORS[1]}
              delay={180}
              label={t("monitoring.kpi.memory")}
              value={
                scope === "cluster" && liveAvailable
                  ? (liveMetrics?.memTotalBytes ?? 0) / (1024 * 1024)
                  : scoped.memMB
              }
              format={(n) => fmtGB(n)}
              spark={
                scope === "cluster"
                  ? liveHistory.map((p) => p.mem)
                  : capacityHistory.map((p) => p.mem)
              }
            />
            <KpiCard
              icon={Activity}
              accent={CHART_COLORS[3]}
              delay={240}
              label={t("monitoring.kpi.runningJobs")}
              value={scope === "whole" ? (overview?.runningJobs ?? 0) : 0}
              sub={
                scope === "whole" && overview
                  ? Object.entries(overview.runningByAction || {})
                      .map(([a, n]) => `${a}: ${n}`)
                      .join(" · ") || undefined
                  : undefined
              }
            />
          </div>

          {scope === "cluster" && selectedCluster ? (
            <>
              <div className="grid gap-3 lg:grid-cols-3">
                <SectionCard title={t("monitoring.liveCpu")} icon={<Cpu className="size-3.5" />} delay={60}>
                  {liveAvailable ? (
                    <Gauge
                      label={t("monitoring.liveCpu")}
                      percent={liveMetrics?.cpuPercent ?? 0}
                      display={`${(liveMetrics?.cpuUsedCores ?? 0).toFixed(2)} / ${(liveMetrics?.cpuTotalCores ?? 0).toFixed(0)} vCPU`}
                    />
                  ) : (
                    <p className="text-sm text-muted-foreground">{t("monitoring.noLiveData")}</p>
                  )}
                </SectionCard>
                <SectionCard title={t("monitoring.liveMemory")} icon={<MemoryStick className="size-3.5" />} delay={120}>
                  {liveAvailable ? (
                    <Gauge
                      label={t("monitoring.liveMemory")}
                      percent={liveMetrics?.memPercent ?? 0}
                      display={`${(liveMetrics?.memUsedBytes ?? 0) / 1024 ** 3 >= 10 ? ((liveMetrics?.memUsedBytes ?? 0) / 1024 ** 3).toFixed(1) : ((liveMetrics?.memUsedBytes ?? 0) / 1024 ** 3).toFixed(2)} / ${((liveMetrics?.memTotalBytes ?? 0) / 1024 ** 3).toFixed(1)} GiB`}
                    />
                  ) : (
                    <p className="text-sm text-muted-foreground">{t("monitoring.noLiveData")}</p>
                  )}
                </SectionCard>
                <SectionCard title={t("monitoring.livePods")} icon={<Layers className="size-3.5" />} delay={180}>
                  {liveAvailable ? (
                    <Gauge
                      label={t("monitoring.livePods")}
                      percent={
                        liveMetrics?.podCapacity
                          ? ((liveMetrics?.runningPods ?? 0) / liveMetrics.podCapacity) * 100
                          : 0
                      }
                      display={`${liveMetrics?.runningPods ?? 0} / ${liveMetrics?.podCapacity ?? 0} pods`}
                    />
                  ) : (
                    <p className="text-sm text-muted-foreground">{t("monitoring.noLiveData")}</p>
                  )}
                </SectionCard>
              </div>

              <SectionCard title={t("monitoring.trend.utilization")} icon={<TrendingUp className="size-3.5" />} delay={120}>
                <div className="mb-2 flex justify-end">
                  <MetricRangeSelect value={trendRange} onChange={setTrendRange} retentionDays={overview?.metricHistoryDays} />
                </div>
                <TrendChart
                  height={240}
                  labels={trendLabels}
                  series={[
                    { label: t("monitoring.liveCpu"), color: CHART_COLORS[0], values: trendHistory.map((p) => p.cpu) },
                    { label: t("monitoring.liveMemory"), color: CHART_COLORS[1], values: trendHistory.map((p) => p.mem) },
                  ]}
                  emptyText={t("monitoring.noLiveData")}
                />
              </SectionCard>

              <SectionCard title={t("monitoring.nodesLive")} icon={<Server className="size-3.5" />} delay={180}>
                {(quickQuery.data?.liveNodeStats ?? []).length > 0 ? (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("monitoring.col.cluster")}</TableHead>
                        <TableHead>{t("monitoring.col.status")}</TableHead>
                        <TableHead>{t("monitoring.col.cpu")}</TableHead>
                        <TableHead>{t("monitoring.col.memory")}</TableHead>
                        <TableHead>{t("nodes.kubelet")}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(quickQuery.data?.liveNodeStats ?? []).map((n) => (
                        <TableRow key={n.name} className="transition-colors hover:bg-muted/40">
                          <TableCell className="font-medium">{n.name}</TableCell>
                          <TableCell>
                            <StatusBadge status={n.status || ""} label={n.status || "—"} />
                          </TableCell>
                          <TableCell className="font-mono text-xs">{n.cpuCapacity || "—"}</TableCell>
                          <TableCell className="font-mono text-xs">{formatK8sMemory(n.memoryCapacity)}</TableCell>
                          <TableCell className="font-mono text-xs">{n.kubeletVersion || "—"}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                ) : (
                  <p className="text-sm text-muted-foreground">{t("monitoring.noLiveData")}</p>
                )}
              </SectionCard>
            </>
          ) : (
            <>
              <div className="grid gap-3 lg:grid-cols-3">
                <SectionCard title={t("monitoring.byStatus")} icon={<Activity className="size-3.5" />} delay={60}>
                  <DonutChart
                    segments={Object.entries(byStatus).map(([label, value]) => ({
                      label: t(statusLabelKey(label) ?? label),
                      value,
                      color: CLUSTER_STATUS_COLORS[label],
                    }))}
                    centerValue={String(scopedClusters.length)}
                    centerLabel={t("monitoring.kpi.clusters").toLowerCase()}
                  />
                </SectionCard>
                <SectionCard title={t("monitoring.nodesByRole")} icon={<Network className="size-3.5" />} delay={120}>
                  <DonutChart
                    segments={Object.entries(byRole).map(([label, value]) => ({
                      label,
                      value,
                      color: ROLE_COLORS[label],
                    }))}
                    centerValue={String(scoped.nodes)}
                    centerLabel={t("common.nodes").toLowerCase()}
                  />
                </SectionCard>
                <SectionCard title={t("monitoring.byPlatform")} icon={<Cloud className="size-3.5" />} delay={180}>
                  <BarList
                    items={Object.entries(
                      scopedClusters.reduce<Record<string, number>>((acc, c) => {
                        acc[c.platform || "unknown"] = (acc[c.platform || "unknown"] || 0) + 1;
                        return acc;
                      }, {}),
                    ).map(([label, value]) => ({ label, value }))}
                  />
                </SectionCard>
              </div>

              <div className="grid gap-3 lg:grid-cols-2">
                <SectionCard title={t("monitoring.trend.capacity")} icon={<TrendingUp className="size-3.5" />} delay={120}>
                  <div className="mb-2 flex justify-end">
                    <MetricRangeSelect value={capacityRange} onChange={setCapacityRange} retentionDays={overview?.metricHistoryDays} />
                  </div>
                  <TrendChart
                    height={200}
                    labels={capacityLabels}
                    series={[
                      { label: t("monitoring.kpi.cpu"), color: CHART_COLORS[0], values: capacityTrend.map((p) => p.cpu) },
                      { label: t("monitoring.kpi.memory"), color: CHART_COLORS[1], values: capacityTrend.map((p) => p.mem) },
                    ]}
                    emptyText={t("monitoring.trend.collecting")}
                  />
                </SectionCard>
                {scope === "whole" ? (
                  <SectionCard title={t("monitoring.byDomain")} icon={<Globe2 className="size-3.5" />} delay={180}>
                    <BarList
                      items={Object.entries(overview?.byDomain ?? {}).map(([label, value]) => ({
                        label: label || "—",
                        value,
                      }))}
                      colorOffset={2}
                    />
                  </SectionCard>
                ) : canJobs ? (
                  <SectionCard title={t("monitoring.jobsByStatus")} icon={<History className="size-3.5" />} delay={180}>
                    <BarList
                      items={Object.entries(overview?.jobsByStatus ?? {}).map(([label, value]) => ({
                        label: t(statusLabelKey(label) ?? label),
                        value,
                        color: JOB_STATUS_COLORS[label],
                      }))}
                    />
                  </SectionCard>
                ) : (
                  <SectionCard title={t("monitoring.byDomain")} icon={<Globe2 className="size-3.5" />} delay={180}>
                    <p className="text-sm text-muted-foreground">{domain || "—"}</p>
                  </SectionCard>
                )}
              </div>
            </>
          )}

          <SectionCard title={t("monitoring.clustersTable")} icon={<Server className="size-3.5" />} delay={220}>
            {scopedClusters.length === 0 ? (
              <p className="text-sm text-muted-foreground">—</p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("monitoring.col.cluster")}</TableHead>
                    <TableHead>{t("monitoring.col.domain")}</TableHead>
                    <TableHead>{t("monitoring.col.platform")}</TableHead>
                    <TableHead>{t("monitoring.col.status")}</TableHead>
                    <TableHead>{t("monitoring.col.nodes")}</TableHead>
                    <TableHead>{t("monitoring.col.cpu")}</TableHead>
                    <TableHead>{t("monitoring.col.memory")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {scopedClusters.map((c) => (
                    <TableRow key={c.id} className="transition-colors hover:bg-muted/40">
                      <TableCell>
                        <ClusterBadge
                          cluster={c.name}
                          onClick={() => openCluster(c.id)}
                          title={c.id}
                        />
                      </TableCell>
                      <TableCell>
                        {c.domain ? (
                          <DomainBadge domain={c.domain} onClick={() => openDomain()} />
                        ) : (
                          "—"
                        )}
                      </TableCell>
                      <TableCell>
                        {c.platform ? (
                          <span className="rounded-full border border-border/70 bg-muted/40 px-1.5 py-px text-xs text-muted-foreground">
                            {c.platform}
                          </span>
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </TableCell>
                      <TableCell>
                        <StatusBadge status={c.status} label={t(statusLabelKey(c.status) ?? c.status)} />
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <span className="tabular-nums">{c.nodes}</span>
                          {nodeBreakdownText(c) ? (
                            <span className="text-xs text-muted-foreground">
                              ({nodeBreakdownText(c)})
                            </span>
                          ) : null}
                        </div>
                      </TableCell>
                      <TableCell className="tabular-nums">
                        {c.liveCpu || c.cpu ? (
                          <>
                            {c.liveCpu || c.cpu} <span className="text-xs text-muted-foreground">vCPU</span>
                          </>
                        ) : (
                          <span className="text-xs text-muted-foreground">n/a</span>
                        )}
                      </TableCell>
                      <TableCell>
                        {c.liveMemoryMB || c.memoryMB ? (
                          <span className="tabular-nums">{fmtGB(c.liveMemoryMB || c.memoryMB)}</span>
                        ) : (
                          <span className="text-xs text-muted-foreground">n/a</span>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </SectionCard>
        </div>
      )}
    </main>
  );
}
