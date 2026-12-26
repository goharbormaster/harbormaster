import { Field } from "@/components/Field";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import type { SettingsShape } from "./types";

type UpdatesValue = NonNullable<SettingsShape["updates"]>;

/** Settings → Updates: GitHub release-check cadence. */
export function UpdatesTab({
  value,
  onChange,
}: {
  value: UpdatesValue | undefined;
  onChange: (next: UpdatesValue) => void;
}) {
  const { t } = useT();
  return (
    <div className="grid max-w-md gap-3">
      <Field
        label={t("settings.update.check.interval")}
        hint={t("settings.checks.github.releases.for.a.newer")}
      >
        <Select
          value={String(value?.checkIntervalMinutes ?? 30)}
          items={[
            { value: "0", label: t("settings.off") },
            { value: "30", label: t("settings.30.minutes") },
            { value: "60", label: t("settings.1.hour") },
          ]}
          onValueChange={(next) =>
            next !== null && onChange({ checkIntervalMinutes: Number(next) || 0 })
          }
        >
          <SelectTrigger className="w-full" aria-label={t("settings.update.check.interval")}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="0">{t("settings.off")}</SelectItem>
            <SelectItem value="30">{t("settings.30.minutes")}</SelectItem>
            <SelectItem value="60">{t("settings.1.hour")}</SelectItem>
          </SelectContent>
        </Select>
      </Field>
    </div>
  );
}
