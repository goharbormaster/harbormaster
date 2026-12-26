import { useMemo } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { useT } from "@/i18n";
import { cn } from "@/lib/utils";

const PERMISSION_ORDER = [
  "*",
  "clusters",
  "nodes",
  "resources",
  "apps",
  "drydocks",
  "jobs",
  "server",
  "settings",
  "users",
];

/** Checkbox row list (group members, user groups, domain bindings). */
export function CheckboxList({
  names,
  selected,
  onChange,
}: {
  names: string[];
  selected: string[];
  onChange: (next: string[]) => void;
}) {
  const toggle = (name: string, checked: boolean) =>
    onChange(checked ? [...selected, name] : selected.filter((s) => s !== name));
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1">
      {names.map((name) => (
        <label key={name} className="inline-flex cursor-pointer items-center gap-1.5 text-sm">
          <Checkbox
            checked={selected.includes(name)}
            aria-label={name}
            onCheckedChange={(v) => toggle(name, v === true)}
          />
          <span>{name}</span>
        </label>
      ))}
    </div>
  );
}

/** Permission checklist grouped by prefix, "*" (full access) first. */
export function PermissionPicker({
  permissions,
  selected,
  onChange,
  disabled,
}: {
  permissions: string[];
  selected: string[];
  onChange: (next: string[]) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const byPrefix = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const perm of permissions) {
      const prefix = perm === "*" ? "*" : perm.split(":")[0];
      if (!map.has(prefix)) map.set(prefix, []);
      map.get(prefix)!.push(perm);
    }
    const keys = [...map.keys()].sort((a, b) => {
      const ia = PERMISSION_ORDER.indexOf(a);
      const ib = PERMISSION_ORDER.indexOf(b);
      return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib) || a.localeCompare(b);
    });
    return keys.map((k) => ({ prefix: k, names: map.get(k)! }));
  }, [permissions]);

  const toggle = (name: string, checked: boolean) =>
    onChange(checked ? [...selected, name] : selected.filter((s) => s !== name));

  return (
    <div>
      {byPrefix.map(({ prefix, names }) => (
        <div key={prefix}>
          <div className="mt-2.5 mb-1 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
            {prefix === "*" ? t("settings.full.access") : `${prefix}:*`}
          </div>
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            {names.map((name) => (
              <label
                key={name}
                className={cn(
                  "inline-flex items-center gap-1.5 text-sm",
                  !disabled && "cursor-pointer",
                )}
              >
                <Checkbox
                  checked={selected.includes(name)}
                  disabled={disabled}
                  aria-label={name === "*" ? t("settings.full.access") : name}
                  onCheckedChange={(v) => toggle(name, v === true)}
                />
                <span>{name === "*" ? `${t("settings.full.access")} (*)` : name}</span>
              </label>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
