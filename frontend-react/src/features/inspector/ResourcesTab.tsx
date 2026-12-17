import { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronRight,
  FileCode2,
  Layers,
  Pencil,
  RefreshCw,
  ScrollText,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { parse as parseYaml, stringify as stringifyYaml } from "yaml";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { HighlightedYaml, YamlEditor } from "./YamlEditor";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import type {
  InspectData,
  InspectResource,
  K8sResourceObject,
} from "@/lib/inspect";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { cn } from "@/lib/utils";
import { LogLines } from "@/components/LogLines";
import { StatusBadge } from "@/features/clusters/StatusBadge";
import { usePermission, PERMS } from "@/lib/perms";
import { CLUSTER_STATUS, statusLabelKey } from "@/lib/cluster";

const LOGGABLE_RESOURCES = new Set(["pods", "deployments", "statefulsets", "daemonsets", "replicasets", "jobs"]);

interface PodLogsData {
  pods?: string[];
  containers?: string[];
  selectedPod?: string;
  logs?: string;
}

function errMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string; message?: string };
      return parsed.error ?? parsed.message ?? fallback;
    } catch {
      return err.body || fallback;
    }
  }
  return fallback;
}

function resourceParams(meta: InspectResource, namespace: string): URLSearchParams {
  return new URLSearchParams({
    group: meta.group || "",
    version: meta.version || "",
    resource: meta.name || "",
    namespaced: String(!!meta.namespaced),
    namespace: meta.namespaced ? namespace : "",
  });
}

function kindKey(m: InspectResource): string {
  return `${m.group || ""}/${m.version}/${m.kind}`;
}

/** Pseudo kind selection: aggregate listing across all kinds. */
const ALL_KINDS = "__all__";

/**
 * Lens-style kind rail grouping: built-in kinds are bucketed into
 * workload/config/networking/storage/access/cluster groups; CRDs
 * get their own group and anything unmapped lands in "other".
 */
const RESOURCE_GROUPS: { id: string; labelKey: string; kinds: string[] }[] = [
  {
    id: "workloads",
    labelKey: "resources.group.workloads",
    kinds: ["Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob", "ReplicationController"],
  },
  { id: "config", labelKey: "resources.group.config", kinds: ["ConfigMap", "Secret"] },
  {
    id: "networking",
    labelKey: "resources.group.networking",
    kinds: ["Service", "Ingress", "IngressClass", "NetworkPolicy", "Endpoints", "EndpointSlice", "Gateway", "HTTPRoute"],
  },
  {
    id: "storage",
    labelKey: "resources.group.storage",
    kinds: ["PersistentVolumeClaim", "PersistentVolume", "StorageClass", "VolumeAttachment", "CSIDriver", "CSINode"],
  },
  {
    id: "access",
    labelKey: "resources.group.access",
    kinds: ["ServiceAccount", "Role", "ClusterRole", "RoleBinding", "ClusterRoleBinding"],
  },
  {
    id: "cluster",
    labelKey: "resources.group.cluster",
    kinds: ["Node", "Namespace", "CustomResourceDefinition"],
  },
];

const RESOURCE_GROUP_ORDER = [...RESOURCE_GROUPS.map((g) => g.id), "custom", "other"];
const RESOURCE_GROUP_LABELS: Record<string, string> = {
  ...Object.fromEntries(RESOURCE_GROUPS.map((g) => [g.id, g.labelKey])),
  custom: "resources.group.custom",
  other: "resources.group.other",
};

function resourceGroupOf(r: InspectResource): string {
  if (r.isCustom) return "custom";
  return RESOURCE_GROUPS.find((g) => g.kinds.includes(r.kind))?.id ?? "other";
}

/** Backend age strings are single-unit ("45s", "12m", "3h", "2d"). */
function parseAgeSeconds(age?: string): number | null {
  const m = /^(\d+)([smhd])$/.exec((age || "").trim());
  if (!m) return null;
  const mult = { s: 1, m: 60, h: 3600, d: 86400 }[m[2] as "s" | "m" | "h" | "d"];
  return Number(m[1]) * mult;
}

type SortKey = "name" | "namespace" | "status" | "age";

function objectKey(obj: K8sResourceObject): string {
  return `${obj.kind}/${obj.namespace || ""}/${obj.name}`;
}

