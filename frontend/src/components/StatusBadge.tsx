import { Badge } from "@/components/ui/badge";
import { useT } from "@/i18n";
import { getBadgeStatus, statusLabelKey, CLUSTER_STATUS } from "@/lib/cluster";
import { cn } from "@/lib/utils";

const STATUS_CLASSES: Record<string, string> = {
  [CLUSTER_STATUS.READY]:
    "border-[color-mix(in_oklch,var(--success)_45%,transparent)] bg-[color-mix(in_oklch,var(--success)_16%,transparent)] text-[var(--success)]",
  [CLUSTER_STATUS.DEGRADED]:
    "border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_16%,transparent)] text-[var(--warn)]",
  [CLUSTER_STATUS.FAILED]:
    "border-[color-mix(in_oklch,var(--danger)_45%,transparent)] bg-[color-mix(in_oklch,var(--danger)_16%,transparent)] text-[var(--danger)]",
  [CLUSTER_STATUS.RUNNING]:
    "border-[color-mix(in_oklch,var(--accent-blue)_45%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_16%,transparent)] text-[var(--accent-blue)]",
  [CLUSTER_STATUS.PROVISIONING]:
    "border-[color-mix(in_oklch,var(--accent-blue)_45%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_16%,transparent)] text-[var(--accent-blue)]",
  [CLUSTER_STATUS.RECONFIGURING]:
    "border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_16%,transparent)] text-[var(--warn)]",
  [CLUSTER_STATUS.DESTROYING]:
    "border-[color-mix(in_oklch,var(--danger)_45%,transparent)] bg-[color-mix(in_oklch,var(--danger)_16%,transparent)] text-[var(--danger)]",
  [CLUSTER_STATUS.CANCELLED]:
    "border-[color-mix(in_oklch,var(--muted)_45%,transparent)] bg-[color-mix(in_oklch,var(--muted)_16%,transparent)] text-[var(--muted)]",
};

/**
 * Status pill mirroring the legacy `.badge.<status>` rendering:
 * label via STATUS_LABEL_KEYS (fallback: raw value), colors from
 * the active theme palette.
 */
export function StatusBadge({
  status,
  badgeStatus: explicitBadgeStatus,
  label,
  className,
}: {
  status: string | undefined | null;
  /** Explicit badge status for coloring when label differs (running actions). */
  badgeStatus?: string;
  label?: string;
  className?: string;
}) {
  const { t } = useT();
  const badgeStatus = explicitBadgeStatus ?? getBadgeStatus(status);
  const text = label ?? t(statusLabelKey(status) || String(status || CLUSTER_STATUS.UNKNOWN));
  return (
    <Badge variant="outline" className={cn("whitespace-nowrap capitalize", STATUS_CLASSES[badgeStatus], className)}>
      {text}
    </Badge>
  );
}

/** Badge resolved the legacy way (running action wins over stored status). */
export function ResolvedStatusBadge({
  label,
  badgeStatus,
  className,
}: {
  label: string;
  badgeStatus: string;
  className?: string;
}) {
  const { t } = useT();
  const text = t(statusLabelKey(label) || label);
  return (
    <Badge variant="outline" className={cn("whitespace-nowrap capitalize", STATUS_CLASSES[badgeStatus], className)}>
      {text}
    </Badge>
  );
}
