import { useAuth } from "@/auth/AuthProvider";
import type { MeResponse } from "@/lib/api";

/**
 * Permission constants mirroring internal/auth (enforced by the
 * backend on every route; these drive UI visibility only — nav
 * pills, views, and action buttons the user cannot use are
 * hidden instead of rendering into 403 errors).
 */
export const PERMS = {
  clustersRead: "clusters:read",
  blueprintsRead: "blueprints:read",
  blueprintsWrite: "blueprints:write",
  clustersCreate: "clusters:create",
  clustersDeploy: "clusters:deploy",
  clustersDelete: "clusters:delete",
  clustersSettings: "clusters:settings",
  clustersPower: "clusters:power",
  clustersKubeconfig: "clusters:kubeconfig",
  nodesManage: "nodes:manage",
  domainsRead: "domains:read",
  domainsWrite: "domains:write",
  networksRead: "networks:read",
  networksWrite: "networks:write",
  baremetalRead: "baremetal:read",
  baremetalWrite: "baremetal:write",
  resourcesRead: "resources:read",
  resourcesWrite: "resources:write",
  appsRead: "apps:read",
  appsInstall: "apps:install",
  appsUninstall: "apps:uninstall",
  appsCatalog: "apps:catalog",
  drydocksRead: "drydocks:read",
  drydocksManage: "drydocks:manage",
  barrelmenRead: "barrelmen:read",
  barrelmenWrite: "barrelmen:write",
  barrelmenManage: "barrelmen:manage",
  barrelmenClusterRead: "barrelmen:cluster:read",
  barrelmenClusterWrite: "barrelmen:cluster:write",
  barrelmenDomainRead: "barrelmen:domain:read",
  barrelmenDomainWrite: "barrelmen:domain:write",
  jobsRead: "jobs:read",
  jobsCancel: "jobs:cancel",
  settingsRead: "settings:read",
  settingsWrite: "settings:write",
  usersRead: "users:read",
  usersWrite: "users:write",
  quartermasterRead: "quartermaster:read",
  quartermasterWrite: "quartermaster:write",
  quartermasterUse: "quartermaster:use",
  serverShutdown: "server:shutdown",
  apiAccess: "api:access",
} as const;

/**
 * Visibility check: auth-disabled dev mode (no authenticated
 * identity) sees everything, matching the backend's
 * unauthenticated-loopback behavior.
 */
export function hasPermission(
  me: MeResponse | null | undefined,
  perm: string,
): boolean {
  if (!me?.authenticated) return true;
  const perms = me.permissions || [];
  if (perms.includes("*") || perms.includes(perm)) return true;
  // Barrelmen scope implication, mirroring internal/auth HasPermission:
  // the global barrelmen permissions cover every scope, a scoped
  // write covers its scoped read, and any scoped barrelmen grant
  // covers the barrelman catalog read (barrelmen:read).
  if (perms.includes(PERMS.barrelmenWrite)) {
    return (
      perm === PERMS.barrelmenClusterRead ||
      perm === PERMS.barrelmenClusterWrite ||
      perm === PERMS.barrelmenDomainRead ||
      perm === PERMS.barrelmenDomainWrite
    );
  }
  if (perms.includes(PERMS.barrelmenRead)) {
    return perm === PERMS.barrelmenClusterRead || perm === PERMS.barrelmenDomainRead;
  }
  if (perms.includes(PERMS.barrelmenClusterWrite)) {
    return perm === PERMS.barrelmenClusterRead || perm === PERMS.barrelmenRead;
  }
  if (perms.includes(PERMS.barrelmenDomainWrite)) {
    return perm === PERMS.barrelmenDomainRead || perm === PERMS.barrelmenRead;
  }
  if (perms.includes(PERMS.barrelmenClusterRead) || perms.includes(PERMS.barrelmenDomainRead)) {
    return perm === PERMS.barrelmenRead;
  }
  return false;
}

/** Current user's permission check (re-renders on identity change). */
export function usePermission(perm: string): boolean {
  const { me } = useAuth();
  return hasPermission(me, perm);
}

/** Current user's permission set as a predicate (for list filtering). */
export function usePermissions(): (perm: string) => boolean {
  const { me } = useAuth();
  return (perm: string) => hasPermission(me, perm);
}
