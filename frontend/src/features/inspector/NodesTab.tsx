import { useEffect, useMemo, useRef, useState } from "react";
import { Plus, Ban, LockOpen, ArrowDownToLine, Trash2 } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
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
import { useT } from "@/i18n";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { AddNodeDialog, type AddNodeDisk, type AddNodeForm } from "./AddNodeDialog";
import { api } from "@/lib/api";
import {
  formatK8sMemory,
  parseK8sMemoryBytes,
  type InspectData,
  type InspectNode,
} from "@/lib/inspect";
import type { ClusterRecord } from "@/lib/cluster";
import { clusterPool, poolForRole, poolVM } from "@/lib/clusterConfig";
import { pick } from "@/lib/utils";
import { Tile } from "@/components/Tile";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import type {
  DrydockInfo,
  NetworkSpec,
  SchemaField as SchemaFieldDef,
} from "@/lib/deploy";
import { StatusBadge } from "@/components/StatusBadge";
import { usePermission, PERMS } from "@/lib/perms";
import {
  BareMetalHostsPanel,
  type BareMetalHost,
} from "@/features/inspector/BareMetalHostsPanel";
import { cn } from "@/lib/utils";
import { errText } from "@/lib/errors";

function poolVmDefaults(cluster: ClusterRecord | undefined, role: string) {
  const pool = clusterPool(cluster?.config, poolForRole(role));
  const vm = poolVM(pool);
  const disks: AddNodeDisk[] = (Array.isArray(vm.disks) ? vm.disks : []).map((d) => {
    const disk = d as Record<string, unknown>;
    return {
      sizeGB: Number(pick(disk, "sizeGB", "SizeGB")) || 0,
      params: { ...(pick<Record<string, string>>(disk, "diskConfig", "DiskConfig") ?? {}) },
    };
  });
  const networks: NetworkSpec[] = (
    Array.isArray(vm.networks) ? vm.networks : Array.isArray(vm.Networks) ? vm.Networks : []
  ).map((n) => {
    const net = n as Record<string, unknown>;
    return {
      ip: pick<string>(net, "ip", "IP") ?? "",
      params: { ...(pick<Record<string, string>>(net, "networkConfig", "NetworkConfig") ?? {}) },
    };
  });
  return {
    cpu: vm.cpu ?? vm.CPU,
    ram: vm.ram ?? vm.RAM,
    template: vm.template ?? vm.Template ?? "",
    disks,
    networks,
  };
}

/**
 * Nodes & Compute tab (legacy inspector-nodes.html + nodes.js
 * parity): capacity tiles, bulk-select toolbar (cordon/uncordon/
 * drain/remove), per-node actions, Add Node modal with pool
 * defaults from the stored cluster config.
 */
