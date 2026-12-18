/**
 * App catalog + cluster app types (mirroring legacy catalog_store /
 * requirements shapes) and requirement-group helpers.
 */

/** One typed configuration field declared by a catalog app (oidc providers). */
export interface AppFieldSchema {
  key: string;
  label: string;
  labels?: Record<string, string>;
  description?: string;
  type?: string; // "text" | "password" | "number" | "select"
  placeholder?: string;
  default?: string;
  required?: boolean;
  options?: string[];
}

export interface CatalogApp {
  id: string;
  name: string;
  description?: string;
  category?: string;
  type?: string;
  version?: string;
  iconDataURL?: string;
  builtIn?: boolean;
  /** "repo:<name>" for apps synced from a configured repository. */
  source?: string;
  requires?: string[];
  suggests?: string[];
  defaultNamespace?: string;
  defaultValues?: string;
  readme?: string;
  /** Typed config fields (oidc provider definitions). */
  fields?: AppFieldSchema[];
  [key: string]: unknown;
}

/**
 * Apps managed at provisioning time rather than installed per
 * cluster (cni/lb components and oidc provider definitions).
 * They never appear in per-cluster install lists.
 */
export function isProvisioningManagedApp(app: CatalogApp): boolean {
  const type = String(app?.type || "").trim().toLowerCase();
  if (type === "cni" || type === "lb" || type === "oidc" || type === "cri") return true;
  return String(app?.category || "").trim().toLowerCase() === "cni";
}

export interface InstalledRelease {
  name: string;
  namespace: string;
  chart: string;
  appVersion?: string;
  status?: string;
  url?: string;
}

export interface ManifestObject {
  appId: string;
  release: string;
  namespace?: string;
  kind: string;
  url?: string;
  [key: string]: unknown;
}

export interface AppJobStatus {
  id?: string;
  state?: string;
  action?: string;
  appId?: string;
  stage?: string;
  error?: string;
  logs?: string[];
}

/** Hard requirements split into any-of groups ("a|b" = alternatives). */
export function requirementGroups(app: CatalogApp): string[][] {
  const raw = Array.isArray(app?.requires) ? app.requires : [];
  return raw
    .map((entry) => String(entry).split("|").map((s) => s.trim()).filter(Boolean))
    .filter((group) => group.length > 0);
}

export function suggestedApps(app: CatalogApp): string[] {
  const raw = Array.isArray(app?.suggests) ? app.suggests : [];
  return raw.map((id) => String(id).trim()).filter(Boolean);
}

export function hasRequirements(app: CatalogApp): boolean {
  return requirementGroups(app).length > 0 || suggestedApps(app).length > 0;
}

export function appsById(apps: CatalogApp[]): Map<string, CatalogApp> {
  return new Map((Array.isArray(apps) ? apps : []).map((a) => [a.id, a]));
}

/** Multi-term AND search over the app's searchable fields (legacy appMatchesSearch). */
export function appMatchesSearch(app: CatalogApp, query: string): boolean {
  const terms = String(query || "").trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!terms.length) return true;
  const haystacks = [app.id, app.name, app.description, app.category, app.type, app.version].map(
    (v) => String(v || "").toLowerCase(),
  );
  return terms.every((term) => haystacks.some((h) => h.includes(term)));
}
