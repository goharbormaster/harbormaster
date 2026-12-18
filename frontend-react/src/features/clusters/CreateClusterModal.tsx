import { useEffect, useMemo, useRef, useState, memo } from "react";
import { ChevronDown, Eye, EyeOff, FolderOpen, Plus, Trash2, X } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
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
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { NumberInput } from "@/components/ui/number-input";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import {
  buildCreateClusterPayload,
  emptyForm,
  formFromDefaults,
  sizingTotals,
  validateDisks,
  POOL_DEFS,
  type CreateClusterForm,
  type DrydockInfo,
  type DefaultsResponse,
  type DiskSpec,
  type ExistingNodeSpec,
  type PoolKey,
  type SchemaField as SchemaFieldDef,
} from "@/lib/deploy";
import type { CatalogApp } from "@/lib/apps";
import type { ClusterRecord } from "@/lib/cluster";
import { NodeAutoscalerFields } from "@/features/clusters/NodeAutoscalerFields";
import { ClusterOidcFields } from "@/features/clusters/ClusterOidcFields";
import { ClusterCniField, ClusterCriField, ClusterCsiField } from "@/features/clusters/ClusterRuntimeFields";
import { ClusterWebhookFields } from "@/features/clusters/ClusterWebhookFields";
import { SchemaField } from "@/features/clusters/SchemaField";
import { NetworkInterfacesField } from "@/features/clusters/NetworkInterfacesField";
import { cn } from "@/lib/utils";

import { QuartermasterSelect } from "@/features/quartermaster/QuartermasterSelect";
const K8S_VERSIONS = ["v1.37", "v1.36", "v1.35", "v1.34", "v1.33", "v1.32", "v1.31"];
// Odd counts only: etcd quorum is floor(n/2)+1, so an even count
// tolerates no more failures than the odd count below it (4 ≈ 3,
// 2 ≈ 1) while costing an extra member. 9 is the practical ceiling
// (7 already tolerates 3 simultaneous failures; beyond that, scale
// workers/etcd separately, don't grow the CP membership).
const CP_COUNTS = [1, 3, 5, 7, 9];
// LB pool topologies: 0 = kube-vip on the control planes (or an
// external/cloud LB), 1 = single dedicated LB, 2 = HA pair behind a
// VIP. More than 2 behind one VIP adds no HA; the backend accepts
// any count via API/YAML for exotic setups.
const LB_COUNTS = [0, 1, 2];

function numValue(v: string): number {
  return Math.max(0, Number(v) || 0);
}

function DiskField({
  disk,
  index,
  onChange,
  onRemove,
  schemaFields,
}: {
  disk: DiskSpec;
  index: number;
  onChange: (d: DiskSpec) => void;
  onRemove: () => void;
  /** Drydock per-node schema fields targeting disks. */
  schemaFields?: SchemaFieldDef[];
}) {
  const { t } = useT();
  const label = index === 0 ? "Disk (MB)" : `Disk ${index + 1} (GB)`;
  const setMount = (i: number, v: string) =>
    onChange({ ...disk, mountPoints: disk.mountPoints.map((m, idx) => (idx === i ? v : m)) });
  const removeMount = (i: number) => {
    if (disk.mountPoints.length > 1) {
      onChange({ ...disk, mountPoints: disk.mountPoints.filter((_, idx) => idx !== i) });
    } else {
      setMount(i, "");
    }
  };

  return (
    <div className="grid gap-1.5 rounded-md border p-2">
      <div className="flex items-center justify-between">
        <Label>{label}</Label>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-6 w-6"
          title="Remove disk"
          aria-label="Remove disk"
          onClick={onRemove}
        >
          <X className="h-3.5 w-3.5" />
        </Button>
      </div>
      <NumberInput
        min={10240}
        step={1024}
        value={disk.sizeMB}
        aria-label={label}
        onChange={(v) => onChange({ ...disk, sizeMB: v })}
      />
      <Label>{t("cluster.disk.layout")}</Label>
      <Select
        value={disk.layout}
        items={[
          { value: "default", label: t("cluster.disk.layout.default") },
          { value: "custom", label: t("cluster.disk.layout.custom") },
        ]}
        onValueChange={(v) => onChange({ ...disk, layout: v === "custom" ? "custom" : "default" })}
      >
        <SelectTrigger className="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="default">{t("cluster.disk.layout.default")}</SelectItem>
          <SelectItem value="custom">{t("cluster.disk.layout.custom")}</SelectItem>
        </SelectContent>
      </Select>
      {disk.layout === "custom" ? (
        <div className="grid gap-1.5">
          <Label>{t("cluster.disk.manager")}</Label>
          <Select
            value={disk.manager}
            items={[
              { value: "lvm", label: t("cluster.disk.manager.lvm") },
              { value: "parted", label: t("cluster.disk.manager.parted") },
            ]}
            onValueChange={(v) => onChange({ ...disk, manager: v === "parted" ? "parted" : "lvm" })}
          >
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="lvm">{t("cluster.disk.manager.lvm")}</SelectItem>
              <SelectItem value="parted">{t("cluster.disk.manager.parted")}</SelectItem>
            </SelectContent>
          </Select>
          <Label>{t("cluster.disk.mountpoints")}</Label>
          <div className="grid gap-1.5">
            {disk.mountPoints.map((mp, i) => (
              <div key={i} className="flex items-center gap-1.5">
                <Input
                  value={mp}
                  placeholder="/data"
                  aria-label={`${t("cluster.disk.mountpoints")} ${i + 1}`}
                  onChange={(e) => setMount(i, e.target.value)}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  className="h-8 w-8 shrink-0"
                  title={t("cluster.disk.mountpoint.remove")}
                  aria-label={t("cluster.disk.mountpoint.remove")}
                  onClick={() => removeMount(i)}
                >
                  ×
                </Button>
              </div>
            ))}
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="w-fit"
            onClick={() => onChange({ ...disk, mountPoints: [...disk.mountPoints, ""] })}
          >
            {t("cluster.disk.mountpoint.add")}
          </Button>
        </div>
      ) : null}
      {(schemaFields ?? []).map((f) => (
        <SchemaField
          key={f.key}
          field={f}
          kind="pernode"
          value={disk.params?.[f.key] ?? String(f.default ?? "")}
          onChange={(v) =>
            onChange({ ...disk, params: { ...(disk.params ?? {}), [f.key]: v } })
          }
        />
      ))}
    </div>
  );
}