/**
 * Map a raw k8s object status (backend extractObjectStatus output:
 * phase, "Ready: x/y", last condition "Type=True/False", or a
 * truncated status JSON) to a StatusBadge tone key. The raw text
 * is kept as the badge label.
 */
function entityBadgeStatus(status: string): string {
  const s = status.trim();
  const ready = s.match(/^Ready:\s*(\d+)\/(\d+)$/);
  if (ready) return ready[1] === ready[2] ? CLUSTER_STATUS.READY : CLUSTER_STATUS.DEGRADED;
  const cond = s.match(/^([A-Za-z]+)=(True|False)$/);
  if (cond) {
    const positive = ["Available", "Ready", "Established", "Bound", "Complete", "Accepted"].includes(cond[1]);
    if (!positive) return CLUSTER_STATUS.UNKNOWN;
    return cond[2] === "True" ? CLUSTER_STATUS.READY : CLUSTER_STATUS.FAILED;
  }
  const lower = s.toLowerCase();
  if (/(failed|error|crashloop|imagepull|deadline|unschedulable|evicted)/.test(lower)) {
    return CLUSTER_STATUS.FAILED;
  }
  if (lower === "running") return CLUSTER_STATUS.RUNNING;
  if (s === "Ready" || /(succeeded|completed|success|bound|active)/.test(lower)) {
    return CLUSTER_STATUS.READY;
  }
  if (/(pending|creating|terminating|progressing|waiting|containercreating)/.test(lower)) {
    return CLUSTER_STATUS.DEGRADED;
  }
  return CLUSTER_STATUS.UNKNOWN;
}

/**
 * K8s Resources & CRDs tab (legacy inspector/resources.js +
 * logs_modal.js parity): kind/namespace selectors fed by inspect
 * data, searchable object list, YAML manifest editor (managedFields
 * stripped, parse errors surfaced inline), delete with confirm,
 * and the workload pod-logs modal (pod/container pickers).
 * Editor is the overlay YamlEditor (syntax highlighting + YAML
 * parse validation on save).
 */
