import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NumberInput } from "@/components/ui/number-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import {
  GPU_VENDORS,
  type CreateClusterForm,
  type DiskSpec,
  type GPUSpec,
  type PoolKey,
  type SchemaField as SchemaFieldDef,
} from "@/lib/deploy";
import { NetworkInterfacesField } from "@/features/clusters/NetworkInterfacesField";
import { SchemaField } from "@/components/SchemaField";

const CP_COUNTS = [1, 3, 5, 7, 9];
// LB pool topologies: 0 = kube-vip on the control planes (or an
// external/cloud LB), 1 = single dedicated LB, 2 = HA pair behind a
// VIP. More than 2 behind one VIP adds no HA; the backend accepts
// any count via API/YAML for exotic setups.
const LB_COUNTS = [0, 1, 2];

/** Nearest allowed preset for a pool count (workers are free numbers). */
export function nearestPoolCount(poolKey: PoolKey, count: number): number {
  const presets = poolKey === "controlPlane" ? CP_COUNTS : poolKey === "lb" ? LB_COUNTS : null;
  if (!presets) return count;
  return presets.reduce((best, n) => (Math.abs(n - count) < Math.abs(best - count) ? n : best), presets[0]);
}

const POOL_TITLES: Record<PoolKey, { titleKey: string; pillKey: string }> = {
  controlPlane: { titleKey: "common.control.plane.pool", pillKey: "common.quorum" },
  worker: { titleKey: "common.worker.pool", pillKey: "common.application.workloads" },
  lb: { titleKey: "common.load.balancer.pool", pillKey: "common.optional.0.1.2" },
};

function DiskField({
  disk,
  index,
  onChange,
  onRemove,
  schemaFields,
  disabled,
}: {
  disk: DiskSpec;
  index: number;
  onChange: (d: DiskSpec) => void;
  onRemove: () => void;
  /** Drydock per-node schema fields targeting disks. */
  schemaFields?: SchemaFieldDef[];
  disabled?: boolean;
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
          disabled={disabled}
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
        disabled={disabled}
        onChange={(v) => onChange({ ...disk, sizeMB: v })}
      />
      <Label>{t("cluster.disk.layout")}</Label>
      <Select
        value={disk.layout}
        disabled={disabled}
        items={[
          { value: "default", label: t("cluster.disk.layout.default") },
          { value: "custom", label: t("cluster.disk.layout.custom") },
        ]}
        onValueChange={(v) => onChange({ ...disk, layout: v === "custom" ? "custom" : "default" })}
      >
        <SelectTrigger className="w-full" aria-label={t("cluster.disk.layout")}>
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
            disabled={disabled}
            items={[
              { value: "lvm", label: t("cluster.disk.manager.lvm") },
              { value: "parted", label: t("cluster.disk.manager.parted") },
            ]}
            onValueChange={(v) => onChange({ ...disk, manager: v === "parted" ? "parted" : "lvm" })}
          >
            <SelectTrigger className="w-full" aria-label={t("cluster.disk.manager")}>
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
                  disabled={disabled}
                  onChange={(e) => setMount(i, e.target.value)}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  className="h-8 w-8 shrink-0"
                  title={t("cluster.disk.mountpoint.remove")}
                  aria-label={t("cluster.disk.mountpoint.remove")}
                  disabled={disabled}
                  onClick={() => removeMount(i)}
                ><X />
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
            disabled={disabled}
            onClick={() => onChange({ ...disk, mountPoints: [...disk.mountPoints, ""] })}
          ><Plus />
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
          disabled={disabled}
          onChange={(v) =>
            onChange({ ...disk, params: { ...(disk.params ?? {}), [f.key]: v } })
          }
        />
      ))}
    </div>
  );
}

/** One node-pool editor (control plane / worker / LB): counts, CPU/RAM,
 *  disks with per-disk drydock params, network interfaces and (workers
 *  only) the GPU request. Shared by the create-cluster dialog and the
 *  blueprint editor. */