const POOL_TITLES: Record<PoolKey, { titleKey: string; pillKey: string }> = {
  controlPlane: { titleKey: "common.control.plane.pool", pillKey: "common.quorum" },
  worker: { titleKey: "common.worker.pool", pillKey: "common.application.workloads" },
  lb: { titleKey: "common.load.balancer.pool", pillKey: "common.optional.0.1.2" },
};

function PoolBox({
  poolKey,
  pool,
  onPoolChange,
  networkSchema,
  diskSchema,
}: {
  poolKey: PoolKey;
  pool: CreateClusterForm["controlPlane"];
  onPoolChange: (p: CreateClusterForm["controlPlane"]) => void;
  /** Drydock per-node schema fields targeting networks. */
  networkSchema?: SchemaFieldDef[];
  /** Drydock per-node schema fields targeting disks. */
  diskSchema?: SchemaFieldDef[];
}) {
  const { t } = useT();
  const meta = POOL_TITLES[poolKey];

  const setDisk = (i: number, d: DiskSpec) =>
    onPoolChange({ ...pool, disks: pool.disks.map((x, idx) => (idx === i ? d : x)) });
  const removeDisk = (i: number) =>
    onPoolChange({ ...pool, disks: pool.disks.filter((_, idx) => idx !== i) });
  const addDisk = () =>
    onPoolChange({
      ...pool,
      disks: [
        ...pool.disks,
        { sizeMB: 10240, layout: "default", manager: "lvm", mountPoints: [""], params: {} },
      ],
    });

  const countControl =
    poolKey === "controlPlane" ? (
      <Select
        value={String(pool.count)}
        items={CP_COUNTS.map((n) => ({ value: String(n), label: String(n) }))}
        onValueChange={(v) => onPoolChange({ ...pool, count: Number(v) || 1 })}
      >
        <SelectTrigger className="w-full" aria-label={t("common.nodes")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {CP_COUNTS.map((n) => (
            <SelectItem key={n} value={String(n)}>
              {n}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    ) : poolKey === "lb" ? (
      <Select
        value={String(pool.count)}
        items={LB_COUNTS.map((n) => ({ value: String(n), label: String(n) }))}
        onValueChange={(v) => onPoolChange({ ...pool, count: Number(v) || 0 })}
      >
        <SelectTrigger className="w-full" aria-label={t("common.nodes")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {LB_COUNTS.map((n) => (
            <SelectItem key={n} value={String(n)}>
              {n}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    ) : (
      <NumberInput
        min={0}
        max={500}
        value={pool.count}
        aria-label={t("common.nodes")}
        onChange={(v) => onPoolChange({ ...pool, count: v })}
      />
    );

  return (
    <div className="rounded-lg border p-3">
      <div className="mb-2 flex items-center justify-between gap-2">
        <span className="text-sm font-semibold">{t(meta.titleKey)}</span>
        <div className="flex items-center gap-2">
          <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{t(meta.pillKey)}</span>
          <Button type="button" variant="outline" size="sm" className="gap-1" onClick={addDisk}>
            <Plus className="h-4 w-4" />
            {t("common.add.disk")}
          </Button>
        </div>
      </div>
      <div className="grid grid-cols-3 gap-2">
        <div className="grid gap-1.5">
          <Label>{t("common.nodes")}</Label>
          {countControl}
        </div>
        <div className="grid gap-1.5">
          <Label>{t("common.vcpus")}</Label>
          <NumberInput
            min={1}
            max={64}
            value={pool.cpu}
            aria-label={t("common.vcpus")}
            onChange={(v) => onPoolChange({ ...pool, cpu: v })}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("common.ram.mb")}</Label>
          <NumberInput
            min={1024}
            max={262144}
            step={512}
            value={pool.ram}
            aria-label={t("common.ram.mb")}
            onChange={(v) => onPoolChange({ ...pool, ram: v })}
          />
        </div>
      </div>
      {pool.disks.length > 0 ? (
        <div className="mt-2 grid gap-2 sm:grid-cols-2">
          {pool.disks.map((disk, i) => (
            <DiskField
              key={i}
              disk={disk}
              index={i}
              onChange={(d) => setDisk(i, d)}
              onRemove={() => removeDisk(i)}
              schemaFields={diskSchema}
            />
          ))}
        </div>
      ) : null}

      <div className="mt-3">
        <NetworkInterfacesField
          value={pool.networks ?? []}
          onChange={(networks) => onPoolChange({ ...pool, networks })}
          schema={networkSchema ?? []}
        />
      </div>
    </div>
  );
}

/**
 * Free-text domain combobox: suggestions from existing domains
 * (managed + derived) with custom values allowed. Selection via
 * onMouseDown so it commits before the input blur closes the list.
 */
function DomainCombobox({
  value,
  options,
  onChange,
  ariaLabel,
}: {
  value: string;
  options: string[];
  onChange: (v: string) => void;
  ariaLabel: string;
}) {
  const [open, setOpen] = useState(false);
  const filtered = useMemo(() => {
    const q = value.trim().toLowerCase();
    const pool = q
      ? options.filter((o) => o.toLowerCase().includes(q))
      : options;
    return pool.slice(0, 20);
  }, [value, options]);

  return (
    <div className="relative">
      <Input
        value={value}
        placeholder="k8s.local"
        aria-label={ariaLabel}
        className="pr-8"
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onChange={(e) => onChange(e.target.value)}
      />
      <ChevronDown className="pointer-events-none absolute right-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
      {open && filtered.length > 0 ? (
        <div className="absolute left-0 right-0 top-full z-50 mt-1 max-h-48 overflow-y-auto rounded-md border bg-popover py-1 shadow-md">
          {filtered.map((o) => (
            <button
              type="button"
              key={o}
              className="block w-full px-3 py-1.5 text-left text-sm hover:bg-accent"
              onMouseDown={(e) => {
                e.preventDefault();
                onChange(o);
                setOpen(false);
              }}
            >
              {o}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}

/**
 * Create & Register cluster modal (legacy deploy_modal.js parity):
 * drydock platform + schema-driven conn/additional fields,
 * cluster identity (live duplicate-name check), network/SSH,
 * node pools with per-disk layouts and mount points, live sizing
 * summary. Submits POST /api/clusters with the legacy payload shape.
 */
function CreateClusterModalInner({
  open,
  onClose,
  onCreated,
  initialExistingMode,
}: {
  open: boolean;
  onClose: () => void;
  onCreated?: () => void;
  /** Preset from the pre-create path chooser (existing-VM deploy). */
  initialExistingMode?: boolean;
}) {
  const { t, lang } = useT();
  const queryClient = useQueryClient();
  const [form, setForm] = useState<CreateClusterForm>(emptyForm);
  const [submitting, setSubmitting] = useState(false);
  const [showSshPassword, setShowSshPassword] = useState(false);
  const sshFileRef = useRef<HTMLInputElement>(null);
  const [shownNodePasswords, setShownNodePasswords] = useState<Record<number, boolean>>({});
  const nodeKeyFileRef = useRef<HTMLInputElement>(null);
  const [nodeKeyTarget, setNodeKeyTarget] = useState<number | null>(null);
  const defaultsAppliedRef = useRef(false);

  const defaultsQuery = useQuery<DefaultsResponse>({
    queryKey: ["defaults"],
    queryFn: () => api.get<DefaultsResponse>("/api/defaults"),
    enabled: open,
  });
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
    enabled: open,
  });
  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
    enabled: open,
  });
  const clustersQuery = useQuery<ClusterRecord[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<ClusterRecord[]>("/api/clusters"),
    enabled: open,
  });
  const domainsQuery = useQuery<{ domain: string }[]>({
    queryKey: ["domains"],
    queryFn: () => api.get<{ domain: string }[]>("/api/domains"),
    enabled: open,
  });
  const domainOptions = useMemo(
    () => (domainsQuery.data ?? []).map((d) => d.domain),
    [domainsQuery.data],
  );

  const drydocks = drydocksQuery.data ?? [];
  const activeDrydock = drydocks.find((d) => d.name === form.platform);
  const connSchema = activeDrydock?.connSchema ?? [];
  const additionalSchema = activeDrydock?.additionalSchema ?? [];
  const perNodeSchema = activeDrydock?.perNodeSchema ?? [];
  const networkSchema = perNodeSchema.filter((f) => f.target === "network");
  const diskSchema = perNodeSchema.filter((f) => f.target === "disk");

  // Preset the node source from the pre-create path chooser when the
  // dialog opens (the in-form toggle can still flip it afterwards).
  useEffect(() => {
    if (!open) return;
    setForm((prev) => {
      const want = !!initialExistingMode;
      if (prev.existingMode === want) return prev;
      return {
        ...prev,
        existingMode: want,
        existingNodes:
          want && prev.existingNodes.length === 0
            ? [
                { name: "", ip: "", role: "control-plane" },
                { name: "", ip: "", role: "worker" },
              ]
            : prev.existingNodes,
      };
    });
  }, [open, initialExistingMode]);

  // Apply server defaults once per dialog session (legacy applies at init).
  useEffect(() => {
    if (open && defaultsQuery.data && !defaultsAppliedRef.current) {
      defaultsAppliedRef.current = true;
      setForm((prev) => ({ ...prev, ...formFromDefaults(defaultsQuery.data) }));
    }
    if (!open) defaultsAppliedRef.current = false;
  }, [open, defaultsQuery.data]);

  // Default platform: the first installed drydock. A server
  // default naming an uninstalled drydock (or none installed at
  // all) must never surface as the selected platform.
  useEffect(() => {
    if (!open) return;
    if (drydocks.length === 0) {
      if (form.platform) setForm((prev) => ({ ...prev, platform: "" }));
      return;
    }
    if (!drydocks.some((d) => d.name === form.platform)) {
      setForm((prev) => ({ ...prev, platform: drydocks[0].name }));
    }
  }, [open, form.platform, drydocks]);

  // Seed conn/additional values from schema defaults (legacy:
  // initialValue = defaultValue ?? field.default) once per platform.
  const seededPlatformRef = useRef<string | null>(null);
  useEffect(() => {
    if (!open || !form.platform || seededPlatformRef.current === form.platform) return;
    const dep = drydocks.find((d) => d.name === form.platform);
    if (!dep) return;
    seededPlatformRef.current = form.platform;
    const pc = defaultsQuery.data?.pluginConn || {};
    const baseConn = pc.conn || pc.Conn || {};
    const baseAdditional = pc.additional || pc.Additional || {};
    const initValues = (
      schema: SchemaFieldDef[] | undefined,
      base: Record<string, string>,
    ): Record<string, string> => {
      const out: Record<string, string> = {};
      for (const f of schema ?? []) out[f.key] = String(base[f.key] ?? f.default ?? "");
      return out;
    };
    setForm((prev) => {
      if (prev.platform !== form.platform) return prev;
      const hasConn = Object.keys(prev.conn).length > 0;
      const hasAdditional = Object.keys(prev.additional).length > 0;
      return {
        ...prev,
        conn: hasConn ? prev.conn : initValues(dep.connSchema, baseConn),
        additional: hasAdditional ? prev.additional : initValues(dep.additionalSchema, baseAdditional),
      };
    });
  }, [open, form.platform, drydocks, defaultsQuery.data]);

  const set = <K extends keyof CreateClusterForm>(key: K, value: CreateClusterForm[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const setExistingMode = (on: boolean) =>
    setForm((prev) => ({
      ...prev,
      existingMode: on,
      existingNodes:
        on && prev.existingNodes.length === 0
          ? [
              { name: "", ip: "", role: "control-plane" },
              { name: "", ip: "", role: "worker" },
            ]
          : prev.existingNodes,
    }));
  const updateExistingNode = (index: number, patch: Partial<ExistingNodeSpec>) =>
    set(
      "existingNodes",
      form.existingNodes.map((r, i) => (i === index ? { ...r, ...patch } : r)),
    );
  const addExistingNode = () =>
    set("existingNodes", [...form.existingNodes, { name: "", ip: "", role: "worker" }]);
  const removeExistingNode = (index: number) =>
    set(
      "existingNodes",
      form.existingNodes.filter((_, i) => i !== index),
    );

  const setCni = (value: string) => {
    setForm((prev) => {
      let podCIDR = prev.podCIDR;
      if (value === "calico" && podCIDR === "10.244.0.0/16") podCIDR = "192.168.0.0/16";
      else if (value === "flannel" && podCIDR === "192.168.0.0/16") podCIDR = "10.244.0.0/16";
      return { ...prev, cni: value, podCIDR };
    });
  };

  const setPlatform = (platform: string) => {
    // Legacy re-renders schema fields from base defaults on switch.
    const pc = defaultsQuery.data?.pluginConn || {};
    const baseConn = pc.conn || pc.Conn || {};
    const baseAdditional = pc.additional || pc.Additional || {};
    const dep = drydocks.find((d) => d.name === platform);
    const initValues = (
      schema: SchemaFieldDef[] | undefined,
      base: Record<string, string>,
    ): Record<string, string> => {
      const out: Record<string, string> = {};
      for (const f of schema ?? []) {
        out[f.key] = String(base[f.key] ?? f.default ?? "");
      }
      return out;
    };
    setForm((prev) => ({
      ...prev,
      platform,
      conn: initValues(dep?.connSchema, baseConn),
      additional: initValues(dep?.additionalSchema, baseAdditional),
    }));
  };

  const existingNames = useMemo(
    () => new Set((clustersQuery.data ?? []).map((c) => String(c.name || "").toLowerCase())),
    [clustersQuery.data],
  );
  const nameDuplicate =
    form.clusterName.trim() !== "" &&
    existingNames.has(form.clusterName.trim().toLowerCase());

  const totals = sizingTotals(form);

  const submitMutation = useMutation({
    mutationFn: async () => {
      const payload = buildCreateClusterPayload(defaultsQuery.data ?? {}, form);
      return api.post("/api/clusters", payload);
    },
    onSuccess: () => {
      toast.success(t("cluster.cluster.registered.name", { name: form.clusterName.trim() }));
      onClose();
      onCreated?.();
      void queryClient.invalidateQueries({ queryKey: ["clusters"] });
    },
    onError: () => {
      // Legacy only logs; keep parity (button re-enables via finally state).
    },
    onSettled: () => setSubmitting(false),
  });

  const onSubmit = () => {
    const diskCheck = validateDisks(form);
    if (!diskCheck.ok) {
      toast.error(t(diskCheck.key, diskCheck.params));
      return;
    }
    for (const f of form.existingMode ? [] : connSchema) {
      if (f.required && !(form.conn[f.key] ?? "").trim()) {
        toast.error(`${f.labels?.[lang] || f.label || f.key} *`);
        return;
      }
    }
    for (const f of form.existingMode ? [] : additionalSchema) {
      if (f.required && !(form.additional[f.key] ?? "").trim()) {
        toast.error(`${f.labels?.[lang] || f.label || f.key} *`);
        return;
      }
    }
    if (!form.clusterName.trim()) {
      toast.warning(t("cluster.cluster.name.is.required"));
      return;
    }
    if (form.existingMode) {
      const rows = form.existingNodes ?? [];
      if (!rows.some((r) => r.role === "control-plane")) {
        toast.error(t("cluster.existing.nodes.need.cp"));
        return;
      }
      if (rows.some((r) => !r.ip.trim())) {
        toast.error(t("cluster.existing.nodes.ip.required"));
        return;
      }
      const ips = rows.map((r) => r.ip.trim());
      if (new Set(ips).size !== ips.length) {
        toast.error(t("cluster.existing.nodes.duplicate.ip"));
        return;
      }
    }
    const na = form.nodeAutoscaler;
    if (na.maxWorkers > 0 && na.minWorkers > na.maxWorkers) {
      toast.error(t("autoscaler.invalid.bounds"));
      return;
    }
    if (nameDuplicate) return;
    setSubmitting(true);
    submitMutation.mutate();
  };

  const onSshKeyFile = async (file: File | undefined) => {
    if (!file) return;
    const text = await file.text();
    set("sshKey", text);
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };

  const onNodeSshKeyFile = async (file: File | undefined) => {
    if (!file || nodeKeyTarget === null) return;
    const text = await file.text();
    updateExistingNode(nodeKeyTarget, { sshKey: text });
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-5xl">
        <DialogHeader>
          <DialogTitle>{t("common.create.register.new.cluster")}</DialogTitle>
        </DialogHeader>

        <div className="grid gap-5 md:grid-cols-2">
          {/* Left: drydock/connection, identity, network & SSH */}
          <div className={cn("flex flex-col gap-5", form.existingMode && "md:col-span-2")}>
            <section>
              <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  checked={form.existingMode}
                  aria-label={t("cluster.existing.vms.use")}
                  onCheckedChange={(checked) => setExistingMode(checked === true)}
                />
                {t("cluster.existing.vms.use")}
              </label>
              <p className="mt-1 text-xs text-muted-foreground">
                {t("cluster.existing.vms.hint")}
              </p>
            </section>
            <section className="border-t pt-4">
              <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t(form.existingMode ? "cluster.existing.nodes" : "common.drydock.connection.settings")}
              </h3>
              {form.existingMode ? (
                <div className="grid gap-2">
                  {form.existingNodes.map((row, i) => (
                    <div key={i} className="grid gap-1.5">
                      <div className="grid grid-cols-[1fr_1fr_auto_auto] items-end gap-2">
                      <Input
                        value={row.name}
                        placeholder={t("cluster.existing.node.name")}
                        aria-label={t("cluster.existing.node.name")}
                        onChange={(e) => updateExistingNode(i, { name: e.target.value })}
                      />
                      <Input
                        value={row.ip}
                        placeholder="192.0.2.51"
                        aria-label={t("cluster.existing.node.ip")}
                        onChange={(e) => updateExistingNode(i, { ip: e.target.value })}
                      />
                      <Select
                        value={row.role}
                        items={[
                          { value: "control-plane", label: "control-plane" },
                          { value: "worker", label: "worker" },
                          { value: "lb", label: "lb" },
                        ]}
                        onValueChange={(v) => v && updateExistingNode(i, { role: v })}
                      >
                        <SelectTrigger className="w-36 shrink-0" aria-label={t("common.role")}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="control-plane">control-plane</SelectItem>
                          <SelectItem value="worker">worker</SelectItem>
                          <SelectItem value="lb">lb</SelectItem>
                        </SelectContent>
                      </Select>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        disabled={form.existingNodes.length <= 1}
                        aria-label={t("common.remove")}
                        onClick={() => removeExistingNode(i)}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                      </div>
                      <div className="grid gap-2">
                        <div className="flex flex-wrap items-start gap-2">
                          <Select
                            value={row.sshSource ?? "cluster"}
                            items={[
                              { value: "cluster", label: t("ssh.source.cluster") },
                              { value: "node", label: t("nodes.ssh.source.node") },
                            ]}
                            onValueChange={(v) =>
                              v && updateExistingNode(i, { sshSource: v as "cluster" | "node" })
                            }
                          >
                            <SelectTrigger className="w-52 shrink-0" aria-label={t("ssh.source")}>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="cluster">{t("ssh.source.cluster")}</SelectItem>
                              <SelectItem value="node">{t("nodes.ssh.source.node")}</SelectItem>
                            </SelectContent>
                          </Select>
                          {(row.sshSource ?? "cluster") === "node" ? (
                            <>
                              <Input
                                value={row.sshUser ?? ""}
                                placeholder="user"
                                aria-label={t("common.ssh.user")}
                                autoComplete="off"
                                className="min-w-[140px] flex-1"
                                onChange={(e) => updateExistingNode(i, { sshUser: e.target.value })}
                              />
                              <div className="flex min-w-[170px] flex-1 gap-1">
                                <Input
                                  type={shownNodePasswords[i] ? "text" : "password"}
                                  value={row.sshPassword ?? ""}
                                  placeholder="••••••••"
                                  aria-label={t("common.ssh.password")}
                                  autoComplete="new-password"
                                  disabled={!!row.sshPasswordQuartermasterId}
                                  onChange={(e) => updateExistingNode(i, { sshPassword: e.target.value })}
                                />
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="icon"
                                  aria-label={t("ui.show.password")}
                                  title={t("ui.show.password")}
                                  onClick={() =>
                                    setShownNodePasswords((s) => ({ ...s, [i]: !s[i] }))
                                  }
                                >
                                  {shownNodePasswords[i] ? (
                                    <EyeOff className="h-4 w-4" />
                                  ) : (
                                    <Eye className="h-4 w-4" />
                                  )}
                                </Button>
                              </div>
                              <div className="min-w-[170px] flex-1">
                                <QuartermasterSelect
                                  kind="ssh-password"
                                  value={row.sshPasswordQuartermasterId ?? ""}
                                  ariaLabel={t("common.ssh.password")}
                                  onChange={(v) =>
                                    updateExistingNode(i, { sshPasswordQuartermasterId: v || undefined })
                                  }
                                />
                              </div>
                            </>
                          ) : null}
                        </div>
                        {(row.sshSource ?? "cluster") === "node" ? (
                          <div className="flex items-start gap-2">
                            <div className="min-w-[170px] flex-1">
                              <QuartermasterSelect
                                kind="ssh-private-key"
                                value={row.sshKeyQuartermasterId ?? ""}
                                ariaLabel={t("common.ssh.private.key")}
                                onChange={(v) =>
                                  updateExistingNode(i, { sshKeyQuartermasterId: v || undefined })
                                }
                              />
                            </div>
                            <Textarea
                              rows={2}
                              disabled={!!row.sshKeyQuartermasterId}
                              value={row.sshKey ?? ""}
                              placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                              aria-label={t("common.ssh.private.key")}
                              spellCheck={false}
                              className="min-w-0 flex-1 font-mono text-xs"
                              onChange={(e) => updateExistingNode(i, { sshKey: e.target.value })}
                            />
                            <Button
                              type="button"
                              variant="outline"
                              size="icon"
                              className="shrink-0"
                              aria-label={t("common.load.key.file")}
                              title={t("common.load.key.file")}
                              onClick={() => {
                                setNodeKeyTarget(i);
                                nodeKeyFileRef.current?.click();
                              }}
                            >
                              <FolderOpen className="h-4 w-4" />
                            </Button>
                          </div>
                        ) : null}
                      </div>
                    </div>
                  ))}
                  <input
                    ref={nodeKeyFileRef}
                    type="file"
                    className="hidden"
                    aria-hidden="true"
                    tabIndex={-1}
                    onChange={(e) => {
                      void onNodeSshKeyFile(e.target.files?.[0]);
                      e.target.value = "";
                    }}
                  />
                  <p className="text-xs text-muted-foreground">{t("nodes.ssh.hint")}</p>
                  <div>
                    <Button type="button" variant="outline" size="sm" onClick={addExistingNode}>
                      <Plus className="mr-1 h-4 w-4" />
                      {t("nodes.add.node.3")}
                    </Button>
                  </div>
                </div>
              ) : null}
              {!form.existingMode ? (
              <>
              <div className="mb-2 grid grid-cols-2 gap-2">
                <div className="grid gap-1.5">
                  <Label>{t("common.drydock.platform")}</Label>
                  <Select
                    value={form.platform}
                    items={drydocks.map((d) => ({ value: d.name, label: d.name }))}
                    onValueChange={(v) => v && setPlatform(v)}
                  >
                    <SelectTrigger className="w-full" aria-label={t("common.drydock.platform")}>
                      <SelectValue placeholder="—" />
                    </SelectTrigger>
                    <SelectContent>
                      {drydocks.map((d) => (
                        <SelectItem key={d.name} value={d.name}>
                          {d.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("common.base.template")}</Label>
                  <Input
                    value={form.template}
                    placeholder="template-name"
                    aria-label={t("common.base.template")}
                    onChange={(e) => set("template", e.target.value)}
                  />
                </div>
              </div>
              <div className="grid gap-2">
                {connSchema.map((f) => (
                  <SchemaField
                    key={`conn-${f.key}`}
                    field={f}
                    kind="conn"
                    value={form.conn[f.key] ?? ""}
                    onChange={(v) => set("conn", { ...form.conn, [f.key]: v })}
                  />
                ))}
                {additionalSchema.map((f) => (
                  <SchemaField
                    key={`additional-${f.key}`}
                    field={f}
                    kind="additional"
                    value={form.additional[f.key] ?? ""}
                    onChange={(v) => set("additional", { ...form.additional, [f.key]: v })}
                  />
                ))}
              </div>
              </>
              ) : null}
            </section>

            <section className="border-t pt-4">
              <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t("common.cluster.identity")}
              </h3>
              <div className="grid grid-cols-3 gap-2">
                <div className="grid gap-1.5">
                  <Label>{t("common.cluster.name")}</Label>
                  <Input
                    value={form.clusterName}
                    placeholder="prod-cluster"
                    aria-label={t("common.cluster.name")}
                    aria-invalid={nameDuplicate || undefined}
                    className={cn(nameDuplicate && "border-destructive")}
                    onChange={(e) => set("clusterName", e.target.value)}
                  />
                  {/* Reserved hint lines keep the row parallel. */}
                  <p
                    role={nameDuplicate ? "alert" : undefined}
                    className={cn(
                      "min-h-8 text-xs",
                      nameDuplicate && "text-destructive",
                    )}
                  >
                    {nameDuplicate
                      ? t("cluster.cluster.with.this.name.already.exists")
                      : " "}
                  </p>
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("common.cluster.domain")}</Label>
                  <DomainCombobox
                    value={form.clusterDomain}
                    options={domainOptions}
                    ariaLabel={t("common.cluster.domain")}
                    onChange={(v) => set("clusterDomain", v)}
                  />
                  <p className="min-h-8 text-xs text-muted-foreground">
                    {t("common.cluster.domain.hint")}
                  </p>
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("common.kubernetes.version")}</Label>
                  <Select
                    value={form.k8sVersion}
                    items={K8S_VERSIONS.map((v) => ({ value: v, label: v }))}
                    onValueChange={(v) => v && set("k8sVersion", v)}
                  >
                    <SelectTrigger className="w-full" aria-label={t("common.kubernetes.version")}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {K8S_VERSIONS.map((v) => (
                        <SelectItem key={v} value={v}>
                          {v}
                          {v === "v1.37" ? " (Latest)" : ""}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <p className="min-h-8 text-xs text-muted-foreground"> </p>
                </div>
              </div>
              {!form.existingMode ? (
                <label className="mt-2 inline-flex cursor-pointer items-center gap-2 text-sm">
                  <Checkbox
                    checked={form.forceRecreate}
                    onCheckedChange={(checked) => set("forceRecreate", checked === true)}
                    aria-label={t("common.force.recreate.existing.vms")}
                  />
                  {t("common.force.recreate.existing.vms")}
                </label>
              ) : null}
            </section>

            <section className="border-t pt-4">
              <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t("common.kubernetes.network.ssh")}
              </h3>
              <div className="mb-3 grid grid-cols-3 gap-2">
                <div className="grid gap-1.5">
                  <Label>{t("common.control.vip")}</Label>
                  <Input
                    value={form.controlVIP}
                    placeholder="192.0.2.250"
                    aria-label={t("common.control.vip")}
                    onChange={(e) => set("controlVIP", e.target.value)}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("common.pod.cidr")}</Label>
                  <Input
                    value={form.podCIDR}
                    placeholder="10.244.0.0/16"
                    aria-label={t("common.pod.cidr")}
                    onChange={(e) => set("podCIDR", e.target.value)}
                  />
                </div>
                <ClusterCniField
                  apps={appsQuery.data}
                  value={form.cni}
                  onChange={setCni}
                />
                <ClusterCriField
                  apps={appsQuery.data}
                  value={form.cri}
                  fields={form.criFields}
                  onChange={(cri, criFields) => setForm((prev) => ({ ...prev, cri, criFields }))}
                  onFieldsChange={(criFields) => set("criFields", criFields)}
                />
                <ClusterCsiField
                  apps={appsQuery.data}
                  value={form.csi}
                  fields={form.csiFields}
                  values={form.csiValues}
                  onChange={(csi, csiFields) => setForm((prev) => ({ ...prev, csi, csiFields }))}
                  onFieldsChange={(csiFields) => set("csiFields", csiFields)}
                  onValuesChange={(csiValues) => set("csiValues", csiValues)}
                />
              </div>
              {form.cni === "custom" ? (
                <div className="mb-3 grid gap-1.5">
                  <Label>{t("common.custom.cni.manifest.url.or.inline")}</Label>
                  <Textarea
                    rows={3}
                    spellCheck={false}
                    placeholder="https://example.com or paste YAML…"
                    value={form.cniManifest}
                    aria-label={t("common.custom.cni.manifest.url.or.inline")}
                    onChange={(e) => set("cniManifest", e.target.value)}
                  />
                </div>
              ) : null}

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-2">
                  <div className="grid gap-1.5">
                    <Label>{t("common.ssh.user")}</Label>
                    <Input
                      value={form.sshUser}
                      placeholder="user"
                      autoComplete="off"
                      aria-label={t("common.ssh.user")}
                      onChange={(e) => set("sshUser", e.target.value)}
                    />
                  </div>
                  <div className="grid gap-1.5">
                    <Label>{t("common.ssh.password")}</Label>
                    <div className="flex gap-1">
                      <Input
                        type={showSshPassword ? "text" : "password"}
                        placeholder="••••••••"
                        autoComplete="new-password"
                        value={form.sshPassword}
                        aria-label={t("common.ssh.password")}
                        disabled={!!form.sshPasswordQuartermasterId}
                        onChange={(e) => set("sshPassword", e.target.value)}
                      />
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        aria-label={t("ui.show.password")}
                        title={t("ui.show.password")}
                        onClick={() => setShowSshPassword((s) => !s)}
                      >
                        {showSshPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                      </Button>
                    </div>
                    <QuartermasterSelect
                      kind="ssh-password"
                      value={form.sshPasswordQuartermasterId}
                      ariaLabel={t("common.ssh.password")}
                      onChange={(v) => set("sshPasswordQuartermasterId", v)}
                    />
                  </div>
                </div>
                <div className="grid gap-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <Label>{t("common.ssh.private.key")}</Label>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="gap-1"
                      onClick={() => sshFileRef.current?.click()}
                    >
                      <FolderOpen className="h-3.5 w-3.5" />
                      {t("common.load.key.file")}
                    </Button>
                    <input
                      ref={sshFileRef}
                      type="file"
                      className="hidden"
                      aria-hidden="true"
                      tabIndex={-1}
                      onChange={(e) => {
                        void onSshKeyFile(e.target.files?.[0]);
                        e.target.value = "";
                      }}
                    />
                  </div>
                  <QuartermasterSelect
                    kind="ssh-private-key"
                    value={form.sshKeyQuartermasterId}
                    ariaLabel={t("common.ssh.private.key")}
                    onChange={(v) => set("sshKeyQuartermasterId", v)}
                  />
                  <Textarea
                    rows={4}
                    spellCheck={false}
                    disabled={!!form.sshKeyQuartermasterId}
                    placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                    value={form.sshKey}
                    aria-label={t("common.ssh.private.key")}
                    onChange={(e) => set("sshKey", e.target.value)}
                  />
                </div>
              </div>
            </section>

            <section className="border-t pt-4">
              <ClusterOidcFields
                value={form.oidc}
                providers={appsQuery.data}
                onChange={(patch) => set("oidc", { ...form.oidc, ...patch })}
              />
            </section>

            <section className="border-t pt-4">
              <ClusterWebhookFields
                value={form.webhookAuth}
                onChange={(patch) =>
                  set("webhookAuth", { ...form.webhookAuth, ...patch })
                }
              />
            </section>

            <section className="border-t pt-4">
              {!form.existingMode ? (
                <NodeAutoscalerFields
                  value={form.nodeAutoscaler}
                  onChange={(patch) =>
                    set("nodeAutoscaler", { ...form.nodeAutoscaler, ...patch })
                  }
                />
              ) : null}
            </section>
          </div>

          {/* Right: node pools + sizing summary */}
          {!form.existingMode ? (
          <div className="flex flex-col gap-3">
            <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              {t("common.node.pools.compute.sizing")}
            </h3>
            {POOL_DEFS.map((def) => (
              <PoolBox
                key={def.key}
                poolKey={def.key}
                pool={form[def.key]}
                onPoolChange={(p) => set(def.key, p)}
                networkSchema={networkSchema}
                diskSchema={diskSchema}
              />
            ))}
            <div className="mt-auto flex items-center justify-between gap-3 rounded-lg border bg-card px-4 py-3">
              <div>
                <div className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                  {t("common.total.cluster.footprint")}
                </div>
                <div aria-live="polite" className="text-sm font-semibold">
                  {t("cluster.vm.vcpus.gb.ram.gb.disk.count.vmPlural", {
                    count: totals.count,
                    vmPlural: totals.count === 1 ? "" : "s",
                    cpu: totals.cpu,
                    ram: totals.ramGB,
                    disk: totals.diskGB,
                    diskPlural: totals.diskGB === "1.0" ? "" : "s",
                  })}
                </div>
              </div>
              <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{t("common.live.estimate")}</span>
            </div>
          </div>
          ) : null}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting || nameDuplicate} onClick={onSubmit}>
            {submitting ? "Registering..." : t("common.register.cluster")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export const CreateClusterModal = memo(CreateClusterModalInner);
