import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";

/**
 * Dashed empty-state panel shared by the list views: icon tile, a short
 * message and optional action buttons.
 */
export function EmptyState({
  icon: Icon,
  actions,
  children,
}: {
  icon: LucideIcon;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="grid justify-items-center gap-3 rounded-xl border border-dashed px-4 py-10 text-center">
      <span className="flex h-12 w-12 items-center justify-center rounded-full bg-accent">
        <Icon className="h-5 w-5 text-muted-foreground" />
      </span>
      <p className="max-w-md text-sm text-muted-foreground">{children}</p>
      {actions ? <div className="flex flex-wrap justify-center gap-2">{actions}</div> : null}
    </div>
  );
}

/** Dashed placeholder note for "no matches" / filtered-empty states. */
export function EmptyNote({ children }: { children: ReactNode }) {
  return (
    <p className="rounded-xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
      {children}
    </p>
  );
}
