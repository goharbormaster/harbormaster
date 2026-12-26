/**
 * Shared Tailwind class strings. Tailwind scans this file too, so the
 * classes stay generated when referenced from components as constants.
 */

/** Blue accent pill (built-in / managed / type badges). */
export const ACCENT_BADGE =
  "rounded-full border border-[color-mix(in_oklch,var(--accent-blue)_40%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_12%,transparent)] px-2 py-0.5 text-[11px] font-semibold text-[var(--accent-blue)] uppercase";

/** Neutral pill for counts and short labels. */
export const MUTED_BADGE =
  "rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase";

/** Standard card grid for list views. */
export const CARD_GRID = "hm-stagger grid gap-3 sm:grid-cols-2 xl:grid-cols-3";
