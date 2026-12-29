import { useEffect, useId, useRef, useState } from "react";

/**
 * Chart palette from theme tokens (CSS vars defined in index.css),
 * so series track every family/mode like the rest of the UI.
 * Apply via style props — var() does not resolve in SVG
 * presentation attributes.
 */
export const CHART_COLORS = [
  "var(--primary)",
  "var(--accent-blue)",
  "var(--success)",
  "var(--warn)",
  "var(--danger)",
  "var(--chart-6)",
  "var(--chart-7)",
  "var(--chart-5)",
];

/**
 * Status colors matching the status badges exactly (StatusBadge
 * STATUS_CLASSES + JobsView RESULT_BADGE mapping): completed uses
 * the "ready" badge; cancelled is neutral muted, distinct from
 * failed. CSS vars, so bars/donuts track every theme like the
 * badges do.
 */
export const JOB_STATUS_COLORS: Record<string, string> = {
  completed: "var(--success)",
  running: "var(--accent-blue)",
  failed: "var(--danger)",
  cancelled: "var(--muted)",
};

export const CLUSTER_STATUS_COLORS: Record<string, string> = {
  ready: "var(--success)",
  degraded: "var(--warn)",
  failed: "var(--danger)",
  running: "var(--accent-blue)",
  provisioning: "var(--accent-blue)",
  reconfiguring: "var(--warn)",
  destroying: "var(--danger)",
};

/** True after the first animation frame — drives mount transitions. */
export function useMounted(): boolean {
  const [mounted, setMounted] = useState(false);
  useEffect(() => {
    let raf2 = 0;
    const raf1 = requestAnimationFrame(() => {
      raf2 = requestAnimationFrame(() => setMounted(true));
    });
    return () => {
      cancelAnimationFrame(raf1);
      cancelAnimationFrame(raf2);
    };
  }, []);
  return mounted;
}

/**
 * Animates a number toward its target with ease-out cubic over
 * `duration` ms (re-animates from the current displayed value when
 * the target changes — polling updates roll smoothly).
 */
export function useAnimatedNumber(value: number, duration = 650): number {
  const [display, setDisplay] = useState(value);
  const fromRef = useRef(value);
  const rafRef = useRef(0);
  useEffect(() => {
    const from = fromRef.current;
    const to = value;
    if (from === to) {
      setDisplay(to);
      return;
    }
    const start = performance.now();
    const tick = (now: number) => {
      const t = Math.min((now - start) / duration, 1);
      const eased = 1 - Math.pow(1 - t, 3);
      const current = from + (to - from) * eased;
      fromRef.current = current;
      setDisplay(current);
      if (t < 1) rafRef.current = requestAnimationFrame(tick);
    };
    rafRef.current = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(rafRef.current);
  }, [value, duration]);
  return display;
}

export interface ChartSegment {
  label: string;
  value: number;
  color?: string;
}

/**
 * Donut chart with a right-side legend. Segments animate in on mount
 * (dasharray/offset transition) and cross-highlight with the legend.
 */