export function NodesTab({
  refLabel,
  data,
  cluster,
  onRefresh,
}: {
  refLabel: string;
  data: InspectData | undefined;
  cluster?: ClusterRecord;
  onRefresh: () => void;
}) {
  const { t } = useT();
  const canWriteBaremetal = usePermission(PERMS.baremetalWrite);
  const canReadBaremetal = usePermission(PERMS.baremetalRead);
  const canManageNodes = usePermission(PERMS.nodesManage);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [bmOpen, setBmOpen] = useState(false);
  const [bmHostId, setBmHostId] = useState<string>("");
  const [addForm, setAddForm] = useState<AddNodeForm>({
    role: "worker",
    cpu: 2,
    ram: 4096,
    template: "",
    disks: [{ sizeGB: 20, params: {} }],
    networks: [],
  });

  // Per-node schema (disk/network params) for the cluster's drydock.
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
    enabled: addOpen,
  });
  const perNodeSchema =
    (drydocksQuery.data ?? []).find((d) => d.name === cluster?.platform)
      ?.perNodeSchema ?? [];
  const diskSchema: SchemaFieldDef[] = perNodeSchema.filter(
    (f) => f.target === "disk",
  );
  const networkSchema: SchemaFieldDef[] = perNodeSchema.filter(
    (f) => f.target === "network",
  );

  const nodes = useMemo(() => data?.nodes ?? [], [data]);
  // External (imported) clusters have no HarborMaster-managed nodes.
  const isExternal = cluster?.platform === "external";

  // Prune selection of nodes that disappeared from the cluster.
  const [prevNodes, setPrevNodes] = useState(nodes);
  if (nodes !== prevNodes) {
    setPrevNodes(nodes);
    setSelected((prev) => {
      const names = new Set(nodes.map((n) => n.name));
      const next = new Set([...prev].filter((n) => names.has(n)));
      return next.size === prev.size ? prev : next;
    });
  }

  const nodeSort = useTableSort<"name" | "status" | "roles" | "ip" | "capacity" | "gpu" | "kubelet">("name");
  const sortedNodes = sortRows(nodes, nodeSort.sortDir, (n) => {
    switch (nodeSort.sortKey) {
      case "status":
        return n.status ?? "";
      case "roles":
        return n.roles ?? "";
      case "ip":
        return n.internalIP ?? "";
      case "capacity":
        return parseInt(n.cpuCapacity || "", 10) || 0;
      case "gpu":
        return n.gpuAllocatable ?? 0;
      case "kubelet":
        return n.kubeletVersion ?? "";
      default:
        return n.name ?? "";
    }
  });
  const readyCount = nodes.filter((n) => String(n.status || "").startsWith("Ready")).length;
  let totalCores = 0;
  let totalMemBytes = 0;
  for (const n of nodes) {
    totalCores += parseInt(n.cpuCapacity || "", 10) || 0;
    totalMemBytes += parseK8sMemoryBytes(n.memoryCapacity) || 0;
  }
  const totalMemGiB = totalMemBytes / 1024 ** 3;

  const selectedNodes = nodes.filter((n) => selected.has(n.name));
  const hasSchedulable = selectedNodes.some((n) => !n.unschedulable);
  const hasCordoned = selectedNodes.some((n) => n.unschedulable);
  const allChecked = nodes.length > 0 && selectedNodes.length === nodes.length;

  const toggleNode = (name: string, checked: boolean) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (checked) next.add(name);
      else next.delete(name);
      return next;
    });
  const toggleAll = (checked: boolean) =>
    setSelected(checked ? new Set(nodes.map((n) => n.name)) : new Set());

  const nodeAction = useMutation({
    mutationFn: async ({ node, action }: { node: InspectNode; action: string }) =>
      api.post(
        `/api/clusters/${encodeURIComponent(refLabel)}/nodes/${encodeURIComponent(node.name)}/${encodeURIComponent(action)}`,
      ),
    onSuccess: (_data, vars) => {
      toast.success(
        t("nodes.node.completed.node.action", { node: vars.node.name, action: vars.action }),
      );
      onRefresh();
    },
    onError: (err, vars) => {
      toast.error(errText(err, t("nodes.failed.to.node.action", { action: vars.action })));
    },
  });

  const deleteNode = useMutation({
    mutationFn: async (node: InspectNode) =>
      api.del(
        `/api/clusters/${encodeURIComponent(refLabel)}/nodes/${encodeURIComponent(node.name)}`,
      ),
    onSuccess: (_data, node) => {
      toast.warning(t("nodes.deleting.node.watch.the.job.status.node", { node: node.name }));
      setSelected((prev) => {
        const next = new Set(prev);
        next.delete(node.name);
        return next;
      });
      onRefresh();
    },
    onError: (err) => toast.error(errText(err, t("nodes.failed.to.delete.node"))),
  });

  const bulkDelete = useMutation({
    mutationFn: async (targets: string[]) =>
      api.post(`/api/clusters/${encodeURIComponent(refLabel)}/nodes/bulk-delete`, {
        nodes: targets,
      }),
    onSuccess: (_data, targets) => {
      toast.warning(t("nodes.deleting.node.vm.s.watch.the.count", { count: targets.length }));
      setSelected(new Set());
      onRefresh();
    },
    onError: (err) => toast.error(errText(err, t("nodes.failed.to.delete.nodes"))),
  });

  const addNode = useMutation({
    mutationFn: async () => {
      const disks = addForm.disks
        .filter((d) => Number.isFinite(d.sizeGB) && d.sizeGB > 0)
        .map((d) => ({
          sizeGB: d.sizeGB,
          ...(Object.keys(d.params ?? {}).length > 0
            ? { diskConfig: { ...d.params } }
            : {}),
        }));
      const networks = addForm.networks.map((n) => ({
        ip: n.ip.trim(),
        ...(Object.keys(n.params ?? {}).length > 0
          ? { networkConfig: { ...n.params } }
          : {}),
      }));
      return api.post<{ node?: string }>(`/api/clusters/${encodeURIComponent(refLabel)}/nodes`, {
        role: addForm.role,
        cpu: addForm.cpu,
        ram: addForm.ram,
        disks,
        networks,
        template: addForm.template.trim(),
      });
    },
    onSuccess: (resp) => {
      setAddOpen(false);
      toast.success(
        t("nodes.adding.node.watch.the.job.status.node.role", {
          node: resp?.node || "",
          role: addForm.role,
        }),
      );
      onRefresh();
    },
    onError: (err) => toast.error(errText(err, t("nodes.failed.to.add.node"))),
  });

  // Manual bare-metal add: pick a free inventory host and join it.
  // (Bare-metal hosts are fixed capacity — never autoscaled.)
  const bmHostsQuery = useQuery<BareMetalHost[]>({
    queryKey: ["baremetal-hosts"],
    queryFn: () => api.get<BareMetalHost[]>("/api/baremetal-hosts"),
    enabled: bmOpen,
  });
  const freeBmHosts = (bmHostsQuery.data ?? []).filter((h) => h.state === "free");

  const addBaremetalNode = useMutation({
    mutationFn: async () =>
      api.post<{ node?: string }>(
        `/api/clusters/${encodeURIComponent(refLabel)}/baremetal-nodes`,
        { hostId: bmHostId },
      ),
    onSuccess: (resp) => {
      setBmOpen(false);
      setBmHostId("");
      toast.success(t("nodes.baremetal.added", { name: resp?.node || "" }));
      onRefresh();
    },
    onError: (err) => toast.error(errText(err, t("nodes.failed.to.add.node"))),
  });

  const originByName = useMemo(() => {
    const m = new Map<string, string>();
    for (const n of cluster?.nodes ?? []) {
      const name = n.name || n.Name || "";
      if (name && n.origin) m.set(name, n.origin);
    }
    return m;
  }, [cluster]);

  const askNodeAction = (node: InspectNode, action: string) => {
    setConfirm({
      title: t("nodes.node.action.action", { action: action.toUpperCase() }),
      message: t("nodes.execute.on.node.action.node", { action, node: node.name }),
      confirmText: t("nodes.run.action", { action }),
      variant: action === "drain" ? "danger" : "primary",
      onConfirm: async () => {
        setConfirm(null);
        await nodeAction.mutateAsync({ node, action });
      },
    });
  };

  const askDeleteNode = (node: InspectNode) => {
    setConfirm({
      title: t("nodes.delete.node.vm"),
      message: t("nodes.delete.vm.the.node.will.be.node", { node: node.name }),
      confirmText: t("nodes.delete.vm"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteNode.mutateAsync(node);
      },
    });
  };

  const askBulk = (action: "cordon" | "uncordon" | "drain") => {
    const targets = [...selected];
    if (!targets.length) return;
    const titleKey =
      action === "cordon"
        ? "nodes.cordon.selected.nodes"
        : action === "uncordon"
          ? "nodes.uncordon.selected.nodes"
          : "nodes.drain.selected.nodes";
    const verbKey =
      action === "cordon"
        ? "nodes.cordoned"
        : action === "uncordon"
          ? "nodes.uncordoned"
          : "nodes.drained";
    setConfirm({
      title: t(titleKey),
      message: t("nodes.selected.node.s.verb.count.targets", {
        verb: t(verbKey),
        count: targets.length,
        targets: targets.join(", "),
      }),
      confirmText: t(titleKey),
      variant: action === "uncordon" ? "primary" : "warn",
      onConfirm: async () => {
        setConfirm(null);
        for (const name of targets) {
          try {
            await api.post(
              `/api/clusters/${encodeURIComponent(refLabel)}/nodes/${encodeURIComponent(name)}/${action}`,
            );
          } catch (err) {
            toast.error(
              t("nodes.failed.on.node.message", {
                node: name,
                message: errText(err, ""),
              }),
            );
            return;
          }
        }
        toast.success(
          t("nodes.completed.for.node.s.verb.count", {
            verb: t(verbKey),
            count: targets.length,
          }),
        );
        onRefresh();
      },
    });
  };

  const askBulkDelete = () => {
    const targets = [...selected];
    if (!targets.length) return;
    setConfirm({
      title: t("nodes.delete.selected.node.vms"),
      message: t("nodes.delete.node.vm.s.permanently.each.count.targets", {
        count: targets.length,
        targets: targets.join(", "),
      }),
      confirmText: t("nodes.delete.vms"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await bulkDelete.mutateAsync(targets);
      },
    });
  };

  const openAddNode = () => {
    applyRoleDefaults("worker");
    setAddOpen(true);
  };

  const applyRoleDefaults = (role: string) => {
    const d = poolVmDefaults(cluster, role);
    setAddForm({
      role,
      cpu: Number(d.cpu) || 2,
      ram: Number(d.ram) || 4096,
      template: String(d.template || ""),
      disks: d.disks.length ? d.disks : [{ sizeGB: 0, params: {} }],
      networks: d.networks,
    });
  };

  const submitAddNode = () => {
    if (!addForm.cpu || addForm.cpu < 1) {
      toast.error(t("nodes.cpu.must.be.at.least.1"));
      return;
    }
    if (!addForm.ram || addForm.ram < 256) {
      toast.error(t("nodes.ram.must.be.at.least.256"));
      return;
    }
    addNode.mutate();
  };

  return (
    <div>
      <div className="mb-4 grid gap-3 sm:grid-cols-3">
        <Tile label={t("nodes.cluster.nodes")}>
          {readyCount} / {nodes.length} Ready
        </Tile>
        <Tile label={t("nodes.total.cpu.capacity")}>{totalCores} vCPU</Tile>
        <Tile label={t("nodes.total.memory.capacity")}>{`${totalMemGiB.toFixed(1)} GiB`}</Tile>
      </div>

      {canManageNodes && !isExternal ? (
        <div className="mb-3 flex justify-end gap-2">
          <Button variant="outline" onClick={() => setBmOpen(true)}><Plus />
            {t("nodes.add.baremetal")}
          </Button>
          {cluster?.platform !== "existing" ? (
            <Button onClick={openAddNode}><Plus />{t("nodes.add.node.3")}</Button>
          ) : null}
        </div>
      ) : null}

      {canManageNodes && selected.size >= 1 ? (
        <div
          role="region"
          aria-label={t("common.bulk.node.actions")}
          className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2"
        >
          <span aria-live="polite" className="text-sm">
            <strong>{selected.size}</strong> node(s) selected
          </span>
          <div className="flex flex-wrap gap-2">
            {hasSchedulable && !hasCordoned ? (
              <Button variant="outline" size="sm" onClick={() => askBulk("cordon")}><Ban />
                {t("nodes.cordon.selected")}
              </Button>
            ) : null}
            {hasCordoned && !hasSchedulable ? (
              <Button variant="outline" size="sm" onClick={() => askBulk("uncordon")}><LockOpen />
                {t("nodes.uncordon.selected")}
              </Button>
            ) : null}
            <Button
              variant="destructive"
              size="sm"
              onClick={() => askBulk("drain")}
            ><ArrowDownToLine />
              {t("nodes.drain.selected")}
            </Button>
            {!isExternal ? (
              <Button variant="destructive" size="sm" onClick={askBulkDelete}><Trash2 />
                {t("nodes.remove.selected")}
              </Button>
            ) : null}
          </div>
        </div>
      ) : null}

      <div className="overflow-hidden rounded-lg border">
        <Table>
          <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
            <TableRow>
              <TableHead className="w-9 text-center">
                <SelectAllCheckbox
                  checked={allChecked}
                  indeterminate={selected.size > 0 && !allChecked}
                  onCheckedChange={(v) => toggleAll(v === true)}
                  label={t("common.select.all.nodes")}
                />
              </TableHead>
              <TableHead>
                <SortHeader label={t("common.node.name")} sortKey="name" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead>
                <SortHeader label={t("update.status")} sortKey="status" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead>
                <SortHeader label={t("ui.roles")} sortKey="roles" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead>
                <SortHeader label={t("nodes.internal.ip")} sortKey="ip" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead>
                <SortHeader label={t("nodes.cpu.ram")} sortKey="capacity" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead>
                <SortHeader label={t("nodes.gpu")} sortKey="gpu" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead>
                <SortHeader label={t("nodes.kubelet")} sortKey="kubelet" activeKey={nodeSort.sortKey} dir={nodeSort.sortDir} onSort={nodeSort.toggleSort} />
              </TableHead>
              <TableHead className="text-right">{t("update.actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {nodes.length === 0 ? (
              <TableRow>
                <TableCell colSpan={9} className="text-muted-foreground">
                  {t("nodes.loading.nodes")}
                </TableCell>
              </TableRow>
            ) : (
              sortedNodes.map((n) => {
                const action = n.unschedulable ? "uncordon" : "cordon";
                const label = n.unschedulable ? "Uncordon" : "Cordon";
                const checked = selected.has(n.name);
                return (
                  <TableRow key={n.name}>
                    <TableCell className="text-center">
                      <Checkbox
                        checked={checked}
                        aria-label={n.name}
                        onCheckedChange={(v) => toggleNode(n.name, v === true)}
                      />
                    </TableCell>
                    <TableCell>
                      <strong>{n.name}</strong>
                      {originByName.get(n.name) === "baremetal" ? (
                        <span className="ml-2 rounded-full bg-muted px-1.5 py-0.5 text-[10px] font-semibold uppercase">
                          {t("nodes.baremetal.badge")}
                        </span>
                      ) : null}
                    </TableCell>
                    <TableCell>
                      <StatusBadge
                        status={String(n.status).startsWith("Ready") ? "ready" : "failed"}
                        label={n.status}
                      />
                    </TableCell>
                    <TableCell>{n.roles}</TableCell>
                    <TableCell>
                      <span className="tabular-nums">{n.internalIP}</span>
                    </TableCell>
                    <TableCell>
                      {n.cpuCapacity} CPU / {formatK8sMemory(n.memoryCapacity)}
                    </TableCell>
                    <TableCell className="tabular-nums">
                      {(n.gpuAllocatable ?? 0) > 0 ? (
                        <>
                          {n.gpuAllocated ?? 0} / {n.gpuAllocatable}{" "}
                          <span className="text-xs text-muted-foreground">GPU</span>
                        </>
                      ) : (
                        <span className="text-xs text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell>{n.kubeletVersion}</TableCell>
                    <TableCell>
                      <div
                        className={cn(
                          "flex justify-end gap-1.5",
                          !canManageNodes && "hidden",
                        )}
                      >
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => askNodeAction(n, action)}
                        >
                          {label}
                        </Button>
                        <Button
                          variant="destructive"
                          size="sm"
                          onClick={() => askNodeAction(n, "drain")}
                        ><ArrowDownToLine />
                          Drain
                        </Button>
                        {!isExternal ? (
                          <Button
                            variant="destructive"
                            size="sm"
                            title={
                              originByName.get(n.name) === "baremetal"
                                ? t("nodes.baremetal.delete.title")
                                : "Delete VM via drydock plugin"
                            }
                            onClick={() => askDeleteNode(n)}
                          ><Trash2 />
                            Delete
                          </Button>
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

      {/* Bare-metal host inventory (global pool; hosts join this
          cluster via Add bare-metal host above). */}
      {canReadBaremetal && !isExternal ? (
        <div className="mt-6">
          <BareMetalHostsPanel readOnly={!canWriteBaremetal} />
        </div>
      ) : null}



      <AddNodeDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        form={addForm}
        onFormChange={setAddForm}
        onRoleChange={applyRoleDefaults}
        diskSchema={diskSchema}
        networkSchema={networkSchema}
        bmOpen={bmOpen}
        onBmOpenChange={setBmOpen}
        bmHostId={bmHostId}
        onBmHostIdChange={setBmHostId}
        freeBmHosts={freeBmHosts}
        onSubmitVm={submitAddNode}
        submittingVm={addNode.isPending}
        onSubmitBaremetal={() => addBaremetalNode.mutate()}
        submittingBm={addBaremetalNode.isPending}
      />
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}

function SelectAllCheckbox({
  checked,
  indeterminate,
  onCheckedChange,
  label,
}: {
  checked: boolean;
  indeterminate: boolean;
  onCheckedChange: (v: boolean | "indeterminate") => void;
  label: string;
}) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate;
  }, [indeterminate]);
  return (
    <Checkbox
      ref={ref as never}
      checked={checked}
      aria-label={label}
      title={label}
      onCheckedChange={onCheckedChange}
    />
  );
}
