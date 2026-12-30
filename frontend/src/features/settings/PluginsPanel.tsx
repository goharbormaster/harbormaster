import { useState } from "react";
import { ChevronDown, ExternalLink } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Field } from "@/components/Field";
import { CredentialField } from "@/components/CredentialField";
import { useT } from "@/i18n";
import type { DrydockInfo } from "@/lib/deploy";

export function PluginsPanel({
  drydocks,
  loading,
  values,
  onChange,
  readOnly,
  onOpenDrydocks,
}: {
  drydocks: DrydockInfo[];
  loading: boolean;
  values: Record<string, Record<string, string>>;
  onChange: (plugin: string, key: string, value: string) => void;
  readOnly: boolean;
  onOpenDrydocks: () => void;
}) {
  const { t, lang } = useT();
  // Per-drydock plugin-settings cards start collapsed (the tab lists
  // every installed drydock); click a card header to show/hide its
  // fields. Keyed by drydock name.
  const [openCards, setOpenCards] = useState<Record<string, boolean>>({});
  const toggleCard = (name: string) =>
    setOpenCards((p) => ({ ...p, [name]: !(p[name] === true) }));
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold">{t("common.drydocks")}</h2>
          <p className="text-sm text-muted-foreground">
            {t("settings.installed.drydock.binaries.and.the.connection")}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={onOpenDrydocks}><ExternalLink />
          {t("settings.open.drydocks")}
        </Button>
      </div>
      {loading ? (
        <p className="text-sm text-muted-foreground">{t("settings.loading.drydocks")}</p>
      ) : drydocks.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t("settings.no.drydock.plugins.installed.for.this")}
        </p>
      ) : (
        <div className="grid gap-4">
          {drydocks.map((d) => {
            const connKeys = (d.connSchema || []).map((f) => f.key).join(", ") || "—";
            const addKeys = (d.additionalSchema || []).map((f) => f.key).join(", ") || "—";
            const schema = d.settingsSchema;
            const saved = values[d.name] || {};
            const isOpen = openCards[d.name] === true;
            return (
              <div key={d.name}>
                <div className="flex flex-wrap items-baseline gap-2 border-b py-2">
                  <strong>{d.name}</strong>
                  <span className="text-xs text-muted-foreground">
                    {t("settings.drydocks.fields.summary", {
                      os: d.os || "",
                      arch: d.arch || "",
                      conn: connKeys,
                      add: addKeys,
                    })}
                  </span>
                </div>
                {Array.isArray(schema) && schema.length > 0 ? (
                  <div className="mt-2 rounded-lg border p-3">
                    {/* Show/hide toggle for this drydock's settings.
                        A div (not a button) so it stays clickable for
                        read-only users inside the disabled fieldset. */}
                    <div
                      role="button"
                      tabIndex={0}
                      aria-expanded={isOpen}
                      className="flex cursor-pointer items-center gap-2 text-sm font-semibold"
                      onClick={() => toggleCard(d.name)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          toggleCard(d.name);
                        }
                      }}
                    >
                      <ChevronDown
                        className={`h-4 w-4 shrink-0 transition-transform duration-200 ${isOpen ? "" : "-rotate-90"}`}
                      />
                      <span>{t("settings.plugin.settings.name", { name: d.name })}</span>
                      <span className="ml-auto text-xs font-normal text-muted-foreground">
                        {t("drydocks.fields.count", { count: schema.length })} ·{" "}
                        {isOpen ? t("common.hide") : t("common.show")}
                      </span>
                    </div>
                    {isOpen ? (
                    <div className="mt-3 grid gap-3 sm:grid-cols-2">
                      {schema.map((field) => {
                        const labelText = field.labels?.[lang] || field.label || field.key;
                        const hintText =
                          field.hints?.[lang] ||
                          field.hint ||
                          field.descriptions?.[lang] ||
                          field.description ||
                          (field.default ? `Default: ${field.default}` : "");
                        const current = saved[field.key] ?? "";
                        const type = String(field.type || "text").toLowerCase();
                        if (type === "credential") {
                          return (
                            <CredentialField
                              key={field.key}
                              label={labelText}
                              hintLines={hintText ? [hintText] : []}
                              value={current}
                              disabled={readOnly}
                              placeholder={field.placeholder || undefined}
                              onChange={(v) => onChange(d.name, field.key, v)}
                            />
                          );
                        }
                        return (
                          <Field key={field.key} label={labelText} hint={hintText || undefined}>
                            {type === "select" ? (
                              <Select
                                value={String(current || field.default || "")}
                                items={(Array.isArray(field.options) ? field.options : []).map((o) => ({
                                  value: String(o),
                                  label: String(o),
                                }))}
                                disabled={readOnly}
                                onValueChange={(v) => v !== null && onChange(d.name, field.key, v)}
                              >
                                <SelectTrigger className="w-full" aria-label={labelText}>
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  {(Array.isArray(field.options) ? field.options : []).map((o) => (
                                    <SelectItem key={String(o)} value={String(o)}>
                                      {String(o)}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            ) : type === "checkbox" || type === "bool" || type === "boolean" ? (
                              <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
                                <Checkbox
                                  checked={
                                    current === "true" ||
                                    (current === "" && String(field.default ?? "") === "true")
                                  }
                                  disabled={readOnly}
                                  aria-label={labelText}
                                  onCheckedChange={(v) =>
                                    onChange(d.name, field.key, v === true ? "true" : "false")
                                  }
                                />
                                {labelText}
                              </label>
                            ) : (
                              <Input
                                type={type === "password" || type === "number" ? type : "text"}
                                value={current}
                                placeholder={
                                  type === "password" ? "" : String(field.placeholder || field.default || "")
                                }
                                disabled={readOnly}
                                aria-label={labelText}
                                onChange={(e) => onChange(d.name, field.key, e.target.value)}
                              />
                            )}
                          </Field>
                        );
                      })}
                    </div>
                    ) : null}
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
