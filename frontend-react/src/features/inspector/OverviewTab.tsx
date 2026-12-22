import { useEffect, useRef, useState } from "react";
import { Card, CardContent } from "@/components/ui/card";
import { useT } from "@/i18n";
import type { InspectData } from "@/lib/inspect";

interface MetricPoint {
  label: string;
  cpuPct: number;
  memPct: number;
}

const MAX_METRIC_POINTS = 30;

function Sparkline({
  points,
  dataKey,
  stroke,
  gradId,
}: {
  points: MetricPoint[];
  dataKey: "cpuPct" | "memPct";
  stroke: string;
  gradId: string;
}) {
  if (!points.length) return null;
  const w = 520;
  const h = 150;
  const padL = 34;
  const padR = 10;
  const padT = 10;
  const padB = 22;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  const coords = points.map((pt, i) => {
    const x = padL + (points.length === 1 ? plotW : (i / (points.length - 1)) * plotW);
    const y = padT + plotH - (pt[dataKey] / 100) * plotH;
    return { x, y, val: pt[dataKey], label: pt.label };
  });
  const linePath = coords
    .map((c, idx) => `${idx === 0 ? "M" : "L"}${c.x.toFixed(1)},${c.y.toFixed(1)}`)
    .join(" ");
  const areaPath = `${linePath} L${coords[coords.length - 1].x.toFixed(1)},${(padT + plotH).toFixed(1)} L${coords[0].x.toFixed(1)},${(padT + plotH).toFixed(1)} Z`;

  return (
    <svg
      viewBox={`0 0 ${w} ${h}`}
      width="100%"
      height="100%"
      preserveAspectRatio="none"
      style={{ overflow: "visible" }}
      role="img"
    >
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={stroke} stopOpacity="0.35" />
          <stop offset="100%" stopColor={stroke} stopOpacity="0.02" />
        </linearGradient>
      </defs>
      {[0, 50, 100].map((pct) => {
        const y = padT + plotH - (pct / 100) * plotH;
        return (
          <g key={pct}>
            <line
              x1={padL}
              y1={y}
              x2={w - padR}
              y2={y}
              stroke="var(--border)"
              strokeDasharray="3 3"
              strokeWidth="1"
            />
            <text x={padL - 6} y={y + 3} fill="var(--muted)" fontSize="10" textAnchor="end">
              {pct}%
            </text>
          </g>
        );
      })}
      <path d={areaPath} fill={`url(#${gradId})`} />
      <path
        d={linePath}
        fill="none"
        stroke={stroke}
        strokeWidth="2.2"
        strokeLinejoin="round"
        strokeLinecap="round"
      />
      {coords.map((c, i) => (
        <circle key={i} cx={c.x} cy={c.y} r="3" fill={stroke}>
          <title>{`${c.label}: ${c.val.toFixed(1)}%`}</title>
        </circle>
      ))}
      <text x={padL} y={h - 4} fill="var(--muted)" fontSize="10">
        {points[0].label}
      </text>
      <text x={w - padR} y={h - 4} fill="var(--muted)" fontSize="10" textAnchor="end">
        {points[points.length - 1].label}
      </text>
    </svg>
  );
}

function Tile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg border bg-card p-3">
      <div className="mb-1 text-sm text-muted-foreground">{label}</div>
      <div className="text-base font-semibold">{children}</div>
    </div>
  );
}

/**
 * Overview & Health tab (legacy inspector-overview.html parity):
 * readyz/version/kinds tiles, namespace + CRD pills, CPU/memory
 * metric cards with sparkline history (last 30 inspect samples).
 */
export function OverviewTab({
  data,
  onOpenNamespace,
}: {
  data: InspectData | undefined;
  onOpenNamespace?: (namespace: string) => void;
}) {
  const { t } = useT();
  const historyRef = useRef<MetricPoint[]>([]);
  const [, setTick] = useState(0);

  useEffect(() => {
    const m = data?.metrics;
    if (!m) return;
    const cpuPct = Math.min(100, Math.max(0, Number(m.cpuPercent || 0)));
    const memPct = Math.min(100, Math.max(0, Number(m.memPercent || 0)));
    const label = new Date().toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    });
    const hist = historyRef.current;
    hist.push({ label, cpuPct, memPct });
    if (hist.length > MAX_METRIC_POINTS) hist.shift();
    setTick((n) => n + 1);
  }, [data?.metrics?.cpuPercent, data?.metrics?.memPercent]);

  const crds = (data?.resources || []).filter((r) => r.isCustom);
  const m = data?.metrics;
  const points = historyRef.current;
  const cpuPct = Math.min(100, Math.max(0, Number(m?.cpuPercent || 0)));
  const memPct = Math.min(100, Math.max(0, Number(m?.memPercent || 0)));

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

      <div className="mt-4 grid gap-3 lg:grid-cols-2">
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
            <div className="h-[150px] w-full">
              <Sparkline points={points} dataKey="cpuPct" stroke="var(--accent-blue)" gradId="cpuGrad" />
            </div>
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
            <div className="h-[150px] w-full">
              <Sparkline points={points} dataKey="memPct" stroke="var(--success)" gradId="memGrad" />
            </div>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
