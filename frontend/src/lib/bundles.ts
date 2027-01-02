import { requirementGroups, type CatalogApp } from "@/lib/apps";
import type { GraphEdge, GraphNode } from "@/lib/structure";

/** Types mirroring GET /api/bundles (internal/model AppBundle). */

export interface BundleApp {
  id: string;
  order: number;
}

export interface AppBundle {
  id: string;
  name: string;
  version?: string;
  description?: string;
  /** Lucide icon name (kebab-case) for the card tile; see bundleIcons. */
  icon?: string;
  extends?: string[];
  apps: BundleApp[];
  readme?: string;
  /** Set at load time: builtin | uploaded. */
  source?: string;
}

/** First alternative of an "a|b" bundle entry present in the catalog. */
export function firstCatalogAlternative(id: string, has: (id: string) => boolean): string {
  const parts = id.split("|").map((p) => p.trim()).filter(Boolean);
  return parts.find((p) => has(p)) ?? parts[0] ?? id;
}

/**
 * Graph of a bundle: one node per resolvable app (alternatives resolved to
 * the first catalog app) and a requires edge between apps of the bundle
 * that depend on each other - the same relationship the Structure tab
 * draws for installed apps.
 */
export function bundleGraph(
  bundle: AppBundle,
  byId: Map<string, CatalogApp>,
): { nodes: GraphNode[]; edges: GraphEdge[] } {
  // Alternative groups ("a|b") become several nodes - the choice is made at
  // install time, so the preview shows every candidate.
  const ids: string[] = [];
  const alternativePairs: [string, string][] = [];
  const add = (id: string) => {
    if (!ids.includes(id)) ids.push(id);
  };
  for (const app of bundle.apps) {
    const parts = app.id.split("|").map((x) => x.trim()).filter(Boolean);
    for (const part of parts) add(part);
    // Candidates are alternatives of each other: one "or" edge per pair.
    for (let i = 1; i < parts.length; i++) {
      alternativePairs.push([parts[i - 1], parts[i]]);
    }
  }
  const present = new Set(ids);
  const nodes: GraphNode[] = ids.map((id) => {
    const app = byId.get(id);
    return {
      id,
      label: app?.name ?? id,
      sub: app?.category ?? id,
      status: "catalog",
      iconDataURL: app?.iconDataURL,
    };
  });
  const edges: GraphEdge[] = [];
  const seen = new Set<string>();
  for (const [a, b] of alternativePairs) {
    edges.push({ from: a, to: b, kind: "alternative" });
  }
  for (const entry of bundle.apps) {
    const entryIDs = entry.id
      .split("|")
      .map((x) => x.trim())
      .filter((id) => byId.has(id));
    for (const id of entryIDs) {
      const app = byId.get(id);
      if (!app) continue;
      for (const group of requirementGroups(app)) {
        for (const alt of group) {
          if (!present.has(alt) || alt === id) continue;
          const key = `${alt}->${id}`;
          if (seen.has(key)) continue;
          seen.add(key);
          edges.push({ from: alt, to: id, kind: "requires" });
        }
      }
    }
  }
  return { nodes, edges };
}
