import { useEffect, useState } from "react";
import { ArrowLeft, Download, Eye, Globe, Network, Pencil, Plus, RefreshCw, Router, Server, Trash2 } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { UnderlineTabs } from "@/components/UnderlineTabs";
import { Field } from "@/components/Field";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { Stat } from "@/components/Stat";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { usePermission, PERMS } from "@/lib/perms";
import { splitList } from "@/lib/utils";
import { MUTED_BADGE } from "@/lib/styles";
import {
  DNS_RECORD_TYPES,
  REVERSE_RECORD_TYPES,
  downloadText,
  isReverseZone,
  type DNSOverview,
  type DNSRecord,
  type DNSZone,
  type DNSZoneDetail,
  type DNSEntry,
  type NetworkPool,
  type PoolUsage,
} from "@/lib/networks";
import { errText } from "@/lib/errors";

/** Standard card badge: a muted pill sized to its content. */
function Pill({ children }: { children: React.ReactNode }) {
  return <span className={`inline-flex w-fit items-center gap-1 ${MUTED_BADGE}`}>{children}</span>;
}

/**
 * Networks view: the underlay address pools (Anchorage) and the DNS zones
 * (per domain) with their records, exports and reverse-zone generator.
 */
export function NetworksView() {
  const { t } = useT();
  const canWrite = usePermission(PERMS.networksWrite);
  // Deep links from the Domains view: ?tab=dns&zone=<domain>.
  const params = new URLSearchParams(window.location.search);
  const [tab, setTab] = useState<"pools" | "dns">(params.get("tab") === "dns" ? "dns" : "pools");
  const [zone, setZone] = useState<string | null>(params.get("zone"));
  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("networks.title")}</h1>
      </div>
      <p className="mb-4 text-sm text-muted-foreground">{t("networks.subtitle")}</p>
      <UnderlineTabs
        ariaLabel={t("networks.title")}
        value={tab}
        onChange={setTab}
        options={[
          { value: "pools", label: t("networks.tab.pools") },
          { value: "dns", label: t("networks.tab.dns") },
        ]}
      />
      {tab === "pools" ? (
        <PoolsPanel canWrite={canWrite} />
      ) : (
        <DNSPanel canWrite={canWrite} selected={zone} onSelect={setZone} />
      )}
    </main>
  );
}

// --- pools ---

