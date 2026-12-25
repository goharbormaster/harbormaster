import { useQuery } from "@tanstack/react-query";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { chartVersionOptions, type AppChartVersions, type CatalogApp } from "@/lib/apps";

/** Select sentinel for "latest" (Radix items cannot use an empty value). */
const LATEST = "__latest__";

/**
 * Helm chart version picker for the install dialog (and, through it, every
 * bundle wizard step). The version list is fetched from the app's repository
 * index on open; "latest" is always the first entry and the default, and the
 * remaining versions follow newest first. An unreachable index degrades to
 * "latest" - it never blocks the install.
 */
export function ChartVersionSelect({
  app,
  value,
  onChange,
  disabled,
}: {
  app: CatalogApp;
  value: string;
  onChange: (version: string) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const enabled = app.type === "helm" && !!app.helmRepoURL;
  const versionsQuery = useQuery<AppChartVersions>({
    queryKey: ["app-chart-versions", app.id],
    queryFn: () => api.get(`/api/apps/${encodeURIComponent(app.id)}/versions`),
    enabled,
    retry: false,
    staleTime: 5 * 60_000,
  });
  if (!enabled) return null;

  const options = chartVersionOptions(versionsQuery.data);
  const labelFor = (v: string | null) => {
    const opt = options.find((o) => (o.value || LATEST) === v);
    if (!opt) return t("apps.chart.version.latest");
    return opt.latest && opt.version
      ? `${opt.version} (${t("apps.chart.version.latest")})`
      : opt.version || t("apps.chart.version.latest");
  };
  return (
    <div className="grid gap-1.5">
      <Label>{t("apps.chart.version")}</Label>
      <Select
        value={value || LATEST}
        onValueChange={(v) => onChange(!v || v === LATEST ? "" : v)}
        disabled={disabled || versionsQuery.isLoading}
      >
        <SelectTrigger aria-label={t("apps.chart.version")}>
          <SelectValue placeholder={t("apps.chart.version.latest")}>{labelFor}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {options.map((opt) => (
            <SelectItem key={opt.value || LATEST} value={opt.value || LATEST}>
              {labelFor(opt.value || LATEST)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {versionsQuery.data?.error ? (
        <p className="text-xs text-muted-foreground">{t("apps.chart.version.error")}</p>
      ) : null}
    </div>
  );
}
