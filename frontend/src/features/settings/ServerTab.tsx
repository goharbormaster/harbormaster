import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import { TLSSettingsCard } from "./TLSSettingsCard";
import { ToggleRow } from "./fields";
import type { SettingsShape } from "./types";

type ServerValue = NonNullable<SettingsShape["server"]>;
type StorageValue = NonNullable<SettingsShape["storage"]>;
type MetricsValue = NonNullable<SettingsShape["metrics"]>;

const LOG_LEVELS = ["debug", "info", "warn", "error"];

/**
 * Settings → Server & Logging: listen address, log level, store DSN, job
 * retention, the CLI connection card, the metrics exporter (with history
 * retention) and the TLS certificate card.
 */
export function ServerTab({
  server,
  storage,
  metrics,
  onServerChange,
  onStorageChange,
  onMetricsChange,
}: {
  server: ServerValue | undefined;
  storage: StorageValue | undefined;
  metrics: MetricsValue | undefined;
  onServerChange: (next: ServerValue) => void;
  onStorageChange: (next: StorageValue) => void;
  onMetricsChange: (next: MetricsValue) => void;
}) {
  const { t } = useT();
  return (
    <>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field
          label={t("settings.server.listen.address")}
          badge
          hint={t("settings.non.loopback.binds.need.authentication.configured")}
        >
          <Input
            value={server?.addr || ""}
            placeholder="127.0.0.1:8080 or :8080"
            aria-label={t("settings.server.listen.address")}
            onChange={(e) => onServerChange({ ...server, addr: e.target.value })}
          />
        </Field>
        <Field label={t("settings.log.level")} hint={t("settings.applies.immediately")}>
          <Select
            value={server?.logLevel || "info"}
            items={LOG_LEVELS.map((v) => ({ value: v, label: v }))}
            onValueChange={(v) => v && onServerChange({ ...server, logLevel: v })}
          >
            <SelectTrigger className="w-full" aria-label={t("settings.log.level")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {LOG_LEVELS.map((v) => (
                <SelectItem key={v} value={v}>
                  {v}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={t("settings.server.store.dsn")} badge hint={t("settings.file.path.or.database.url")}>
          <Input
            value={storage?.storeDSN || ""}
            placeholder="harbormaster.db, postgres://…, mysql://…"
            aria-label={t("settings.server.store.dsn")}
            onChange={(e) => onStorageChange({ ...storage, storeDSN: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.job.history.retention.days")}
          hint={t("settings.how.long.finished.job.records.are")}
        >
          <NumberInput
            min={0}
            step={1}
            value={storage?.jobsRetentionDays ?? ""}
            placeholder="30"
            aria-label={t("settings.job.history.retention.days")}
            onChange={(jobsRetentionDays) => onStorageChange({ ...storage, jobsRetentionDays })}
          />
        </Field>
      </div>
      <div className="rounded-lg border p-3">
        <div className="mb-1 text-sm font-semibold">{t("settings.cli.connection.title")}</div>
        <p className="text-sm text-muted-foreground">{t("settings.cli.connection.body")}</p>
        <pre className="mt-2 overflow-x-auto rounded-lg bg-[var(--surface-code)] p-3 font-mono text-xs leading-relaxed text-foreground/90">{`harbormaster config set-context home --server ${window.location.origin} --token <your-api-token> --current\nharbormaster config use-context home\nharbormaster cluster list\nharbormaster export -o harbor.yaml\nharbormaster plan -f harbor.yaml`}</pre>
      </div>
      <div className="rounded-lg border p-3">
        <div className="mb-1 text-sm font-semibold">{t("settings.metrics")}</div>
        <ToggleRow
          checked={Boolean(metrics?.enabled)}
          title={t("settings.metrics.enableExporter")}
          sub={t("settings.metrics.hint")}
          onCheckedChange={(enabled) => onMetricsChange({ ...metrics, enabled })}
        />
        <div className="mt-4 max-w-sm">
          <Field label={t("settings.metrics.endpoint")}>
            <Input value="/metrics" readOnly />
          </Field>
        </div>
        <div className="mt-4 max-w-sm">
          <Field
            label={t("settings.metrics.historyDays")}
            hint={t("settings.metrics.historyDays.hint")}
          >
            <NumberInput
              value={metrics?.historyRetentionDays ?? 7}
              min={0}
              max={90}
              aria-label={t("settings.metrics.historyDays")}
              onChange={(historyRetentionDays) =>
                onMetricsChange({ ...metrics, historyRetentionDays })
              }
            />
          </Field>
        </div>
        <p className="mt-3 text-xs text-muted-foreground">{t("settings.metrics.scrapeHint")}</p>
      </div>
      <TLSSettingsCard />
    </>
  );
}
