import { useEffect, useMemo, useRef, useState } from "react";
import { X, Save } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { useT } from "@/i18n";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ClusterCniField, ClusterCriField, ClusterCsiField, ClusterGpuField } from "@/features/clusters/ClusterRuntimeFields";
import { PoolBox, nearestPoolCount } from "@/features/clusters/PoolBox";
import { AppSetPicker } from "@/features/apps/AppSetPicker";
import type { CatalogApp } from "@/lib/apps";
import { K8S_VERSIONS, POOL_DEFS, type DrydockInfo, type PoolKey, type PoolSpec } from "@/lib/deploy";
import { blueprintSpec, type ClusterBlueprint } from "@/lib/blueprints";

type Spec = Record<string, unknown>;
type Dict = Record<string, unknown>;

const asDict = (v: unknown): Dict => (v && typeof v === "object" && !Array.isArray(v) ? (v as Dict) : {});
const str = (v: unknown): string => (v === undefined || v === null ? "" : String(v));
const num = (v: unknown, fallback: number): number => {
  const n = Number(v);
  return Number.isFinite(n) ? n : fallback;
};

/** Finds the actual key in d matching wire case-insensitively, else wire. */
function wireKeyOf(d: Dict, wire: string): string {
  return Object.keys(d).find((k) => k.toLowerCase() === wire.toLowerCase()) ?? wire;
}

/** Sets a field preserving an existing key's casing, else using fallback. */
function setField(d: Dict, name: string, fallback: string, value: unknown): Dict {
  const key = Object.keys(d).find((k) => k.toLowerCase() === name.toLowerCase()) ?? fallback;
  return { ...d, [key]: value };
}

/** Reads a value trying the wire (PascalCase) key first, then camelCase. */
function pick(d: Dict, wire: string, camel: string): unknown {
  return d[wire] !== undefined ? d[wire] : d[camel];
}

const STARTER_SPEC: Spec = {
  platform: "",
  cluster: {
    clusterName: "",
    clusterDomain: "k8s.local",
    provision: {
      KubernetesVersion: "v1.35",
      PodCIDR: "10.244.0.0/16",
      CNI: "flannel",
      CRI: "containerd",
      CSI: "",
      GPU: "",
    },
    ControlPlane: { Count: 1, VMConfig: { CPU: 2, RAM: 2048 } },
    Worker: { Count: 0, VMConfig: { CPU: 2, RAM: 2048 } },
    LB: { Count: 0, VMConfig: { CPU: 1, RAM: 1024 } },
  },
};

/** Reads one pool from the spec in the create-form shape. */
function formPool(spec: Spec, wireKey: string): PoolSpec {
  const cluster = asDict(spec.cluster);
  const pool = asDict(cluster[wireKeyOf(cluster, wireKey)]);
  const vm = asDict(pool[wireKeyOf(pool, "VMConfig")]);
  const rawDisks = pick(vm, "Disks", "disks");
  const rawNetworks = pick(vm, "Networks", "networks");
  const disks = (Array.isArray(rawDisks) ? (rawDisks as unknown[]) : []).map((raw) => {
    const d = asDict(raw);
    const mounts = Array.isArray(d.MountPoints) ? (d.MountPoints as unknown[]).map(String) : [];
    return {
      sizeMB: Math.round(num(pick(d, "SizeGB", "sizeGB"), 0) * 1024),
      layout: d.Layout === "custom" || d.layout === "custom" ? ("custom" as const) : ("default" as const),
      manager: d.DiskManager === "parted" || d.diskManager === "parted" ? ("parted" as const) : ("lvm" as const),
      mountPoints: mounts.length ? mounts : [""],
      params: Object.fromEntries(Object.entries(asDict(d.DiskConfig ?? d.diskConfig)).map(([k, v]) => [k, str(v)])),
    };
  });
  const networks = (Array.isArray(rawNetworks) ? (rawNetworks as unknown[]) : []).map((raw) => {
    const n = asDict(raw);
    return {
      ip: str(pick(n, "IP", "ip")),
      params: Object.fromEntries(Object.entries(asDict(n.NetworkConfig ?? n.networkConfig)).map(([k, v]) => [k, str(v)])),
    };
  });
  const rawGPU = asDict(pick(vm, "GPU", "gpu"));
  const gpuCount = num(pick(rawGPU, "Count", "count"), 0);
  const taint = pick(rawGPU, "Taint", "taint");
  return {
    count: num(pick(pool, "Count", "count"), 0),
    cpu: num(pick(vm, "CPU", "cpu"), 2),
    ram: num(pick(vm, "RAM", "ram"), 2048),
    disks,
    networks,
    ...(gpuCount > 0
      ? {
          gpu: {
            count: gpuCount,
            vendor: str(pick(rawGPU, "Vendor", "vendor")) || "nvidia",
            type: str(pick(rawGPU, "Type", "type")),
            taint: taint === undefined ? true : !!taint,
            params: Object.fromEntries(
              Object.entries(asDict(rawGPU.Device ?? rawGPU.device)).map(([k, v]) => [k, str(v)]),
            ),
          },
        }
      : {}),
  };
}

