import { useT } from "@/i18n";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

/** Auto-refresh choices for the inspector data (value in ms, "0" = off). */
export const REFRESH_OPTIONS = [
  { value: "0", labelKey: "settings.off" },
  { value: "5000", labelKey: "cluster.5s" },
  { value: "10000", labelKey: "cluster.10s" },
  { value: "30000", labelKey: "cluster.30s" },
  { value: "60000", labelKey: "cluster.1m" },
];

/** Auto-refresh interval picker (controlled). */
export function ClusterRefreshSelect({
  value,
  onChange,
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useT();
  return (
    <div className="mb-2 flex items-center justify-end gap-2">
      <label className="text-xs font-semibold whitespace-nowrap" htmlFor="inspector-refresh">
        {t("cluster.auto.refresh")}
      </label>
      <Select
        value={value}
        items={REFRESH_OPTIONS.map((opt) => ({ value: opt.value, label: t(opt.labelKey) }))}
        onValueChange={(next) => {
          if (next) onChange(next);
        }}
      >
        <SelectTrigger id="inspector-refresh" className="w-28">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {REFRESH_OPTIONS.map((opt) => (
            <SelectItem key={opt.value} value={opt.value}>
              {t(opt.labelKey)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}
