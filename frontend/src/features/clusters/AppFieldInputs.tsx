import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { FieldHint } from "@/components/Field";
import { CredentialField } from "@/components/CredentialField";
import { useT } from "@/i18n";
import type { AppFieldSchema } from "@/lib/apps";

/**
 * Shared renderer for catalog app schema fields (AppFieldSchema):
 * used by the per-cluster OIDC provider picker (extra provider
 * fields) and the app install modal (any app's declared fields).
 * Rendering by field.type: select (with options), credential (Quartermaster
 * picker), password, number, otherwise text.
 */
export function AppFieldInput({
  field,
  value,
  onChange,
  disabled,
  invalid,
}: {
  field: AppFieldSchema;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  /** Required field left empty: marks the control as invalid. */
  invalid?: boolean;
}) {
  const { t } = useT();
  const inputDisabled = disabled;
  const hintLines: string[] = [];
  if (field.description?.trim()) hintLines.push(field.description.trim());
  if (field.required) hintLines.push(t("drydocks.fields.required"));
  if (field.default) hintLines.push(`${t("drydocks.fields.default")}: ${field.default}`);
  if (field.placeholder)
    hintLines.push(`${t("drydocks.fields.placeholder")}: ${field.placeholder}`);
  if (field.options && field.options.length > 0)
    hintLines.push(`${t("drydocks.fields.options")}: ${field.options.join(", ")}`);
  const labelRow = (
    <div className="flex min-h-5 items-center gap-1.5">
      <Label>
        {field.label}
        {field.required ? " *" : ""}
      </Label>
      <FieldHint lines={hintLines} />
    </div>
  );
  if (field.type === "select" && (field.options?.length ?? 0) > 0) {    const opts = (field.options ?? []).map((o) => ({ value: o, label: o }));
    return (
      <div className="grid content-start gap-1.5">
        {labelRow}
        <Select
          value={value}
          items={opts}
          disabled={inputDisabled}
          onValueChange={(v) => v && onChange(v)}
        >
          <SelectTrigger
            className={`w-full ${invalid ? "border-destructive" : ""}`}
            aria-label={field.label}
            aria-invalid={invalid || undefined}
          >
            <SelectValue placeholder={field.placeholder ?? field.label} />
          </SelectTrigger>
          <SelectContent>
            {opts.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    );
  }
  if (field.type === "credential") {
    return (
      <CredentialField
        label={field.label + (field.required ? " *" : "")}
        hintLines={hintLines}
        value={value}
        onChange={onChange}
        disabled={inputDisabled}
        placeholder={field.placeholder}
      />
    );
  }
  return (
    <div className="grid content-start gap-1.5">
      {labelRow}
      <Input
        type={field.type === "password" ? "password" : field.type === "number" ? "number" : "text"}
        value={value}
        placeholder={field.placeholder ?? ""}
        disabled={inputDisabled}
        aria-label={field.label}
        aria-invalid={invalid || undefined}
        className={invalid ? "border-destructive" : undefined}
        onChange={(e) => onChange(e.target.value)}
      />
    </div>
  );
}

/**
 * Two-column grid of AppFieldInput for a whole field schema,
 * bound to a values record (missing keys fall back to the
 * field's declared default).
 */
export function AppFieldsForm({
  fields,
  values,
  onChange,
  disabled,
  invalidKeys,
}: {
  fields: AppFieldSchema[];
  values: Record<string, string>;
  onChange: (key: string, value: string) => void;
  disabled?: boolean;
  /** Keys of required fields left empty (rendered invalid). */
  invalidKeys?: Set<string>;
}) {
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {fields.map((f) => (
        <AppFieldInput
          key={f.key}
          field={f}
          value={values[f.key] ?? f.default ?? ""}
          onChange={(v) => onChange(f.key, v)}
          disabled={disabled}
          invalid={invalidKeys?.has(f.key)}
        />
      ))}
    </div>
  );
}
