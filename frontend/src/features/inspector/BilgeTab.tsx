import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Filter, RefreshCw, Trash2, Save } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EmptyState } from "@/components/EmptyState";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { usePermission, PERMS } from "@/lib/perms";

/** One stale object returned by GET /api/clusters/{id}/garbage. */
interface GarbageItem {
  group?: string;
  version: string;
  resource: string;
  kind: string;
  namespace?: string;
  name: string;
  uid: string;
  category: string;
  reason: string;
  risk: string;
  ageSeconds: number;
}

const itemKey = (item: GarbageItem) => `${item.resource}/${item.namespace ?? ""}/${item.name}`;

/** Per-type scan/risk rule (mirrors model.GarbageRule). */
interface BilgeRule {
  type: string;
  enabled: boolean;
  risk: string;
}

const RULE_DEFAULTS: BilgeRule[] = [
  { type: "pods", enabled: true, risk: "safe" },
  { type: "jobs", enabled: true, risk: "safe" },
  { type: "orphans", enabled: true, risk: "safe" },
  { type: "crds", enabled: true, risk: "dangerous" },
  { type: "pvcs", enabled: true, risk: "dangerous" },
  { type: "pvs", enabled: true, risk: "dangerous" },
  { type: "namespaces", enabled: true, risk: "dangerous" },
];

/** 3700 -> "1h 1m", 90000 -> "1d 1h". */
function formatAge(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "—";
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  return `${minutes}m`;
}

/**
 * Bilge tab (garbage collector): scans for stale/unused objects and deletes
 * exactly what the operator confirms. Everything is selected by default;
 * deletion is UID-matched, so a recreated object is never removed.
 */