export function DonutChart({
  segments,
  centerValue,
  centerLabel,
  emptyText,
}: {
  segments: ChartSegment[];
  centerValue?: string;
  centerLabel?: string;
  emptyText?: string;
}) {
  const uid = useId().replace(/:/g, "");
  const mounted = useMounted();
  const [hover, setHover] = useState<number | null>(null);
  const items = segments.filter((s) => s.value > 0);
  const total = items.reduce((sum, s) => sum + s.value, 0);
  const centerNum = centerValue !== undefined ? Number(centerValue.replace(/,/g, "")) : NaN;
  const animatedCenter = useAnimatedNumber(Number.isNaN(centerNum) ? 0 : centerNum);
  if (total === 0) {
    return <p className="text-sm text-muted-foreground">{emptyText || "—"}</p>;
  }
  const r = 52;
  const circumference = 2 * Math.PI * r;
  return (
    <div className="flex items-center gap-4">
      <svg viewBox="0 0 140 140" className="size-36 shrink-0" role="img" aria-label={centerLabel || ""}>
        <circle cx="70" cy="70" r={r} fill="none" strokeWidth="20" className="stroke-muted" opacity="0.35" />
        {items.map((seg, i) => {
          const frac = seg.value / total;
          const dash = frac * circumference;
          const offset = items
            .slice(0, i)
            .reduce((sum, prev) => sum + (prev.value / total) * circumference, 0);
          const el = (
            <circle
              key={`${seg.label}-${i}`}
              cx="70"
              cy="70"
              r={r}
              fill="none"
              strokeWidth={hover === i ? 24 : 20}
              opacity={hover === null || hover === i ? 1 : 0.35}
              strokeDasharray={`${Math.max((mounted ? dash : 0) - 1.5, 0)} ${circumference - (mounted ? dash : 0) + 1.5}`}
              strokeDashoffset={-offset}
              transform="rotate(-90 70 70)"
              style={{
                stroke: seg.color || CHART_COLORS[i % CHART_COLORS.length],
                transition:
                  "stroke-dasharray 0.8s cubic-bezier(0.22,1,0.36,1), stroke-dashoffset 0.8s cubic-bezier(0.22,1,0.36,1), opacity 0.25s ease, stroke-width 0.25s ease",
              }}
              onMouseEnter={() => setHover(i)}
              onMouseLeave={() => setHover(null)}
            />
          );
          return el;
        })}
        {centerValue !== undefined ? (
          <>
            <text x="70" y="68" textAnchor="middle" className="fill-foreground text-xl font-semibold tabular-nums">
              {Number.isNaN(centerNum) ? centerValue : Math.round(animatedCenter).toLocaleString()}
            </text>
            {centerLabel ? (
              <text x="70" y="86" textAnchor="middle" className="fill-muted-foreground text-[10px]">
                {centerLabel}
              </text>
            ) : null}
          </>
        ) : null}
        <defs>
          <title>{`donut-${uid}`}</title>
        </defs>
      </svg>
      <ul className="min-w-0 flex-1 space-y-1.5">
        {items.map((seg, i) => (
          <li
            key={`${seg.label}-${i}`}
            className="flex items-center gap-2 text-sm transition-opacity"
            style={{ opacity: hover === null || hover === i ? 1 : 0.45 }}
            onMouseEnter={() => setHover(i)}
            onMouseLeave={() => setHover(null)}
          >
            <span
              className="size-2.5 shrink-0 rounded-[3px]"
              style={{ background: seg.color || CHART_COLORS[i % CHART_COLORS.length] }}
            />
            <span className="min-w-0 truncate">{seg.label}</span>
            <span className="font-mono text-xs text-muted-foreground tabular-nums">
              {seg.value} · {Math.round((seg.value / total) * 100)}%
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Horizontal bar list: label, animated proportional bar, value. */
export function BarList({
  items,
  colorOffset = 0,
  emptyText,
}: {
  items: { label: string; value: number; display?: string; color?: string }[];
  colorOffset?: number;
  emptyText?: string;
}) {
  const mounted = useMounted();
  const sorted = [...items].filter((i) => i.value > 0).sort((a, b) => b.value - a.value);
  if (sorted.length === 0) {
    return <p className="text-sm text-muted-foreground">{emptyText || "—"}</p>;
  }
  const max = sorted[0].value;
  return (
    <ul className="space-y-2.5">
      {sorted.map((item, i) => (
        <li key={item.label} className="flex items-center gap-2 text-sm">
          <span className="w-36 shrink-0 truncate" title={item.label}>
            {item.label}
          </span>
          <span className="h-2.5 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
            <span
              className="block h-full rounded-full"
              style={{
                width: mounted ? `${Math.max((item.value / max) * 100, 2)}%` : "0%",
                background: item.color || CHART_COLORS[(i + colorOffset) % CHART_COLORS.length],
                transition: `width 0.8s cubic-bezier(0.22,1,0.36,1) ${i * 70}ms`,
              }}
            />
          </span>
          <span className="w-16 shrink-0 text-right font-mono text-xs text-muted-foreground tabular-nums">
            {item.display ?? item.value}
          </span>
        </li>
      ))}
    </ul>
  );
}

export interface TrendSeries {
  label: string;
  color: string;
  values: number[];
  /** Unit suffix for hover values (overrides the chart-level unit). */
  unit?: string;
}

/**
 * Multi-series line/area trend with draw-in animation, gridlines,
 * hover inspection (crosshair + per-series values) and optional x-axis
 * time labels. `yMax` pins the scale (e.g. 100 for percentages) and
 * `unit` is appended to the axis and hover values.
 */
export function TrendChart({
  series,
  height = 130,
  labels,
  yMax,
  unit,
  emptyText,
}: {
  series: TrendSeries[];
  height?: number;
  labels?: string[];
  yMax?: number;
  unit?: string;
  emptyText?: string;
}) {
  const uid = useId().replace(/:/g, "");
  const [hover, setHover] = useState<number | null>(null);
  // Match the viewBox to the rendered width so the plot spans the card
  // instead of being letterboxed by the aspect ratio.
  const [wrapEl, setWrapEl] = useState<HTMLDivElement | null>(null);
  const [chartWidth, setChartWidth] = useState(560);
  useEffect(() => {
    if (!wrapEl || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver((entries) => {
      const w = Math.round(entries[0]?.contentRect.width ?? 0);
      if (w > 0) setChartWidth(w);
    });
    ro.observe(wrapEl);
    return () => ro.disconnect();
  }, [wrapEl]);
  const width = chartWidth;
  const padX = 8;
  const padTop = 10;
  const padBottom = labels && labels.length > 0 ? 22 : 8;
  const all = series.flatMap((s) => s.values);
  if (all.length < 2 || series.every((s) => s.values.length < 2)) {
    return (
      <div
        className="flex items-center justify-center rounded-lg border border-dashed px-4 text-center text-xs text-muted-foreground"
        style={{ height }}
      >
        {emptyText || "\u2014"}
      </div>
    );
  }
  const count = Math.max(...series.map((s) => s.values.length), 1);
  const min = Math.min(...all);
  const max = yMax !== undefined ? yMax : Math.max(...all);
  const span = max - min || 1;
  const lo = yMax !== undefined ? 0 : min - span * 0.1;
  const hi = yMax !== undefined ? yMax : max + span * 0.1;
  const x = (i: number, n: number) => padX + (i / Math.max(n - 1, 1)) * (width - padX * 2);
  const y = (v: number) => padTop + (1 - (v - lo) / (hi - lo)) * (height - padTop - padBottom);
  const gridYs = [lo + (hi - lo) * 0.25, lo + (hi - lo) * 0.5, lo + (hi - lo) * 0.75];
  const hoverX = hover !== null ? x(hover, count) : null;
  const fmt = (v: number | undefined) =>
    v === undefined ? "—" : Number.isInteger(v) ? String(v) : v.toFixed(1);
  const onMove = (e: React.MouseEvent<SVGSVGElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    if (rect.width === 0) return;
    const vx = ((e.clientX - rect.left) / rect.width) * width;
    const i = Math.round(((vx - padX) / (width - padX * 2)) * (count - 1));
    setHover(Math.max(0, Math.min(count - 1, i)));
  };
  return (
    <div className="relative" ref={setWrapEl}>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        className="w-full"
        style={{ height }}
        role="img"
        onMouseMove={onMove}
        onMouseLeave={() => setHover(null)}
      >
        <defs>
          {series.map((s, i) => (
            <linearGradient key={s.label} id={`${uid}-area-${i}`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" style={{ stopColor: s.color }} stopOpacity="0.32" />
              <stop offset="1" style={{ stopColor: s.color }} stopOpacity="0" />
            </linearGradient>
          ))}
        </defs>
        {gridYs.map((v) => (
          <line
            key={v}
            x1={padX}
            x2={width - padX}
            y1={y(v)}
            y2={y(v)}
            stroke="currentColor"
            strokeWidth="1"
            strokeDasharray="3 4"
            opacity="0.12"
          />
        ))}
        <text x={padX} y={padTop + 2} className="fill-muted-foreground text-[10px] tabular-nums">
          {Math.round(hi)}
          {unit ?? ""}
        </text>
        <text x={padX} y={height - padBottom} className="fill-muted-foreground text-[10px] tabular-nums">
          {Math.round(lo)}
          {unit ?? ""}
        </text>
        {series.map((s, si) => {
          const pts = s.values.map((v, i) => `${x(i, s.values.length).toFixed(1)},${y(v).toFixed(1)}`);
          const line = `M${pts.join(" L")}`;
          const area = `${line} L${x(s.values.length - 1, s.values.length)},${height - padBottom} L${x(0, s.values.length)},${height - padBottom} Z`;
          const last = s.values[s.values.length - 1];
          return (
            <g key={s.label}>
              <path d={area} fill={`url(#${uid}-area-${si})`} />
              <path
                d={line}
                fill="none"
                style={{ stroke: s.color }}
                strokeWidth="2"
                strokeLinejoin="round"
                strokeLinecap="round"
                pathLength={1}
                className="hm-line-draw"
              />
              <circle
                cx={x(s.values.length - 1, s.values.length)}
                cy={y(last)}
                r="3.5"
                fill={s.color}
                className="hm-dot-pulse"
              />
            </g>
          );
        })}
        {hoverX !== null ? (
          <g>
            <line
              x1={hoverX}
              x2={hoverX}
              y1={padTop}
              y2={height - padBottom}
              stroke="currentColor"
              strokeWidth="1"
              opacity="0.3"
            />
            {series.map((s) => {
              const v = s.values[hover as number];
              if (v === undefined) return null;
              return (
                <circle
                  key={s.label}
                  cx={hoverX}
                  cy={y(v)}
                  r="3"
                  fill={s.color}
                  stroke="var(--background)"
                  strokeWidth="1.5"
                />
              );
            })}
          </g>
        ) : null}
        {labels && labels.length > 0 ? (
          <>
            <text x={padX} y={height - 6} className="fill-muted-foreground text-[10px]">
              {labels[0]}
            </text>
            <text
              x={width / 2}
              y={height - 6}
              textAnchor="middle"
              className="fill-muted-foreground text-[10px]"
            >
              {labels[Math.floor((labels.length - 1) / 2)]}
            </text>
            <text
              x={width - padX}
              y={height - 6}
              textAnchor="end"
              className="fill-muted-foreground text-[10px]"
            >
              {labels[labels.length - 1]}
            </text>
          </>
        ) : null}
      </svg>
      {hover !== null && hoverX !== null ? (
        <div
          className="pointer-events-none absolute top-1 z-10 grid min-w-32 -translate-x-1/2 gap-0.5 rounded-md border bg-[var(--popover)] px-2 py-1 text-xs text-[var(--popover-foreground)] shadow-md"
          style={{ left: `${Math.min(92, Math.max(8, (hoverX / width) * 100))}%` }}
        >
          {labels && labels[hover] ? (
            <div className="text-[10px] text-muted-foreground">{labels[hover]}</div>
          ) : null}
          {series.map((s) => (
            <div key={s.label} className="flex items-center gap-1.5 whitespace-nowrap">
              <span className="size-2 shrink-0 rounded-full" style={{ background: s.color }} />
              <span className="text-muted-foreground">{s.label}</span>
              <span className="ml-auto font-mono tabular-nums">
                {fmt(s.values[hover])}
                {s.unit ?? unit ?? ""}
              </span>
            </div>
          ))}
        </div>
      ) : null}
      <div className="mt-1 flex flex-wrap gap-3 text-xs text-muted-foreground">
        {series.map((s) => (
          <span key={s.label} className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full" style={{ background: s.color }} />
            {s.label}
            {s.values.length > 0 ? (
              <span className="font-mono tabular-nums">
                {fmt(s.values[s.values.length - 1])}
                {s.unit ?? unit ?? ""}
              </span>
            ) : null}
          </span>
        ))}
      </div>
    </div>
  );
}

export function Gauge({
  label,
  percent,
  display,
}: {
  label: string;
  percent: number;
  display?: string;
}) {
  const mounted = useMounted();
  const pct = Math.max(0, Math.min(100, percent || 0));
  const animated = useAnimatedNumber(pct, 700);
  const color = pct >= 85 ? "var(--danger)" : pct >= 70 ? "var(--warn)" : "var(--success)";
  return (
    <div>
      <div className="mb-1 flex items-baseline justify-between text-sm">
        <span>{label}</span>
        <span className="font-mono text-xs text-muted-foreground tabular-nums">
          {display ?? `${animated.toFixed(1)}%`}
        </span>
      </div>
      <div className="h-2.5 overflow-hidden rounded-full bg-muted">
        <div
          className="h-full rounded-full"
          style={{
            width: mounted ? `${pct}%` : "0%",
            background: color,
            boxShadow: `0 0 10px color-mix(in oklch, ${color} 35%, transparent)`,
            transition: "width 0.9s cubic-bezier(0.22,1,0.36,1)",
          }}
        />
      </div>
    </div>
  );
}
