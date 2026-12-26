import type { ReactNode } from "react";

/** Small labelled stat card used across the inspector tab grids. */
export function Tile({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="rounded-lg border bg-card p-3">
      <div className="mb-1 text-sm text-muted-foreground">{label}</div>
      <div className="text-base font-semibold">{children}</div>
    </div>
  );
}
