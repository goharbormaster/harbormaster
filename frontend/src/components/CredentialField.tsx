import { Label } from "@/components/ui/label";
import { FieldHint } from "@/components/Field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useQuartermasters } from "@/components/QuartermasterSelect";
import { useT } from "@/i18n";

/**
 * Credential input shared by every schema-driven form (drydock connection/
 * additional/per-node fields, barrelman channel configs, plugin settings):
 * a masked secret value or a Quartermaster reference picked from the vault
 * ("qm:<credential-id>"). References are resolved server-side at use time.
 */
export function CredentialField({
  label,
  hintLines,
  value,
  onChange,
  disabled,
  placeholder,
}: {
  label: string;
  hintLines?: string[];
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
  placeholder?: string;
}) {
  const { t } = useT();
  const quartermasters = useQuartermasters();
  const options = (quartermasters.data ?? []).filter((c) => !c.system);
  const selected = value.startsWith("qm:") ? value.slice(3) : "";
  return (
    <div className="grid content-start gap-1.5">
      <div className="flex min-h-5 items-center gap-1.5">
        <Label>{label}</Label>
        {hintLines && hintLines.length > 0 ? <FieldHint lines={hintLines} /> : null}
      </div>
      <div className="flex gap-1.5">
        <Input
          type="password"
          autoComplete="new-password"
          value={value}
          disabled={disabled}
          placeholder={placeholder ?? "qm:<credential-id> or secret"}
          aria-label={label}
          onChange={(e) => onChange(e.target.value)}
        />
        {options.length > 0 ? (
          <Select
            value={selected}
            items={options.map((c) => ({ value: c.id, label: c.name }))}
            disabled={disabled}
            onValueChange={(id) => id && onChange("qm:" + id)}
          >
            <SelectTrigger className="w-44" aria-label={t("quartermaster.pick")}>
              <SelectValue placeholder={t("quartermaster.pick")} />
            </SelectTrigger>
            <SelectContent>
              {options.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
      </div>
    </div>
  );
}
