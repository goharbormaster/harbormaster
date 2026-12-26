import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Globe, Network, Package, Settings, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Stat } from "@/components/Stat";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { ScopedBarrelmenSection } from "@/features/barrelmen/ScopedBarrelmenSection";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { appReleaseBadgeStatus, statusLabelKey } from "@/lib/cluster";
import { ACCENT_BADGE, MUTED_BADGE } from "@/lib/styles";
import { StatusBadge } from "@/components/StatusBadge";
import { ClusterBadge } from "@/components/ClusterBadge";
import { LinkBadge } from "@/components/LinkBadge";
import { openCluster } from "@/lib/navigation";

export interface DomainDetailZone {
  domain: string;
  kind: "forward" | "reverse";
  serial: number;
  primaryNs?: string;
  ptrEnabled?: boolean;
  clusters: number;
  manualRecords: number;
  generatedRecords: number;
}

export interface DomainNetwork {
  id: string;
  name: string;
  cidr: string;
  gateway?: string;
  vlan?: number;
  global: boolean;
}

export interface DomainCluster {
  id: string;
  name: string;
  status: string;
  platform: string;
  kubernetesVersion?: string;
  nodeCount: number;
  nodes?: string[];
  domain: string;
}

export interface DomainApp {
  clusterId: string;
  clusterName: string;
  kind: string;
  name: string;
  namespace: string;
  chart?: string;
  chartVersion?: string;
  appVersion?: string;
  status?: string;
  url?: string;
}

export interface DomainUser {
  username: string;
  subject?: string;
  provider?: string;
  groups?: string[];
  jobs: number;
  lastActiveAt?: string;
}

export interface DomainDetailData {
  domain: string;
  description?: string;
  managed: boolean;
  clusters: DomainCluster[];
  apps: DomainApp[];
  users: DomainUser[];
  networks?: DomainNetwork[];
  dnsZones?: DomainDetailZone[];
  assignedUsers?: string[];
  members?: string[];
  groups?: string[];
  localGroups?: string[];
  errors?: { clusterId: string; clusterName: string; error: string }[];
}

export interface DomainSettingsTarget {
  domain: string;
  description?: string;
  users?: string[];
  groups?: string[];
  localGroups?: string[];
  managed: boolean;
}

