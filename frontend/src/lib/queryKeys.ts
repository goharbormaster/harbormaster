/**
 * React Query key roots shared across views. One key must always mean
 * one data shape everywhere (a mismatched duplicate once blanked a view),
 * so shared keys live here instead of as string literals per file.
 */
export const QUERY_KEYS = {
  clusters: ["clusters"] as const,
  settings: ["settings"] as const,
  quartermasters: ["quartermasters"] as const,
  apps: ["apps"] as const,
  drydocks: ["drydocks"] as const,
  barrelmen: ["barrelmen"] as const,
  dnsZones: ["dns-zones"] as const,
  dnsRecords: ["dns-records"] as const,
  networkPools: ["network-pools"] as const,
  clusterApps: (ref: string) => ["cluster-apps", ref] as const,
  clusterManifestApps: (ref: string) => ["cluster-manifest-apps", ref] as const,
  clusterStatus: (ref: string) => ["cluster-status", ref] as const,
  monitoringQuick: (id: string) => ["monitoring-quick", id] as const,
  dnsZone: (domain: string) => ["dns-zone", domain] as const,
  appValues: (ref: string, ns: string, release: string) => ["app-values", ref, ns, release] as const,
};
