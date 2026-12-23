import { useCallback, useEffect, useState } from "react";
import type { ClusterBlueprint } from "@/lib/blueprints";
import { Download, Eye, Globe, Search, SearchX, Trash2, X } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { cn } from "@/lib/utils";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import {
  clusterRef,
  getNodeBreakdown,
  statusLabelKey,
  type ClusterJobStatus,
  type ClusterRecord,
} from "@/lib/cluster";
import type { QuickClusterSummary } from "@/lib/monitoring";
import { clusterProvision } from "@/lib/clusterConfig";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { DomainBadge } from "@/components/DomainBadge";
import { openDomain } from "@/lib/navigation";
import { ClusterBadge } from "@/components/ClusterBadge";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { CreateClusterModal } from "./CreateClusterModal";
import { CreateClusterChoiceDialog } from "./CreateClusterChoiceDialog";
import { usePermission, PERMS } from "@/lib/perms";
import { QUERY_KEYS } from "@/lib/queryKeys";
import { ImportClusterModal } from "./ImportClusterModal";
import { OidcConnectModal } from "./OidcConnectModal";
import { KeyRound } from "lucide-react";
import { QuickInspectModal } from "./QuickInspectModal";
import { ClusterDNSSettingsDialog } from "./ClusterDNSSettingsDialog";
import { StatusBadge } from "@/components/StatusBadge";

interface ServerStatus {
  state?: string;
  progress?: number;
}

/**
 * Cluster list view (legacy frontend/js/cluster/list.js parity):
 * 2s polling of /api/clusters + /api/status, status badge from
 * effectiveStatus, kubeconfig download, quick-inspect and domain
 * apps modals, delete with confirm.
 */
