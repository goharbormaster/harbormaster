import { Checkbox } from "@/components/ui/checkbox";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

export function joinList(list: string[] | undefined): string {
  return Array.isArray(list) ? list.join(", ") : "";
}

export function GroupSelect({
  value,
  onChange,
  groups,
  placeholder,
  ariaLabel,
}: {
  value: string;
  onChange: (v: string) => void;
  groups: string[];
  placeholder?: string;
  ariaLabel: string;
}) {
  return (
    <Select value={value} onValueChange={(v) => { if (v !== null) onChange(v); }}>
      <SelectTrigger className="w-full" aria-label={ariaLabel}>
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {groups.map((name) => (
          <SelectItem key={name} value={name}>
            {name}
          </SelectItem>
        ))}
        {value && !groups.includes(value) ? <SelectItem value={value}>{value}</SelectItem> : null}
      </SelectContent>
    </Select>
  );
}

export function ToggleRow({
  checked,
  onCheckedChange,
  title,
  sub,
}: {
  checked: boolean;
  onCheckedChange: (v: boolean) => void;
  title: string;
  sub?: string;
}) {
  return (
    <label className="mt-3 inline-flex cursor-pointer items-start gap-2.5 text-sm">
      <Checkbox
        checked={checked}
        className="mt-0.5"
        aria-label={title}
        onCheckedChange={(v) => onCheckedChange(v === true)}
      />
      <span>
        <span className="block font-medium">{title}</span>
        {sub ? <span className="block text-xs text-muted-foreground">{sub}</span> : null}
      </span>
    </label>
  );
}

/**
 * Global Settings view (legacy js/settings/settings.js parity):
 * categorized persisted settings with live apply, read-only mode
 * for groups without settings:write, OIDC provider presets, Helm
 * repository overrides, per-plugin operator settings rendered
 * from plugin schemas, read-only drydock/app panels, Pluto/Trivy
 * binary status + download, and the Users & Groups panel.
 */
