import type { MeResponse } from "@/lib/api";
import { cn } from "@/lib/utils";

function initials(name: string): string {
  const parts = String(name || "")
    .split(/[^A-Za-z0-9]+/)
    .filter(Boolean);
  if (parts.length === 0) return "U";
  if (parts.length === 1) return parts[0].slice(0, 1).toUpperCase();
  return (parts[0].slice(0, 1) + parts[1].slice(0, 1)).toUpperCase();
}

/**
 * User avatar: uploaded image when the identity has one
 * (me.avatarUrl), otherwise the legacy initials circle.
 */
export function Avatar({
  me,
  className,
}: {
  me: MeResponse | null;
  className?: string;
}) {
  if (me?.avatarUrl) {
    return (
      <img
        src={me.avatarUrl}
        alt=""
        className={cn("shrink-0 rounded-full object-cover", className)}
      />
    );
  }
  const name = me?.displayName || me?.username || "U";
  return (
    <span
      aria-hidden="true"
      className={cn(
        "flex shrink-0 items-center justify-center rounded-full bg-[var(--surface-dark)] font-semibold text-[var(--text)]",
        className,
      )}
    >
      {initials(name)}
    </span>
  );
}
