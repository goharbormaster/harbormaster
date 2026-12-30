import { requirementGroups, suggestedApps, type CatalogApp } from "@/lib/apps";

/** One installed Helm release as returned by /api/clusters/{id}/apps. */
export interface InstalledRelease {
  name: string;
  namespace: string;
  chart?: string;
  chartVersion?: string;
  appVersion?: string;
  status?: string;
  url?: string;
}

export type AppNodeStatus = "healthy" | "deploying" | "error" | "missing" | "catalog" | "unknown";

export interface AppNode {
  id: string;
  label: string;
  kind: "installed" | "missing" | "catalog";
  /** Status driving the border color (green/yellow/blue/red/grey). */
  status?: AppNodeStatus;
  category?: string;
  /** Catalog icon (data URL) when the app is known. */
  iconDataURL?: string;
  /** Helm release + namespace for installed nodes (drill-down target). */
  release?: string;
  namespace?: string;
}

export interface AppEdge {
  from: string;
  to: string;
  kind: "requires" | "suggests";
  anyOf?: string[];
}

export interface AppGraph {
  nodes: AppNode[];
  edges: AppEdge[];
}

/** Best-effort catalog ID for an installed release (release name, then chart). */
function releaseAppId(r: InstalledRelease): string {
  const name = String(r.name ?? "").trim().toLowerCase();
  if (name) return name;
  const chart = String(r.chart ?? "").trim().toLowerCase();
  return chart.replace(/-\d+(\.\d+)*.*$/, "");
}

/** One manifest/kustomize app instance (grouped from /apps/manifests). */
export interface ManifestGroup {
  appId?: string;
  release: string;
  namespace?: string;
}

/** Maps a Helm release status to the graph status (one per legend state). */
export function releaseNodeStatus(status: string | undefined): AppNodeStatus {
  const s = String(status ?? "").toLowerCase();
  if (s === "deployed") return "healthy";
  if (s.startsWith("pending")) return "deploying";
  if (s === "failed") return "error";
  if (s === "uninstalling" || s === "uninstalled") return "missing";
  if (s === "superseded") return "healthy"; // old revision; the app is deployed
  return "unknown";
}

/**
 * Builds the app dependency graph for one cluster: installed releases (and
 * manifest/kustomize app groups) as nodes, catalog `requires`/`suggests` as
 * edges. A required dependency that is not installed appears as a "missing"
 * node (any-of groups try every alternative first); suggested apps appear as
 * plain catalog nodes.
 */
