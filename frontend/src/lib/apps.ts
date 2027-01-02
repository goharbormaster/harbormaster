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
  type?: string; // "text" | "password" | "number" | "select" | "credential"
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
  /** Remote Helm chart coordinates (helm apps). */
  helmRepoName?: string;
  helmRepoURL?: string;
  helmChart?: string;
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

/** Where a catalog app comes from (matches the bundles view source filter). */
export type AppSourceKind = "builtin" | "repository" | "uploaded";

export function appSourceKind(app: CatalogApp): AppSourceKind {
  if (app.builtIn) return "builtin";
  if (String(app.source || "").startsWith("repo:")) return "repository";
  return "uploaded";
}

export interface InstalledRelease {
  name: string;
  namespace: string;
  chart: string;
  appVersion?: string;
  status?: string;
  url?: string;
  /** Every access URL of the release (all ingress hosts, root path only). */
  urls?: string[];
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

/**
 * Catalog ids of apps of one runtime type ("csi", "gpu") that are installed on
 * a cluster, matched from Helm releases (release name or chart) and manifest
 * groups (appId) by catalog id or name. Used to fill the cluster header tiles
 * and the settings pickers when the app was installed after creation.
 */
export function installedAppIdsByType(
  releases: { name?: string; chart?: string }[],
  manifestAppIds: string[],
  catalog: CatalogApp[],
  type: string,
): string[] {
  const keys = new Set<string>();
  const add = (v: string | undefined) => {
    const k = String(v ?? "").trim().toLowerCase();
    if (k) keys.add(k);
  };
  for (const r of releases ?? []) {
    add(r.name);
    // "nvidia-gpu-operator-26.7.3" -> "nvidia-gpu-operator"
    add(String(r.chart ?? "").trim().toLowerCase().replace(/-\d+(\.\d+)*.*$/, ""));
  }
  for (const id of manifestAppIds ?? []) add(id);
  const wanted = String(type ?? "").trim().toLowerCase();
  const out: string[] = [];
  for (const a of catalog ?? []) {
    if (String(a.type ?? "").trim().toLowerCase() !== wanted) continue;
    if (!keys.has(String(a.id ?? "").toLowerCase()) && !keys.has(String(a.name ?? "").toLowerCase())) continue;
    out.push(a.id);
  }
  return out;
}

/** Display names of {@link installedAppIdsByType} results. */
export function installedAppNamesByType(
  releases: { name?: string; chart?: string }[],
  manifestAppIds: string[],
  catalog: CatalogApp[],
  type: string,
): string[] {
  const byId = appsById(catalog);
  return installedAppIdsByType(releases, manifestAppIds, catalog, type).map(
    (id) => byId.get(id)?.name || id,
  );
}

/**
 * Fills app specs with the catalog's declared field defaults and default
 * values YAML (entries that already carry them are untouched).
 */
export function seedAppSpecs<
  T extends { appId: string; fields?: Record<string, string>; valuesYaml?: string },
>(specs: T[], catalog: CatalogApp[]): T[] {
  const byId = appsById(catalog);
  let changed = false;
  const out = specs.map((spec) => {
    const app = byId.get(spec.appId);
    if (!app) return spec;
    let next = spec;
    if (!spec.fields || Object.keys(spec.fields).length === 0) {
      const fields: Record<string, string> = {};
      for (const f of app.fields ?? []) fields[f.key] = f.default ?? "";
      if (Object.keys(fields).length) {
        next = { ...next, fields };
        changed = true;
      }
    }
    if (!spec.valuesYaml && app.defaultValues) {
      next = { ...next, valuesYaml: app.defaultValues };
      changed = true;
    }
    return next;
  });
  return changed ? out : specs;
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

/** One manifest/kustomize app instance (grouped labeled objects). */
export interface ManifestGroup {
  appId: string;
  release: string;
  namespace: string;
  objects: ManifestObject[];
}

/** App install payload shared by the install dialog and the bundle wizard. */
export interface InstallForm {
  namespace: string;
  release: string;
  /** Pinned Helm chart version ("" = latest). */
  version: string;
  valuesYaml: string;
  force: boolean;
  /** Values for the app's declared schema fields (.Fields.*). */
  fields: Record<string, string>;
  /** Chosen app per multi-alternative requires entry, keyed by
   *  alternatives joined with "|" (e.g. "longhorn|openebs"). */
  requiresChoice: Record<string, string>;
}

/** GET /api/apps/{id}/versions response (newest first, [] + error on failure). */
export interface AppChartVersions {
  appId: string;
  chart?: string;
  repoUrl?: string;
  versions: string[];
  latest?: string;
  error?: string;
}

/**
 * Chart-version combobox options: "latest" first (value "", index 0), then
 * every other published version newest first (the API list is sorted, the
 * latest is dropped from it to avoid a duplicate entry).
 */
export function chartVersionOptions(data?: AppChartVersions): { value: string; version: string; latest: boolean }[] {
  const versions = data?.versions ?? [];
  const latest = data?.latest ?? versions[0] ?? "";
  return [
    { value: "", version: latest, latest: true },
    ...versions.filter((v) => v !== latest).map((v) => ({ value: v, version: v, latest: false })),
  ];
}