/** Writes one pool back into the spec in the create-form wire shape. */
function withPool(spec: Spec, wireKey: string, role: string, pool: PoolSpec): Spec {
  const cluster = asDict(spec.cluster);
  const pk = wireKeyOf(cluster, wireKey);
  const current = asDict(cluster[pk]);
  const vm = asDict(current[wireKeyOf(current, "VMConfig")]);
  const disks = pool.disks
    .map((d) => {
      const disk: Dict = { sizeGB: Math.round(num(d.sizeMB, 0) / 1024) };
      if (d.layout === "custom") {
        disk.layout = "custom";
        disk.diskManager = d.manager || "lvm";
        disk.mountPoints = d.mountPoints.map((m) => m.trim()).filter(Boolean);
      }
      if (d.params && Object.keys(d.params).length > 0) disk.diskConfig = { ...d.params };
      return disk;
    })
    .filter((d) => num(pick(d, "SizeGB", "sizeGB"), 0) > 0);
  const networks = (pool.networks ?? []).map((n) => ({
    ip: n.ip.trim(),
    ...(n.params && Object.keys(n.params).length ? { networkConfig: { ...n.params } } : {}),
  }));
  let nextVM = setField(vm, "CPU", "cpu", Math.max(0, pool.cpu));
  nextVM = setField(nextVM, "RAM", "ram", Math.max(0, pool.ram));
  nextVM = setField(nextVM, "Disks", "disks", disks);
  nextVM = setField(nextVM, "Networks", "networks", networks);
  if (pool.gpu && pool.gpu.count > 0) {
    nextVM = setField(nextVM, "GPU", "gpu", {
      count: Math.max(1, pool.gpu.count),
      vendor: pool.gpu.vendor || "nvidia",
      ...(pool.gpu.type.trim() ? { type: pool.gpu.type.trim() } : {}),
      taint: pool.gpu.taint,
      ...(Object.keys(pool.gpu.params ?? {}).length ? { device: { ...pool.gpu.params } } : {}),
    });
  } else if ("GPU" in nextVM || "gpu" in nextVM) {
    nextVM = { ...nextVM };
    delete nextVM.GPU;
    delete nextVM.gpu;
  }
  let nextPool = setField(current, "Role", "role", role);
  nextPool = setField(nextPool, "Count", "count", Math.max(0, pool.count));
  nextPool = setField(nextPool, "VMConfig", "vmConfig", nextVM);
  return { ...spec, cluster: { ...cluster, [pk]: nextPool } };
}

/**
 * Snaps off-list CP/LB counts (possible via YAML edits) to the nearest
 * preset so the combobox and the spec always agree.
 */
function normalizePoolCounts(spec: Spec): Spec {
  let next = spec;
  for (const def of POOL_DEFS) {
    const pool = formPool(next, def.wireKey);
    const snapped = nearestPoolCount(def.key as PoolKey, pool.count);
    if (snapped !== pool.count) {
      next = withPool(next, def.wireKey, def.role, { ...pool, count: snapped });
    }
  }
  return next;
}