function PoolsPanel({ canWrite }: { canWrite: boolean }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [editor, setEditor] = useState<{ pool: NetworkPool | null } | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [search, setSearch] = useState("");
  const [selectedPool, setSelectedPool] = useState<string | null>(null);
  const poolsQuery = useQuery<NetworkPool[]>({
    queryKey: ["network-pools"],
    queryFn: () => api.get<NetworkPool[]>("/api/networks"),
  });
  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.del(`/api/networks/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("networks.pool.deleted"));
      void queryClient.invalidateQueries({ queryKey: ["network-pools"] });
    },
    onError: (err) => toast.error(errText(err)),
  });
  const pools = poolsQuery.data ?? [];
  const q = search.trim().toLowerCase();
  const visiblePools = pools.filter(
    (pool) =>
      !q ||
      [
        pool.name,
        pool.domain ?? "",
        pool.cidr,
        pool.gateway ?? "",
        String(pool.vlan ?? ""),
        ...(pool.excluded ?? []),
        ...(pool.dns ?? []),
      ]
        .join(" ")
        .toLowerCase()
        .includes(q),
  );
  if (selectedPool) {
    const pool = pools.find((p) => p.id === selectedPool);
    if (pool) {
      return (
        <section className="mt-4 grid gap-3">
          <PoolDetail
            pool={pool}
            canWrite={canWrite}
            onBack={() => setSelectedPool(null)}
            onEdit={() => setEditor({ pool })}
          />
          {editor ? <PoolDialog pool={editor.pool} onClose={() => setEditor(null)} /> : null}
          <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
        </section>
      );
    }
  }
  return (
    <section className="mt-4 grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">
          {t("networks.tab.pools")} ({pools.length})
        </h2>
        {canWrite ? (
          <Button onClick={() => setEditor({ pool: null })}>
            <Plus className="mr-1 h-4 w-4" />
            {t("networks.pool.add")}
          </Button>
        ) : null}
      </div>
      <p className="text-sm text-muted-foreground">{t("networks.pools.hint")}</p>
      <div className="max-w-md">
        <Input
          type="search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={t("networks.pools.search")}
          aria-label={t("networks.pools.search")}
        />
      </div>
      {poolsQuery.isPending ? (
        <p className="text-sm text-muted-foreground">…</p>
      ) : poolsQuery.isError ? (
        <p className="text-sm text-destructive">{errText(poolsQuery.error)}</p>
      ) : pools.length === 0 ? (
        <div className="grid justify-items-center gap-3 rounded-xl border border-dashed px-4 py-10 text-center">
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-accent">
            <Network className="h-5 w-5 text-muted-foreground" />
          </span>
          <p className="max-w-md text-sm text-muted-foreground">{t("networks.pools.empty")}</p>
        </div>
      ) : visiblePools.length === 0 ? (
        <p className="rounded-xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
          {t("networks.noResults")}
        </p>
      ) : (
        <div className="hm-stagger grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {visiblePools.map((pool) => (
            <PoolCard
              key={pool.id}
              pool={pool}
              canWrite={canWrite}
              onOpen={() => setSelectedPool(pool.id)}
              onEdit={() => setEditor({ pool })}
              onDelete={() =>
                setConfirm({
                  title: t("networks.pool.delete"),
                  message: t("networks.pool.delete.confirm", { name: pool.name }),
                  confirmText: t("networks.pool.delete"),
                  variant: "danger",
                  onConfirm: () => {
                    setConfirm(null);
                    deleteMutation.mutate(pool.id);
                  },
                })
              }
            />
          ))}
        </div>
      )}
      {editor ? (
        <PoolDialog pool={editor.pool} onClose={() => setEditor(null)} />
      ) : null}
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </section>
  );
}

function PoolCard({
  pool,
  canWrite,
  onOpen,
  onEdit,
  onDelete,
}: {
  pool: NetworkPool;
  canWrite: boolean;
  onOpen: () => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const { t } = useT();
  const usageQuery = useQuery<PoolUsage>({
    queryKey: ["network-pool-usage", pool.id],
    queryFn: () => api.get<PoolUsage>(`/api/networks/${encodeURIComponent(pool.id)}/usage`),
  });
  const usage = usageQuery.data;
  const count = (n: number | undefined) => {
    if (n === undefined) return "…";
    if (n < 0) return "∞";
    return String(n);
  };
  return (
    <div className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4">
      <div>
        <div className="mb-2.5 flex items-center gap-3">
          <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
            <Network className="h-6 w-6" />
          </span>
          <div className="min-w-0">
            <div className="truncate text-base font-bold">{pool.name}</div>
            <div className="mt-1 flex flex-wrap gap-1.5">
              <Pill>
                <Network className="h-3 w-3" />
                {pool.cidr}
              </Pill>
              {pool.gateway ? (
                <Pill>
                  <Router className="h-3 w-3" />
                  {pool.gateway}
                </Pill>
              ) : null}
              {pool.vlan ? <Pill>VLAN {pool.vlan}</Pill> : null}
            </div>
          </div>
        </div>
        <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-3">
          <Stat label={t("networks.pool.capacity")} value={count(usage?.capacity)} />
          <Stat label={t("networks.pool.used")} value={count(usage?.used)} />
          <Stat label={t("networks.pool.free")} value={count(usage?.free)} />
          <Stat label={t("networks.pool.next")} value={usage?.next || "—"} />
        </dl>
        {pool.excluded && pool.excluded.length > 0 ? (
          <p className="mt-2 text-xs text-muted-foreground">
            {t("networks.pool.excluded")}: {pool.excluded.join(", ")}
          </p>
        ) : null}
      </div>
      <div className="flex items-center justify-between gap-2 border-t pt-2.5">
        <span className="text-xs text-muted-foreground" />
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" className="gap-1" onClick={onOpen}>
            <Eye className="h-3.5 w-3.5" />
            {t("networks.pool.open")}
          </Button>
          {canWrite ? (
            <Button size="sm" variant="outline" onClick={onEdit}>
              <Pencil className="mr-1 h-3.5 w-3.5" />
              {t("networks.pool.edit")}
            </Button>
          ) : null}
          {canWrite ? (
            <Button
              size="sm"
              variant="destructive"
              className="ml-auto"
              onClick={onDelete}
            >
              <Trash2 className="mr-1 h-3.5 w-3.5" />
              {t("networks.pool.delete")}
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  );
}

/** Pool detail view: capacity summary plus the addresses in use, sortable. */
function PoolDetail({
  pool,
  canWrite,
  onBack,
  onEdit,
}: {
  pool: NetworkPool;
  canWrite: boolean;
  onBack: () => void;
  onEdit: () => void;
}) {
  const { t } = useT();
  const sort = useTableSort<"address" | "cluster" | "purpose">("address");
  const usageQuery = useQuery<PoolUsage>({
    queryKey: ["network-pool-usage", pool.id],
    queryFn: () => api.get<PoolUsage>(`/api/networks/${encodeURIComponent(pool.id)}/usage`),
  });
  const usage = usageQuery.data;
  const rows = sortRows(usage?.usedBy ?? [], sort.sortDir, (u) => {
    switch (sort.sortKey) {
      case "cluster":
        return u.cluster;
      case "purpose":
        return u.purpose;
      default:
        return u.address;
    }
  });
  const count = (n: number | undefined) => (n === undefined ? "…" : n < 0 ? "∞" : String(n));
  return (
    <section className="mt-4 grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" className="gap-1" onClick={onBack}>
          <ArrowLeft className="h-4 w-4" />
          {t("networks.pool.back")}
        </Button>
        <Network className="h-5 w-5" />
        <h1 className="text-lg font-semibold">{pool.name}</h1>
        <Badge variant="secondary" className="gap-1 font-mono text-xs font-normal">
          <Network className="h-3 w-3" />
          {pool.cidr}
        </Badge>
        {pool.gateway ? (
          <Badge variant="secondary" className="gap-1 font-mono text-xs font-normal">
            <Router className="h-3 w-3" />
            {pool.gateway}
          </Badge>
        ) : null}
        {canWrite ? (
          <Button size="sm" variant="outline" className="ml-auto gap-1" onClick={onEdit}>
            <Pencil className="h-3.5 w-3.5" />
            {t("networks.pool.edit")}
          </Button>
        ) : null}
      </div>
      <div className="flex flex-wrap gap-1.5">
        <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
          {pool.domain || t("networks.pool.global")}
        </span>
        {pool.vlan ? (
          <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
            VLAN {pool.vlan}
          </span>
        ) : null}
        {pool.excluded && pool.excluded.length > 0 ? (
          <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
            {t("networks.pool.excluded")}: {pool.excluded.join(", ")}
          </span>
        ) : null}
      </div>
      <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <Stat label={t("networks.pool.capacity")} value={count(usage?.capacity)} />
        <Stat label={t("networks.pool.used")} value={count(usage?.used)} />
        <Stat label={t("networks.pool.free")} value={count(usage?.free)} />
        <Stat label={t("networks.pool.next")} value={usage?.next || "—"} />
      </dl>
      <div className="rounded-lg border">
        <div className="border-b px-4 py-2">
          <h2 className="text-sm font-semibold">{t("networks.pool.addresses")}</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b bg-muted/50 text-xs">
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.pool.address")} sortKey="address" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.pool.cluster")} sortKey="cluster" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.pool.purpose")} sortKey="purpose" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} />
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((u, i) => (
                <tr key={`${u.address}-${u.cluster}-${i}`} className="border-b last:border-0">
                  <td className="px-3 py-2 font-mono">{u.address}</td>
                  <td className="px-3 py-2">{u.cluster}</td>
                  <td className="px-3 py-2">{u.purpose}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {rows.length === 0 ? (
            <p className="px-3 py-3 text-sm text-muted-foreground">
              {usageQuery.isPending ? t("common.loading") : t("networks.pool.inspect.empty")}
            </p>
          ) : null}
        </div>
      </div>
    </section>
  );
}

function PoolDialog({ pool, onClose }: { pool: NetworkPool | null; onClose: () => void }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const editing = pool !== null;
  const [form, setForm] = useState(() => ({
    name: pool?.name ?? "",
    domain: pool?.domain ?? "",
    cidr: pool?.cidr ?? "",
    gateway: pool?.gateway ?? "",
    vlan: pool?.vlan ? String(pool.vlan) : "",
    range: pool?.range ?? "",
    excluded: (pool?.excluded ?? []).join(", "),
    dns: (pool?.dns ?? []).join(", "),
  }));
  const set = (key: keyof typeof form, value: string) =>
    setForm((prev) => ({ ...prev, [key]: value }));
  const saveMutation = useMutation({
    mutationFn: async () => {
      const payload = {
        name: form.name.trim(),
        domain: form.domain.trim(),
        cidr: form.cidr.trim(),
        gateway: form.gateway.trim(),
        vlan: Number(form.vlan) || 0,
        range: form.range.trim(),
        excluded: splitList(form.excluded),
        dns: splitList(form.dns),
        labels: pool?.labels,
      };
      if (editing) return api.put(`/api/networks/${encodeURIComponent(pool.id)}`, payload);
      return api.post("/api/networks", payload);
    },
    onSuccess: () => {
      toast.success(editing ? t("networks.pool.saved") : t("networks.pool.created"));
      void queryClient.invalidateQueries({ queryKey: ["network-pools"] });
      onClose();
    },
    onError: (err) => toast.error(errText(err)),
  });
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{editing ? t("networks.pool.edit") : t("networks.pool.add")}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t("networks.pool.name")}>
            <Input value={form.name} onChange={(e) => set("name", e.target.value)} autoFocus />
          </Field>
          <Field label={t("networks.pool.domain")}>
            <Input
              value={form.domain}
              placeholder={t("networks.pool.global.placeholder")}
              onChange={(e) => set("domain", e.target.value)}
            />
          </Field>
          <Field label={t("networks.pool.cidr")}>
            <Input
              value={form.cidr}
              placeholder="10.0.0.0/24"
              onChange={(e) => set("cidr", e.target.value)}
            />
          </Field>
          <Field label={t("networks.pool.gateway")}>
            <Input
              value={form.gateway}
              placeholder="10.0.0.1"
              onChange={(e) => set("gateway", e.target.value)}
            />
          </Field>
          <Field label={t("networks.pool.vlan")}>
            <Input
              value={form.vlan}
              inputMode="numeric"
              placeholder="0"
              onChange={(e) => set("vlan", e.target.value)}
            />
          </Field>
          <Field label={t("networks.pool.range")}>
            <Input
              value={form.range}
              placeholder={t("networks.pool.range.placeholder")}
              onChange={(e) => set("range", e.target.value)}
            />
          </Field>
          <Field label={t("networks.pool.excluded")}>
            <Input
              value={form.excluded}
              placeholder="10.0.0.5, 10.0.0.6"
              onChange={(e) => set("excluded", e.target.value)}
            />
          </Field>
          <Field label={t("networks.pool.dns")}>
            <Input
              value={form.dns}
              placeholder="10.0.0.53"
              onChange={(e) => set("dns", e.target.value)}
            />
          </Field>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={saveMutation.isPending} onClick={() => saveMutation.mutate()}>
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

// --- DNS ---

function DNSPanel({
  canWrite,
  selected,
  onSelect,
}: {
  canWrite: boolean;
  selected: string | null;
  onSelect: (domain: string | null) => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [createOpen, setCreateOpen] = useState(false);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [search, setSearch] = useState("");
  const overviewQuery = useQuery<DNSOverview>({
    queryKey: ["dns-zones"],
    queryFn: () => api.get<DNSOverview>("/api/dns/zones"),
  });
  const deleteZone = useMutation({
    mutationFn: (domain: string) => api.del(`/api/dns/zones/${encodeURIComponent(domain)}`),
    onSuccess: (_data, domain) => {
      toast.success(t("networks.dns.zone.deleted", { name: domain }));
      void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
    },
    onError: (err) => toast.error(errText(err)),
  });
  const overview = overviewQuery.data;
  const q = search.trim().toLowerCase();
  const visibleZones = (overview?.zones ?? []).filter(
    (zone) =>
      !q || [zone.domain, zone.primaryNs ?? ""].join(" ").toLowerCase().includes(q),
  );
  if (selected) {
    return (
      <ZoneDetail
        domain={selected}
        canWrite={canWrite}
        onBack={() => onSelect(null)}
      />
    );
  }
  return (
    <section className="mt-4 grid gap-4">
      {overviewQuery.isError ? (
        <p className="text-sm text-destructive">{errText(overviewQuery.error)}</p>
      ) : null}
      <DNSServerBanner overview={overview} />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">
          {t("networks.dns.zones")} ({overview?.zones.length ?? 0})
        </h2>
        {canWrite ? (
          <Button onClick={() => setCreateOpen(true)}>
            <Plus className="mr-1 h-4 w-4" />
            {t("networks.dns.zone.add")}
          </Button>
        ) : null}
      </div>
      <p className="text-sm text-muted-foreground">{t("networks.dns.hint")}</p>
      <div className="max-w-md">
        <Input
          type="search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={t("networks.dns.search")}
          aria-label={t("networks.dns.search")}
        />
      </div>
      {overviewQuery.isPending ? (
        <p className="text-sm text-muted-foreground">…</p>
      ) : overview && overview.zones.length === 0 ? (
        <div className="grid justify-items-center gap-3 rounded-xl border border-dashed px-4 py-10 text-center">
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-accent">
            <Globe className="h-5 w-5 text-muted-foreground" />
          </span>
          <p className="max-w-md text-sm text-muted-foreground">{t("networks.dns.zones.empty")}</p>
        </div>
      ) : visibleZones.length === 0 ? (
        <p className="rounded-xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
          {t("networks.noResults")}
        </p>
      ) : (
        <div className="hm-stagger grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {visibleZones.map((zone) => (
            <div key={zone.domain} className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4">
              <div>
                <div className="mb-2.5 flex items-center gap-3">
                  <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
                    <Globe className="h-6 w-6" />
                  </span>
                  <div className="min-w-0">
                    <div className="truncate text-base font-bold">{zone.domain}</div>
                    <div className="mt-1 flex flex-wrap gap-1.5">
                      <Pill>
                        {zone.kind === "reverse" ? t("networks.dns.zone.type.ptr") : t("networks.dns.zone.type.forward")}
                      </Pill>
                      {zone.ptrEnabled ? <Pill>PTR</Pill> : null}
                    </div>
                  </div>
                </div>
                <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-3">
                  {zone.kind === "reverse" ? (
                    <>
                      <Stat label={t("domains.dns.generated.records")} value={String(zone.generatedRecords)} />
                      <Stat label={t("domains.dns.manual.records")} value={String(zone.manualRecords)} />
                    </>
                  ) : (
                    <>
                      <Stat label={t("domains.clusters")} value={String(zone.clusters)} />
                      <Stat label={t("domains.dns.manual.records")} value={String(zone.manualRecords)} />
                    </>
                  )}
                </dl>
              </div>
              <div className="flex items-center justify-between gap-2 border-t pt-2.5">
                <span className="text-xs text-muted-foreground" />
                <div className="flex flex-wrap items-center gap-2">
                  <Button size="sm" onClick={() => onSelect(zone.domain)}>
                    <Eye className="mr-1 h-3.5 w-3.5" />
                    {t("networks.dns.open")}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                      void downloadText(
                        `/api/dns/zones/${encodeURIComponent(zone.domain)}/export`,
                        `${zone.domain}.zone`,
                      ).catch((err) => toast.error(errText(err)))
                    }
                  >
                    <Download className="mr-1 h-3.5 w-3.5" />
                    {t("networks.dns.export")}
                  </Button>
                  {canWrite && zone.stored !== false ? (
                    <Button
                      size="sm"
                      variant="destructive"
                      className="ml-auto"
                      onClick={() =>
                        setConfirm({
                          title: t("networks.dns.zone.delete"),
                          message: t("networks.dns.zone.delete.confirm", { name: zone.domain }),
                          confirmText: t("networks.dns.zone.delete"),
                          variant: "danger",
                          onConfirm: () => {
                            setConfirm(null);
                            deleteZone.mutate(zone.domain);
                          },
                        })
                      }
                    >
                      <Trash2 className="mr-1 h-3.5 w-3.5" />
                      {t("networks.dns.zone.delete")}
                    </Button>
                  ) : null}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
      {createOpen ? <CreateZoneDialog onClose={() => setCreateOpen(false)} /> : null}
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </section>
  );
}

function DNSServerBanner({ overview }: { overview?: DNSOverview }) {
  const { t } = useT();
  if (!overview) return null;
  if (overview.serverRunning) {
    return (
      <div className="flex items-start gap-2 rounded-lg border border-[var(--warn)]/40 p-3 text-sm">
        <Server className="mt-0.5 h-4 w-4" />
        <div>
          <p className="font-medium">{t("networks.dns.server.running", { addr: overview.serverAddr ?? "" })}</p>
          <p className="text-xs text-muted-foreground">{t("networks.dns.server.running.hint")}</p>
          {overview.ingressRunning ? (
            <p className="text-xs text-muted-foreground">
              {t("networks.dns.ingress.running", { addr: overview.ingressAddr ?? "" })}
            </p>
          ) : null}
        </div>
      </div>
    );
  }
  return (
    <div className="flex items-start gap-2 rounded-lg border border-[var(--warn)]/40 p-3 text-sm">
      <Server className="mt-0.5 h-4 w-4" />
      <div className="grid gap-1">
        <p className="font-medium">{t("networks.dns.server.off")}</p>
        <p className="text-xs text-muted-foreground">{t("networks.dns.server.off.hint")}</p>
        <code className="rounded bg-muted px-2 py-1 text-xs">harbormaster serve --dns-addr :53</code>
        <code className="rounded bg-muted px-2 py-1 text-xs">HARBORMASTER_DNS_ADDR=:53</code>
      </div>
    </div>
  );
}

function CreateZoneDialog({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [domain, setDomain] = useState("");
  const createMutation = useMutation({
    mutationFn: () => api.post("/api/dns/zones", { domain: domain.trim() }),
    onSuccess: () => {
      toast.success(t("networks.dns.zone.created", { name: domain.trim() }));
      void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
      onClose();
    },
    onError: (err) => toast.error(errText(err)),
  });
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t("networks.dns.zone.add")}</DialogTitle>
        </DialogHeader>
        <Field label={t("networks.dns.zone.domain")}>
          <Input
            value={domain}
            placeholder="prod.example.com"
            autoFocus
            onChange={(e) => setDomain(e.target.value)}
          />
        </Field>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={!domain.trim() || createMutation.isPending} onClick={() => createMutation.mutate()}>
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function entryValue(e: DNSEntry, zone: DNSZone): string {
  switch (e.type) {
    case "SOA":
      return `${zone.primaryNs ?? ""} · serial ${zone.serial}`;
    case "MX":
      return `${e.priority ?? 0} ${e.value}`;
    case "SRV":
      return `${e.priority ?? 0} ${e.weight ?? 0} ${e.port ?? 0} ${e.value}`;
    case "CAA":
      return `${e.flags ?? 0} ${e.tag ?? ""} "${e.value}"`;
    default:
      return e.value;
  }
}

function SourceBadge({ source }: { source: string }) {
  const cls =
    source === "manual"
      ? "border-[var(--accent-blue-light)] text-[var(--accent-blue-light)]"
      : source === "cluster"
        ? "border-[var(--ok)] text-[var(--ok)]"
        : "border-border text-muted-foreground";
  return (
    <span className={`rounded-full border px-2 py-0.5 text-[10px] uppercase ${cls}`}>{source}</span>
  );
}

function ZoneDetail({
  domain,
  canWrite,
  onBack,
}: {
  domain: string;
  canWrite: boolean;
  onBack: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [soa, setSoa] = useState<{
    primaryNs: string;
    adminEmail: string;
    refresh: number;
    retry: number;
    expire: number;
    minimum: number;
    ptrEnabled: boolean;
  } | null>(null);
  const [recordEditor, setRecordEditor] = useState<{ record: DNSRecord | null } | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [selectedRecords, setSelectedRecords] = useState<Set<string>>(new Set());
  const entrySort = useTableSort<"name" | "type" | "value" | "ttl" | "source">("name");
  const recordSort = useTableSort<"name" | "type" | "value" | "ttl">("name");
  const detailQuery = useQuery<DNSZoneDetail>({
    queryKey: ["dns-zone", domain],
    queryFn: () => api.get<DNSZoneDetail>(`/api/dns/zones/${encodeURIComponent(domain)}`),
  });
  const detail = detailQuery.data;

  useEffect(() => {
    if (!detail) return;
    setSoa({
      primaryNs: detail.zone.primaryNs ?? "",
      adminEmail: detail.zone.adminEmail ?? "",
      refresh: detail.zone.refresh ?? 3600,
      retry: detail.zone.retry ?? 600,
      expire: detail.zone.expire ?? 86400,
      minimum: detail.zone.minimum ?? 60,
      ptrEnabled: Boolean(detail.zone.ptrEnabled),
    });
  }, [detail]);

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["dns-zone", domain] });
    void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
    // The reverse-records panel keeps its own cross-zone record list.
    void queryClient.invalidateQueries({ queryKey: ["dns-records"] });
  };

  const saveSOA = useMutation({
    mutationFn: () =>
      api.put(`/api/dns/zones/${encodeURIComponent(domain)}`, {
        primaryNs: soa?.primaryNs,
        adminEmail: soa?.adminEmail,
        refresh: soa?.refresh,
        retry: soa?.retry,
        expire: soa?.expire,
        minimum: soa?.minimum,
        ptrEnabled: soa?.ptrEnabled,
      }),
    onSuccess: () => {
      toast.success(t("networks.dns.zone.saved"));
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const saveRecord = useMutation({
    mutationFn: async (payload: Partial<DNSRecord>) => {
      if (recordEditor?.record) {
        return api.put(`/api/dns/records/${encodeURIComponent(recordEditor.record.id)}`, payload);
      }
      return api.post("/api/dns/records", payload);
    },
    onSuccess: () => {
      toast.success(t("networks.dns.record.saved"));
      setRecordEditor(null);
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteRecord = useMutation({
    mutationFn: (id: string) => api.del(`/api/dns/records/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("networks.dns.record.deleted"));
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteSelected = useMutation({
    mutationFn: async (ids: string[]) => {
      for (const id of ids) {
        await api.del(`/api/dns/records/${encodeURIComponent(id)}`);
      }
    },
    onSuccess: () => {
      toast.success(t("networks.dns.records.deleted"));
      setSelectedRecords(new Set());
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteZone = useMutation({
    mutationFn: () => api.del(`/api/dns/zones/${encodeURIComponent(domain)}`),
    onSuccess: () => {
      toast.success(t("networks.dns.zone.deleted", { name: domain }));
      void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
      onBack();
    },
    onError: (err) => toast.error(errText(err)),
  });

  // Materialize inspected ingress hosts as stored records so the live DNS
  // server answers them (the zone view alone only displays them).
  const syncAppHosts = useMutation({
    mutationFn: () =>
      api.post<{ hosts: number; created: number }>(
        `/api/dns/zones/${encodeURIComponent(domain)}/sync-app-hosts`,
      ),
    onSuccess: (res) => {
      toast.success(t("networks.dns.sync.apps.done", { created: res?.created ?? 0 }));
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const doExport = async (path: string, filename: string) => {
    try {
      await downloadText(path, filename);
    } catch (err) {
      toast.error(errText(err));
    }
  };

  const sortedRecords = sortRows(detail?.records ?? [], recordSort.sortDir, (rec) => {
    switch (recordSort.sortKey) {
      case "type":
        return rec.type;
      case "value":
        return rec.value;
      case "ttl":
        return rec.ttl ?? 60;
      default:
        return rec.name;
    }
  });
  const allSelected = sortedRecords.length > 0 && sortedRecords.every((r) => selectedRecords.has(r.id));
  const toggleAll = (checked: boolean) =>
    setSelectedRecords(checked ? new Set(sortedRecords.map((r) => r.id)) : new Set());
  const toggleOne = (id: string, checked: boolean) =>
    setSelectedRecords((prev) => {
      const next = new Set(prev);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });

  return (
    <section className="mt-4 grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" className="gap-1" onClick={onBack}>
          <ArrowLeft className="h-4 w-4" />
          {t("networks.dns.back")}
        </Button>
        <Globe className="h-5 w-5" />
        <h1 className="text-lg font-semibold">{domain}</h1>
        <div className="ml-auto flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            onClick={() => doExport(`/api/dns/zones/${encodeURIComponent(domain)}/export`, `${domain}.zone`)}
          >
            <Download className="h-4 w-4" />
            {t("networks.dns.export")}
          </Button>
          {canWrite ? (
            <Button
              variant="destructive"
              size="sm"
              className="gap-1"
              onClick={() =>
                setConfirm({
                  title: t("networks.dns.zone.delete"),
                  message: t("networks.dns.zone.delete.confirm", { name: domain }),
                  confirmText: t("networks.dns.zone.delete"),
                  variant: "danger",
                  onConfirm: () => {
                    setConfirm(null);
                    deleteZone.mutate();
                  },
                })
              }
            >
              <Trash2 className="h-4 w-4" />
              {t("networks.dns.zone.delete")}
            </Button>
          ) : null}
        </div>
      </div>

      {detailQuery.isError ? (
        <p className="text-sm text-destructive">{errText(detailQuery.error)}</p>
      ) : null}

      {soa ? (
        <div className="rounded-lg border p-4">
          <h2 className="mb-3 text-sm font-semibold">{t("networks.dns.soa")}</h2>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <Field label={t("networks.dns.primaryNs")}>
              <Input
                value={soa.primaryNs}
                disabled={!canWrite}
                onChange={(e) => setSoa({ ...soa, primaryNs: e.target.value })}
              />
            </Field>
            <Field label={t("networks.dns.adminEmail")}>
              <Input
                value={soa.adminEmail}
                disabled={!canWrite}
                onChange={(e) => setSoa({ ...soa, adminEmail: e.target.value })}
              />
            </Field>
            <Field label={t("networks.dns.refresh")}>
              <NumberInput
                value={soa.refresh}
                min={1}
                max={86400}
                disabled={!canWrite}
                aria-label={t("networks.dns.refresh")}
                onChange={(v) => setSoa({ ...soa, refresh: v })}
              />
            </Field>
            <Field label={t("networks.dns.retry")}>
              <NumberInput
                value={soa.retry}
                min={1}
                max={86400}
                disabled={!canWrite}
                aria-label={t("networks.dns.retry")}
                onChange={(v) => setSoa({ ...soa, retry: v })}
              />
            </Field>
            <Field label={t("networks.dns.expire")}>
              <NumberInput
                value={soa.expire}
                min={1}
                max={2419200}
                disabled={!canWrite}
                aria-label={t("networks.dns.expire")}
                onChange={(v) => setSoa({ ...soa, expire: v })}
              />
            </Field>
            <Field label={t("networks.dns.minimum")}>
              <NumberInput
                value={soa.minimum}
                min={0}
                max={86400}
                disabled={!canWrite}
                aria-label={t("networks.dns.minimum")}
                onChange={(v) => setSoa({ ...soa, minimum: v })}
              />
            </Field>
            <label className="flex items-center gap-2 text-sm sm:col-span-2">
              <Checkbox
                checked={soa.ptrEnabled}
                disabled={!canWrite}
                aria-label={t("networks.dns.zone.ptr")}
                onCheckedChange={(v) => setSoa({ ...soa, ptrEnabled: v === true })}
              />
              {t("networks.dns.zone.ptr")}
            </label>
          </div>
          {canWrite ? (
            <div className="mt-3 flex justify-end">
              <Button size="sm" disabled={saveSOA.isPending} onClick={() => saveSOA.mutate()}>
                {t("networks.save")}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}

      <div className="rounded-lg border">
        <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
          <h2 className="text-sm font-semibold">{t("networks.dns.entries")}</h2>
          <span className="text-xs text-muted-foreground">{t("networks.dns.entries.hint")}</span>
          {canWrite ? (
            <Button
              size="sm"
              variant="outline"
              className="ml-auto gap-1"
              disabled={syncAppHosts.isPending}
              onClick={() => syncAppHosts.mutate()}
            >
              <RefreshCw className="h-4 w-4" />
              {t("networks.dns.sync.apps")}
            </Button>
          ) : null}
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b bg-muted/50 text-xs">
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.name")} sortKey="name" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.type")} sortKey="type" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.value")} sortKey="value" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.ttl")} sortKey="ttl" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.source")} sortKey="source" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
              </tr>
            </thead>
            <tbody>
              {sortRows(detail?.entries ?? [], entrySort.sortDir, (e) => {
                switch (entrySort.sortKey) {
                  case "type": return e.type;
                  case "value": return e.value;
                  case "ttl": return e.ttl;
                  case "source": return e.source;
                  default: return e.name;
                }
              }).map((e, i) => (
                <tr key={`${e.name}-${e.type}-${e.value}-${i}`} className="border-b last:border-0">
                  <td className="px-3 py-2 font-mono">{e.name}</td>
                  <td className="px-3 py-2">{e.type}</td>
                  <td className="max-w-[420px] truncate px-3 py-2 font-mono" title={e.value}>
                    {detail ? entryValue(e, detail.zone) : e.value}
                  </td>
                  <td className="px-3 py-2">{e.ttl}</td>
                  <td className="px-3 py-2">
                    <SourceBadge source={e.source} />
                    {e.cluster ? (
                      <span className="ml-1 text-xs text-muted-foreground">{e.cluster}</span>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="rounded-lg border">
        <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
          <h2 className="text-sm font-semibold">{t("networks.dns.records")}</h2>
          <span className="text-xs text-muted-foreground">{t("networks.dns.records.hint")}</span>
          <div className="ml-auto flex items-center gap-2">
            {canWrite && selectedRecords.size > 0 ? (
              <Button
                size="sm"
                variant="destructive"
                className="gap-1"
                disabled={deleteSelected.isPending}
                onClick={() => deleteSelected.mutate([...selectedRecords])}
              >
                <Trash2 className="h-4 w-4" />
                {t("networks.dns.delete.selected")} ({selectedRecords.size})
              </Button>
            ) : null}
            {canWrite ? (
              <Button size="sm" className="gap-1" onClick={() => setRecordEditor({ record: null })}>
                <Plus className="h-4 w-4" />
                {t("networks.dns.record.add")}
              </Button>
            ) : null}
          </div>
        </div>
        {(detail?.records ?? []).length === 0 ? (
          <p className="px-4 py-3 text-sm text-muted-foreground">{t("networks.dns.records.empty")}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b bg-muted/50 text-xs">
                  <th className="w-8 px-3 py-2">
                    <Checkbox
                      checked={allSelected}
                      aria-label={t("networks.dns.select.all")}
                      onCheckedChange={(v) => toggleAll(v === true)}
                    />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.name")} sortKey="name" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.type")} sortKey="type" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.value")} sortKey="value" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.ttl")} sortKey="ttl" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2" />
                </tr>
              </thead>
              <tbody>
                {sortedRecords.map((rec) => (
                  <tr
                    key={rec.id}
                    className={canWrite ? "cursor-pointer border-b last:border-0 hover:bg-muted/40" : "border-b last:border-0"}
                    onClick={() => canWrite && setRecordEditor({ record: rec })}
                  >
                    <td className="px-3 py-2" onClick={(e) => e.stopPropagation()}>
                      <Checkbox
                        checked={selectedRecords.has(rec.id)}
                        aria-label={rec.name}
                        onCheckedChange={(v) => toggleOne(rec.id, v === true)}
                      />
                    </td>
                    <td className="px-3 py-2 font-mono">{rec.name}</td>
                    <td className="px-3 py-2">{rec.type}</td>
                    <td className="max-w-[420px] truncate px-3 py-2 font-mono" title={rec.value}>
                      {rec.value}
                    </td>
                    <td className="px-3 py-2">{rec.ttl || 60}</td>
                    <td className="px-3 py-2">
                      {canWrite ? (
                        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
                          <Button
                            variant="ghost"
                            size="sm"
                            aria-label={t("networks.dns.record.edit")}
                            onClick={() => setRecordEditor({ record: rec })}
                          >
                            <Pencil className="h-4 w-4" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            aria-label={t("networks.dns.record.delete")}
                            onClick={() => deleteRecord.mutate(rec.id)}
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        </div>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {recordEditor ? (
        <RecordDialog
          domain={domain}
          record={recordEditor.record}
          types={isReverseZone(domain) ? [...REVERSE_RECORD_TYPES] : undefined}
          initialType={isReverseZone(domain) ? "PTR" : undefined}
          onSubmit={(payload) => saveRecord.mutate(payload)}
          onClose={() => setRecordEditor(null)}
        />
      ) : null}
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </section>
  );
}

function RecordDialog({
  domain,
  record,
  initialType,
  allowDomain,
  types,
  onSubmit,
  onClose,
}: {
  domain: string;
  record: DNSRecord | null;
  initialType?: string;
  allowDomain?: boolean;
  types?: string[];
  onSubmit: (payload: Partial<DNSRecord>) => void;
  onClose: () => void;
}) {
  const { t } = useT();
  const recordTypes = types ?? DNS_RECORD_TYPES;
  const [form, setForm] = useState(() => ({
    domain: record?.domain ?? domain,
    name: record?.name ?? "",
    type: record?.type ?? initialType ?? "A",
    value: record?.value ?? "",
    ttl: record?.ttl ? String(record.ttl) : "",
    priority: record?.priority ? String(record.priority) : "",
    weight: record?.weight ? String(record.weight) : "",
    port: record?.port ? String(record.port) : "",
    flags: record?.flags ? String(record.flags) : "",
    tag: record?.tag ?? "issue",
  }));
  const set = (key: keyof typeof form, value: string) =>
    setForm((prev) => ({ ...prev, [key]: value }));
  const submit = () => {
    onSubmit({
      domain: form.domain.trim(),
      name: form.name.trim() || "@",
      type: form.type,
      value: form.value.trim(),
      ttl: Number(form.ttl) || 0,
      priority: Number(form.priority) || 0,
      weight: Number(form.weight) || 0,
      port: Number(form.port) || 0,
      flags: Number(form.flags) || 0,
      tag: form.tag,
    });
  };
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {record ? t("networks.dns.record.edit") : t("networks.dns.record.add")} · {form.domain}
          </DialogTitle>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          {allowDomain ? (
            <Field label={t("networks.dns.zone.domain")}>
              <Input
                value={form.domain}
                className="font-mono"
                onChange={(e) => set("domain", e.target.value)}
              />
            </Field>
          ) : null}
          <Field label={t("networks.dns.name")}>
            <Input
              value={form.name}
              placeholder="@ / api / *.apps"
              autoFocus
              onChange={(e) => set("name", e.target.value)}
            />
          </Field>
          <Field label={t("networks.dns.type")}>
            <Select value={form.type} onValueChange={(v) => v && set("type", v)}>
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {recordTypes.map((typ) => (
                  <SelectItem key={typ} value={typ}>
                    {typ}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("networks.dns.value")}>
            <Input value={form.value} onChange={(e) => set("value", e.target.value)} />
          </Field>
          <Field label={t("networks.dns.ttl")}>
            <Input
              value={form.ttl}
              inputMode="numeric"
              placeholder="60"
              onChange={(e) => set("ttl", e.target.value)}
            />
          </Field>
          {form.type === "MX" ? (
            <Field label={t("networks.dns.priority")}>
              <Input value={form.priority} inputMode="numeric" onChange={(e) => set("priority", e.target.value)} />
            </Field>
          ) : null}
          {form.type === "SRV" ? (
            <>
              <Field label={t("networks.dns.priority")}>
                <Input value={form.priority} inputMode="numeric" onChange={(e) => set("priority", e.target.value)} />
              </Field>
              <Field label={t("networks.dns.weight")}>
                <Input value={form.weight} inputMode="numeric" onChange={(e) => set("weight", e.target.value)} />
              </Field>
              <Field label={t("networks.dns.port")}>
                <Input value={form.port} inputMode="numeric" onChange={(e) => set("port", e.target.value)} />
              </Field>
            </>
          ) : null}
          {form.type === "CAA" ? (
            <>
              <Field label={t("networks.dns.flags")}>
                <Input value={form.flags} inputMode="numeric" onChange={(e) => set("flags", e.target.value)} />
              </Field>
              <Field label={t("networks.dns.tag")}>
                <Select value={form.tag} onValueChange={(v) => v && set("tag", v)}>
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["issue", "issuewild", "iodef"].map((tag) => (
                      <SelectItem key={tag} value={tag}>
                        {tag}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={!form.value.trim()} onClick={submit}>
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
