import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Maximize2, Minus, Package, Plus } from "lucide-react";
import { useT } from "@/i18n";
import { Button } from "@/components/ui/button";
import {
  fitText,
  GRAPH_NODE_H,
  layoutGraph,
  wheelZoomFactor,
  type GraphEdge,
  type GraphNode,
  type PlacedGraphNode,
} from "@/lib/structure";

const STATUS_COLOR: Record<string, string> = {
  healthy: "var(--success)",
  deploying: "var(--primary)",
  error: "var(--danger)",
  missing: "var(--muted-foreground)",
  catalog: "var(--muted-foreground)",
  unknown: "var(--muted-foreground)",
};

/** Border pattern per status: missing is dashed, catalog dotted+faded. */
const STATUS_DASH: Record<string, string | undefined> = {
  missing: "7 5",
  catalog: "2 4",
};

const statusOf = (n: GraphNode): string => n.status ?? "catalog";
const colorOf = (n: GraphNode): string => STATUS_COLOR[statusOf(n)] ?? STATUS_COLOR.catalog;

/**
 * Zoomable layered graph shared by the Structure tab's app scope and in-app
 * scope: status-colored nodes with rounded app icons, curved edges routed
 * around the boxes, and a status/edge legend.
 */
export function StructureGraph({
  nodes,
  edges,
  onSelect,
  selectable,
  frameless,
  iconFor,
  focusId,
  topLeft,
  topRight,
  heightClass = "h-[440px]",
}: {
  nodes: GraphNode[];
  edges: GraphEdge[];
  onSelect?: (node: GraphNode) => void;
  selectable?: (node: GraphNode) => boolean;
  /** Skip the surrounding card when embedded in one (Structure in-app scope). */
  frameless?: boolean;
  /** Custom node icon (e.g. per Kubernetes kind); null falls back. */
  iconFor?: (node: GraphNode) => ReactNode;
  /** Node to smoothly center when this changes (search-to-zoom). */
  focusId?: string | null;
  /** Extra control rendered in the graph's top-left corner (e.g. search). */
  topLeft?: ReactNode;
  /** Extra control rendered in the graph's top-right corner (e.g. search). */
  topRight?: ReactNode;
  /** Height utility of the drawing area (default h-[440px]). */
  heightClass?: string;
}) {
  const { t } = useT();
  const [scale, setScale] = useState(1);
  // Camera: top-left of the visible content box (clamped while rendering).
  const [cam, setCam] = useState({ x: 0, y: 0 });
  const [dragging, setDragging] = useState(false);
  // Hovered node: its dependency edges highlight while the rest dim.
  const [hovered, setHovered] = useState<string | null>(null);
  // Set while a drag actually moved, so the pointerup click is suppressed.
  const dragMovedRef = useRef(false);
  const svgRef = useRef<SVGSVGElement | null>(null);

  const placed = useMemo(() => layoutGraph(nodes, edges), [nodes, edges]);
  const byId = useMemo(() => new Map(placed.nodes.map((n) => [n.id, n])), [placed.nodes]);
  const W = placed.nodeW;

  // Fan edges sharing a source/target out so their curves do not overlap.
  const fanOffsets = useMemo(() => {
    const byFrom = new Map<string, number[]>();
    const byTo = new Map<string, number[]>();
    edges.forEach((e, i) => {
      byFrom.set(e.from, [...(byFrom.get(e.from) ?? []), i]);
      byTo.set(e.to, [...(byTo.get(e.to) ?? []), i]);
    });
    const out = new Map<number, { dx1: number; dx2: number }>();
    // Order the fan by the neighbour's x: edges leave a node in the order
    // they arrive, so they never cross right below it.
    const byTargetX = (list: number[]) =>
      [...list].sort((a, b) => (byId.get(edges[a].to)?.x ?? 0) - (byId.get(edges[b].to)?.x ?? 0));
    const bySourceX = (list: number[]) =>
      [...list].sort((a, b) => (byId.get(edges[a].from)?.x ?? 0) - (byId.get(edges[b].from)?.x ?? 0));
    edges.forEach((e, i) => {
      const fromList = byTargetX(byFrom.get(e.from)!);
      const toList = bySourceX(byTo.get(e.to)!);
      out.set(i, {
        dx1: (fromList.indexOf(i) - (fromList.length - 1) / 2) * 18,
        dx2: (toList.indexOf(i) - (toList.length - 1) / 2) * 18,
      });
    });
    return out;
  }, [edges, byId]);

  // Search-to-zoom: glide the camera onto the focused node.
  const lastFocus = useRef<string | null>(null);
  useEffect(() => {
    const id = focusId ?? null;
    if (id === lastFocus.current) return;
    lastFocus.current = id;
    if (!id) {
      // Clearing the search glides back to the fitted default view.
      moveCamera(1, { x: 0, y: 0 });
      return;
    }
    const n = byId.get(id);
    if (!n) return;
    const next = Math.max(scale, 1.4);
    const cx = n.x + W / 2;
    const cy = n.y + GRAPH_NODE_H / 2;
    // Eased glide for search jumps.
    moveCamera(next, { x: cx - placed.width / next / 2, y: cy - placed.height / next / 2 });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusId, byId]);

  const viewW = placed.width / scale;
  const viewH = placed.height / scale;
  const maxX = Math.max(0, placed.width - viewW);
  const maxY = Math.max(0, placed.height - viewH);
  const viewX = maxX === 0 ? (placed.width - viewW) / 2 : Math.min(Math.max(cam.x, 0), maxX);
  const viewY = maxY === 0 ? (placed.height - viewH) / 2 : Math.min(Math.max(cam.y, 0), maxY);
  const viewBox = `${viewX} ${viewY} ${viewW} ${viewH}`;

  // Viewport culling: the graph pans and zooms, so only draw nodes (and
  // edges touching them) that can be visible, plus a margin.
  const margin = 240;
  const visibleNodes = placed.nodes.filter(
    (n) =>
      n.x + W >= viewX - margin &&
      n.x <= viewX + viewW + margin &&
      n.y + GRAPH_NODE_H >= viewY - margin &&
      n.y <= viewY + viewH + margin,
  );
  const visibleIds = new Set(visibleNodes.map((n) => n.id));
  const visibleEdges = edges
    .map((e, i) => ({ e, i }))
    .filter(({ e }) => visibleIds.has(e.from) || visibleIds.has(e.to));

  // Camera motion is target-based: wheel/buttons/search move a target and a
  // rAF loop eases the rendered camera toward it. Rapid wheel events stack on
  // the target instead of restarting a tween from a stale position, which is
  // what made zooming feel slow.
  const animRef = useRef<number | null>(null);
  const scaleRef = useRef(scale);
  const camRef = useRef(cam);
  const targetRef = useRef({ scale: 1, x: 0, y: 0 });
  useEffect(() => () => {
    if (animRef.current != null) cancelAnimationFrame(animRef.current);
  }, []);

  const clampScale = (s: number) => Math.min(10, Math.max(0.4, s));
  // Center of the rendered view for a camera, matching the clamping above
  // (content smaller than the viewport stays centered).
  const viewCenterOf = (s: number, c: { x: number; y: number }) => {
    const vw = placed.width / s;
    const vh = placed.height / s;
    const maxX = Math.max(0, placed.width - vw);
    const maxY = Math.max(0, placed.height - vh);
    const x = maxX === 0 ? (placed.width - vw) / 2 : Math.min(Math.max(c.x, 0), maxX);
    const y = maxY === 0 ? (placed.height - vh) / 2 : Math.min(Math.max(c.y, 0), maxY);
    return { x: x + vw / 2, y: y + vh / 2 };
  };
  const startCameraLoop = () => {
    if (animRef.current != null) return;
    const step = () => {
      animRef.current = null;
      const target = targetRef.current;
      const s = scaleRef.current;
      const c = camRef.current;
      const ds = target.scale - s;
      const dx = target.x - c.x;
      const dy = target.y - c.y;
      if (Math.abs(ds) < 0.0008 && Math.abs(dx) < 0.2 && Math.abs(dy) < 0.2) {
        scaleRef.current = target.scale;
        camRef.current = { x: target.x, y: target.y };
        setScale(target.scale);
        setCam({ x: target.x, y: target.y });
        return;
      }
      const k = 0.28;
      const nextScale = s + ds * k;
      const nextCam = { x: c.x + dx * k, y: c.y + dy * k };
      scaleRef.current = nextScale;
      camRef.current = nextCam;
      setScale(nextScale);
      setCam(nextCam);
      animRef.current = requestAnimationFrame(step);
    };
    animRef.current = requestAnimationFrame(step);
  };
  function moveCamera(nextScale: number, nextCam: { x: number; y: number }) {
    const s = clampScale(nextScale);
    const vw = placed.width / s;
    const vh = placed.height / s;
    targetRef.current = {
      scale: s,
      x: Math.min(Math.max(nextCam.x, 0), Math.max(0, placed.width - vw)),
      y: Math.min(Math.max(nextCam.y, 0), Math.max(0, placed.height - vh)),
    };
    startCameraLoop();
  }
  // Zoom keeps the view's center fixed, so the "camera" stays where the
  // operator pointed it. Factors stack on the target, not the rendered state.
  const zoomBy = (factor: number) => {
    const target = targetRef.current;
    const next = clampScale(target.scale * factor);
    if (next === target.scale) return;
    const center = viewCenterOf(target.scale, target);
    moveCamera(next, {
      x: center.x - placed.width / next / 2,
      y: center.y - placed.height / next / 2,
    });
  };
  const fit = () => moveCamera(1, { x: 0, y: 0 });
  const zoomRef = useRef(zoomBy);
  useEffect(() => {
    zoomRef.current = zoomBy;
  });

  // Native wheel listener so preventDefault works (React attaches wheel
  // handlers passively at the root). deltaY is normalized across pixel/line/
  // page modes and eased exponentially: one notch is ~20%, trackpads stay
  // fine-grained.
  useEffect(() => {
    const el = svgRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      zoomRef.current(wheelZoomFactor(e.deltaY, e.deltaMode));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  // Drag-to-pan with window listeners: capturing the pointer on the SVG
  // would retarget the click away from the node <g> elements (they would
  // stop being clickable).
  const onPointerDown = (e: React.PointerEvent<SVGSVGElement>) => {
    if (e.button !== 0) return;
    const rect = svgRef.current?.getBoundingClientRect();
    if (!rect) return;
    // A drag takes over from any running camera glide.
    if (animRef.current != null) {
      cancelAnimationFrame(animRef.current);
      animRef.current = null;
    }
    scaleRef.current = scale;
    camRef.current = { x: viewX, y: viewY };
    targetRef.current = { scale, x: viewX, y: viewY };
    const start = { x: e.clientX, y: e.clientY, camX: viewX, camY: viewY };
    const sx = viewW / rect.width;
    const sy = viewH / rect.height;
    let moved = false;
    setDragging(true);
    const move = (ev: PointerEvent) => {
      const dx = ev.clientX - start.x;
      const dy = ev.clientY - start.y;
      if (Math.abs(dx) + Math.abs(dy) > 3) moved = true;
      const next = { x: start.camX - dx * sx, y: start.camY - dy * sy };
      camRef.current = next;
      targetRef.current = { ...targetRef.current, x: next.x, y: next.y };
      setCam(next);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      setDragging(false);
      if (moved) {
        // Keep the flag until the click event has been dispatched.
        dragMovedRef.current = true;
        window.setTimeout(() => (dragMovedRef.current = false), 0);
      }
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  /**
   * Curved routing that never runs through a box: vertical S-curves between
   * layers (pulled back from the target border so the arrowhead sits in the
   * gap), shallow dips below the row for same-row edges.
   */
  const edgePath = (a: PlacedGraphNode, b: PlacedGraphNode, off: { dx1: number; dx2: number }): string => {
    const sameRow = Math.abs(a.y - b.y) < GRAPH_NODE_H;
    if (sameRow) {
      const right = b.x > a.x;
      const y = a.y + GRAPH_NODE_H / 2;
      const x1 = a.x + (right ? W + 3 : -3);
      // Stop at the arrow's base (arrow is 7 long) so its tip meets the border.
      const x2 = b.x + (right ? -5 : W + 5);
      const bend = 46;
      return `M ${x1} ${y} C ${x1 + (right ? bend : -bend)} ${y + 54}, ${x2 - (right ? bend : -bend)} ${y + 54}, ${x2} ${y}`;
    }
    const down = a.y < b.y;
    const x1 = a.x + W / 2 + off.dx1;
    const y1 = down ? a.y + GRAPH_NODE_H + 3 : a.y - 3;
    const x2 = b.x + W / 2 + off.dx2;
    const y2 = down ? b.y - 7 : b.y + GRAPH_NODE_H + 7;
    const my = (y1 + y2) / 2;
    return `M ${x1} ${y1} C ${x1} ${my}, ${x2} ${my}, ${x2} ${y2}`;
  };

  // All edges are solid grey arrows: the border colors carry the status
  // (the legend explains only the borders).
  const edgeStroke = (_e: GraphEdge, _target?: PlacedGraphNode): string => "var(--muted-foreground)";


  return (
    // heightClass sizes the whole drawing box, so the legend and zoom
    // controls (absolute, bottom) always sit on its bottom edge even when a
    // caller stretches it (h-full inside a flex column).
    <div
      className={`relative overflow-hidden ${frameless ? "" : "rounded-lg border bg-card"} ${heightClass}`}
    >
      <svg
        ref={svgRef}
        viewBox={viewBox}
        className={`h-full w-full touch-none select-none ${dragging ? "cursor-grabbing" : "cursor-grab"}`}
        role="img"
        aria-label={t("structure.apps.scope")}
        onPointerDown={onPointerDown}
      >
        <defs>
          {[
            ["arrow-success", "var(--success)"],
            ["arrow-danger", "var(--danger)"],
            ["arrow-muted", "var(--muted-foreground)"],
            ["arrow-hover", "var(--primary)"],
          ].map(([id, fill]) => (
            <marker
              key={id}
              id={id}
              viewBox="0 0 10 10"
              refX="0"
              refY="5"
              markerUnits="userSpaceOnUse"
              markerWidth="7"
              markerHeight="7"
              orient="auto-start-reverse"
            >
              {/* Flat-backed arrow: the line ends exactly at the base center,
                  so the stroke is always on the arrow's axis. */}
              <path
                d="M 0 1 L 10 5 L 0 9 Z"
                fill={fill}
                stroke={fill}
                strokeWidth="1.2"
                strokeLinejoin="round"
              />
            </marker>
          ))}
          {visibleNodes.map((n) =>
            n.iconDataURL ? (
              <clipPath key={n.id} id={`icon-clip-${n.id.replace(/[^a-zA-Z0-9_-]/g, "-")}`}>
                <rect x={n.x + 10} y={n.y + (GRAPH_NODE_H - 26) / 2} width={26} height={26} rx={7} />
              </clipPath>
            ) : null,
          )}
        </defs>

        {visibleEdges.map(({ e, i }) => {
          const a = byId.get(e.from);
          const b = byId.get(e.to);
          if (!a || !b) return null;
          const stroke = edgeStroke(e, b);
          const marker = "arrow-muted";
          // Alternatives ("a|b") are a dashed link labelled "or".
          const alternative = e.kind === "alternative";
          const connected = hovered !== null && (e.from === hovered || e.to === hovered);
          return (
            <g key={i}>
              <path
                d={edgePath(a, b, fanOffsets.get(i) ?? { dx1: 0, dx2: 0 })}
                pathLength={1}
                className="hm-edge-in"
                fill="none"
                stroke={connected ? "var(--primary)" : stroke}
                strokeWidth={connected ? 2.4 : 1.4}
                strokeLinecap="round"
                strokeDasharray={alternative ? "5 4" : undefined}
                markerEnd={alternative ? undefined : connected ? "url(#arrow-hover)" : `url(#${marker})`}
                opacity={hovered === null ? 0.8 : connected ? 1 : 0.12}
              />
              {alternative ? (
                <text
                  x={(a.x + b.x) / 2 + W / 2}
                  y={(a.y + b.y) / 2 + GRAPH_NODE_H / 2 - 4}
                  textAnchor="middle"
                  fontSize={10}
                  fontWeight={600}
                  fill="var(--muted-foreground)"
                >
                  or
                </text>
              ) : null}
            </g>
          );
        })}

        {visibleNodes.map((n, nodeIdx) => {
          const clickable = !!onSelect && (!selectable || selectable(n));
          const clip = `icon-clip-${n.id.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
          return (
            <g
              key={n.id}
              onMouseEnter={() => setHovered(n.id)}
              onMouseLeave={() => setHovered(null)}
              onClick={() => {
                if (dragMovedRef.current) return;
                if (clickable) onSelect!(n);
              }}
              className={clickable ? "hm-node-in cursor-pointer" : "hm-node-in"}
              style={{ animationDelay: `${Math.min(nodeIdx, 12) * 30}ms` }}
            >
              {statusOf(n) === "deploying" ? (
                <rect
                  x={n.x - 3}
                  y={n.y - 3}
                  width={W + 6}
                  height={GRAPH_NODE_H + 6}
                  rx={12}
                  fill="none"
                  stroke="var(--primary)"
                  strokeWidth={2}
                  className="hm-pulse-ring"
                />
              ) : null}
              <rect
                x={n.x}
                y={n.y}
                width={W}
                height={GRAPH_NODE_H}
                rx={10}
                fill="var(--card)"
                strokeOpacity={statusOf(n) === "catalog" ? 0.6 : 1}
                className="hm-node-box"
                stroke={colorOf(n)}
                strokeWidth={1.5}
                strokeDasharray={STATUS_DASH[statusOf(n)]}
              />
              {(() => {
                const custom = iconFor?.(n);
                if (custom) {
                  return (
                    <g transform={`translate(${n.x + 8}, ${n.y + (GRAPH_NODE_H - 24) / 2})`}>
                      {custom}
                    </g>
                  );
                }
                if (n.iconDataURL) {
                  return (
                    <image
                      href={n.iconDataURL}
                      x={n.x + 10}
                      y={n.y + (GRAPH_NODE_H - 26) / 2}
                      width={26}
                      height={26}
                      clipPath={`url(#${clip})`}
                      opacity={statusOf(n) === "catalog" ? 0.55 : 1}
                    />
                  );
                }
                // No specific icon: generic app glyph on the muted tile.
                return (
                  <g>
                    <rect
                      x={n.x + 10}
                      y={n.y + (GRAPH_NODE_H - 26) / 2}
                      width={26}
                      height={26}
                      rx={7}
                      fill="var(--muted)"
                      stroke={colorOf(n)}
                    />
                    <Package
                      x={n.x + 14}
                      y={n.y + (GRAPH_NODE_H - 18) / 2}
                      width={18}
                      height={18}
                      color="var(--foreground)"
                      opacity={0.55}
                    />
                  </g>
                );
              })()}
              <text x={n.x + 46} y={n.y + 22} fontSize={13} fontWeight={600} fill="var(--foreground)">
                {fitText(n.label, W - 46 - 14, 13)}
              </text>
              <text
                x={n.x + 46}
                y={n.y + 38}
                fontSize={10}
                fill="var(--muted-foreground)"
                fontFamily="monospace"
              >
                {fitText(n.sub ?? "", W - 46 - 14, 10, true)}
              </text>
            </g>
          );
        })}
      </svg>

      {topLeft ? <div className="absolute top-3 left-3 z-10">{topLeft}</div> : null}
      {topRight ? <div className="absolute top-3 right-3 z-10">{topRight}</div> : null}

      <div className="absolute right-3 bottom-3 flex flex-col gap-1">
        <Button size="icon" variant="outline" className="h-8 w-8" onClick={() => zoomBy(1.2)} aria-label={t("structure.zoom.in")}>
          <Plus className="h-4 w-4" />
        </Button>
        <Button size="icon" variant="outline" className="h-8 w-8" onClick={() => zoomBy(1 / 1.2)} aria-label={t("structure.zoom.out")}>
          <Minus className="h-4 w-4" />
        </Button>
        <Button size="icon" variant="outline" className="h-8 w-8" onClick={fit} aria-label={t("structure.zoom.fit")}>
          <Maximize2 className="h-4 w-4" />
        </Button>
        <span className="text-center text-[10px] text-muted-foreground">{Math.round(scale * 100)}%</span>
      </div>

      <div className="absolute bottom-3 left-3 flex max-w-[75%] flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground">
        {(["healthy", "deploying", "error"] as const).map((key) => (
          <span key={key} className="inline-flex items-center gap-1.5">
            <span
              className="inline-block h-3 w-5 rounded-sm border"
              style={{ borderColor: STATUS_COLOR[key] }}
            />
            {t(`structure.legend.${key}`)}
          </span>
        ))}
        <span className="inline-flex items-center gap-1.5">
          <span className="inline-block h-3 w-5 rounded-sm border border-dashed border-muted-foreground" />
          {t("structure.legend.missing")}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="inline-block h-3 w-5 rounded-sm border border-dotted border-muted-foreground opacity-60" />
          {t("structure.legend.catalog")}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="inline-block h-3 w-5 rounded-sm border border-muted-foreground" />
          {t("structure.legend.unknown")}
        </span>
      </div>
    </div>
  );
}