export function PoolBox({
  poolKey,
  pool,
  onPoolChange,
  networkSchema,
  diskSchema,
  gpuSchema,
  disabled,
}: {
  poolKey: PoolKey;
  pool: CreateClusterForm["controlPlane"];
  onPoolChange: (p: CreateClusterForm["controlPlane"]) => void;
  /** Drydock per-node schema fields targeting networks. */
  networkSchema?: SchemaFieldDef[];
  /** Drydock per-node schema fields targeting disks. */
  diskSchema?: SchemaFieldDef[];
  /** Drydock per-node schema fields targeting GPUs. */
  gpuSchema?: SchemaFieldDef[];
  /** Read-only rendering (blueprint view mode). */
  disabled?: boolean;
}) {
  const { t } = useT();
  const meta = POOL_TITLES[poolKey];
  const gpu = pool.gpu;
  const setGpu = (patch: Partial<GPUSpec>) =>
    onPoolChange({
      ...pool,
      gpu: { count: 1, vendor: "nvidia", type: "", taint: true, params: {}, ...gpu, ...patch },
    });
  const toggleGpu = (on: boolean) =>
    onPoolChange({
      ...pool,
      gpu: on ? { count: 1, vendor: "nvidia", type: "", taint: true, params: {}, ...gpu } : undefined,
    });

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

  // The combobox never shows a count outside its presets: off-list values
  // (set through YAML) snap to the nearest allowed option.
  const shownCount = nearestPoolCount(poolKey, pool.count);
  const countControl =
    poolKey === "controlPlane" ? (
      <Select
        value={String(shownCount)}
        items={CP_COUNTS.map((n) => ({ value: String(n), label: String(n) }))}
        disabled={disabled}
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
        value={String(shownCount)}
        items={LB_COUNTS.map((n) => ({ value: String(n), label: String(n) }))}
        disabled={disabled}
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
        disabled={disabled}
        onChange={(v) => onPoolChange({ ...pool, count: v })}
      />
    );

  return (
    <div className="rounded-lg border p-3">
      <div className="mb-2 flex items-center justify-between gap-2">
        <span className="text-sm font-semibold">{t(meta.titleKey)}</span>
        <div className="flex items-center gap-2">
          <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{t(meta.pillKey)}</span>
          <Button type="button" variant="outline" size="sm" className="gap-1" disabled={disabled} onClick={addDisk}>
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
            disabled={disabled}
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
            disabled={disabled}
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
              disabled={disabled}
            />
          ))}
        </div>
      ) : null}

      <div className="mt-3">
        <NetworkInterfacesField
          value={pool.networks ?? []}
          onChange={(networks) => onPoolChange({ ...pool, networks })}
          schema={networkSchema ?? []}
          disabled={disabled}
        />
      </div>

      {poolKey === "worker" ? (
        <div className="mt-3 border-t pt-3">
          <div className="flex items-center justify-between gap-2">
            <label className="flex items-center gap-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              <Checkbox
                checked={!!gpu}
                disabled={disabled}
                onCheckedChange={(checked) => toggleGpu(checked === true)}
              />
              {t("cluster.gpu.title")}
            </label>
            {gpu ? (
              <span className="rounded-full bg-muted px-2 py-0.5 text-[11px]">
                {gpu.vendor} × {gpu.count}
              </span>
            ) : null}
          </div>
          {gpu ? (
            <div className="mt-2 grid gap-2">
              <div className="grid grid-cols-3 gap-2">
                <NumberInput
                  value={gpu.count}
                  min={1}
                  aria-label={t("cluster.gpu.count")}
                  disabled={disabled}
                  onChange={(v) => setGpu({ count: Math.max(1, v) })}
                />
                <Select
                  value={gpu.vendor}
                  disabled={disabled}
                  onValueChange={(v) => setGpu({ vendor: v ?? "nvidia" })}
                >
                  <SelectTrigger aria-label={t("cluster.gpu.vendor")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {GPU_VENDORS.map((v) => (
                      <SelectItem key={v} value={v}>
                        {v}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Input
                  value={gpu.type}
                  placeholder={t("cluster.gpu.type.placeholder")}
                  aria-label={t("cluster.gpu.type")}
                  disabled={disabled}
                  onChange={(e) => setGpu({ type: e.target.value })}
                />
              </div>
              <label className="flex items-center gap-2 text-xs text-muted-foreground">
                <Checkbox
                  checked={gpu.taint}
                  disabled={disabled}
                  onCheckedChange={(checked) => setGpu({ taint: checked === true })}
                />
                {t("cluster.gpu.taint")}
              </label>
              {(gpuSchema ?? []).map((field) => (
                <SchemaField
                  key={field.key}
                  field={field}
                  kind="pernode"
                  value={gpu.params?.[field.key] ?? ""}
                  disabled={disabled}
                  onChange={(v) =>
                    setGpu({ params: { ...(gpu.params ?? {}), [field.key]: v } })
                  }
                />
              ))}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
