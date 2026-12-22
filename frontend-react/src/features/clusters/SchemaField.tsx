import { useEffect, useRef, useState } from "react";
import { Eye, EyeOff, Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { FieldHint } from "@/components/FieldHint";
import { useQuartermasters } from "@/features/quartermaster/QuartermasterSelect";
import { useT } from "@/i18n";
import type { SchemaField as SchemaFieldDef } from "@/lib/deploy";

/**
 * Schema-driven plugin field (conn/additional/per-node), port of
 * createPluginFieldElement in legacy deploy_modal.js. Select
 * rendering applies to additional/per-node fields; conn fields
 * stay free-text (except password/number typing) as before.
 *
 * Field types: text (default), password, number, select, checkbox,
 * and stringlist — a repeatable list of text rows with Add/Remove
 * buttons. The stored value is the entries joined with "," (plugins
 * split on commas); typing a comma-separated value into a row and
 * clicking Add re-renders it as separate fields.
 */
function splitListValue(s: string): string[] {
  return s
    .split(",")
    .map((x) => x.trim())
    .filter(Boolean);
}

export function StringListField({
  field,
  labelText,
  value,
  onChange,
  disabled,
  hintLines,
}: {
  field: SchemaFieldDef;
  labelText: string;
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
  hintLines?: string[];
}) {
  const { t } = useT();
  const initial = splitListValue(value ?? "");
  const [rows, setRows] = useState<string[]>(initial.length > 0 ? initial : [""]);
  const lastEmitted = useRef(value ?? "");

  // Sync from externally-changed values (settings load/reset) without
  // clobbering in-progress typing (our own emits are tracked).
  useEffect(() => {
    if (value !== lastEmitted.current) {
      lastEmitted.current = value ?? "";
      const parts = splitListValue(value ?? "");
      setRows(parts.length > 0 ? parts : [""]);
    }
  }, [value]);

  const emit = (next: string[]) => {
    const joined = next.map((x) => x.trim()).filter(Boolean).join(",");
    lastEmitted.current = joined;
    onChange(joined);
  };
  const setRow = (i: number, v: string) => {
    const next = [...rows];
    next[i] = v;
    setRows(next);
    emit(next);
  };
  const addRow = () => {
    // Split any comma-filled rows into separate fields, then append
    // one fresh empty row.
    const parts = rows.flatMap((r) => splitListValue(r));
    const next = [...parts, ""];
    setRows(next);
    emit(next);
  };
  const removeRow = (i: number) => {
    const next = rows.filter((_, j) => j !== i);
    const final = next.length > 0 ? next : [""];
    setRows(final);
    emit(final);
  };

  return (
    <div className="grid content-start gap-1.5">
      <div className="flex min-h-5 items-center gap-1.5">
        <Label>{labelText}</Label>
        {hintLines && hintLines.length > 0 ? <FieldHint lines={hintLines} /> : null}
      </div>
      <div className="grid content-start gap-1.5">
        {rows.map((row, i) => (
          <div key={i} className="flex gap-1">
            <Input
              value={row}
              disabled={disabled}
              placeholder={i === 0 ? field.placeholder || "" : ""}
              aria-label={`${labelText} ${i + 1}`}
              onChange={(e) => setRow(i, e.target.value)}
            />
            {rows.length > 1 ? (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                disabled={disabled}
                aria-label={t("common.remove")}
                title={t("common.remove")}
                onClick={() => removeRow(i)}
              >
                <X className="h-4 w-4" />
              </Button>
            ) : null}
          </div>
        ))}
        <div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={disabled}
            className="gap-1"
            onClick={addRow}
          >
            <Plus className="h-3.5 w-3.5" />
            {t("common.add")}
          </Button>
        </div>
      </div>
    </div>
  );
}
/**
 * Credential input: a secret value (password-masked) or a Quartermaster
 * reference picked from the vault ("qm:<credential-id>"). The reference is
 * resolved server-side at operation time.
 */
function CredentialField({
  labelText,
  labelRow,
  value,
  onChange,
  disabled,
  placeholder,
}: {
  labelText: string;
  labelRow: React.ReactNode;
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
      {labelRow}
      <div className="flex gap-1.5">
        <Input
          type="password"
          autoComplete="new-password"
          value={value}
          disabled={disabled}
          placeholder={placeholder ?? "qm:<credential-id> or secret"}
          aria-label={labelText}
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

export function SchemaField({
  field,
  kind = "additional",
  value,
  onChange,
  disabled,
}: {
  field: SchemaFieldDef;
  kind?: "conn" | "additional" | "pernode";
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
}) {
  const { t, lang } = useT();
  const [showPassword, setShowPassword] = useState(false);
  const labelText = `${field.labels?.[lang] || field.label || field.key}${field.required ? " *" : ""}`;
  // Press-to-show hint lines: plugin description first, then meta
  // synthesized from the schema (required/default/placeholder/options).
  const hintLines: string[] = [];
  const desc = field.descriptions?.[lang] || field.description || "";
  if (desc.trim()) hintLines.push(desc.trim());
  const hintText = field.hints?.[lang] || field.hint || "";
  if (hintText.trim() && hintText.trim() !== desc.trim()) hintLines.push(hintText.trim());
  if (field.required) hintLines.push(t("drydocks.fields.required"));
  if (field.default !== undefined && field.default !== "") {
    hintLines.push(`${t("drydocks.fields.default")}: ${field.default}`);
  }
  if (field.placeholder) {
    hintLines.push(`${t("drydocks.fields.placeholder")}: ${field.placeholder}`);
  }
  if (field.options && field.options.length > 0) {
    const opts = field.options
      .map((o) =>
        o && typeof o === "object" ? String(o.label ?? o.value ?? "") : String(o),
      )
      .filter(Boolean)
      .join(", ");
    if (opts) hintLines.push(`${t("drydocks.fields.options")}: ${opts}`);
  }
  const labelRow = (
    <div className="flex min-h-5 items-center gap-1.5">
      <Label>{labelText}</Label>
      <FieldHint lines={hintLines} />
    </div>
  );

  // Checkbox fields (additional/per-node): value is the string
  // "true"/"false". An empty (unset) value falls back to the schema
  // default so clusters created before the field existed show the
  // plugin's effective default state.
  const fieldType = String(field.type || "").toLowerCase();
  if (kind !== "conn" && (fieldType === "checkbox" || fieldType === "bool" || fieldType === "boolean")) {
    const raw = String(value ?? "").trim().toLowerCase();
    const checked =
      raw === "true" ||
      raw === "1" ||
      (raw === "" && String(field.default ?? "").trim().toLowerCase() === "true");
    return (
      <div className="grid content-start gap-1.5">
        {/* Spacer matching the Label row of text/select fields so the
            checkbox aligns with sibling inputs in grid layouts
            instead of floating mid-row against taller cells. */}
        <Label aria-hidden="true" className="invisible leading-5">
          {labelText}
        </Label>
        <div className="flex items-center gap-1.5">
          <label className="flex h-8 cursor-pointer items-center gap-2.5 text-sm">
            <Checkbox
              checked={checked}
              disabled={disabled}
              aria-label={labelText}
              onCheckedChange={(v) => onChange(v === true ? "true" : "false")}
            />
            {labelText}
          </label>
          <FieldHint lines={hintLines} />
        </div>
      </div>
    );
  }

  // Stringlist fields: repeatable text rows (Add/Remove buttons);
  // value is the comma-joined list. Available for any field kind.
  if (fieldType === "stringlist") {
    return (
      <StringListField
        field={field}
        labelText={labelText}
        value={value}
        onChange={onChange}
        disabled={disabled}
        hintLines={hintLines}
      />
    );
  }

  // Credential fields: a secret or a Quartermaster reference ("qm:<id>").
  if (fieldType === "credential") {
    return (
      <CredentialField
        labelText={labelText}
        labelRow={labelRow}
        value={value}
        onChange={onChange}
        disabled={disabled}
        placeholder={field.placeholder}
      />
    );
  }

  if (kind !== "conn" && field.type === "select") {
    const options = (field.options ?? []).map((o) =>
      o && typeof o === "object"
        ? { value: String(o.value ?? ""), label: String(o.label ?? o.value ?? "") }
        : { value: String(o), label: String(o) },
    );
    const items = [
      ...(field.placeholder
        ? [{ value: "", label: field.placeholder }]
        : []),
      ...options,
    ];
    return (
      <div className="grid content-start gap-1.5">
        {labelRow}
        <Select
          value={value}
          items={items}
          disabled={disabled}
          onValueChange={(v) => onChange(v ?? "")}
        >
          <SelectTrigger className="w-full" aria-label={labelText}>
            <SelectValue placeholder={field.placeholder} />
          </SelectTrigger>
          <SelectContent>
            {items.map((o) => (
              <SelectItem key={o.value} value={o.value} disabled={o.value === "" && field.required}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    );
  }

  const type =
    field.type === "password" ? (showPassword ? "text" : "password") : field.type === "number" ? "number" : "text";

  return (
    <div className="grid content-start gap-1.5">
      {labelRow}
      {field.type === "password" ? (
        <div className="flex gap-1">
          <Input
            type={type}
            value={value}
            placeholder="••••••••"
            required={field.required}
            disabled={disabled}
            aria-label={labelText}
            onChange={(e) => onChange(e.target.value)}
          />
          <Button
            type="button"
            variant="outline"
            size="icon"
            aria-label={showPassword ? "Hide Password" : "Show Password"}
            title={t("ui.show.password")}
            onClick={() => setShowPassword((s) => !s)}
          >
            {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
          </Button>
        </div>
      ) : (
        <Input
          type={type}
          value={value}
          placeholder={field.placeholder || ""}
          required={field.required}
          disabled={disabled}
          aria-label={labelText}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </div>
  );
}