/** Drops null/undefined/empty containers so the YAML pane shows only used fields. */
function cleanValue(v: unknown): unknown {
  if (v === null || v === undefined) return undefined;
  if (Array.isArray(v)) {
    const arr = v.map(cleanValue).filter((x) => x !== undefined);
    return arr.length ? arr : undefined;
  }
  if (typeof v === "object") {
    const out: Dict = {};
    for (const [k, raw] of Object.entries(v as Dict)) {
      const cleaned = cleanValue(raw);
      if (cleaned !== undefined) out[k] = cleaned;
    }
    return Object.keys(out).length ? out : undefined;
  }
  return v;
}

/** Strips unused pool fields (empty template, false force) from a loaded spec. */
function cleanSpec(spec: Spec): Spec {
  const cleaned = (cleanValue(spec) ?? {}) as Spec;
  const cluster = asDict(cleaned.cluster);
  for (const def of POOL_DEFS) {
    const pk = wireKeyOf(cluster, def.wireKey);
    if (!(pk in cluster)) continue;
    const pool = asDict(cluster[pk]);
    const vmKey = wireKeyOf(pool, "VMConfig");
    if (!(vmKey in pool)) continue;
    const vm = asDict(pool[vmKey]);
    for (const key of ["template", "Template"]) {
      if (vm[key] === "") delete vm[key];
    }
    for (const key of ["force", "Force"]) {
      if (vm[key] === false) delete vm[key];
    }
    pool[vmKey] = vm;
    cluster[pk] = pool;
  }
  if (Object.keys(cluster).length > 0) cleaned.cluster = cluster;
  return cleaned;
}

