import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import yaml from "yaml";
import { ArrowLeft, ChevronDown, ChevronRight, Copy, Eye, ListTree, Network } from "lucide-react";
import { KindIcon } from "@/components/kindIcons";
import { toast } from "sonner";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import { cleanK8sObject, type K8sObjectMeta } from "@/lib/inspect";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import {
  buildResourceTree,
  flattenTree,
  objectHealth,
  treeToGraph,
  type AppNodeStatus,
  type GraphNode,
  NODE_STATUS_COLOR,
  type ObjectItem,
  type TreeNode,
} from "@/lib/structure";
import { StructureGraph } from "@/components/StructureGraph";
import { ResourceDetailPanel } from "@/features/inspector/ResourceDetailPanel";

const HEALTH_COLOR: Record<string, string> = {
  healthy: "var(--success)",
  progressing: "var(--warn)",
  failed: "var(--danger)",
  unknown: "var(--muted-foreground)",
};


/**
 * One app's objects: a Graph/List switch (the same graph component as the app
 * dependency scope), the ownership list with status dots and kind chips, and
 * a shared resource detail panel with the selected object's manifest.
 */
export function ResourceTree({ objects, refLabel, onBack }: { objects: ObjectItem[]; refLabel: string; onBack?: () => void }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const canWrite = usePermission(PERMS.resourcesWrite);
  const [mode, setMode] = useState<"graph" | "list">("graph");
  const [query, setQuery] = useState("");
  const [kindFilter, setKindFilter] = useState<string | null>(null);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<TreeNode | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [logsTarget, setLogsTarget] = useState<ObjectItem | null>(null);
  const [logsText, setLogsText] = useState("");
  const [logsLoading, setLogsLoading] = useState(false);

  const roots = useMemo(() => buildResourceTree(objects), [objects]);
  const graph = useMemo(() => treeToGraph(roots, expandedGroups), [roots, expandedGroups]);

  const nodeByUid = useMemo(() => {
    const m = new Map<string, TreeNode>();
    const walk = (n: TreeNode) => {
      m.set(n.uid, n);
      n.children.forEach(walk);
    };
    roots.forEach(walk);
    return m;
  }, [roots]);

  // Only vanilla Kubernetes kinds get an icon: CRDs and custom resources
  // keep the neutral square.
  const iconFor = (n: GraphNode) => {
    const item = nodeByUid.get(n.id)?.item;
    if (!item) return null;
    // The icon matches the node border (status), not the kind palette.
    const color = NODE_STATUS_COLOR[(n.status ?? "unknown") as AppNodeStatus];
    return <KindIcon kind={item.kind} group={item.group} size={22} color={color} />;
  };

  const kinds = useMemo(() => {
    const counts = new Map<string, number>();
    const walk = (n: TreeNode) => {
      counts.set(n.item.kind, (counts.get(n.item.kind) ?? 0) + 1);
      n.children.forEach(walk);
    };
    roots.forEach(walk);
    return [...counts.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [roots]);

  const flat = useMemo(() => flattenTree(roots, collapsed), [roots, collapsed]);

  const q = query.trim().toLowerCase();
  const rows = flat.filter(({ node }) => {
    if (kindFilter && node.item.kind !== kindFilter) return false;
    if (!q) return true;
    return `${node.item.kind} ${node.item.name} ${node.item.namespace ?? ""}`
      .toLowerCase()
      .includes(q);
  });

  // Graph mode: the filter box doubles as search-to-zoom.
  const focusId = useMemo(() => {
    if (mode !== "graph") return null;
    const q = query.trim().toLowerCase();
    if (!q) return null;
    const matches = graph.nodes.filter((n) => `${n.label} ${n.sub ?? ""}`.toLowerCase().includes(q));
    const best =
      matches.find((n) => n.label.toLowerCase() === q) ??
      matches.find((n) => n.label.toLowerCase().startsWith(q)) ??
      matches[0];
    return best?.id ?? null;
  }, [mode, query, graph.nodes]);

  const toggle = (uid: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(uid)) next.delete(uid);
      else next.add(uid);
      return next;
    });

  const selectedYaml = useMemo(() => {
    if (!selected) return "";
    return yaml.stringify(cleanK8sObject(selected.item.raw));
  }, [selected]);

  const copyYaml = async () => {
    if (!selected) return;
    await navigator.clipboard.writeText(selectedYaml);
    toast.success(t("structure.copied"));
  };

  const openLogs = async (item: ObjectItem) => {
    setLogsTarget(item);
    setLogsLoading(true);
    setLogsText("");
    try {
      const data = await api.get<{ logs: string }>(
        `/api/clusters/${encodeURIComponent(refLabel)}/pods/${encodeURIComponent(item.namespace ?? "default")}/${encodeURIComponent(item.name)}/logs?tail=1000`,
      );
      setLogsText(data.logs ?? "");
    } catch (err) {
      setLogsText(err instanceof Error ? err.message : String(err));
    } finally {
      setLogsLoading(false);
    }
  };

  const askDelete = (item: ObjectItem) => {
    setConfirm({
      title: `Delete ${item.kind} ${item.name}?`,
      message: "The object is removed from the cluster. This cannot be undone.",
      confirmText: "Delete",
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        const params = new URLSearchParams({
          group: item.group ?? "",
          version: item.version ?? "",
          resource: item.resource ?? "",
          namespace: item.namespace ?? "",
          namespaced: String(!!item.namespace),
          object: item.name,
        });
        try {
          await api.del(`/api/clusters/${encodeURIComponent(refLabel)}/resources?${params.toString()}`);
          toast.success(`Deleted ${item.kind} ${item.name}`);
          setSelected(null);
          void queryClient.invalidateQueries({ queryKey: ["app-tree"] });
        } catch (err) {
          toast.error(err instanceof Error ? err.message : String(err));
        }
      },
    });
  };

  const meta = selected?.item.raw?.metadata as K8sObjectMeta | undefined;
  const labels = meta?.labels;
  const annotations = meta?.annotations;

  return (
    <div className={selected ? "grid gap-3 lg:grid-cols-[minmax(0,1fr)_380px]" : "grid gap-3"}>
      <div className="rounded-lg border bg-card">
        <div className="flex flex-wrap items-center gap-2 border-b p-2.5">
          {onBack ? (
            <Button variant="outline" size="sm" onClick={onBack}>
              <ArrowLeft className="mr-1 h-4 w-4" />
              {t("structure.back")}
            </Button>
          ) : null}
          {mode === "list"
            ? kinds.map(([kind, count]) => (
                <Button
                  key={kind}
                  size="sm"
                  variant={kindFilter === kind ? "default" : "outline"}
                  onClick={() => setKindFilter((cur) => (cur === kind ? null : kind))}
                >
                  {kind} {count}
                </Button>
              ))
            : null}
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("structure.search")}
              aria-label={t("structure.search")}
              className="w-[220px]"
            />
              <div className="flex rounded-md border p-0.5" role="group" aria-label="View mode">
                <Button
                  size="sm"
                  variant={mode === "graph" ? "default" : "ghost"}
                  className="h-7 gap-1 px-2"
                  onClick={() => setMode("graph")}
                >
                  <Network className="h-3.5 w-3.5" />
                  {t("structure.view.graph")}
                </Button>
                <Button
                  size="sm"
                  variant={mode === "list" ? "default" : "ghost"}
                  className="h-7 gap-1 px-2"
                  onClick={() => setMode("list")}
                >
                  <ListTree className="h-3.5 w-3.5" />
                  {t("structure.view.list")}
                </Button>
              </div>          </div>
        </div>

        {mode === "graph" ? (
          <div>
            {graph.nodes.length === 0 ? (
              <p className="p-3 text-sm text-muted-foreground">{t("structure.no.objects")}</p>
            ) : (
              <StructureGraph
                frameless
                iconFor={iconFor}
                focusId={focusId}
                nodes={graph.nodes}
                edges={graph.edges}
                onSelect={(n) => {
                  if (n.id.startsWith("group:")) {
                    setExpandedGroups((prev) => {
                      const next = new Set(prev);
                      if (next.has(n.id)) next.delete(n.id);
                      else next.add(n.id);
                      return next;
                    });
                    return;
                  }
                  const found = findNode(roots, n.id);
                  if (found) setSelected(found);
                }}
                selectable={() => true}
              />
            )}
          </div>
        ) : (
          <div className="max-h-[480px] overflow-auto p-1.5">
            {rows.length === 0 ? (
              <p className="p-3 text-sm text-muted-foreground">{t("structure.no.objects")}</p>
            ) : (
              rows.map(({ node, depth }) => {
                const health = objectHealth(node.item);
                return (
                  <div
                    key={node.uid}
                    role="button"
                    tabIndex={0}
                    onClick={() => setSelected(node)}
                    onKeyDown={(e) => e.key === "Enter" && setSelected(node)}
                    className={`flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm hover:bg-accent ${selected?.uid === node.uid ? "bg-accent" : ""}`}
                    style={{ paddingLeft: 8 + depth * 22 }}
                  >
                    {node.children.length > 0 ? (
                      <span
                        role="button"
                        tabIndex={-1}
                        aria-label={collapsed.has(node.uid) ? "expand" : "collapse"}
                        onClick={(e) => {
                          e.stopPropagation();
                          toggle(node.uid);
                        }}
                      >
                        {collapsed.has(node.uid) ? (
                          <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />
                        ) : (
                          <ChevronDown className="h-3.5 w-3.5 text-muted-foreground" />
                        )}
                      </span>
                    ) : (
                      <span className="w-3.5" />
                    )}
                    <span
                      className="h-2 w-2 shrink-0 rounded-full"
                      style={{ background: HEALTH_COLOR[health] }}
                      aria-label={health}
                    />
                    <span className="shrink-0 rounded border px-1 font-mono text-[10px] text-muted-foreground">
                      {node.item.kind}
                    </span>
                    <span className="truncate font-mono text-xs">{node.item.name}</span>
                    {node.item.status ? (
                      <span className="ml-auto shrink-0 truncate pl-2 text-[10px] text-muted-foreground">
                        {node.item.status}
                      </span>
                    ) : null}
                  </div>
                );
              })
            )}
          </div>
        )}
      </div>

      {selected ? (
        <ResourceDetailPanel
          kind={selected.item.kind}
          group={selected.item.group}
          version={selected.item.version}
          name={selected.item.name}
          namespace={selected.item.namespace}
          refLabel={refLabel}
          age={selected.item.age}
          status={selected.item.status}
          labels={labels ? Object.entries(labels) : []}
          annotations={annotations ? Object.entries(annotations) : []}
          yaml={selectedYaml}
          onClose={() => setSelected(null)}
          actions={
            <>
              <Button variant="outline" size="sm" onClick={() => void copyYaml()}>
                <Copy className="mr-1 h-3.5 w-3.5" />
                {t("structure.copy.yaml")}
              </Button>
              {selected.item.kind === "Pod" ? (
                <Button variant="outline" size="sm" onClick={() => void openLogs(selected.item)}>
                  <Eye className="mr-1 h-3.5 w-3.5" />
                  Logs
                </Button>
              ) : null}
              {canWrite ? (
                <Button variant="destructive" size="sm" onClick={() => askDelete(selected.item)}>
                  Delete
                </Button>
              ) : null}
            </>
          }
        />
      ) : null}

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />

      <Dialog open={!!logsTarget} onOpenChange={(v) => (v ? null : setLogsTarget(null))}>
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>
              Logs: {logsTarget?.namespace}/{logsTarget?.name}
            </DialogTitle>
          </DialogHeader>
          <pre className="max-h-[60vh] overflow-auto rounded-md bg-[var(--surface-code)] p-3 font-mono text-[11px] leading-relaxed text-slate-300">
            {logsLoading ? "Loading…" : logsText || "No logs."}
          </pre>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function findNode(nodes: TreeNode[], uid: string): TreeNode | null {
  for (const n of nodes) {
    if (n.uid === uid) return n;
    const child = findNode(n.children, uid);
    if (child) return child;
  }
  return null;
}
