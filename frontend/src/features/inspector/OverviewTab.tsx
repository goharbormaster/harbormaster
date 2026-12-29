import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Card, CardContent } from "@/components/ui/card";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import type { MetricSample } from "@/lib/monitoring";
import { METRIC_RANGES, metricTimeLabel, useMetricRetentionDays } from "@/lib/monitoring";
import { MetricRangeSelect } from "@/components/MetricRangeSelect";
import { TrendChart } from "@/components/charts";
import type { InspectData } from "@/lib/inspect";
import { Tile } from "@/components/Tile";

interface MetricPoint {
  ts: number;
  cpuPct: number;
  memPct: number;
  /** Live accelerator telemetry from a vendor metrics exporter, if any. */
  gpu?: GpuPoint;
}

interface GpuPoint {
  util: number;
  sm: number;
  tensor: number;
  memUsedMB: number;
  tempC: number;
  powerW: number;
}

const MAX_METRIC_POINTS = 360;

/**
 * Overview & Health tab (legacy inspector-overview.html parity):
 * readyz/version/kinds tiles, namespace + CRD pills, CPU/memory
 * metric cards with trend history and a time-range selector.
 */
export function OverviewTab({
  data,
  refLabel,
  onOpenNamespace,
}: {
  data: InspectData | undefined;
  refLabel?: string;
  onOpenNamespace?: (namespace: string) => void;
}) {
  const { t } = useT();
  const [points, setPoints] = useState<MetricPoint[]>([]);
  const [now, setNow] = useState(() => Date.now());
  const [trendRange, setTrendRange] = useState("15m");
  const retentionDays = useMetricRetentionDays();

  const metrics = data?.metrics;
  const cpuPercent = metrics?.cpuPercent;
  const memPercent = metrics?.memPercent;
  const gpuDevice = metrics?.gpuDevice;
  useEffect(() => {
    if (cpuPercent === undefined && memPercent === undefined && gpuDevice === undefined) return;
    const cpuPct = Math.min(100, Math.max(0, Number(cpuPercent || 0)));
    const memPct = Math.min(100, Math.max(0, Number(memPercent || 0)));
    const gpu = gpuDevice
      ? {
          util: gpuDevice.utilPercent,
          sm: gpuDevice.smActivePercent,
          tensor: gpuDevice.tensorActivePercent,
          memUsedMB: gpuDevice.memUsedMB,
          tempC: gpuDevice.tempC,
          powerW: gpuDevice.powerW,
        }
      : undefined;
    const ts = Date.now();
    setNow(ts);
    setPoints((hist) => {
      const next = [...hist, { ts, cpuPct, memPct, gpu }];
      return next.length > MAX_METRIC_POINTS ? next.slice(next.length - MAX_METRIC_POINTS) : next;
    });
  }, [cpuPercent, memPercent, gpuDevice]);

  const crds = (data?.resources || []).filter((r) => r.isCustom);
  const m = data?.metrics;
  // Trend range: short windows read the kept live samples, long ones the
  // stored server history (survives page refresh, shared across replicas).
  const activeRange = METRIC_RANGES.find((r) => r.id === trendRange) ?? METRIC_RANGES[1];
  const historyQuery = useQuery<MetricSample[]>({
    queryKey: ["metric-history", refLabel, trendRange],
    queryFn: () =>
      api.get<MetricSample[]>(
        `/api/clusters/${encodeURIComponent(refLabel ?? "")}/metrics/history?range=${encodeURIComponent(trendRange)}`,
      ),
    enabled: !!refLabel,
  });
  const serverPoints: MetricPoint[] = (historyQuery.data ?? []).map((sm) => ({
    ts: new Date(sm.timestamp).getTime(),
    cpuPct: Math.round(sm.cpuPercent * 10) / 10,
    memPct: Math.round(sm.memPercent * 10) / 10,
  }));
  // The stored history is the base for every range (survives reloads);
  // local samples newer than the last stored one are appended.
  const lastStored = serverPoints.length > 0 ? serverPoints[serverPoints.length - 1].ts : 0;
  const windowStart = now - activeRange.minutes * 60_000;
  const liveTail = points.filter((p) => p.ts > lastStored && p.ts >= windowStart);
  const visiblePoints: MetricPoint[] = [...serverPoints, ...liveTail];
  const pointLabels = visiblePoints.map((p) => metricTimeLabel(p.ts, activeRange.minutes));
  const cpuPct = Math.min(100, Math.max(0, Number(m?.cpuPercent || 0)));
  const memPct = Math.min(100, Math.max(0, Number(m?.memPercent || 0)));
  // The GPU card only makes sense when the cluster advertises accelerators
  // (live) or a vendor metrics exporter reported some.
  const hasGPU = Number(m?.gpuTotal || 0) > 0;
  // Vendor-neutral telemetry from whatever GPU metrics exporter is running
  // (NVIDIA DCGM, AMD device-metrics-exporter, Intel XPUM).
  const gd = m?.gpuDevice;
  const fmtMB = (mb: number) =>
    mb >= 1024 ? `${(mb / 1024).toFixed(1)} GiB` : `${Math.round(mb)} MiB`;
  // Device telemetry is live-only (not part of the stored metric history).
  const gpuPoints = points.filter((p) => p.gpu && p.ts >= windowStart);
  const gpuLabels = gpuPoints.map((p) => metricTimeLabel(p.ts, activeRange.minutes));
  const gpuSeries = (pick: (g: GpuPoint) => number) =>
    gpuPoints.map((p) => (p.gpu ? pick(p.gpu) : 0));

  return (
    <div>
      <div className="mb-4 grid gap-3 sm:grid-cols-3">
        <Tile label="API Server / Readyz">
          <span
            className={
              data?.readyzStatus && String(data.readyzStatus).toLowerCase().includes("ok")
                ? "text-[var(--success)]"
                : undefined
            }
          >
            {data?.readyzStatus || t("nodes.unknown")}
          </span>
        </Tile>
        <Tile label={t("cluster.kubernetes.version")}>
          {data?.serverVersion || "—"}
        </Tile>
        <Tile label={t("inspector.discovered.kinds.core.crds")}>
          {t("nodes.total.crds.count.crds", {
            count: (data?.resources || []).length,
            crds: crds.length,
          })}
        </Tile>
      </div>

      <div className="grid gap-3 lg:grid-cols-2">
        <div className="rounded-lg border bg-card p-3">
          <div className="text-sm text-muted-foreground">{t("inspector.namespaces")}</div>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {(data?.namespaces || []).map((ns) => (
              <button
                key={ns}
                type="button"
                className="rounded-full bg-muted px-2 py-0.5 text-xs hover:bg-accent"
                title={ns}
                onClick={() => onOpenNamespace?.(ns)}
              >
                {ns}
              </button>
            ))}
          </div>
        </div>
        <div className="rounded-lg border bg-card p-3">
          <div className="text-sm text-muted-foreground">
            {t("inspector.custom.resource.definitions.crds")}
          </div>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {crds.length > 0 ? (
              crds.map((c) => (
                <span
                  key={`${c.group}/${c.version}/${c.kind}`}
                  className="rounded-full border border-[color-mix(in_oklch,var(--accent-blue)_40%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_12%,transparent)] px-2 py-0.5 text-xs"
                  title={`${c.group}/${c.version}`}
                >
                  {c.kind}
                </span>
              ))
            ) : (
              <span className="text-sm text-muted-foreground">No custom resources installed</span>
            )}
          </div>
        </div>
      </div>

      <div className="mt-4 flex justify-end">
        <MetricRangeSelect value={trendRange} onChange={setTrendRange} retentionDays={retentionDays} />
      </div>

      <div className="mt-3 grid gap-3 lg:grid-cols-2">
        <Card>
          <CardContent className="pt-4">
            <div className="mb-2 flex items-baseline justify-between">
              <div>
                <strong>{t("inspector.cluster.cpu.usage")}</strong>{" "}
                <span className="text-xs text-muted-foreground">
                  {m
                    ? `${Number(m.cpuUsedCores || 0).toFixed(2)} / ${Number(m.cpuTotalCores || 0).toFixed(0)} cores (${m.source || "live"})`
                    : "—"}
                </span>
              </div>
              <strong className="text-[var(--accent-blue)]">{cpuPct.toFixed(1)}%</strong>
            </div>
            <TrendChart
              height={220}
              yMax={100}
              labels={pointLabels}
              series={[
                {
                  label: t("inspector.cluster.cpu.usage"),
                  color: "var(--accent-blue)",
                  values: visiblePoints.map((pt) => pt.cpuPct),
                },
              ]}
              emptyText="—"
            />
          </CardContent>
        </Card>
        <Card>
          <CardContent className="pt-4">
            <div className="mb-2 flex items-baseline justify-between">
              <div>
                <strong>{t("inspector.cluster.memory.usage")}</strong>{" "}
                <span className="text-xs text-muted-foreground">
                  {m
                    ? `${(Number(m.memUsedBytes || 0) / 1e9).toFixed(2)} / ${Math.round(Number(m.memTotalBytes || 0) / 1e9)} GB (${m.source || "live"})`
                    : "—"}
                </span>
              </div>
              <strong className="text-[var(--success)]">{memPct.toFixed(1)}%</strong>
            </div>
            <TrendChart
              height={220}
              yMax={100}
              labels={pointLabels}
              series={[
                {
                  label: t("inspector.cluster.memory.usage"),
                  color: "var(--success)",
                  values: visiblePoints.map((pt) => pt.memPct),
                },
              ]}
              emptyText="-"
            />
          </CardContent>
        </Card>
        {hasGPU ? (
          <Card className="lg:col-span-2">
            <CardContent className="pt-4">
              <div className="mb-2 flex items-baseline justify-between">
                <div>
                  <strong>{t("inspector.cluster.gpu.telemetry")}</strong>{" "}
                  <span className="text-xs text-muted-foreground">
                    {gd
                      ? t("inspector.cluster.gpu.devices", { count: gd.devices })
                      : t("inspector.cluster.gpu.noExporter")}
                  </span>
                </div>
              </div>
              {gd ? (
                <>
                  <div className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6">
                    <Tile label={t("inspector.cluster.gpu.util")}>{gd.utilPercent.toFixed(1)}%</Tile>
                    <Tile label={t("inspector.cluster.gpu.memory")}>
                      {fmtMB(gd.memUsedMB)} / {fmtMB(gd.memTotalMB)}
                    </Tile>
                    <Tile label={t("inspector.cluster.gpu.temp")}>{Math.round(gd.tempC)} °C</Tile>
                    <Tile label={t("inspector.cluster.gpu.power")}>{Math.round(gd.powerW)} W</Tile>
                    {gd.smActivePercent > 0 ? (
                      <Tile label={t("inspector.cluster.gpu.sm")}>{gd.smActivePercent.toFixed(1)}%</Tile>
                    ) : null}
                    {gd.tensorActivePercent > 0 ? (
                      <Tile label={t("inspector.cluster.gpu.tensor")}>
                        {gd.tensorActivePercent.toFixed(1)}%
                      </Tile>
                    ) : null}
                  </div>
                  <div className="grid gap-3 lg:grid-cols-2">
                    <TrendChart
                      height={160}
                      yMax={100}
                      labels={gpuLabels}
                      series={[
                        {
                          label: t("inspector.cluster.gpu.util"),
                          color: "var(--primary)",
                          values: gpuSeries((g) => g.util),
                        },
                        ...(gd.smActivePercent > 0
                          ? [
                              {
                                label: t("inspector.cluster.gpu.sm"),
                                color: "var(--accent-blue)",
                                values: gpuSeries((g) => g.sm),
                              },
                            ]
                          : []),
                        ...(gd.tensorActivePercent > 0
                          ? [
                              {
                                label: t("inspector.cluster.gpu.tensor"),
                                color: "var(--success)",
                                values: gpuSeries((g) => g.tensor),
                              },
                            ]
                          : []),
                      ]}
                      emptyText="-"
                    />
                    <TrendChart
                      height={160}
                      labels={gpuLabels}
                      series={[
                        {
                          label: t("inspector.cluster.gpu.memory"),
                          color: "var(--accent-blue)",
                          values: gpuSeries((g) => g.memUsedMB),
                        },
                      ]}
                      emptyText="-"
                    />
                    <TrendChart
                      height={160}
                      labels={gpuLabels}
                      series={[
                        {
                          label: t("inspector.cluster.gpu.temp"),
                          color: "var(--warn)",
                          values: gpuSeries((g) => g.tempC),
                        },
                      ]}
                      emptyText="-"
                    />
                    <TrendChart
                      height={160}
                      labels={gpuLabels}
                      series={[
                        {
                          label: t("inspector.cluster.gpu.power"),
                          color: "var(--danger)",
                          values: gpuSeries((g) => g.powerW),
                        },
                      ]}
                      emptyText="-"
                    />
                  </div>
                </>
              ) : null}
            </CardContent>
          </Card>
        ) : null}
      </div>
    </div>
  );
}