export function BlueprintEditor({
  open,
  initial,
  readOnly,
  onClose,
}: {
  open: boolean;
  initial: ClusterBlueprint | null;
  /** View mode: fields disabled, YAML read-only, no save (View shares this dialog). */
  readOnly?: boolean;
  onClose: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [spec, setSpec] = useState<Spec>(STARTER_SPEC);

  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
    enabled: open,
  });
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
    enabled: open,
  });

  const [prevSeed, setPrevSeed] = useState({ open, initial });
  if (prevSeed.open !== open || prevSeed.initial !== initial) {
    setPrevSeed({ open, initial });
    if (open) {
      const nextSpec = normalizePoolCounts(
        cleanSpec(initial ? (blueprintSpec(initial) as unknown as Spec) : STARTER_SPEC),
      );
      setName(initial?.name ?? "");
      setDescription(initial?.description ?? "");
      setSpec(nextSpec);
    }
  }

  const cluster = asDict(spec.cluster);
  const provision = asDict(cluster.provision);
  const ssh = asDict(provision.SSHConfig);

  /** Single source of truth: form changes replace the spec. */
  const apply = (next: Spec) => {
    setSpec(next);
  };
  const patchCluster = (key: string, value: unknown) =>
    apply({ ...spec, cluster: { ...cluster, [key]: value } });
  const patchProvision = (key: string, value: unknown) =>
    patchCluster("provision", { ...provision, [key]: value });
  const patchProvisionMany = (patch: Dict) =>
    patchCluster("provision", { ...provision, ...patch });

  // Builtin blueprints store bare app IDs: seed each entry with its catalog
  // field defaults and values once the catalog loads (display + edit).
  const seededRef = useRef(false);
  useEffect(() => {
    if (!open) {
      seededRef.current = false;
      return;
    }
    const catalog = appsQuery.data;
    if (seededRef.current || !catalog) return;
    seededRef.current = true;
    const byId = new Map(catalog.map((a) => [a.id, a]));
    setSpec((prev) => {
      const list = Array.isArray(prev.apps) ? (prev.apps as Dict[]) : [];
      let changed = false;
      const next = list.map((entry) => {
        const app = byId.get(str(entry.appId));
        if (!app) return entry;
        let out = entry;
        if (!Object.keys(asDict(entry.fields)).length) {
          const fields: Record<string, string> = {};
          for (const f of app.fields ?? []) fields[f.key] = f.default ?? "";
          if (Object.keys(fields).length) {
            out = { ...out, fields };
            changed = true;
          }
        }
        if (!str(entry.valuesYaml) && app.defaultValues) {
          out = { ...out, valuesYaml: app.defaultValues };
          changed = true;
        }
        return out;
      });
      return changed ? { ...prev, apps: next } : prev;
    });
  }, [open, appsQuery.data]);

  const save = useMutation({
    mutationFn: async () => {
      const body = { name: name.trim(), description: description.trim(), ...spec };
      if (initial) return api.put(`/api/blueprints/${encodeURIComponent(initial.id)}`, body);
      return api.post("/api/blueprints", body);
    },
    onSuccess: () => {
      toast.success(t("blueprints.saved"));
      void queryClient.invalidateQueries({ queryKey: ["blueprints"] });
      onClose();
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : String(err)),
  });

  const drydocks = drydocksQuery.data ?? [];
  const platform = str(spec.platform);
  const activeDrydock = drydocks.find((d) => d.name === platform);
  const perNodeSchema = activeDrydock?.perNodeSchema ?? [];
  const networkSchema = perNodeSchema.filter((f) => f.target === "network");
  const diskSchema = perNodeSchema.filter((f) => f.target === "disk");
  const gpuSchema = perNodeSchema.filter((f) => f.target === "gpu");
  const runtimeApps = useMemo(() => appsQuery.data, [appsQuery.data]);

  // Selected apps whose required fields are still empty: saving would only
  // fail server-side, so block it and name them.
  const missingRequiredApps = useMemo(() => {
    const byId = new Map((appsQuery.data ?? []).map((a) => [a.id, a]));
    const list = Array.isArray(spec.apps) ? (spec.apps as Dict[]) : [];
    const out: string[] = [];
    for (const entry of list) {
      const app = byId.get(str(entry.appId));
      if (!app) continue;
      const fields = asDict(entry.fields);
      if (
        (app.fields ?? []).some(
          (f) => f.required && !String(fields[f.key] ?? f.default ?? "").trim(),
        )
      ) {
        out.push(app.name || app.id);
      }
    }
    return out;
  }, [appsQuery.data, spec.apps]);

  // App set saved in the blueprint: preselected in the create-cluster
  // view when the blueprint is instantiated.
  const apps = Array.isArray(spec.apps) ? (spec.apps as Dict[]) : [];

  const title = readOnly
    ? initial?.name || t("blueprints.view")
    : initial
      ? t("blueprints.edit")
      : t("blueprints.new");

  return (
    <Dialog open={open} onOpenChange={(v) => (v ? null : onClose())}>
      <DialogContent className="max-h-[92vh] w-[95vw] overflow-y-auto sm:max-w-[1200px]">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>

        <div className="grid gap-4">
          <div className="grid min-w-0 content-start gap-3">
            <div className="grid gap-1.5">
              <Label>{t("blueprints.name")}</Label>
              <Input aria-label={t("blueprints.name")} value={name} disabled={readOnly} onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("blueprints.description")}</Label>
              <Input aria-label={t("blueprints.description")} value={description} disabled={readOnly} onChange={(e) => setDescription(e.target.value)} />
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>{t("blueprints.platform")}</Label>
                <Select value={platform} disabled={readOnly} onValueChange={(v) => v && apply({ ...spec, platform: v })}>
                  <SelectTrigger className="w-full" aria-label={t("blueprints.platform")}>
                    <SelectValue placeholder={t("blueprints.platform.pick")} />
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
                <Label>{t("blueprints.k8s.version")}</Label>
                <Select
                  value={str(provision.KubernetesVersion) || "v1.35"}
                  disabled={readOnly}
                  onValueChange={(v) => v && patchProvision("KubernetesVersion", v)}
                >
                  <SelectTrigger className="w-full" aria-label={t("blueprints.k8s.version")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {K8S_VERSIONS.map((v) => (
                      <SelectItem key={v} value={v}>
                        {v}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("blueprints.cluster.name")}</Label>
                <Input
                  aria-label={t("blueprints.cluster.name")}
                  disabled={readOnly}
                  value={str(cluster.clusterName)}
                  onChange={(e) => patchCluster("clusterName", e.target.value)}
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("blueprints.cluster.domain")}</Label>
                <Input
                  aria-label={t("blueprints.cluster.domain")}
                  disabled={readOnly}
                  value={str(cluster.clusterDomain)}
                  onChange={(e) => patchCluster("clusterDomain", e.target.value)}
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("common.pod.cidr")}</Label>
                <Input
                  aria-label={t("common.pod.cidr")}
                  disabled={readOnly}
                  value={str(provision.PodCIDR)}
                  placeholder="10.244.0.0/16"
                  onChange={(e) => patchProvision("PodCIDR", e.target.value)}
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("common.ssh.user")}</Label>
                <Input
                  aria-label={t("common.ssh.user")}
                  disabled={readOnly}
                  value={str(ssh.SSHUser)}
                  onChange={(e) => patchProvision("SSHConfig", { ...ssh, SSHUser: e.target.value })}
                />
              </div>
            </div>

            <div className="grid gap-2">
              <Label>{t("blueprints.node.pools")}</Label>
              {POOL_DEFS.map((def) => (
                <PoolBox
                  key={def.key}
                  poolKey={def.key as PoolKey}
                  pool={formPool(spec, def.wireKey)}
                  onPoolChange={(p) => !readOnly && apply(withPool(spec, def.wireKey, def.role, p))}
                  networkSchema={networkSchema}
                  diskSchema={diskSchema}
                  gpuSchema={gpuSchema}
                  disabled={readOnly}
                />
              ))}
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <ClusterCniField
                apps={runtimeApps}
                value={str(provision.CNI) || "flannel"}
                onChange={(v) => patchProvision("CNI", v)}
                disabled={readOnly}
              />
              <ClusterCriField
                apps={runtimeApps}
                value={str(provision.CRI) || "containerd"}
                fields={asDict(provision.criFields) as Record<string, string>}
                onChange={(cri, criFields) => patchProvisionMany({ CRI: cri, criFields })}
                onFieldsChange={(fields) => patchProvision("criFields", fields)}
                disabled={readOnly}
              />
              <ClusterCsiField
                apps={runtimeApps}
                value={str(provision.CSI)}
                fields={asDict(provision.csiFields) as Record<string, string>}
                values={str(provision.csiValues)}
                onChange={(csi, csiFields) => patchProvisionMany({ CSI: csi, csiFields })}
                onFieldsChange={(fields) => patchProvision("csiFields", fields)}
                onValuesChange={(v) => patchProvision("csiValues", v)}
                disabled={readOnly}
              />
              <ClusterGpuField
                apps={runtimeApps}
                value={str(provision.GPU)}
                fields={asDict(provision.gpuFields) as Record<string, string>}
                values={str(provision.gpuValues)}
                onChange={(gpu, gpuFields) => patchProvisionMany({ GPU: gpu, gpuFields })}
                onFieldsChange={(fields) => patchProvision("gpuFields", fields)}
                onValuesChange={(v) => patchProvision("gpuValues", v)}
                disabled={readOnly}
              />
            </div>

            <div className="grid gap-2">
              <div className="flex items-center justify-between gap-2">
                <Label>{t("cluster.install.apps.title")}</Label>
                <span className="rounded-full bg-muted px-2 py-0.5 text-xs">
                  {apps.length}
                </span>
              </div>
              <p className="text-xs text-muted-foreground">{t("blueprints.apps.hint")}</p>
              <AppSetPicker
                apps={runtimeApps}
                value={apps.map((a) => ({
                  appId: str(a.appId),
                  fields: asDict(a.fields) as Record<string, string>,
                  valuesYaml: str(a.valuesYaml),
                }))}
                onChange={(next) => apply({ ...spec, apps: next })}
                disabled={readOnly}
              />
            </div>
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {readOnly ? t("common.close") : t("settings.cancel")}
          </Button>
          {readOnly ? null : (
            <>
              {missingRequiredApps.length > 0 ? (
                <p className="mr-auto self-center text-xs text-destructive">
                  {t("blueprints.apps.missing.required.fields", {
                    apps: missingRequiredApps.join(", "),
                  })}
                </p>
              ) : null}
              <Button
                disabled={
                  save.isPending || !name.trim() || missingRequiredApps.length > 0
                }
                onClick={() => save.mutate()}
              ><Save />
                {t("blueprints.save")}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