export function BilgeTab({
  refLabel,
  clusterName,
  inspectable,
  onOpenNamespace,
}: {
  refLabel: string;
  clusterName?: string;
  inspectable: boolean;
  onOpenNamespace?: (namespace: string) => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const canWrite = usePermission(PERMS.resourcesWrite);
  const canSettings = usePermission(PERMS.clustersSettings);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [category, setCategory] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const sort = useTableSort<"reason" | "kind" | "namespace" | "name" | "age">("age", "desc");

  const scanQuery = useQuery<{
    items?: GarbageItem[];
    scannedAt?: string;
    settings?: { enabled?: boolean; intervalMinutes?: number; lastRunAt?: string; minAgeMinutes?: number };
    rules?: BilgeRule[];
  }>({
    queryKey: ["bilge", refLabel],
    queryFn: () =>
      api.get<{
        items?: GarbageItem[];
        scannedAt?: string;
        settings?: { enabled?: boolean; intervalMinutes?: number; lastRunAt?: string; minAgeMinutes?: number };
        rules?: BilgeRule[];
      }>(
        `/api/clusters/${encodeURIComponent(refLabel)}/garbage`,
      ),
    enabled: inspectable,
    retry: false,
  });
  const items = useMemo(() => scanQuery.data?.items ?? [], [scanQuery.data]);

  // Every fresh scan starts fully selected - the operator unchecks what to keep.
  const [prevScanData, setPrevScanData] = useState(scanQuery.data);
  if (scanQuery.data !== prevScanData) {
    setPrevScanData(scanQuery.data);
    if (scanQuery.data) setSelected(new Set(items.map(itemKey)));
  }

  const visible = sortRows(
    category ? items.filter((i) => i.category === category) : items,
    sort.sortDir,
    (i) => {
      switch (sort.sortKey) {
        case "reason":
          return i.reason;
        case "kind":
          return i.kind;
        case "namespace":
          return i.namespace ?? "";
        case "name":
          return i.name;
        default:
          return i.ageSeconds;
      }
    },
  );
  const counts = useMemo(() => {
    const map = new Map<string, number>();
    for (const item of items) map.set(item.category, (map.get(item.category) ?? 0) + 1);
    return map;
  }, [items]);
  const allChecked = visible.length > 0 && visible.every((i) => selected.has(itemKey(i)));

  const toggle = (key: string, on: boolean) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });

  const deleteMutation = useMutation({
    mutationFn: async (list: GarbageItem[]) =>
      api.post<{ deleted?: number; failed?: string[] }>(
        `/api/clusters/${encodeURIComponent(refLabel)}/garbage`,
        { items: list },
      ),
    onSuccess: (res, list) => {
      const failed = res?.failed ?? [];
      if (failed.length > 0) {
        toast.warning(t("bilge.deleted.partial", { done: res?.deleted ?? 0, failed: failed.length }));
      } else {
        toast.success(t("bilge.deleted", { count: list.length }));
      }
      void queryClient.invalidateQueries({ queryKey: ["bilge", refLabel] });
    },
    onError: (err) => toast.error(errText(err)),
  });

  const askDelete = () => {
    const list = items.filter((i) => selected.has(itemKey(i)));
    if (list.length === 0) return;
    setConfirm({
      title: t("bilge.delete.title", { count: list.length }),
      message: t("bilge.delete.confirm", { count: list.length, cluster: clusterName ?? refLabel }),
      confirmText: t("bilge.delete"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteMutation.mutateAsync(list);
      },
    });
  };

  const storedSettings = scanQuery.data?.settings;
  const [autoEnabled, setAutoEnabled] = useState(false);
  const [interval, setInterval] = useState(60);
  const [minAgeMinutes, setMinAgeMinutes] = useState(15);
  const [rules, setRules] = useState<BilgeRule[]>(RULE_DEFAULTS);
  const storedRules = scanQuery.data?.rules;
  const [prevStoredSettings, setPrevStoredSettings] = useState(storedSettings);
  if (storedSettings !== prevStoredSettings) {
    setPrevStoredSettings(storedSettings);
    if (storedSettings) {
      setAutoEnabled(Boolean(storedSettings.enabled));
      setInterval(storedSettings.intervalMinutes || 60);
      setMinAgeMinutes(storedSettings.minAgeMinutes || 15);
    }
  }
  const [prevStoredRules, setPrevStoredRules] = useState(storedRules);
  if (storedRules !== prevStoredRules) {
    setPrevStoredRules(storedRules);
    if (storedRules && storedRules.length > 0) setRules(storedRules);
  }
  const dirty =
    Boolean(storedSettings?.enabled) !== autoEnabled ||
    (storedSettings?.intervalMinutes || 60) !== interval ||
    (storedSettings?.minAgeMinutes || 15) !== minAgeMinutes ||
    JSON.stringify(storedRules ?? RULE_DEFAULTS) !== JSON.stringify(rules);
  const lastRunAt = storedSettings?.lastRunAt;
  const lastRunLabel =
    lastRunAt && new Date(lastRunAt).getFullYear() > 1 ? new Date(lastRunAt).toLocaleString() : null;
  const saveSettings = useMutation({
    mutationFn: async () =>
      api.put(`/api/clusters/${encodeURIComponent(refLabel)}/garbage/settings`, {
        enabled: autoEnabled,
        intervalMinutes: interval,
        rules,
        minAgeMinutes,
      }),
    onSuccess: () => {
      toast.success(t("bilge.saved"));
      void queryClient.invalidateQueries({ queryKey: ["bilge", refLabel] });
    },
    onError: (err) => toast.error(errText(err)),
  });

  if (!inspectable) {
    return <p className="text-sm text-muted-foreground">{t("bilge.unavailable")}</p>;
  }

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-base font-semibold">{t("bilge.title")}</h3>
        <div className="ml-auto flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            disabled={scanQuery.isFetching}
            onClick={() => void scanQuery.refetch()}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${scanQuery.isFetching ? "animate-spin" : ""}`} />
            {t("bilge.rescan")}
          </Button>
          {canWrite ? (
            <Button
              variant="destructive"
              size="sm"
              className="gap-1"
              disabled={selected.size === 0 || deleteMutation.isPending}
              onClick={askDelete}
            >
              <Trash2 className="h-3.5 w-3.5" />
              {t("bilge.delete.selected", { count: selected.size })}
            </Button>
          ) : null}
        </div>
      </div>
      <p className="text-sm text-muted-foreground">{t("bilge.hint")}</p>

      <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-card px-3 py-2">
        <label className="flex cursor-pointer items-center gap-2 text-sm">
          <Checkbox
            checked={autoEnabled}
            disabled={!canSettings}
            aria-label={t("bilge.auto")}
            onCheckedChange={(v) => setAutoEnabled(v === true)}
          />
          <span className="font-medium">{t("bilge.auto")}</span>
        </label>
        <Select
          value={String(interval)}
          items={[
            { value: "15", label: "15m" },
            { value: "60", label: "1h" },
            { value: "360", label: "6h" },
            { value: "1440", label: "24h" },
          ]}
          disabled={!autoEnabled || !canSettings}
          onValueChange={(v) => v && setInterval(Number(v))}
        >
          <SelectTrigger className="w-24" aria-label={t("bilge.interval")}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="15">15m</SelectItem>
            <SelectItem value="60">1h</SelectItem>
            <SelectItem value="360">6h</SelectItem>
            <SelectItem value="1440">24h</SelectItem>
          </SelectContent>
        </Select>
        <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
          {t("bilge.minage")}
          <Select
            value={String(minAgeMinutes)}
            items={[
              { value: "15", label: "15m" },
              { value: "60", label: "1h" },
              { value: "360", label: "6h" },
              { value: "1440", label: "24h" },
              { value: "10080", label: "7d" },
            ]}
            disabled={!canSettings}
            onValueChange={(v) => v && setMinAgeMinutes(Number(v))}
          >
            <SelectTrigger className="h-7 w-20" aria-label={t("bilge.minage")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="15">15m</SelectItem>
              <SelectItem value="60">1h</SelectItem>
              <SelectItem value="360">6h</SelectItem>
              <SelectItem value="1440">24h</SelectItem>
              <SelectItem value="10080">7d</SelectItem>
            </SelectContent>
          </Select>
        </span>
        <span className="text-xs text-muted-foreground">{t("bilge.auto.hint")}</span>
        {lastRunLabel ? (
          <span className="text-xs text-muted-foreground">
            {t("bilge.last.run", { time: lastRunLabel })}
          </span>
        ) : null}
        {canSettings ? (
          <Button
            size="sm"
            className="ml-auto"
            disabled={!dirty || saveSettings.isPending}
            onClick={() => saveSettings.mutate()}
          ><Save />
            {t("bilge.save")}
          </Button>
        ) : null}
        <div className="grid w-full gap-1.5 border-t pt-2 sm:grid-cols-2">
          <span className="text-xs font-semibold tracking-wide text-muted-foreground uppercase sm:col-span-2">
            {t("bilge.rules")}
          </span>
          {rules.map((rule) => (
            <div key={rule.type} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={rule.enabled}
                disabled={!canSettings}
                aria-label={t(`bilge.type.${rule.type}`)}
                onCheckedChange={(v) =>
                  setRules((prev) =>
                    prev.map((r) => (r.type === rule.type ? { ...r, enabled: v === true } : r)),
                  )
                }
              />
              <span className="flex-1">{t(`bilge.type.${rule.type}`)}</span>
              <Select
                value={rule.risk}
                items={[
                  { value: "safe", label: t("bilge.risk.safe") },
                  { value: "dangerous", label: t("bilge.risk.dangerous") },
                ]}
                disabled={!canSettings || !rule.enabled}
                onValueChange={(v) =>
                  v &&
                  setRules((prev) => prev.map((r) => (r.type === rule.type ? { ...r, risk: v } : r)))
                }
              >
                <SelectTrigger className="w-28" aria-label={t("bilge.risk")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="safe">{t("bilge.risk.safe")}</SelectItem>
                  <SelectItem value="dangerous">{t("bilge.risk.dangerous")}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          ))}
        </div>
      </div>

      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant={category === null ? "default" : "outline"} onClick={() => setCategory(null)}>
          {t("common.all")} ({items.length})
        </Button>
        {[...counts.entries()].map(([cat, count]) => (
          <Button
            key={cat}
            size="sm"
            variant={category === cat ? "default" : "outline"}
            onClick={() => setCategory(category === cat ? null : cat)}
          >
            {cat === "orphans" ? t("bilge.category.orphans") : cat === "volumes" ? t("bilge.category.volumes") : cat === "crds" ? t("bilge.category.crds") : cat === "namespaces" ? t("bilge.category.namespaces") : t("bilge.category.workloads")} ({count})
          </Button>
        ))}
      </div>

      <div className="overflow-hidden rounded-lg border">
        <Table>
          <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
            <TableRow>
              <TableHead className="w-8">
                <Checkbox
                  checked={allChecked}
                  aria-label={t("inspector.select.all")}
                  onCheckedChange={(v) =>
                    setSelected((prev) => {
                      const next = new Set(prev);
                      for (const item of visible) {
                        if (v === true) next.add(itemKey(item));
                        else next.delete(itemKey(item));
                      }
                      return next;
                    })
                  }
                />
              </TableHead>
              <TableHead><SortHeader label={t("bilge.reason")} sortKey="reason" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} /></TableHead>
              <TableHead><SortHeader label={t("bilge.kind")} sortKey="kind" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} /></TableHead>
              <TableHead><SortHeader label={t("apps.namespace")} sortKey="namespace" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} /></TableHead>
              <TableHead><SortHeader label={t("bilge.name")} sortKey="name" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} /></TableHead>
              <TableHead><SortHeader label={t("inspector.age")} sortKey="age" activeKey={sort.sortKey} dir={sort.sortDir} onSort={sort.toggleSort} /></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {scanQuery.isPending ? (
              <TableRow>
                <TableCell colSpan={6} className="text-muted-foreground">
                  {t("bilge.scanning")}
                </TableCell>
              </TableRow>
            ) : scanQuery.isError ? (
              <TableRow>
                <TableCell colSpan={6} className="text-sm text-destructive">
                  {errText(scanQuery.error)}
                </TableCell>
              </TableRow>
            ) : visible.length === 0 ? (
              <TableRow>
                <TableCell colSpan={6} className="text-muted-foreground">
                  {t("bilge.empty")}
                </TableCell>
              </TableRow>
            ) : (
              visible.map((item) => (
                <TableRow key={itemKey(item)}>
                  <TableCell>
                    <Checkbox
                      checked={selected.has(itemKey(item))}
                      aria-label={item.name}
                      onCheckedChange={(v) => toggle(itemKey(item), v === true)}
                    />
                  </TableCell>
                  <TableCell>
                    {item.reason}
                    {item.risk !== "safe" ? (
                      <span className="ml-2 rounded-full bg-[color-mix(in_oklch,var(--danger)_12%,transparent)] px-2 py-0.5 text-[10px] font-semibold text-[var(--danger)] uppercase">
                        {t("bilge.risk.dangerous")}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell>{item.kind}</TableCell>
                  <TableCell>
                    {item.namespace ? (
                      <button
                        type="button"
                        className="rounded-full bg-muted px-2 py-0.5 text-xs hover:bg-accent"
                        title={item.namespace}
                        onClick={() => onOpenNamespace?.(item.namespace as string)}
                      >
                        {item.namespace}
                      </button>
                    ) : (
                      <span className="rounded-full bg-muted px-2 py-0.5 text-xs">—</span>
                    )}
                  </TableCell>
                  <TableCell className="font-mono text-xs">{item.name}</TableCell>
                  <TableCell className="tabular-nums text-muted-foreground">
                    {formatAge(item.ageSeconds)}
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>

      {items.length === 0 && scanQuery.isSuccess ? (
        <EmptyState icon={Filter}>{t("bilge.empty")}</EmptyState>
      ) : null}

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}
