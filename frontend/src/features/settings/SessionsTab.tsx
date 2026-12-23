import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import { useT } from "@/i18n";
import type { SettingsShape } from "./types";

type SessionsValue = NonNullable<SettingsShape["sessions"]>;

/** Settings → User Sessions: session lifetime and the optional Redis backend. */
export function SessionsTab({
  value,
  onChange,
}: {
  value: SessionsValue | undefined;
  onChange: (next: SessionsValue) => void;
}) {
  const { t } = useT();
  const v = value ?? {};
  return (
    <div className="grid gap-4">
      <div className="rounded-lg border p-3">
        <div className="mb-1 text-sm font-semibold">{t("settings.sessions.title")}</div>
        <p className="text-sm text-muted-foreground">{t("settings.sessions.body")}</p>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("settings.sessions.ttl")} hint={t("settings.sessions.ttl.hint")}>
          <NumberInput
            min={1}
            step={1}
            value={v.ttlMinutes ?? ""}
            placeholder="720"
            aria-label={t("settings.sessions.ttl")}
            onChange={(ttlMinutes) => onChange({ ...v, ttlMinutes })}
          />
        </Field>
        <Field
          label={t("settings.sessions.redis.ping")}
          badge
          hint={t("settings.sessions.redis.ping.hint")}
        >
          <NumberInput
            min={0}
            step={1}
            value={v.redisPingTimeoutSeconds ?? ""}
            placeholder="5"
            aria-label={t("settings.sessions.redis.ping")}
            onChange={(redisPingTimeoutSeconds) => onChange({ ...v, redisPingTimeoutSeconds })}
          />
        </Field>
        <Field
          label={t("settings.sessions.redis.url")}
          badge
          hint={t("settings.sessions.redis.url.hint")}
        >
          <Input
            type="password"
            value={v.redisURL || ""}
            placeholder="redis://127.0.0.1:6379/0"
            aria-label={t("settings.sessions.redis.url")}
            onChange={(e) => onChange({ ...v, redisURL: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.sessions.redis.prefix")}
          badge
          hint={t("settings.sessions.redis.prefix.hint")}
        >
          <Input
            value={v.redisKeyPrefix || ""}
            placeholder="hm:session:"
            aria-label={t("settings.sessions.redis.prefix")}
            onChange={(e) => onChange({ ...v, redisKeyPrefix: e.target.value })}
          />
        </Field>
      </div>
    </div>
  );
}
