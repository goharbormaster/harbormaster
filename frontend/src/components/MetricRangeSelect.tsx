import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import { metricRanges } from "@/lib/monitoring";

/**
 * Grafana-style time-range combobox for the metric charts: short ranges
 * read the in-browser live buffer, long ones the stored server history.
 */
export function MetricRangeSelect({
  value,
  onChange,
  retentionDays,
}: {
  value: string;
  onChange: (id: string) => void;
  /** Stored-history retention: day ranges beyond it are not offered. */
  retentionDays?: number;
}) {
  const { t } = useT();
  const ranges = metricRanges(retentionDays);
  return (
    <Select
      value={value}
      items={ranges.map((r) => ({ value: r.id, label: r.label }))}
      onValueChange={(v) => v && onChange(v)}
    >
      <SelectTrigger size="sm" className="w-28" aria-label={t("monitoring.range")}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {ranges.map((r) => (
          <SelectItem key={r.id} value={r.id}>
            {r.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
