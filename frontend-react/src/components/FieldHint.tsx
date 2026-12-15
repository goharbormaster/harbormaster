import { useEffect, useRef, useState } from "react";
import { Info, X } from "lucide-react";
import { useT } from "@/i18n";

/**
 * Press-to-show field hint: a small info button rendered next to a
 * field label; pressing it toggles a panel explaining how to fill
 * the field. `lines[0]` is the description; any further lines are
 * meta (required, default, placeholder, options). Renders nothing
 * when there are no lines.
 */
export function FieldHint({ lines }: { lines: string[] }) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLSpanElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  if (lines.length === 0) return null;

  return (
    <span ref={wrapRef} className="relative inline-flex shrink-0 align-middle">
      <button
        type="button"
        aria-label={t("common.field.hint")}
        aria-expanded={open}
        title={t("common.field.hint")}
        onClick={(e) => {
          e.preventDefault();
          setOpen((o) => !o);
        }}
        className="inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-[color-mix(in_oklch,var(--foreground)_10%,transparent)] hover:text-foreground"
      >
        <Info className="h-3.5 w-3.5" />
      </button>
      {open ? (
        <span
          role="note"
          className="absolute left-0 top-full z-50 mt-1.5 block w-64 max-w-[80vw] rounded-lg border bg-[var(--popover)] p-3 text-left text-[var(--popover-foreground)] shadow-lg"
        >
          <span className="block pr-5 text-xs leading-relaxed">{lines[0]}</span>
          {lines.length > 1 ? (
            <span className="mt-2 block space-y-1 border-t pt-2">
              {lines.slice(1).map((l, i) => (
                <span key={i} className="block text-xs text-muted-foreground">
                  {l}
                </span>
              ))}
            </span>
          ) : null}
          <button
            type="button"
            aria-label={t("common.close")}
            onClick={() => setOpen(false)}
            className="absolute right-1.5 top-1.5 inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded text-muted-foreground transition-colors hover:bg-[color-mix(in_oklch,var(--foreground)_10%,transparent)] hover:text-foreground"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </span>
      ) : null}
    </span>
  );
}