export function ClusterList({
  blueprintPrefill,
  onBlueprintConsumed,
}: {
  /** Blueprint chosen in the Blueprints view: opens the create dialog prefilled. */
  blueprintPrefill?: ClusterBlueprint | null;
  /** Called once the prefill has been handed to the create dialog. */
  onBlueprintConsumed?: () => void;
} = {}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [quickInspectRef, setQuickInspectRef] = useState<string | null>(null);
  const [dnsCluster, setDnsCluster] = useState<ClusterRecord | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createChoiceOpen, setCreateChoiceOpen] = useState(false);
  const [createExistingInit, setCreateExistingInit] = useState(false);
  // Blueprint held for the dialog's lifetime: it must survive until the
  // modal applies it, so it is only cleared when the dialog closes.
  const [createBlueprintInit, setCreateBlueprintInit] = useState<ClusterBlueprint | null>(null);
  const closeCreate = useCallback(() => {
    setCreateOpen(false);
    setCreateBlueprintInit(null);
  }, []);
  // A blueprint handed over from the Blueprints view opens the create
  // dialog prefilled (review-first flow).
  useEffect(() => {
    if (!blueprintPrefill) return;
    setCreateBlueprintInit(blueprintPrefill);
    setCreateOpen(true);
    onBlueprintConsumed?.();
  }, [blueprintPrefill, onBlueprintConsumed]);
  const closeImport = useCallback(() => setImportOpen(false), []);
  const [importOpen, setImportOpen] = useState(false);
  const [oidcOpen, setOidcOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<string>("all");
  const [domainFilter, setDomainFilter] = useState<string>("all");


  const clustersQuery = useQuery<ClusterRecord[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<ClusterRecord[]>("/api/clusters"),
    refetchInterval: 2000,
  });
  const statusQuery = useQuery<ServerStatus>({
    queryKey: ["server-status"],
    queryFn: () => api.get<ServerStatus>("/api/status"),
    refetchInterval: 2000,
  });

  const clusters = clustersQuery.data ?? [];

  // Search + status/domain filtering over the polled list. Status
  // uses the computed effectiveStatus (displayed badge value).
  const effectiveStatusOf = (c: ClusterRecord) => c.effectiveStatus || c.status || "";
  const statusOptions = (() => {
    const counts = new Map<string, number>();
    for (const c of clusters) {
      const s = effectiveStatusOf(c);
      if (s) counts.set(s, (counts.get(s) ?? 0) + 1);
    }
    return [...counts.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  })();
  const domainOptions = [
    ...new Set(clusters.map((c) => (c.domain || "").trim()).filter(Boolean)),
  ].sort();
  const activeStatus =
    statusFilter !== "all" && statusOptions.some(([s]) => s === statusFilter)
      ? statusFilter
      : "all";
  const activeDomain =
    domainFilter !== "all" && domainOptions.includes(domainFilter)
      ? domainFilter
      : "all";
  const filtered = clusters.filter((c) => {
    if (activeStatus !== "all" && effectiveStatusOf(c) !== activeStatus) return false;
    if (activeDomain !== "all" && (c.domain || "") !== activeDomain) return false;
    const q = search.trim().toLowerCase();
    if (q) {
      const hay = `${c.name} ${c.id ?? ""} ${c.domain ?? ""} ${c.platform ?? ""}`.toLowerCase();
      if (!q.split(/\s+/).every((term) => hay.includes(term))) return false;
    }
    return true;
  });
  const tableSort = useTableSort<"name" | "domain" | "nodes" | "vip" | "status">("name");
  const sorted = sortRows(filtered, tableSort.sortDir, (c) => {
    switch (tableSort.sortKey) {
      case "domain":
        return c.domain ?? "";
      case "nodes":
        return getNodeBreakdown(c).total;
      case "vip":
        return clusterProvision(c.config).ControlVIP || "";
      case "status":
        return c.effectiveStatus || c.status || "";
      default:
        return c.name ?? "";
    }
  });
  const filtersActive =
    search.trim() !== "" || activeStatus !== "all" || activeDomain !== "all";
  const clearFilters = () => {
    setSearch("");
    setStatusFilter("all");
    setDomainFilter("all");
  };
  const jobStatus = statusQuery.data;
  const stateLabel = (() => {
    const state = (jobStatus?.state || "idle").toLowerCase();
    if (state === "running")
      return t("cluster.running.percent", { percent: jobStatus?.progress ?? 0 });
    if (state === "completed") return t("cluster.completed");
    if (state === "failed") return t("cluster.failed");
    return t("cluster.idle");
  })();

  const canCreate = usePermission(PERMS.clustersCreate);
  const canDeleteCluster = usePermission(PERMS.clustersDelete);
  const canClusterSettings = usePermission(PERMS.clustersSettings);
  const deleteMutation = useMutation({
    mutationFn: async (ref: string) =>
      api.del(`/api/clusters/${encodeURIComponent(ref)}`),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["clusters"] });
    },
    onError: (err) => {
      toast.error(err instanceof ApiError ? err.body || t("apps.delete") : t("apps.delete"));
    },
  });

  const askDelete = (c: ClusterRecord) => {
    const ref = clusterRef(c);
    const isExternal = c.platform === "external";
    setConfirm({
      title: isExternal ? t("cluster.remove.external.cluster") : t("cluster.destroy.cluster"),
      message: isExternal
        ? t("cluster.remove.from.harbormaster.your.external.cluster.name", { name: c.name })
        : t("cluster.destroy.all.vms.and.unregister.cluster.name", { name: c.name }),
      confirmText: isExternal ? t("cluster.remove") : t("cluster.destroy.cluster"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteMutation.mutateAsync(ref);
        toast.success(
          isExternal
            ? t("cluster.removed.external.cluster.name", { name: c.name })
            : t("cluster.destroying.cluster.name", { name: c.name }),
          { duration: isExternal ? undefined : 4000 },
        );
      },
    });
  };

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <h1 className="text-lg font-semibold">{t("ui.cluster.list")}</h1>
        <StatusBadge status={jobStatus?.state} label={stateLabel} />
        {canCreate ? (
          <div className="ml-auto flex gap-2">
            <Button variant="outline" onClick={() => setOidcOpen(true)}>
              <KeyRound className="mr-1 h-4 w-4" />
              {t("cluster.connect.oidc")}
            </Button>
            <Button variant="outline" onClick={() => setImportOpen(true)}>
              {t("common.add.cluster")}
            </Button>
            <Button data-tutorial="create-cluster" onClick={() => setCreateChoiceOpen(true)} disabled={clustersQuery.isPending}>
              {t("common.create.cluster")}
            </Button>
          </div>
        ) : null}
      </div>

      <Card>
        <CardHeader className="gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <div>
              <div className="flex items-center gap-2">
                <CardTitle>{t("common.registered.clusters")}</CardTitle>
                <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-semibold text-muted-foreground">
                  {filtersActive ? `${filtered.length}/${clusters.length}` : clusters.length}
                </span>
              </div>
            </div>
            <div className="ml-auto flex flex-wrap items-center gap-2">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={t("cluster.search.placeholder")}
                  aria-label={t("cluster.search.placeholder")}
                  className="h-9 w-64 max-w-full pl-8 pr-8"
                />
                {search ? (
                  <button
                    type="button"
                    aria-label={t("cluster.search.clear.filters")}
                    title={t("cluster.search.clear.filters")}
                    onClick={() => setSearch("")}
                    className="absolute right-1.5 top-1/2 inline-flex h-6 w-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-[color-mix(in_oklch,var(--foreground)_10%,transparent)] hover:text-foreground"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                ) : null}
              </div>
              {domainOptions.length > 0 ? (
                <Select
                  value={activeDomain}
                  items={[
                    { value: "all", label: t("cluster.filter.all.domains") },
                    ...domainOptions.map((d) => ({ value: d, label: d })),
                  ]}
                  onValueChange={(v) => setDomainFilter(v ?? "all")}
                >
                  <SelectTrigger className="h-9 w-44" aria-label={t("common.domain")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{t("cluster.filter.all.domains")}</SelectItem>
                    {domainOptions.map((d) => (
                      <SelectItem key={d} value={d}>
                        {d}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : null}
            </div>
          </div>
          {statusOptions.length > 1 ? (
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                onClick={() => setStatusFilter("all")}
                className={cn(
                  "cursor-pointer rounded-full border px-2.5 py-1 text-xs font-medium transition-colors",
                  activeStatus === "all"
                    ? "border-primary bg-primary text-primary-foreground"
                    : "bg-card hover:border-primary/50 hover:bg-accent",
                )}
              >
                {t("cluster.filter.all.statuses")}{" "}
                <span className="opacity-70">({clusters.length})</span>
              </button>
              {statusOptions.map(([s, count]) => (
                <button
                  key={s}
                  type="button"
                  onClick={() => setStatusFilter(activeStatus === s ? "all" : s)}
                  className={cn(
                    "cursor-pointer rounded-full border px-2.5 py-1 text-xs font-medium transition-colors",
                    activeStatus === s
                      ? "border-primary bg-primary text-primary-foreground"
                      : "bg-card hover:border-primary/50 hover:bg-accent",
                  )}
                >
                  {t(statusLabelKey(s) || s)}{" "}
                  <span className="opacity-70">({count})</span>
                </button>
              ))}
              {filtersActive ? (
                <Button variant="ghost" size="sm" className="h-7 gap-1" onClick={clearFilters}>
                  <X className="h-3.5 w-3.5" />
                  {t("cluster.search.clear.filters")}
                </Button>
              ) : null}
            </div>
          ) : null}
        </CardHeader>
        <CardContent>
          {clustersQuery.isPending ? (
            <p className="py-4 text-sm text-muted-foreground">…</p>
          ) : clusters.length === 0 ? (
            <p className="py-4 text-sm text-muted-foreground">
              No clusters registered in HarborMaster yet. Click{" "}
              <strong>{t("common.create.cluster")}</strong> to register a new cluster.
            </p>
          ) : filtered.length === 0 ? (
            <div className="flex flex-col items-center gap-3 py-10 text-center">
              <SearchX className="h-8 w-8 text-muted-foreground" />
              <p className="text-sm text-muted-foreground">
                {t("cluster.search.no.matches")}
              </p>
              <Button variant="outline" size="sm" onClick={clearFilters}>
                <X className="mr-1 h-3.5 w-3.5" />
                {t("cluster.search.clear.filters")}
              </Button>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>
                    <SortHeader label={t("common.cluster.name")} sortKey="name" activeKey={tableSort.sortKey} dir={tableSort.sortDir} onSort={tableSort.toggleSort} />
                  </TableHead>
                  <TableHead>
                    <SortHeader label={t("common.domain")} sortKey="domain" activeKey={tableSort.sortKey} dir={tableSort.sortDir} onSort={tableSort.toggleSort} />
                  </TableHead>
                  <TableHead>
                    <SortHeader label={t("common.nodes")} sortKey="nodes" activeKey={tableSort.sortKey} dir={tableSort.sortDir} onSort={tableSort.toggleSort} />
                  </TableHead>
                  <TableHead>{t("common.pods")}</TableHead>
                  <TableHead>
                    <SortHeader label="Control VIP" sortKey="vip" activeKey={tableSort.sortKey} dir={tableSort.sortDir} onSort={tableSort.toggleSort} />
                  </TableHead>
                  <TableHead>
                    <SortHeader label={t("update.status")} sortKey="status" activeKey={tableSort.sortKey} dir={tableSort.sortDir} onSort={tableSort.toggleSort} />
                  </TableHead>
                  <TableHead className="text-right">{t("update.actions")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {sorted.map((c) => {
                  const ref = clusterRef(c);
                  const { total, breakdown } = getNodeBreakdown(c);
                  const displayStatus = c.effectiveStatus || c.status;
                  return (
                    <TableRow key={ref}>
                      <TableCell>
                        <div className="flex flex-wrap items-center gap-2">
                          <ClusterBadge cluster={c.name} href={`/cluster?name=${encodeURIComponent(ref)}`} />
                          {c.id ? (
                            <span
                              className="font-mono text-xs text-muted-foreground"
                              title={c.id}
                            >
                              · {c.id.slice(0, 8)}
                            </span>
                          ) : null}
                          {c.platform && c.platform !== "external" ? (
                            <span className="rounded-full border px-1.5 py-px text-[10px] font-medium text-muted-foreground">
                              {c.platform}
                            </span>
                          ) : null}
                          {c.kubeconfig ? (
                            <Button
                              variant="secondary"
                              size="sm"
                              className="h-6 gap-1 px-2 text-xs"
                              onClick={() => {
                                window.location.href = `/api/kubeconfig/${encodeURIComponent(ref)}`;
                              }}
                            >
                              <Download className="h-3 w-3" />
                              Kubeconfig
                            </Button>
                          ) : null}
                        </div>
                      </TableCell>
                      <TableCell>
                        {c.domain ? (
                          <DomainBadge
                            domain={c.domain}
                            onClick={() => openDomain(c.domain)}
                          />
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </TableCell>
                      <TableCell>
                        <div>
                          <span>{total}</span>{" "}
                          <span className="text-muted-foreground">({breakdown})</span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <ClusterPodsCell clusterRef={ref} enabled={Boolean(c.kubeconfig)} />
                      </TableCell>
                      <TableCell>
                        <span className="tabular-nums">
                          {clusterProvision(c.config).ControlVIP || "—"}
                        </span>
                      </TableCell>
                      <TableCell>
                        <StatusBadge status={displayStatus} />
                      </TableCell>
                      <TableCell>
                        <div className="flex justify-end gap-2">
                          {canClusterSettings ? (
                            <Button
                              variant="outline"
                              size="sm"
                              className="gap-1"
                              onClick={() => setDnsCluster(c)}
                            >
                              <Globe className="h-3.5 w-3.5" />
                              {t("cluster.dns.button")}
                            </Button>
                          ) : null}
                          <Button
                            variant="outline"
                            size="sm"
                            className="gap-1"
                            onClick={() => setQuickInspectRef(ref)}
                          >
                            <Eye className="h-3.5 w-3.5" />
                            {t("cluster.inspect")}
                          </Button>
                          {canDeleteCluster ? (
                            <Button
                              variant="destructive"
                              size="sm"
                              className="gap-1"
                              onClick={() => askDelete(c)}
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                              {t("apps.delete")}
                            </Button>
                          ) : null}
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
      <QuickInspectModal
        clusterRef={quickInspectRef}
        onClose={() => setQuickInspectRef(null)}
      />
      <ClusterDNSSettingsDialog cluster={dnsCluster} onClose={() => setDnsCluster(null)} />
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
      <CreateClusterChoiceDialog
        open={createChoiceOpen}
        onClose={() => setCreateChoiceOpen(false)}
        onPick={(existing) => {
          setCreateExistingInit(existing);
          setCreateOpen(true);
        }}
      />
      <CreateClusterModal
        open={createOpen}
        onClose={closeCreate}
        initialExistingMode={createExistingInit}
        initialBlueprint={createBlueprintInit}
      />
      <ImportClusterModal open={importOpen} onClose={closeImport} />
      <OidcConnectModal open={oidcOpen} onClose={() => setOidcOpen(false)} />
    </main>
  );
}

// Re-exported for the detail page's shared status polling shape.
export type { ClusterJobStatus, ClusterRecord };

/** Pods utilization (running / kubelet capacity) from the quick summary. */
function ClusterPodsCell({ clusterRef, enabled }: { clusterRef: string; enabled: boolean }) {
  const query = useQuery<QuickClusterSummary>({
    // Same cache key as the Monitoring view so the probe is shared.
    queryKey: QUERY_KEYS.monitoringQuick(clusterRef),
    queryFn: () =>
      api.get<QuickClusterSummary>(`/api/clusters/${encodeURIComponent(clusterRef)}/quick`),
    enabled,
    staleTime: 60_000,
    retry: false,
  });
  const m = query.data?.metrics;
  if (!enabled || !m?.source) {
    return <span className="text-xs text-muted-foreground">n/a</span>;
  }
  return (
    <span className="tabular-nums">
      {m.runningPods ?? 0}
      <span className="text-xs text-muted-foreground"> / {m.podCapacity ?? 0}</span>
    </span>
  );
}
