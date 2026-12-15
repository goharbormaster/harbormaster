import { useMemo } from "react";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import type { CatalogApp } from "@/lib/apps";
import { AppFieldInput } from "@/features/clusters/AppFieldInputs";

/**
 * Shared CNI/CRI provisioning pickers used by the create-cluster
 * form and the cluster Settings tab. Both the network plugin and
 * the container runtime are catalog apps (type "cni" / "cri")
 * selected at provisioning time; CRI apps may declare fields
 * (rendered below the picker) whose values persist as criFields
 * on the cluster provision config.
 */

export function appsOfType(
  apps: CatalogApp[] | undefined,
  type: string,
  category?: string,
): CatalogApp[] {
  return (apps ?? []).filter((a) => {
    const t = String(a.type || "").trim().toLowerCase();
    const c = String(a.category || "").trim().toLowerCase();
    return t === type || (category != null && c === category.toLowerCase());
  });
}

/** Declared-field defaults for a freshly picked CRI app. */
export function criFieldDefaults(app?: CatalogApp): Record<string, string> {
  const out: Record<string, string> = {};
  for (const f of app?.fields ?? []) {
    if (f.default) out[f.key] = f.default;
  }
  return out;
}

export function ClusterCniField({
  apps,
  value,
  onChange,
  disabled,
}: {
  apps?: CatalogApp[];
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const options = useMemo(
    () => [
      ...appsOfType(apps, "cni", "cni").map((a) => ({ value: a.id, label: a.name })),
      { value: "custom", label: t("common.custom.manifest.url.yaml") },
    ],
    [apps, t],
  );
  return (
    <div className="grid gap-1.5">
      <Label>{t("common.cni.network.plugin")}</Label>
      <Select
        value={value}
        items={options}
        disabled={disabled}
        onValueChange={(v) => v && onChange(v)}
      >
        <SelectTrigger className="w-full" aria-label={t("common.cni.network.plugin")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

export function ClusterCriField({
  apps,
  value,
  fields,
  onChange,
  onFieldsChange,
  disabled,
}: {
  apps?: CatalogApp[];
  value: string;
  fields: Record<string, string>;
  /** onChange receives the picked CRI id plus its declared-field defaults. */
  onChange: (value: string, defaults: Record<string, string>) => void;
  onFieldsChange: (fields: Record<string, string>) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const criApps = useMemo(() => appsOfType(apps, "cri", "container runtime"), [apps]);
  const options = useMemo(
    () => criApps.map((a) => ({ value: a.id, label: a.name })),
    [criApps],
  );
  const selected = criApps.find((a) => a.id === value);
  const pick = (v: string) => {
    const app = criApps.find((a) => a.id === v);
    onChange(v, criFieldDefaults(app));
  };
  // The CRI picker and the selected runtime's fields share one
  // full-width row (parallel columns, uniform label rows) instead
  // of stacking the fields under the picker in the parent grid.
  return (
    <div className="grid content-start gap-3 col-span-full sm:grid-cols-2">
      <div className="grid content-start gap-1.5">
        <div className="flex min-h-5 items-center gap-1.5">
          <Label>{t("common.cri.container.runtime")}</Label>
        </div>
        <Select
          value={value}
          items={options}
          disabled={disabled}
          onValueChange={(v) => v && pick(v)}
        >
          <SelectTrigger className="w-full" aria-label={t("common.cri.container.runtime")}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {options.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {(selected?.fields ?? []).map((f) => (
        <AppFieldInput
          key={f.key}
          field={f}
          value={fields[f.key] ?? f.default ?? ""}
          disabled={disabled}
          onChange={(v) => onFieldsChange({ ...fields, [f.key]: v })}
        />
      ))}
    </div>
  );
}
