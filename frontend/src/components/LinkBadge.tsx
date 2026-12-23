import type { LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * Standard link pill (icon + label) used for domain and cluster links.
 * Renders an anchor when `href` is given (right-click/copy friendly) and a
 * button otherwise.
 */
export function LinkBadge({
  icon: Icon,
  label,
  href,
  onClick,
  title,
  className,
  external,
}: {
  icon: LucideIcon;
  label: string;
  href?: string;
  onClick?: () => void;
  title?: string;
  className?: string;
  /** Open the href in a new tab (external app URLs). */
  external?: boolean;
}) {
  const cls = cn(
    "inline-flex items-center gap-1 rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-xs text-muted-foreground transition-colors",
    "hover:border-[color-mix(in_oklch,var(--accent-blue)_40%,transparent)] hover:bg-[color-mix(in_oklch,var(--accent-blue)_12%,transparent)] hover:text-[var(--accent-blue)]",
    className,
  );
  const content = (
    <>
      <Icon className="h-3 w-3 shrink-0" />
      {label}
    </>
  );
  if (href) {
    return (
      <a
        href={href}
        className={cls}
        title={title ?? label}
        onClick={onClick}
        {...(external ? { target: "_blank", rel: "noreferrer" } : {})}
      >
        {content}
      </a>
    );
  }
  return (
    <button type="button" className={cls} title={title ?? label} onClick={onClick}>
      {content}
    </button>
  );
}
