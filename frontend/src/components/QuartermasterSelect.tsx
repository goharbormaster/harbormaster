import { useQuery } from "@tanstack/react-query";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import { QUERY_KEYS } from "@/lib/queryKeys";

export interface QuartermasterEntry {
  id: string;
  name: string;
  kind: string;
  system?: boolean;
  createdAt: string;
  updatedAt: string;
  lastUsedAt?: string;
  expiresAt?: string;
  rotateAfterDays?: number;
}

export type SSHQuartermasterKind = "ssh-password" | "ssh-private-key";

const MANUAL = "__manual__";

/** Vault credential list (metadata only — secrets are never returned). */
export function useQuartermasters(enabled = true) {
  return useQuery<QuartermasterEntry[]>({
    queryKey: QUERY_KEYS.quartermasters,
    queryFn: async () => {
      const res = await api.get<{ quartermasters?: QuartermasterEntry[] }>("/api/quartermasters");
      return res.quartermasters ?? [];
    },
    enabled,
  });
}

/**
 * Quartermaster picker for SSH password/private-key fields:
 * "Type manually" (inline plaintext, legacy path) or pick a stored
 * Quartermaster entry by name. Renders nothing without credentials:use.
 */
export function QuartermasterSelect({
  kind,
  value,
  onChange,
  disabled,
  ariaLabel,
}: {
  kind: SSHQuartermasterKind;
  value: string;
  onChange: (id: string) => void;
  disabled?: boolean;
  ariaLabel?: string;
}) {
  const { t } = useT();
  const canUse = usePermission(PERMS.quartermasterUse);
  const query = useQuartermasters();
  if (!canUse) return null;
  const options = (query.data ?? []).filter((c) => !c.system && c.kind === kind);
  const current = value || MANUAL;
  const items = [
    { value: MANUAL, label: t("quartermaster.manual") },
    ...options.map((c) => ({ value: c.id, label: c.name })),
    ...(value && !options.some((c) => c.id === value)
      ? [{ value, label: value }]
      : []),
  ];
  return (
    <Select
      value={current}
      items={items}
      disabled={disabled}
      onValueChange={(v) => onChange(v === MANUAL ? "" : (v ?? ""))}
    >
      <SelectTrigger className="w-full" aria-label={ariaLabel ?? t("quartermaster.pick")}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={MANUAL}>{t("quartermaster.manual")}</SelectItem>
        {options.map((c) => (
          <SelectItem key={c.id} value={c.id}>
            {c.name}
          </SelectItem>
        ))}
        {value && !options.some((c) => c.id === value) ? (
          <SelectItem value={value}>{value}</SelectItem>
        ) : null}
      </SelectContent>
    </Select>
  );
}
