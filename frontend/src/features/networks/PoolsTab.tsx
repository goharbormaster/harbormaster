import { useState } from "react";
import { ArrowLeft, Eye, Network, Pencil, Plus, Router, Trash2, X, Save } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Field } from "@/components/Field";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { Stat } from "@/components/Stat";
import { EmptyState, EmptyNote } from "@/components/EmptyState";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { Pill } from "@/features/networks/shared";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { splitList } from "@/lib/utils";
import type { NetworkPool, PoolUsage } from "@/lib/networks";
import { CARD_GRID } from "@/lib/styles";

export function PoolsPanel({ canWrite }: { canWrite: boolean }) {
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
        <EmptyState icon={Network}>{t("networks.pools.empty")}</EmptyState>
      ) : visiblePools.length === 0 ? (
        <EmptyNote>{t("networks.noResults")}</EmptyNote>
      ) : (
        <div className={CARD_GRID}>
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
              <Pencil className="h-3.5 w-3.5" />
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
              <Trash2 className="h-3.5 w-3.5" />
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
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button
            disabled={saveMutation.isPending || !form.name.trim() || !form.cidr.trim()}
            onClick={() => saveMutation.mutate()}
          ><Save />
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

// --- DNS ---