export function ResourcesTab({
  refLabel,
  inspectData,
  inspectable,
  clusterStatus,
}: {
  refLabel: string;
  inspectData: InspectData | undefined;
  inspectable: boolean;
  clusterStatus?: string;
}) {
  const { t } = useT();
  const canWriteResources = usePermission(PERMS.resourcesWrite);
  const resources = useMemo(() => inspectData?.resources ?? [], [inspectData]);
  const namespaces = useMemo(() => inspectData?.namespaces ?? [], [inspectData]);

  const [kindSel, setKindSel] = useState<string>(() => {
    const pods = (inspectData?.resources ?? []).find((r) => r.kind === "Pod" && !r.group);
    return pods ? kindKey(pods) : "";
  });
  // Default to core Pod once inspect data first arrives.
  useEffect(() => {
    if (!kindSel && resources.length) {
      const pods = resources.find((r) => r.kind === "Pod" && !r.group);
      setKindSel(pods ? kindKey(pods) : kindKey(resources[0]));
    }
  }, [resources, kindSel]);

  const allKinds = kindSel === ALL_KINDS;
  const meta = useMemo(
    () =>
      allKinds
        ? undefined
        : resources.find((r) => kindKey(r) === kindSel) ?? resources[0],
    [resources, kindSel, allKinds],
  );

  // Resolve the discovery meta for a listed object (row actions in
  // all-kinds mode need the object's own GVR, not the selected kind).
  const metaFor = (obj: K8sResourceObject): InspectResource | undefined =>
    resources.find(
      (r) =>
        r.kind === obj.kind &&
        (r.group || "") === (obj.group || "") &&
        r.version === (obj.version || ""),
    ) ?? meta;

  const [namespaceSel, setNamespaceSel] = useState("_all");
  const [search, setSearch] = useState("");
  const [kindQuery, setKindQuery] = useState("");
  // Kind-rail categories start collapsed (all hidden by default).
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({});
  const [sortKey, setSortKey] = useState<SortKey>("name");
  const [sortDir, setSortDir] = useState<1 | -1>(1);
  const [statusFilter, setStatusFilter] = useState<string | null>(null);
  const [selectedKey, setSelectedKey] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  // Changing kind/namespace starts a fresh list: clear the detail
  // selection and status filter.
  useEffect(() => {
    setSelectedKey(null);
    setStatusFilter(null);
  }, [kindSel, namespaceSel]);

  // Manifest editor state
  const [editing, setEditing] = useState<{ meta: InspectResource; obj: K8sResourceObject } | null>(null);
  const [editorText, setEditorText] = useState("");
  const [editorError, setEditorError] = useState<string | null>(null);

  // Pod logs modal state
  const [logsTarget, setLogsTarget] = useState<{ meta: InspectResource; obj: K8sResourceObject } | null>(null);
  const [logsPod, setLogsPod] = useState("");
  const [logsContainer, setLogsContainer] = useState("");
  const [logsBody, setLogsBody] = useState("");
  const [logsPods, setLogsPods] = useState<string[]>([]);
  const [logsContainers, setLogsContainers] = useState<string[]>([]);
  const logsAbortRef = useRef<AbortController | null>(null);

  const listQuery = useQuery<K8sResourceObject[]>({
    queryKey: [
      "k8s-resources",
      refLabel,
      allKinds ? ALL_KINDS : meta ? kindKey(meta) : "",
      allKinds || meta?.namespaced ? namespaceSel : "",
    ],
    queryFn: () => {
      if (allKinds) {
        return api.get<K8sResourceObject[]>(
          `/api/clusters/${encodeURIComponent(refLabel)}/resources/all?namespace=${encodeURIComponent(namespaceSel)}`,
        );
      }
      const params = resourceParams(meta!, namespaceSel);
      return api.get<K8sResourceObject[]>(
        `/api/clusters/${encodeURIComponent(refLabel)}/resources?${params}`,
      );
    },
    enabled: inspectable && (allKinds || !!meta),
  });

  const objects = listQuery.data ?? [];
  const searched = useMemo(
    () =>
      objects.filter((item) =>
        String(item.name || "").toLowerCase().includes(search.trim().toLowerCase()),
      ),
    [objects, search],
  );
  const statusCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const o of searched) {
      const s = entityBadgeStatus(o.status || "");
      counts.set(s, (counts.get(s) ?? 0) + 1);
    }
    return counts;
  }, [searched]);
  const filtered = useMemo(() => {
    const rows = searched.filter(
      (o) => !statusFilter || entityBadgeStatus(o.status || "") === statusFilter,
    );
    const cmp = (a: K8sResourceObject, b: K8sResourceObject): number => {
      if (sortKey === "age") {
        const av = parseAgeSeconds(a.age);
        const bv = parseAgeSeconds(b.age);
        if (av === null && bv === null) return 0;
        if (av === null) return 1;
        if (bv === null) return -1;
        return (av - bv) * sortDir;
      }
      const av = sortKey === "namespace" ? (a.namespace || "") : sortKey === "status" ? (a.status || "") : (a.name || "");
      const bv = sortKey === "namespace" ? (b.namespace || "") : sortKey === "status" ? (b.status || "") : (b.name || "");
      return av.localeCompare(bv) * sortDir;
    };
    return [...rows].sort(cmp);
  }, [searched, statusFilter, sortKey, sortDir]);

  const toggleSort = (key: SortKey) => {
    if (key === sortKey) {
      setSortDir((d) => (d === 1 ? -1 : 1));
    } else {
      setSortKey(key);
      setSortDir(1);
    }
  };

  const sortHeader = (label: string, key: SortKey) => (
    <button
      type="button"
      onClick={() => toggleSort(key)}
      className="inline-flex cursor-pointer items-center gap-1 hover:text-foreground"
    >
      {label}
      {sortKey === key ? (
        sortDir === 1 ? (
          <ArrowUp className="h-3 w-3" />
        ) : (
          <ArrowDown className="h-3 w-3" />
        )
      ) : (
        <ArrowUpDown className="h-3 w-3 opacity-40" />
      )}
    </button>
  );

  const selectedObj = useMemo(
    () => objects.find((o) => objectKey(o) === selectedKey),
    [objects, selectedKey],
  );
  const selectedYaml = useMemo(() => {
    if (!selectedObj?.raw) return "";
    const clean = JSON.parse(JSON.stringify(selectedObj.raw)) as Record<string, any>;
    if (clean?.metadata?.managedFields) delete clean.metadata.managedFields;
    return stringifyYaml(clean);
  }, [selectedObj]);
  const selectedLabels = useMemo(() => {
    const labels = (selectedObj?.raw as any)?.metadata?.labels as Record<string, string> | undefined;
    return labels ? Object.entries(labels) : [];
  }, [selectedObj]);

  // Kind rail groups (filtered by the rail search box).
  const kindGroups = useMemo(() => {
    const q = kindQuery.trim().toLowerCase();
    const groups = new Map<string, InspectResource[]>();
    for (const r of resources) {
      const hay = `${r.kind} ${r.group}/${r.version}`.toLowerCase();
      if (q && !hay.includes(q)) continue;
      const g = resourceGroupOf(r);
      const list = groups.get(g) ?? [];
      list.push(r);
      groups.set(g, list);
    }
    return RESOURCE_GROUP_ORDER.filter((g) => groups.has(g)).map((g) => ({
      id: g,
      labelKey: RESOURCE_GROUP_LABELS[g],
      items: [...(groups.get(g) ?? [])].sort((a, b) => a.kind.localeCompare(b.kind)),
    }));
  }, [resources, kindQuery]);

  const saveManifest = useMutation({
    mutationFn: async () => {
      if (!editing) throw new Error("no target");
      const parsedObj = parseYaml(editorText) as Record<string, unknown>;
      const params = resourceParams(editing.meta, editing.obj.namespace || "");
      return api.put(`/api/clusters/${encodeURIComponent(refLabel)}/resources?${params}`, parsedObj);
    },
    onSuccess: () => {
      if (!editing) return;
      toast.success(
        t("inspector.updated.kind.name", { kind: editing.obj.kind, name: editing.obj.name }),
      );
      setEditing(null);
      void listQuery.refetch();
    },
    onError: (err) => setEditorError(errMessage(err, t("inspector.failed.to.update.resource"))),
  });

  const onSaveManifest = () => {
    if (!editing) return;
    try {
      parseYaml(editorText);
    } catch (e) {
      setEditorError(`Invalid YAML syntax: ${(e as Error).message}`);
      return;
    }
    setEditorError(null);
    saveManifest.mutate();
  };

  const openEditor = (obj: K8sResourceObject) => {
    const m = metaFor(obj);
    if (!m) return;
    const clean = JSON.parse(JSON.stringify(obj.raw ?? {})) as Record<string, any>;
    if (clean?.metadata?.managedFields) delete clean.metadata.managedFields;
    setEditing({ meta: m, obj });
    setEditorError(null);
    setEditorText(`${stringifyYaml(clean)}\n`);
  };

  const deleteMutation = useMutation({
    mutationFn: async (obj: K8sResourceObject) => {
      const m = metaFor(obj);
      if (!m) throw new Error("no meta");
      const params = resourceParams(m, obj.namespace || "");
      params.set("object", obj.name);
      return api.del(`/api/clusters/${encodeURIComponent(refLabel)}/resources?${params}`);
    },
    onSuccess: (_data, obj) => {
      const label = obj.namespace ? `${obj.namespace}/${obj.name}` : obj.name;
      toast.success(t("inspector.deleted.kind.name", { kind: obj.kind, name: label }));
      void listQuery.refetch();
    },
    onError: (err, obj) =>
      toast.error(errMessage(err, t("inspector.failed.to.delete.kind", { kind: obj.kind }))),
  });

  const askDelete = (obj: K8sResourceObject) => {
    const label = obj.namespace ? `${obj.namespace}/${obj.name}` : obj.name;
    setConfirm({
      title: t("inspector.delete.kind", { kind: obj.kind }),
      message: t("inspector.are.you.sure.you.want.to.label.cluster", {
        label,
        cluster: refLabel,
      }),
      confirmText: t("inspector.delete.resource"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteMutation.mutateAsync(obj);
      },
    });
  };

  const fetchLogs = async (
    target: { meta: InspectResource; obj: K8sResourceObject },
    pod: string,
    container: string,
  ) => {
    logsAbortRef.current?.abort();
    const controller = new AbortController();
    logsAbortRef.current = controller;
    setLogsBody("Fetching logs...");
    const params = new URLSearchParams({
      group: target.meta.group || "",
      version: target.meta.version || "",
      resource: target.meta.name || "",
      namespace: target.obj.namespace || "default",
      object: target.obj.name,
      pod,
      container,
      tail: "300",
    });
    try {
      const data = await api.get<PodLogsData>(
        `/api/clusters/${encodeURIComponent(refLabel)}/logs?${params}`,
        { signal: controller.signal },
      );
      setLogsPods(data.pods || []);
      if (data.selectedPod) setLogsPod(data.selectedPod);
      setLogsContainers(data.containers || []);
      if (container && (data.containers || []).includes(container)) setLogsContainer(container);
      setLogsBody(data.logs || "(No logs output yet)");
    } catch (err) {
      if ((err as Error).name === "AbortError") return;
      setLogsBody(`Error: ${errMessage(err, "Failed to load logs")}`);
    }
  };

  const openLogs = (obj: K8sResourceObject) => {
    const m = metaFor(obj);
    if (!m) return;
    const target = { meta: m, obj };
    setLogsTarget(target);
    setLogsPod("");
    setLogsContainer("");
    void fetchLogs(target, "", "");
  };

  if (!inspectable) {
    return (
      <p className="text-sm text-muted-foreground">
        {t("cluster.cluster.is.inspection.unavailable.status", {
          status: t(statusLabelKey(clusterStatus) || clusterStatus || "unknown"),
        })}
      </p>
    );
  }

  return (
    <>
    <div className="flex flex-col gap-4 xl:flex-row xl:items-start">
      {/* Kind rail (Lens-style navigation) */}
      <aside className="shrink-0 rounded-lg border bg-card p-3 xl:sticky xl:top-3 xl:w-60">
        <div className="relative mb-2">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={kindQuery}
            onChange={(e) => setKindQuery(e.target.value)}
            placeholder={t("resources.filterKinds")}
            aria-label={t("resources.filterKinds")}
            className="h-8 pl-8 text-sm"
          />
        </div>
        <nav
          className="flex max-h-56 gap-4 overflow-x-auto pb-1 lg:flex-col lg:overflow-x-visible lg:overflow-y-auto xl:max-h-[calc(100vh-240px)]"
          aria-label={t("common.resource.kind.built.in.crds")}
        >
          <div className="shrink-0">
            <button
              type="button"
              onClick={() => setKindSel(ALL_KINDS)}
              className={cn(
                "flex w-full min-w-40 items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-sm transition lg:min-w-0",
                allKinds ? "bg-accent font-semibold text-accent-foreground" : "hover:bg-accent/60",
              )}
            >
              <Layers className="h-4 w-4 shrink-0" />
              <span className="truncate">{t("inspector.all.kinds")}</span>
            </button>
          </div>
          {kindGroups.map((group) => {
            // Collapsed by default; a non-empty rail search forces
            // groups with matches open so results are visible.
            const open = Boolean(expandedGroups[group.id]) || kindQuery.trim() !== "";
            return (
              <div key={group.id} className="shrink-0">
                <button
                  type="button"
                  aria-expanded={open}
                  onClick={() =>
                    setExpandedGroups((prev) => ({ ...prev, [group.id]: !prev[group.id] }))
                  }
                  className="flex w-full cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-left transition hover:bg-accent/60"
                >
                  <ChevronRight
                    className={cn(
                      "h-3.5 w-3.5 shrink-0 text-muted-foreground transition-transform duration-200",
                      open && "rotate-90",
                    )}
                  />
                  <span className="flex-1 truncate text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
                    {t(group.labelKey)}
                  </span>
                  <span className="text-[10px] text-muted-foreground">{group.items.length}</span>
                </button>
                <div
                  className={cn(
                    "grid transition-[grid-template-rows] duration-200 ease-out",
                    open ? "grid-rows-[1fr]" : "grid-rows-[0fr]",
                  )}
                >
                  <div className="min-h-0 overflow-hidden">
                    <div className="grid gap-0.5 pt-0.5">
                      {group.items.map((r) => {
                        const active = !allKinds && meta && kindKey(r) === kindKey(meta);
                        return (
                          <button
                            key={kindKey(r)}
                            type="button"
                            onClick={() => setKindSel(kindKey(r))}
                            className={cn(
                              "flex w-full min-w-40 flex-col items-start rounded-md px-2.5 py-1.5 text-left transition lg:min-w-0",
                              active ? "bg-accent font-semibold text-accent-foreground" : "hover:bg-accent/60",
                            )}
                          >
                            <span className="flex w-full items-center justify-between gap-2">
                              <span className="truncate text-sm">{r.kind}</span>
                              {r.isCustom ? (
                                <span className="rounded bg-muted px-1 py-px font-mono text-[9px] font-semibold text-muted-foreground">
                                  CRD
                                </span>
                              ) : null}
                            </span>
                            <span className="truncate font-mono text-[10px] font-normal text-muted-foreground">
                              {r.group ? `${r.group}/${r.version}` : r.version}
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  </div>
                </div>
              </div>
            );
          })}
        </nav>
      </aside>

      <div className="min-w-0 flex-1">
        {/* Toolbar */}
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h3 className="truncate text-base font-semibold">
                {allKinds || !meta ? t("inspector.all.kinds") : meta.kind}
              </h3>
              <span className="rounded-full bg-accent px-2 py-0.5 text-[11px] font-semibold text-accent-foreground">
                {filtered.length}
              </span>
            </div>
            <p className="truncate font-mono text-[11px] text-muted-foreground">
              {allKinds || !meta
                ? t("inspector.all.kinds")
                : `${meta.group ? `${meta.group}/${meta.version}` : meta.version} · ${meta.namespaced ? "namespaced" : "cluster-scoped"}`}
            </p>
          </div>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <Select
              value={namespaceSel}
              items={[
                { value: "_all", label: "All Namespaces" },
                ...namespaces.map((ns) => ({ value: ns, label: ns })),
              ]}
              disabled={!allKinds && !meta?.namespaced}
              onValueChange={(v) => v && setNamespaceSel(v)}
            >
              <SelectTrigger className="w-44" aria-label={t("apps.namespace")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="_all">All Namespaces</SelectItem>
                {namespaces.map((ns) => (
                  <SelectItem key={ns} value={ns}>
                    {ns}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                type="search"
                value={search}
                placeholder={t("common.search.object.name")}
                aria-label={t("inspector.filter.by.name")}
                className="w-56 pl-8"
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
            <Button
              variant="outline"
              size="sm"
              disabled={listQuery.isFetching}
              onClick={() => void listQuery.refetch()}
            >
              <RefreshCw className={cn("mr-1 h-3.5 w-3.5", listQuery.isFetching && "animate-spin")} />
              {t("resources.refresh")}
            </Button>
          </div>
        </div>

        {statusCounts.size > 0 ? (
          <div className="mb-3 flex flex-wrap gap-1.5">
            <Button size="sm" variant={statusFilter === null ? "default" : "outline"} onClick={() => setStatusFilter(null)}>
              All ({searched.length})
            </Button>
            {[...statusCounts.entries()]
              .sort(([a], [b]) => a.localeCompare(b))
              .map(([s, c]) => (
                <Button
                  key={s}
                  size="sm"
                  variant={statusFilter === s ? "default" : "outline"}
                  onClick={() => setStatusFilter(statusFilter === s ? null : s)}
                >
                  {t(statusLabelKey(s) || "") || s} ({c})
                </Button>
              ))}
          </div>
        ) : null}

        <div className="max-h-[560px] overflow-auto rounded-lg border [&_[data-slot=table-container]]:overflow-visible">
          <Table>
            <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
              <TableRow>
                <TableHead>{sortHeader(t("inspector.name"), "name")}</TableHead>
                {allKinds ? <TableHead>{t("inspector.kind")}</TableHead> : null}
                <TableHead>{sortHeader(t("apps.namespace"), "namespace")}</TableHead>
                <TableHead>{sortHeader(t("inspector.status.summary"), "status")}</TableHead>
                <TableHead>{sortHeader(t("inspector.age"), "age")}</TableHead>
                <TableHead className="text-right">{t("update.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {listQuery.isPending ? (
                <TableRow>
                  <TableCell colSpan={allKinds ? 6 : 5} className="text-muted-foreground">
                    {meta ? t("inspector.loading.kind", { kind: meta.kind }) : t("inspector.loading.resources")}
                  </TableCell>
                </TableRow>
              ) : listQuery.isError ? (
                <TableRow>
                  <TableCell colSpan={allKinds ? 6 : 5} className="text-sm text-destructive">
                    {errMessage(listQuery.error, "Failed to load resources")}
                  </TableCell>
                </TableRow>
              ) : filtered.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={allKinds ? 6 : 5} className="text-muted-foreground">
                    No objects found.
                  </TableCell>
                </TableRow>
              ) : (
                filtered.map((obj) => {
                  const rowMeta = metaFor(obj);
                  const rowLogs = LOGGABLE_RESOURCES.has(rowMeta?.name || obj.resource || "");
                  const isSelected = selectedKey === objectKey(obj);
                  return (
                    <TableRow
                      key={objectKey(obj)}
                      onClick={() => setSelectedKey(isSelected ? null : objectKey(obj))}
                      className={cn("cursor-pointer", isSelected && "bg-accent/50 hover:bg-accent/60")}
                    >
                      <TableCell>
                        <span className="font-medium">{obj.name}</span>
                      </TableCell>
                      {allKinds ? <TableCell className="font-mono text-xs">{obj.kind}</TableCell> : null}
                      <TableCell>
                        {obj.namespace ? (
                          <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">{obj.namespace}</span>
                        ) : (
                          <span className="text-xs text-muted-foreground italic">cluster-scoped</span>
                        )}
                      </TableCell>
                      <TableCell>
                        {obj.status ? (
                          <StatusBadge status={entityBadgeStatus(obj.status)} label={obj.status} />
                        ) : (
                          "—"
                        )}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-muted-foreground">{obj.age || "—"}</TableCell>
                      <TableCell>
                        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
                          {rowLogs ? (
                            <Button variant="ghost" size="icon-sm" title="Logs" aria-label="Logs" onClick={() => openLogs(obj)}>
                              <ScrollText className="h-4 w-4" />
                            </Button>
                          ) : null}
                          {canWriteResources ? (
                            <>
                              <Button variant="ghost" size="icon-sm" title="Edit" aria-label="Edit" onClick={() => openEditor(obj)}>
                                <Pencil className="h-4 w-4" />
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                className="text-destructive hover:text-destructive"
                                title="Delete"
                                aria-label="Delete"
                                onClick={() => askDelete(obj)}
                              >
                                <Trash2 className="h-4 w-4" />
                              </Button>
                            </>
                          ) : null}
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })
              )}
            </TableBody>
          </Table>
        </div>
      </div>

      {selectedObj ? (
        <aside className="w-full shrink-0 rounded-lg border bg-card p-4 xl:w-80">
          <div className="mb-1 flex items-start justify-between gap-2">
            <div className="min-w-0">
              <p className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
                {selectedObj.kind}
                {(selectedObj.group || selectedObj.version)
                  ? ` · ${selectedObj.group ? `${selectedObj.group}/` : ""}${selectedObj.version || ""}`
                  : ""}
              </p>
              <h4 className="break-all text-base font-bold">{selectedObj.name}</h4>
            </div>
            <Button variant="ghost" size="icon-sm" aria-label="Close details" onClick={() => setSelectedKey(null)}>
              <X className="h-4 w-4" />
            </Button>
          </div>
          {selectedObj.status ? (
            <div className="mt-2">
              <StatusBadge status={entityBadgeStatus(selectedObj.status)} label={selectedObj.status} />
            </div>
          ) : null}
          <dl className="mt-3 grid grid-cols-[110px_1fr] gap-x-3 gap-y-1.5 text-sm">
            <dt className="text-muted-foreground">{t("apps.namespace")}</dt>
            <dd className="break-words">{selectedObj.namespace || "cluster-scoped"}</dd>
            <dt className="text-muted-foreground">{t("inspector.age")}</dt>
            <dd>{selectedObj.age || "—"}</dd>
          </dl>
          <p className="mt-4 mb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
            Labels
          </p>
          {selectedLabels.length > 0 ? (
            <div className="flex flex-wrap gap-1">
              {selectedLabels.map(([k, v]) => (
                <span key={k} className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px]">
                  {k}={v}
                </span>
              ))}
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">—</p>
          )}
          <div className="mt-4 flex flex-wrap gap-1.5">
            {LOGGABLE_RESOURCES.has(metaFor(selectedObj)?.name || selectedObj.resource || "") ? (
              <Button variant="outline" size="sm" onClick={() => openLogs(selectedObj)}>
                <ScrollText className="mr-1 h-3.5 w-3.5" />
                Logs
              </Button>
            ) : null}
            <Button variant="outline" size="sm" onClick={() => openEditor(selectedObj)}>
              <FileCode2 className="mr-1 h-3.5 w-3.5" />
              YAML
            </Button>
            {canWriteResources ? (
              <Button variant="destructive" size="sm" onClick={() => askDelete(selectedObj)}>
                <Trash2 className="mr-1 h-3.5 w-3.5" />
                Delete
              </Button>
            ) : null}
          </div>
          {selectedYaml ? (
            <>
              <p className="mt-4 mb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
                YAML
              </p>
              <HighlightedYaml code={selectedYaml} />
            </>
          ) : null}
        </aside>
      ) : null}
    </div>

      {/* Manifest editor */}
      <Dialog
        open={editing !== null}
        onOpenChange={(next) => {
          if (!next) setEditing(null);
        }}
      >
        <DialogContent className="flex h-[min(720px,90vh)] max-h-[90vh] w-full flex-col sm:max-w-4xl">
          <DialogHeader className="shrink-0">
            <DialogTitle>
              {editing ? `Edit ${editing.obj.kind}: ${editing.obj.name} (YAML)` : ""}
            </DialogTitle>
          </DialogHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-2">
            {editorError ? (
              <p className="shrink-0 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive">
                {editorError}
              </p>
            ) : null}
            <YamlEditor
              readOnly={!canWriteResources}
              className="min-h-0 flex-1"
              value={editorText}
              ariaLabel="YAML manifest"
              onChange={setEditorText}
            />
          </div>
          <DialogFooter className="shrink-0">
            <Button variant="outline" onClick={() => setEditing(null)}>
              {t("settings.cancel")}
            </Button>
            <Button disabled={!canWriteResources || saveManifest.isPending} onClick={onSaveManifest}>
              {saveManifest.isPending ? "Saving..." : t("inspector.save.changes")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Pod logs modal */}
      <Dialog
        open={logsTarget !== null}
        onOpenChange={(next) => {
          if (!next) {
            logsAbortRef.current?.abort();
            setLogsTarget(null);
          }
        }}
      >
        <DialogContent className="max-w-3xl sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>
              {logsTarget
                ? `Logs (${logsTarget.obj.kind}): ${logsTarget.obj.namespace || "default"}/${logsTarget.obj.name}`
                : ""}
            </DialogTitle>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="flex flex-wrap items-center gap-2">
              {logsPods.length > 1 ? (
                <Select
                  value={logsPod}
                  items={logsPods.map((p) => ({ value: p, label: p }))}
                  onValueChange={(v) => {
                    if (v && logsTarget) {
                      setLogsPod(v);
                      void fetchLogs(logsTarget, v, logsContainer);
                    }
                  }}
                >
                  <SelectTrigger className="w-64" aria-label="Pod">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {logsPods.map((p) => (
                      <SelectItem key={p} value={p}>
                        {p}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : null}
              {logsContainers.length > 1 ? (
                <Select
                  value={logsContainer}
                  items={logsContainers.map((c) => ({ value: c, label: c }))}
                  onValueChange={(v) => {
                    if (v !== null && logsTarget) {
                      setLogsContainer(v);
                      void fetchLogs(logsTarget, logsPod, v);
                    }
                  }}
                >
                  <SelectTrigger className="w-52" aria-label="Container">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {logsContainers.map((c) => (
                      <SelectItem key={c} value={c}>
                        {c}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : null}
              <Button
                variant="outline"
                size="sm"
                className="gap-1"
                onClick={() => logsTarget && void fetchLogs(logsTarget, logsPod, logsContainer)}
              >
                <RefreshCw className="h-3.5 w-3.5" />
                Refresh
              </Button>
            </div>
            <LogLines text={logsBody} className="max-h-[55vh]" />
          </div>
        </DialogContent>
      </Dialog>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </>
  );
}
