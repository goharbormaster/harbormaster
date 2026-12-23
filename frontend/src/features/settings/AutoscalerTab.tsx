import { NodeAutoscalerFields } from "@/features/clusters/NodeAutoscalerFields";
import { useT } from "@/i18n";
import { DEFAULT_NODE_AUTOSCALER, type NodeAutoscalerSpec } from "@/lib/deploy";
import type { SettingsShape } from "./types";

type AutoscalerValue = NonNullable<SettingsShape["nodeAutoscaler"]>;

/** Settings → Node Autoscaler (experimental): the global threshold defaults. */
export function AutoscalerTab({
  value,
  onChange,
  canWrite,
}: {
  value: AutoscalerValue | undefined;
  onChange: (next: AutoscalerValue) => void;
  canWrite: boolean;
}) {
  const { t } = useT();
  const v = value;
  return (
    <section className="rounded-lg border p-4">
      <NodeAutoscalerFields
        disabled={!canWrite}
        enabledLabelKey="autoscaler.enabled.default"
        hideWorkerBounds
        value={{
          enabled: Boolean(v?.enabled),
          minWorkers: DEFAULT_NODE_AUTOSCALER.minWorkers,
          maxWorkers: DEFAULT_NODE_AUTOSCALER.maxWorkers,
          scaleDownEnabled: Boolean(v?.scaleDownEnabled),
          pendingThresholdMinutes:
            v?.pendingThresholdMinutes ?? DEFAULT_NODE_AUTOSCALER.pendingThresholdMinutes,
          cooldownMinutes: v?.cooldownMinutes ?? DEFAULT_NODE_AUTOSCALER.cooldownMinutes,
          scaleUpUtilizationPercent:
            v?.scaleUpUtilizationPercent ?? DEFAULT_NODE_AUTOSCALER.scaleUpUtilizationPercent,
          scaleDownUtilizationPercent:
            v?.scaleDownUtilizationPercent ?? DEFAULT_NODE_AUTOSCALER.scaleDownUtilizationPercent,
        }}
        onChange={(patch: Partial<NodeAutoscalerSpec>) => onChange({ ...v, ...patch })}
      />
      <p className="mt-3 text-xs text-muted-foreground">{t("autoscaler.global.hint")}</p>
    </section>
  );
}
