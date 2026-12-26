import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { NumberInput } from "@/components/ui/number-input";
import { useT } from "@/i18n";
import type { NodeAutoscalerSpec } from "@/lib/deploy";

/**
 * Node-autoscaler settings block shared by the create-cluster form,
 * the per-cluster Cluster Settings tab, and the global Settings
 * defaults tab. The feature is Experimental: the badge is part of
 * the block so no surface can present it as generally available.
 */
export function NodeAutoscalerFields({
  value,
  onChange,
  disabled,
  enabledLabelKey = "autoscaler.enabled",
  hideWorkerBounds = false,
}: {
  value: NodeAutoscalerSpec;
  onChange: (patch: Partial<NodeAutoscalerSpec>) => void;
  disabled?: boolean;
  enabledLabelKey?: string;
  /** Global settings surface: min/max workers are per-cluster only. */
  hideWorkerBounds?: boolean;
}) {
  const { t } = useT();
  const numField = (
    label: string,
    field: keyof NodeAutoscalerSpec,
    hint: string,
    max?: number,
  ) => (
    <div className="grid gap-1.5">
      {/* Two reserved label lines + two reserved hint lines keep
          every grid row parallel even when labels/hints wrap or
          are absent in narrow (modal) columns. */}
      <Label className="min-h-10">{label}</Label>
      <NumberInput
        value={Number(value[field]) || 0}
        min={0}
        max={max}
        disabled={disabled || !value.enabled}
        aria-label={label}
        onChange={(n) => onChange({ [field]: n } as Partial<NodeAutoscalerSpec>)}
      />
      <p className="min-h-8 text-xs text-muted-foreground">{hint}</p>
    </div>
  );

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h4 className="text-sm font-semibold">{t("autoscaler.title")}</h4>
        <span className="rounded-full border border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_18%,transparent)] px-2 py-0.5 text-[11px] font-semibold text-[var(--warn)]">
          {t("autoscaler.experimental")}
        </span>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("autoscaler.description")}
      </p>
      <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
        <Checkbox
          checked={value.enabled}
          disabled={disabled}
          aria-label={t(enabledLabelKey)}
          onCheckedChange={(checked) => onChange({ enabled: checked === true })}
        />
        {t(enabledLabelKey)}
      </label>
      <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
        <Checkbox
          checked={value.scaleDownEnabled}
          disabled={disabled || !value.enabled}
          aria-label={t("autoscaler.scale.down")}
          onCheckedChange={(checked) =>
            onChange({ scaleDownEnabled: checked === true })
          }
        />
        {t("autoscaler.scale.down")}
      </label>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-3">
        {!hideWorkerBounds ? (
          <>
            {numField(t("autoscaler.min.workers"), "minWorkers", "")}
            {numField(
              t("autoscaler.max.workers"),
              "maxWorkers",
              t("autoscaler.max.workers.hint"),
            )}
          </>
        ) : null}
        {numField(
          t("autoscaler.pending.threshold"),
          "pendingThresholdMinutes",
          t("autoscaler.pending.threshold.hint"),
        )}
        {numField(
          t("autoscaler.cooldown"),
          "cooldownMinutes",
          t("autoscaler.cooldown.hint"),
        )}
        {numField(
          t("autoscaler.scale.up.util"),
          "scaleUpUtilizationPercent",
          t("autoscaler.scale.up.util.hint"),
          100,
        )}
        {numField(
          t("autoscaler.scale.down.util"),
          "scaleDownUtilizationPercent",
          t("autoscaler.scale.down.util.hint"),
          100,
        )}
      </div>
    </div>
  );
}