export function buildAppGraph(
  releases: InstalledRelease[],
  catalog: CatalogApp[],
  manifests: ManifestGroup[] = [],
): AppGraph {
  const byId = new Map((catalog ?? []).map((a) => [a.id.toLowerCase(), a]));
  const nodes = new Map<string, AppNode>();
  for (const r of releases) {
    const id = releaseAppId(r);
    if (!id || nodes.has(id)) continue;
    const app = byId.get(id);
    nodes.set(id, {
      id,
      label: app?.name ?? r.name,
      kind: "installed",
      category: app?.category,
      iconDataURL: app?.iconDataURL,
      release: r.name,
      namespace: r.namespace,
      status: releaseNodeStatus(r.status),
    });
  }
  // Manifest/kustomize apps are tracked by HarborMaster labels, not Helm.
  for (const m of manifests) {
    const id = String(m.appId || m.release || "").trim().toLowerCase();
    if (!id || nodes.has(id)) continue;
    const app = byId.get(id);
    nodes.set(id, {
      id,
      label: app?.name ?? m.release,
      kind: "installed",
      category: app?.category,
      iconDataURL: app?.iconDataURL,
      release: m.release,
      namespace: m.namespace,
      status: "healthy",
    });
  }

  const edges: AppEdge[] = [];
  for (const node of [...nodes.values()]) {
    const app = byId.get(node.id);
    if (!app) continue;
    for (const group of requirementGroups(app)) {
      const alt = group.find((g) => nodes.has(g.toLowerCase()));
      if (alt) {
        edges.push({ from: node.id, to: alt.toLowerCase(), kind: "requires" });
        continue;
      }
      const target = group[0]?.toLowerCase();
      if (!target) continue;
      if (!nodes.has(target)) {
        nodes.set(target, {
          id: target,
          label: byId.get(target)?.name ?? target,
          kind: "missing",
          iconDataURL: byId.get(target)?.iconDataURL,
          status: "missing",
        });
      }
      edges.push({ from: node.id, to: target, kind: "requires", anyOf: group });
    }
    for (const sug of suggestedApps(app)) {
      const target = sug.toLowerCase();
      if (!nodes.has(target)) {
        nodes.set(target, {
          id: target,
          label: byId.get(target)?.name ?? target,
          kind: "catalog",
          iconDataURL: byId.get(target)?.iconDataURL,
          status: "catalog",
        });
      }
      edges.push({ from: node.id, to: target, kind: "suggests" });
    }
  }
  // Mutual relations (grafana suggests prometheus and vice versa) and
  // repeated requirement entries would draw the same edge twice: keep one
  // per ordered pair (requires) or unordered pair (suggests).
  const seen = new Set<string>();
  const uniqueEdges = edges.filter((e) => {
    const key =
      e.kind === "suggests"
        ? `s|${[e.from, e.to].sort().join("|")}`
        : `${e.kind}|${e.from}|${e.to}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
  return { nodes: [...nodes.values()], edges: uniqueEdges };
}

// ---------------------------------------------------------------------------
// Generic layered graph layout (app dependency scope + in-app object scope).
// ---------------------------------------------------------------------------

/** Border/status colors shared by every Structure graph and icon. */
export const NODE_STATUS_COLOR: Record<AppNodeStatus, string> = {
  healthy: "var(--success)",
  deploying: "var(--primary)",
  error: "var(--danger)",
  missing: "var(--muted-foreground)",
  catalog: "var(--muted-foreground)",
  unknown: "var(--muted-foreground)",
};
export interface GraphNode {
  id: string;
  label: string;
  sub?: string;
  status?: AppNodeStatus;
  iconDataURL?: string;
}

export interface GraphEdge {
  from: string;
  to: string;
  kind?: "requires" | "suggests" | "owns" | "alternative";
}

export interface PlacedGraphNode extends GraphNode {
  x: number;
  y: number;
}

export interface PlacedGraph {
  nodes: PlacedGraphNode[];
  width: number;
  height: number;
  nodeW: number;
}

export const GRAPH_NODE_H = 52;
const ROW_H = 136;

/** Rough text width (no DOM in the layout): Segoe UI vs monospace metrics. */
const textW = (s: string, size: number, mono = false) => s.length * size * (mono ? 0.6 : 0.53);

/** Truncates text with an ellipsis so it fits maxPx at the given font size. */
export function fitText(s: string, maxPx: number, size: number, mono = false): string {
  if (textW(s, size, mono) <= maxPx) return s;
  let out = s;
  while (out.length > 1 && textW(out + "…", size, mono) > maxPx) out = out.slice(0, -1);
  return out + "…";
}

/**
 * Layered layout: layers by longest path (dependencies below dependents),
 * rows ordered by a barycenter sweep to keep edges from crossing, and the
 * node width sized to the longest label so nothing overflows.
 */
export function layoutGraph(nodes: GraphNode[], edges: GraphEdge[]): PlacedGraph {
  const ids = new Set(nodes.map((n) => n.id));
  const outs = new Map<string, string[]>();
  for (const n of nodes) outs.set(n.id, []);
  for (const e of edges) {
    if (ids.has(e.from) && ids.has(e.to)) outs.get(e.from)!.push(e.to);
  }

  const layer = new Map<string, number>();
  const visiting = new Set<string>();
  const depth = (id: string): number => {
    const known = layer.get(id);
    if (known !== undefined) return known;
    if (visiting.has(id)) return 0; // cycle guard
    visiting.add(id);
    let d = 0;
    for (const dep of outs.get(id) ?? []) d = Math.max(d, depth(dep) + 1);
    visiting.delete(id);
    layer.set(id, d);
    return d;
  };
  for (const n of nodes) depth(n.id);
  // Alternative candidates (a|b) share one layer so they render on the
  // same line of the graph.
  for (const e of edges) {
    if (e.kind !== "alternative") continue;
    const l = Math.max(layer.get(e.from) ?? 0, layer.get(e.to) ?? 0);
    layer.set(e.from, l);
    layer.set(e.to, l);
  }

  const rows = new Map<number, GraphNode[]>();
  for (const n of nodes) {
    const l = layer.get(n.id) ?? 0;
    rows.set(l, [...(rows.get(l) ?? []), n]);
  }
  const maxLayer = Math.max(0, ...[...rows.keys()]);
  for (const row of rows.values()) row.sort((a, b) => a.label.localeCompare(b.label));

  // Barycenter sweeps: order each row by where its neighbours sit.
  const order = new Map<string, number>();
  const reindex = (l: number) => (rows.get(l) ?? []).forEach((n, i) => order.set(n.id, i));
  for (let l = 0; l <= maxLayer; l++) reindex(l);
  const barycenter = (n: GraphNode, lookAtSources: boolean): number => {
    const vals: number[] = [];
    for (const e of edges) {
      if (lookAtSources ? e.to !== n.id : e.from !== n.id) continue;
      const other = lookAtSources ? e.from : e.to;
      const o = order.get(other);
      if (o !== undefined) vals.push(o);
    }
    return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : Number.MAX_SAFE_INTEGER;
  };
  // Pairwise edge crossings for the current ordering (same layer pairs only).
  const countCrossings = (): number => {
    const pos = new Map<string, { row: number; idx: number }>();
    for (const [l, row] of rows) row.forEach((n, i) => pos.set(n.id, { row: l, idx: i }));
    let count = 0;
    for (let i = 0; i < edges.length; i++) {
      const a1 = pos.get(edges[i].from);
      const b1 = pos.get(edges[i].to);
      if (!a1 || !b1 || a1.row === b1.row) continue;
      for (let j = i + 1; j < edges.length; j++) {
        const a2 = pos.get(edges[j].from);
        const b2 = pos.get(edges[j].to);
        if (!a2 || !b2 || a2.row === b2.row) continue;
        if (a1.row === a2.row && b1.row === b2.row && (a1.idx - a2.idx) * (b1.idx - b2.idx) < 0) {
          count++;
        }
      }
    }
    return count;
  };
  const layerKeys = [...rows.keys()].sort((a, b) => a - b);
  const snapshot = () => layerKeys.map((l) => [...(rows.get(l) ?? [])]);
  const restore = (snap: GraphNode[][]) => {
    layerKeys.forEach((l, i) => {
      rows.set(l, [...snap[i]]);
      reindex(l);
    });
  };
  let bestSnap = snapshot();
  let bestCrossings = countCrossings();
  for (let sweep = 0; sweep < 4 && bestCrossings > 0; sweep++) {
    // Down: order each row by the average position of its parents above.
    for (let l = maxLayer - 1; l >= 0; l--) {
      (rows.get(l) ?? []).sort((a, b) => barycenter(a, true) - barycenter(b, true) || a.label.localeCompare(b.label));
      reindex(l);
    }
    // Up: order each row by the average position of its children below.
    for (let l = 1; l <= maxLayer; l++) {
      (rows.get(l) ?? []).sort((a, b) => barycenter(a, false) - barycenter(b, false) || a.label.localeCompare(b.label));
      reindex(l);
    }
    const c = countCrossings();
    if (c < bestCrossings) {
      bestCrossings = c;
      bestSnap = snapshot();
    }
  }
  restore(bestSnap);

  // Keep alternative candidates next to each other inside their row.
  const altPairs = edges.filter((e) => e.kind === "alternative");
  for (const row of rows.values()) {
    for (const pair of altPairs) {
      const from = row.findIndex((n) => n.id === pair.from);
      const to = row.findIndex((n) => n.id === pair.to);
      if (from < 0 || to < 0 || to === from + 1) continue;
      const [candidate] = row.splice(to, 1);
      row.splice(row.findIndex((n) => n.id === pair.from) + 1, 0, candidate);
    }
  }

  const maxLabel = Math.max(...nodes.map((n) => textW(n.label, 13)), 0);
  const maxSub = Math.max(...nodes.map((n) => textW(n.sub ?? "", 10, true)), 0);
  const nodeW = Math.min(360, Math.max(190, Math.ceil(46 + Math.max(maxLabel, maxSub) + 18)));
  const colW = nodeW + 64;
  // Wrap wide layers into several lines: one long strip is unreadable and
  // squashes everything when the graph is scaled to fit its frame.
  const maxCols = Math.max(4, Math.min(10, Math.ceil(2200 / colW)));
  const lineRows = new Map<number, GraphNode[][]>();
  let totalLines = 0;
  for (const [l, row] of rows) {
    const chunks: GraphNode[][] = [];
    for (let i = 0; i < row.length; i += maxCols) chunks.push(row.slice(i, i + maxCols));
    lineRows.set(l, chunks);
    totalLines += chunks.length;
  }
  const widestLine = Math.max(1, ...[...lineRows.values()].flatMap((chunks) => chunks.map((r) => r.length)));
  const width = Math.max(680, widestLine * colW + 120);
  const height = 120 + totalLines * ROW_H;

  const placed: PlacedGraphNode[] = [];
  let slot = 0; // vertical line index counted from the bottom
  for (let l = 0; l <= maxLayer; l++) {
    const chunks = lineRows.get(l) ?? [];
    // The layer's last chunk sits closest to the previous layer.
    for (let k = chunks.length - 1; k >= 0; k--) {
      const row = chunks[k];
      const startX = (width - row.length * colW) / 2 + (colW - nodeW) / 2;
      const y = 50 + slot * ROW_H;
      row.forEach((n, i) => placed.push({ ...n, x: startX + i * colW, y }));
      slot++;
    }
  }
  return { nodes: placed, width, height, nodeW };
}

// ---------------------------------------------------------------------------
// In-app object tree.
// ---------------------------------------------------------------------------

/** One raw object from the release-tree endpoint. */
export interface ObjectItem {
  name: string;
  namespace?: string;
  kind: string;
  group?: string;
  version?: string;
  resource?: string;
  age?: string;
  status?: string;
  raw?: Record<string, unknown>;
}

export interface TreeNode {
  item: ObjectItem;
  uid: string;
  children: TreeNode[];
}

export type ObjectHealth = "healthy" | "progressing" | "failed" | "unknown";

const NEGATIVE_CONDITION = /(fail|error|crash|evicted|backoff|unavailable|notready|not ready|forbidden|degraded)/;
const PROGRESS_CONDITION = /(progress|updating|creating|reconcil|scaling)/;

/**
 * Rewrites a "Type=True|False" condition summary (the backend keeps the last
 * condition) into plain health words. Polarity matters: ClusterPolicy ends
 * with "Error=False" while being Ready=True, so a False negative condition
 * is a pass, not a failure.
 */
function conditionHealth(type: string, on: boolean): string {
  if (NEGATIVE_CONDITION.test(type)) return on ? "error" : "ready";
  if (PROGRESS_CONDITION.test(type)) return on ? "progressing" : "ready";
  return on ? "ready" : "progressing";
}

/** Coarse health of one object from its status text. */
export function objectHealth(item: ObjectItem): ObjectHealth {
  const raw = String(item.status ?? "").toLowerCase();
  // "Ready: 1/2" workload rollup: healthy only when every replica is ready.
  const ready = /^ready: (\d+)\/(\d+)$/.exec(raw);
  if (ready) return Number(ready[1]) >= Number(ready[2]) && Number(ready[2]) > 0 ? "healthy" : "progressing";
  const cond = /^([a-z][a-z ]*?)=(true|false)$/.exec(raw);
  const s = cond ? conditionHealth(cond[1], cond[2] === "true") : raw;
  if (/(fail|error|crash|evicted|backoff|unavailable|notready|not ready|forbidden)/.test(s)) return "failed";
  if (/(pending|progressing|creating|init|terminat|waiting|updating|scaling)/.test(s)) return "progressing";
  if (/(running|ready|active|available|deployed|bound|complete|succeeded|healthy)/.test(s)) return "healthy";
  return "unknown";
}

/** Object health mapped to the graph status palette. */
export function objectNodeStatus(item: ObjectItem): AppNodeStatus {
  switch (objectHealth(item)) {
    case "healthy":
      return "healthy";
    case "progressing":
      return "deploying";
    case "failed":
      return "error";
    default:
      return "unknown";
  }
}

/** Aggregates health over a subtree (worst child wins). */
export function subtreeHealth(node: TreeNode): ObjectHealth {
  const rank: Record<ObjectHealth, number> = { failed: 3, progressing: 2, unknown: 1, healthy: 0 };
  let worst = objectHealth(node.item);
  for (const child of node.children) {
    const h = subtreeHealth(child);
    if (rank[h] > rank[worst]) worst = h;
  }
  return worst;
}

/**
 * Builds the ownership forest from one release's objects: an object nests
 * under the owner named by its ownerReferences UID, everything else is a
 * root. Cycles are cut by only ever attaching to an object seen earlier in
 * the list.
 */
export function buildResourceTree(objects: ObjectItem[]): TreeNode[] {
  const nodes = new Map<string, TreeNode>();
  for (const item of objects) {
    const meta = (item.raw?.metadata ?? {}) as Record<string, unknown>;
    const uid = String(meta.uid ?? `${item.kind}/${item.namespace ?? ""}/${item.name}`);
    if (!nodes.has(uid)) nodes.set(uid, { item, uid, children: [] });
  }
  const roots: TreeNode[] = [];
  for (const node of nodes.values()) {
    const meta = (node.item.raw?.metadata ?? {}) as Record<string, unknown>;
    const refs = Array.isArray(meta.ownerReferences) ? (meta.ownerReferences as Record<string, unknown>[]) : [];
    let parent: TreeNode | undefined;
    for (const ref of refs) {
      const owner = nodes.get(String(ref.uid ?? ""));
      if (owner && owner !== node && !isDescendant(node, owner)) {
        parent = owner;
        break;
      }
    }
    if (parent) parent.children.push(node);
    else roots.push(node);
  }
  const byKindName = (a: TreeNode, b: TreeNode) =>
    `${a.item.kind}/${a.item.name}`.localeCompare(`${b.item.kind}/${b.item.name}`);
  const sortRec = (list: TreeNode[]) => {
    list.sort(byKindName);
    for (const n of list) sortRec(n.children);
  };
  sortRec(roots);
  return roots;
}

function isDescendant(node: TreeNode, maybeAncestor: TreeNode): boolean {
  // Walk up is impossible (no parent links), so guard by checking that the
  // prospective parent doesn't already sit below this node.
  const stack = [...maybeAncestor.children];
  while (stack.length) {
    const cur = stack.pop()!;
    if (cur === node) return true;
    stack.push(...cur.children);
  }
  return false;
}

/** Flattens a tree with depths (for the list view and the graph). */
export function flattenTree(roots: TreeNode[], collapsed: Set<string>): { node: TreeNode; depth: number }[] {
  const out: { node: TreeNode; depth: number }[] = [];
  const walk = (n: TreeNode, depth: number) => {
    out.push({ node: n, depth });
    if (!collapsed.has(n.uid)) n.children.forEach((c) => walk(c, depth + 1));
  };
  roots.forEach((n) => walk(n, 0));
  return out;
}

/** Same-kind siblings above this count collapse into one graph node. */
export const GRAPH_GROUP_MIN = 8;

/** Converts the object tree to graph nodes/edges (parent -> child owns).
 *  Same-kind siblings above GRAPH_GROUP_MIN collapse into one node unless
 *  their group id is in expandedGroups (click to expand in the UI). */
export function treeToGraph(
  roots: TreeNode[],
  expandedGroups?: Set<string>,
): { nodes: GraphNode[]; edges: GraphEdge[] } {
  const nodes: GraphNode[] = [];
  const edges: GraphEdge[] = [];
  const walk = (n: TreeNode) => {
    nodes.push({
      id: n.uid,
      label: n.item.name,
      sub: `${n.item.kind}${n.item.namespace ? " · " + n.item.namespace : ""}`,
      status: objectNodeStatus(n.item),
    });
    const byKind = new Map<string, TreeNode[]>();
    for (const c of n.children) {
      byKind.set(c.item.kind, [...(byKind.get(c.item.kind) ?? []), c]);
    }
    for (const [kind, list] of byKind) {
      const gid = `group:${n.uid}:${kind}`;
      if (list.length >= GRAPH_GROUP_MIN && !expandedGroups?.has(gid)) {
        nodes.push({
          id: gid,
          label: `${kind} ×${list.length}`,
          sub: "grouped · click to expand",
          status: groupStatus(list),
        });
        edges.push({ from: n.uid, to: gid, kind: "owns" });
        continue;
      }
      for (const c of list) {
        edges.push({ from: n.uid, to: c.uid, kind: "owns" });
        walk(c);
      }
    }
  };
  roots.forEach(walk);
  return { nodes, edges };
}

/** Worst status of a grouped set (error > deploying > missing > unknown > healthy). */
function groupStatus(list: TreeNode[]): GraphNode["status"] {
  const rank: Record<string, number> = {
    error: 5,
    deploying: 4,
    missing: 3,
    unknown: 2,
    catalog: 1,
    healthy: 0,
  };
  let worst: GraphNode["status"] = "healthy";
  for (const n of list) {
    const st = objectNodeStatus(n.item);
    if ((rank[st] ?? 0) > (rank[worst ?? "healthy"] ?? 0)) worst = st as GraphNode["status"];
  }
  return worst;
}

/** One resource in a flat object list (install preview or live objects). */
export interface StructureObject {
  kind: string;
  name: string;
  namespace?: string;
  ownerKind?: string;
  ownerName?: string;
  status?: AppNodeStatus;
}

/**
 * Flat objects -> graph nodes/edges, matching owners by kind+name (the
 * install preview has no UIDs). Shared by the install dialog preview and
 * any other flat-object graph.
 */
export function objectsToGraph(objects: StructureObject[]): { nodes: GraphNode[]; edges: GraphEdge[] } {
  const nodeId = (o: StructureObject) => `${o.kind}/${o.namespace ?? ""}/${o.name}`;
  const nodes: GraphNode[] = objects.map((o) => ({
    id: nodeId(o),
    label: o.name,
    sub: `${o.kind}${o.namespace ? " · " + o.namespace : ""}`,
    status: o.status ?? "catalog",
  }));
  const byKindName = new Map<string, string>();
  for (const o of objects) byKindName.set(`${o.kind}/${o.name}`, nodeId(o));
  const edges: GraphEdge[] = [];
  for (const o of objects) {
    if (!o.ownerKind || !o.ownerName) continue;
    const from = byKindName.get(`${o.ownerKind}/${o.ownerName}`);
    if (from && from !== nodeId(o)) edges.push({ from, to: nodeId(o), kind: "owns" });
  }
  return { nodes, edges };
}

/**
 * Wheel delta -> zoom factor for the structure graph. Exponential and
 * normalized across pixel/line/page delta modes, clamped so one event can
 * never jump too far: ~20% per 100px notch, finer for trackpads.
 */
export function wheelZoomFactor(deltaY: number, deltaMode = 0): number {
  const unit = deltaMode === 1 ? 16 : deltaMode === 2 ? 400 : 1;
  return Math.min(1.5, Math.max(0.67, Math.exp(-deltaY * unit * 0.002)));
}