/** yyyy-mm-dd hh:mm local time (or the raw value when unparsable). */
export function formatTime(iso: string | undefined): string {
  if (!iso) return "\u2014";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

/**
 * One domain's inspection page: header with its pools and forward/PTR
 * zones, clusters, installed apps, members, mapped groups, barrelman
 * scope and operating users. Owns its detail query; the page keeps the
 * settings/delete dialogs and passes them in as callbacks.
 */
export function DomainDetail({
  domain,
  onBack,
  onNavigate,
  onOpenSettings,
  onDelete,
  deleting,
  canWrite,
  canWriteDomainBarrelmen,
  canReadDomainBarrelmen,
  directoryUsers,
}: {
  domain: string;
  onBack: () => void;
  onNavigate: (view: string, params?: Record<string, string>) => void;
  onOpenSettings: (target: DomainSettingsTarget) => void;
  onDelete: (domain: string) => void;
  deleting: boolean;
  canWrite: boolean;
  canWriteDomainBarrelmen: boolean;
  canReadDomainBarrelmen: boolean;
  directoryUsers: { id: string; username: string; groups?: string[] }[];
}) {
  const { t } = useT();
  const networkSort = useTableSort<"name" | "cidr" | "gateway" | "vlan" | "scope">("name");
  const zoneSort = useTableSort<"domain" | "serial" | "primaryNs" | "clusters" | "manualRecords">("domain");
  const ptrSort = useTableSort<"domain" | "serial" | "generatedRecords" | "manualRecords">("domain");
  const detailQuery = useQuery<DomainDetailData>({
    queryKey: ["domain", domain],
    queryFn: () => api.get<DomainDetailData>(`/api/domains/${encodeURIComponent(domain)}`),
  });
    const detail = detailQuery.data;
    const forwardZones = (detail?.dnsZones ?? []).filter((z) => z.kind !== "reverse");
    const ptrZones = (detail?.dnsZones ?? []).filter((z) => z.kind === "reverse");
    return (
      <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
        <div className="mb-4 rounded-xl border bg-card p-4">
          <div className="flex flex-wrap items-center gap-3">
            <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
              <Globe className="h-6 w-6" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="truncate text-lg font-semibold">{domain}</h1>
                {detail?.managed ? (
                  <span className={ACCENT_BADGE}>{t("domains.managed")}</span>
                ) : (
                  <span className={MUTED_BADGE}>{t("domains.derived")}</span>
                )}
              </div>
              {detail?.description ? (
                <p className="mt-1 line-clamp-2 text-sm text-muted-foreground">{detail.description}</p>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" className="gap-1" onClick={() => onBack()}>
                <ArrowLeft className="h-4 w-4" />
                {t("domains.back")}
              </Button>
              {canWrite && detail?.managed ? (
                <Button
                  variant="outline"
                  size="sm"
                  className="gap-1"
                  onClick={() =>
                    onOpenSettings({
                      domain: detail.domain,
                      description: detail.description,
                      users: detail.assignedUsers,
                      groups: detail.groups,
                      localGroups: detail.localGroups,
                      managed: detail.managed,
                    })
                  }
                >
                  <Settings className="h-4 w-4" />
                  {t("domains.settings.button")}
                </Button>
              ) : null}
              {canWrite && detail?.managed && detail.clusters.length === 0 ? (
                <Button
                  variant="destructive"
                  size="sm"
                  className="gap-1"
                  disabled={deleting}
                  onClick={() => onDelete(detail.domain)}
                >
                  <Trash2 className="h-4 w-4" />
                  {t("domains.delete")}
                </Button>
              ) : null}
            </div>
          </div>
          <dl className="mt-3 grid grid-cols-2 gap-3 border-t pt-3 sm:grid-cols-3 lg:grid-cols-5">
            <Stat label={t("domains.clusters")} value={String(detail?.clusters.length ?? 0)} />
            <Stat
              label={t("domains.nodes")}
              value={String((detail?.clusters ?? []).reduce((sum, c) => sum + c.nodeCount, 0))}
            />
            <Stat label={t("networks.tab.pools")} value={String(detail?.networks?.length ?? 0)} />
            <Stat label={t("domains.dns.zones")} value={String(forwardZones.length)} />
            <Stat label={t("domains.dns.ptr.zones")} value={String(ptrZones.length)} />
          </dl>
        </div>

          {detailQuery.isPending ? (
            <p className="text-sm text-muted-foreground">…</p>
          ) : detailQuery.isError ? (
            <p className="text-sm text-destructive">
              {detailQuery.error instanceof Error ? detailQuery.error.message : ""}
            </p>
          ) : detail ? (
            <div className="grid gap-6">
              {detail.errors && detail.errors.length > 0 ? (
                <section className="rounded-lg border border-[var(--danger)] p-4">
                  <h2 className="mb-2 text-sm font-semibold text-[var(--danger)]">
                    {t("domains.inspection.errors")}
                  </h2>
                  <ul className="grid gap-1 text-sm">
                    {detail.errors.map((e, i) => (
                      <li key={i}>
                        <span className="font-medium">{e.clusterName}</span>:{" "}
                        <span className="break-words text-muted-foreground">{e.error}</span>
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.clusters")} ({detail.clusters.length})
                </h2>
                <div className="grid gap-3">
                  {detail.clusters.map((c) => {
                    const key = statusLabelKey(c.status);
                    return (
                      <div key={c.id} className="rounded-md border p-3">
                        <div className="flex flex-wrap items-center gap-2">
                          <ClusterBadge cluster={c.name} href={`/cluster?name=${encodeURIComponent(c.id)}`} />
                          <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold">
                            {key ? t(key) : c.status}
                          </span>
                          <span className="text-xs text-muted-foreground">{c.platform}</span>
                          {c.kubernetesVersion ? (
                            <span className="text-xs text-muted-foreground">{c.kubernetesVersion}</span>
                          ) : null}
                          <span className="text-xs text-muted-foreground">
                            {t("domains.nodes")}: {c.nodeCount}
                          </span>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </section>

              {canReadDomainBarrelmen ? (
                <section>
                  <h2 className="mb-1 text-base font-semibold">
                    {t("barrelmen.domainScopeTitle")}
                  </h2>
                  <p className="mb-3 text-xs text-muted-foreground">
                    {t("barrelmen.domainScopeHint")}
                  </p>
                  <ScopedBarrelmenSection
                    key={`domain:${detail.domain}`}
                    getPath={`/api/domains/${encodeURIComponent(detail.domain)}/barrelmen`}
                    putPath={`/api/domains/${encodeURIComponent(detail.domain)}/barrelmen`}
                    testPathBase={`/api/domains/${encodeURIComponent(detail.domain)}/barrelmen`}
                    canWrite={canWriteDomainBarrelmen}
                  />
                </section>
              ) : null}

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.installed.apps")} ({detail.apps.length})
                </h2>
                {detail.apps.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.apps")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t("domains.cluster")}</TableHead>
                          <TableHead>{t("domains.app")}</TableHead>
                          <TableHead>{t("domains.kind")}</TableHead>
                          <TableHead>{t("domains.namespace")}</TableHead>
                          <TableHead>{t("domains.chart")}</TableHead>
                          <TableHead>{t("domains.version")}</TableHead>
                          <TableHead>{t("domains.status")}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {detail.apps.map((app, i) => (
                          <TableRow key={i} className="border-b last:border-0">
                            <TableCell>
                              <ClusterBadge
                                cluster={app.clusterName}
                                href={`/cluster?name=${encodeURIComponent(app.clusterId)}`}
                              />
                            </TableCell>
                            <TableCell>
                              {app.url ? (
                                <LinkBadge icon={Package} label={app.name} href={app.url} external />
                              ) : (
                                <span className={MUTED_BADGE}>{app.name}</span>
                              )}
                            </TableCell>
                            <TableCell>{app.kind}</TableCell>
                            <TableCell>
                              {app.namespace ? (
                                <button
                                  type="button"
                                  className="rounded-full bg-muted px-2 py-0.5 font-mono text-[11px] transition-colors hover:bg-accent"
                                  onClick={() => openCluster(app.clusterId, app.namespace)}
                                >
                                  {app.namespace}
                                </button>
                              ) : (
                                "—"
                              )}
                            </TableCell>
                            <TableCell>{app.chart || "—"}</TableCell>
                            <TableCell>
                              {app.chartVersion || app.appVersion || "—"}
                            </TableCell>
                            <TableCell>
                              <StatusBadge status={appReleaseBadgeStatus(app.status)} label={app.status} />
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </section>

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.networks")} ({detail.networks?.length ?? 0})
                </h2>
                {!detail.networks || detail.networks.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.networks")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow className="hover:bg-transparent">
                          <TableHead>
                            <SortHeader label={t("networks.pool.name")} sortKey="name" activeKey={networkSort.sortKey} dir={networkSort.sortDir} onSort={networkSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("networks.pool.cidr")} sortKey="cidr" activeKey={networkSort.sortKey} dir={networkSort.sortDir} onSort={networkSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.gateway")} sortKey="gateway" activeKey={networkSort.sortKey} dir={networkSort.sortDir} onSort={networkSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("networks.pool.vlan")} sortKey="vlan" activeKey={networkSort.sortKey} dir={networkSort.sortDir} onSort={networkSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.scope")} sortKey="scope" activeKey={networkSort.sortKey} dir={networkSort.sortDir} onSort={networkSort.toggleSort} />
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {sortRows(detail.networks, networkSort.sortDir, (n) => {
                          switch (networkSort.sortKey) {
                            case "cidr": return n.cidr;
                            case "gateway": return n.gateway ?? "";
                            case "vlan": return n.vlan ?? 0;
                            case "scope": return n.global ? 0 : 1;
                            default: return n.name;
                          }
                        }).map((n) => (
                          <TableRow
                            key={n.id}
                            className="cursor-pointer border-b last:border-0 hover:bg-muted/40"
                            onClick={() => onNavigate("networks", { tab: "pools" })}
                          >
                            <TableCell className="font-medium">
                              <span className="flex items-center gap-2">
                                <Network className="h-4 w-4 text-muted-foreground" />
                                {n.name}
                              </span>
                            </TableCell>
                            <TableCell>
                              <span className="rounded-full bg-muted px-2 py-0.5 font-mono text-[11px]">
                                {n.cidr}
                              </span>
                            </TableCell>
                            <TableCell>{n.gateway || "—"}</TableCell>
                            <TableCell>{n.vlan ?? "—"}</TableCell>
                            <TableCell>
                              {n.global ? t("domains.global") : t("domains.scoped")}
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </section>

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.dns.zones")} ({forwardZones.length})
                </h2>
                {forwardZones.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.dns.zones")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow className="hover:bg-transparent">
                          <TableHead>
                            <SortHeader label={t("domains.dns.zone")} sortKey="domain" activeKey={zoneSort.sortKey} dir={zoneSort.sortDir} onSort={zoneSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.dns.serial")} sortKey="serial" activeKey={zoneSort.sortKey} dir={zoneSort.sortDir} onSort={zoneSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.dns.primary.ns")} sortKey="primaryNs" activeKey={zoneSort.sortKey} dir={zoneSort.sortDir} onSort={zoneSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.clusters")} sortKey="clusters" activeKey={zoneSort.sortKey} dir={zoneSort.sortDir} onSort={zoneSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.dns.manual.records")} sortKey="manualRecords" activeKey={zoneSort.sortKey} dir={zoneSort.sortDir} onSort={zoneSort.toggleSort} />
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {sortRows(forwardZones, zoneSort.sortDir, (z) => {
                          switch (zoneSort.sortKey) {
                            case "serial": return z.serial;
                            case "primaryNs": return z.primaryNs ?? "";
                            case "clusters": return z.clusters;
                            case "manualRecords": return z.manualRecords;
                            default: return z.domain;
                          }
                        }).map((z) => (
                          <TableRow
                            key={z.domain}
                            className="cursor-pointer border-b last:border-0 hover:bg-muted/40"
                            onClick={() => onNavigate("networks", { tab: "dns", zone: z.domain })}
                          >
                            <TableCell className="font-medium">{z.domain}</TableCell>
                            <TableCell className="font-mono">{z.serial}</TableCell>
                            <TableCell>{z.primaryNs || "—"}</TableCell>
                            <TableCell>{z.clusters}</TableCell>
                            <TableCell>{z.manualRecords}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </section>

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.dns.ptr.zones")} ({ptrZones.length})
                </h2>
                {ptrZones.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.dns.ptr.zones")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow className="hover:bg-transparent">
                          <TableHead>
                            <SortHeader label={t("domains.dns.zone")} sortKey="domain" activeKey={ptrSort.sortKey} dir={ptrSort.sortDir} onSort={ptrSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.dns.serial")} sortKey="serial" activeKey={ptrSort.sortKey} dir={ptrSort.sortDir} onSort={ptrSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.dns.generated.records")} sortKey="generatedRecords" activeKey={ptrSort.sortKey} dir={ptrSort.sortDir} onSort={ptrSort.toggleSort} />
                          </TableHead>
                          <TableHead>
                            <SortHeader label={t("domains.dns.manual.records")} sortKey="manualRecords" activeKey={ptrSort.sortKey} dir={ptrSort.sortDir} onSort={ptrSort.toggleSort} />
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {sortRows(ptrZones, ptrSort.sortDir, (z) => {
                          switch (ptrSort.sortKey) {
                            case "serial": return z.serial;
                            case "generatedRecords": return z.generatedRecords;
                            case "manualRecords": return z.manualRecords;
                            default: return z.domain;
                          }
                        }).map((z) => (
                          <TableRow
                            key={z.domain}
                            className="cursor-pointer border-b last:border-0 hover:bg-muted/40"
                            onClick={() => onNavigate("networks", { tab: "dns", zone: z.domain })}
                          >
                            <TableCell className="font-medium">{z.domain}</TableCell>
                            <TableCell className="font-mono">{z.serial}</TableCell>
                            <TableCell>{z.generatedRecords}</TableCell>
                            <TableCell>{z.manualRecords}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </section>

              {detail.members && detail.members.length > 0 ? (
                <section className="mb-6">
                  <h2 className="mb-2 text-base font-semibold">
                    {t("domains.members")} ({detail.members.length})
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    {detail.members.map((id) => (
                      <span
                        key={id}
                        title={id}
                        className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-xs font-medium"
                      >
                        {directoryUsers.find((u) => u.id === id)?.username ?? id.slice(0, 8)}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}

              {detail.groups && detail.groups.length > 0 ? (
                <section className="mb-6">
                  <h2 className="mb-2 text-base font-semibold">
                    {t("domains.mapped.groups")} ({detail.groups.length})
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    {detail.groups.map((g) => (
                      <span
                        key={g}
                        className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 font-mono text-xs"
                      >
                        {g}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}

              {detail.localGroups && detail.localGroups.length > 0 ? (
                <section className="mb-6">
                  <h2 className="mb-2 text-base font-semibold">
                    {t("domains.local.groups.label")} ({detail.localGroups.length})
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    {detail.localGroups.map((g) => (
                      <span
                        key={g}
                        className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-xs font-medium"
                      >
                        {g}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.operating.users")} ({detail.users.length})
                </h2>
                {detail.users.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.users")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t("jobs.username")}</TableHead>
                          <TableHead>{t("jobs.provider")}</TableHead>
                          <TableHead>{t("jobs.groups")}</TableHead>
                          <TableHead>{t("domains.jobs")}</TableHead>
                          <TableHead>{t("domains.last.active")}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {detail.users.map((u) => (
                          <TableRow key={u.subject || u.username} className="border-b last:border-0">
                            <TableCell className="font-medium">{u.username}</TableCell>
                            <TableCell>{u.provider || "—"}</TableCell>
                            <TableCell>
                              {u.groups && u.groups.length > 0 ? u.groups.join(", ") : "—"}
                            </TableCell>
                            <TableCell>{u.jobs}</TableCell>
                            <TableCell>{formatTime(u.lastActiveAt)}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </section>
            </div>
          ) : null}
      </main>
    );
}
