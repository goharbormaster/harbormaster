import { Field } from "@/components/Field";
import { ToggleRow } from "./fields";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { QuartermasterEntry } from "@/components/QuartermasterSelect";
import { useT } from "@/i18n";
import type { SettingsShape } from "./types";

type NetworksValue = NonNullable<SettingsShape["networks"]>;

/** Settings → Networks: zone/DNS toggles, listener address, ExternalDNS token. */
export function NetworksTab({
  value,
  onChange,
  quartermasters,
  canReadQuartermaster,
}: {
  value: NetworksValue | undefined;
  onChange: (next: NetworksValue) => void;
  quartermasters: QuartermasterEntry[];
  canReadQuartermaster: boolean;
}) {
  const { t } = useT();
  const v = value ?? {};
  const genericSecrets = quartermasters.filter((q) => q.kind === "generic-secret");
  return (
    <section className="rounded-lg border p-4">
      <div className="mb-1 text-sm font-semibold">{t("networks.title")}</div>
      <ToggleRow
        checked={v.autoCreateZones !== false}
        title={t("networks.settings.autoZones")}
        sub={t("networks.settings.autoZones.hint")}
        onCheckedChange={(checked) => onChange({ ...v, autoCreateZones: checked })}
      />
      <ToggleRow
        checked={Boolean(v.ptrRecords)}
        title={t("networks.settings.ptr")}
        sub={t("networks.settings.ptr.hint")}
        onCheckedChange={(checked) => onChange({ ...v, ptrRecords: checked })}
      />
      <ToggleRow
        checked={v.dnsAddr !== undefined && v.dnsAddr !== ""}
        title={t("networks.settings.dns")}
        sub={t("networks.settings.dns.hint")}
        onCheckedChange={(checked) =>
          onChange({ ...v, dnsAddr: checked ? v.dnsAddr || "127.0.0.1:53" : "" })
        }
      />
      <div className="mt-2 max-w-sm">
        <Field label={t("networks.settings.dns.addr")}>
          <Input
            value={v.dnsAddr ?? ""}
            placeholder="127.0.0.1:53"
            onChange={(e) => onChange({ ...v, dnsAddr: e.target.value })}
          />
        </Field>
      </div>
      <div className="mt-4 grid max-w-xl gap-2">
        <Field
          label={t("networks.settings.externalDnsToken")}
          hint={t("networks.settings.externalDnsToken.hint")}
        >
          <Input
            type="password"
            autoComplete="off"
            value={v.externalDnsToken ?? ""}
            placeholder={t("networks.settings.externalDnsToken.placeholder")}
            onChange={(e) => onChange({ ...v, externalDnsToken: e.target.value })}
          />
        </Field>
        {canReadQuartermaster && genericSecrets.length > 0 ? (
          <Field label={t("networks.settings.externalDnsToken.pick")}>
            <Select
              value=""
              onValueChange={(id) => id && onChange({ ...v, externalDnsToken: "qm:" + id })}
            >
              <SelectTrigger className="w-full" aria-label={t("networks.settings.externalDnsToken.pick")}>
                <SelectValue placeholder={t("networks.settings.externalDnsToken.pick")} />
              </SelectTrigger>
              <SelectContent>
                {genericSecrets.map((q) => (
                  <SelectItem key={q.id} value={q.id}>
                    {q.name} ({q.kind})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        ) : null}
      </div>
    </section>
  );
}

