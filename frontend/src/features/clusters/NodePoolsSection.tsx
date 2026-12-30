import { useT } from "@/i18n";
import { POOL_DEFS, type CreateClusterForm, type PoolKey, type SchemaField as SchemaFieldDef } from "@/lib/deploy";
import { PoolBox } from "./PoolBox";

/**
 * Right column of the create-cluster form: one pool box per node role
 * (control plane, workers, load balancers) plus the live sizing summary.
 * Hidden for "deploy onto existing VMs" mode.
 */
export function NodePoolsSection({
  form,
  set,
  networkSchema,
  diskSchema,
  gpuSchema,
  totals,
}: {
  form: CreateClusterForm;
  set: <K extends keyof CreateClusterForm>(key: K, value: CreateClusterForm[K]) => void;
  networkSchema: SchemaFieldDef[];
  diskSchema: SchemaFieldDef[];
  gpuSchema?: SchemaFieldDef[];
  totals: { count: number; cpu: number; ramGB: string; diskGB: string };
}) {
  const { t } = useT();
  if (form.existingMode) return null;
  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
        {t("common.node.pools.compute.sizing")}
      </h3>
      {POOL_DEFS.map((def) => (
        <PoolBox
          key={def.key}
          poolKey={def.key}
          pool={form[def.key]}
          onPoolChange={(p) => set(def.key as PoolKey, p)}
          networkSchema={networkSchema}
          diskSchema={diskSchema}
          gpuSchema={gpuSchema}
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
  );
}
