import {
  Children,
  cloneElement,
  isValidElement,
  useEffect,
  useId,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
} from "react";
import { Info, X } from "lucide-react";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";

/**
 * Form field wrapper: a label row (optional Restart badge and hint popover)
 * above the control. Shared by the Settings and Networks forms.
 *
 * When the control is a single element, the label is associated with it:
 * an existing `id` is reused, otherwise one is generated and injected.
 * Composite children (e.g. an input plus a toggle button) are left alone.
 */
export function Field({
  label,
  hint,
  badge,
  children,
}: {
  label: string;
  hint?: string;
  badge?: boolean;
  children: ReactNode;
}) {
  const generatedId = useId();
  const single: ReactElement<{ id?: string }> | null =
    Children.count(children) === 1 && isValidElement(children)
      ? (children as ReactElement<{ id?: string }>)
      : null;
  const controlId = single ? (single.props.id ?? generatedId) : undefined;

  return (
    <div className="grid content-start gap-1.5">
      <div className="flex min-h-5 items-center gap-1.5">
        <Label htmlFor={controlId}>
          {label}{" "}
          {badge ? (
            <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] font-semibold tracking-wide uppercase">
              Restart
            </span>
          ) : null}
        </Label>
        {hint ? <FieldHint lines={[hint]} /> : null}
      </div>
      {single && !single.props.id
        ? cloneElement(single, { id: generatedId })
        : children}
    </div>
  );
}

/**
 * Press-to-show field hint: a small info button rendered next to a field
 * label; pressing it toggles a panel explaining how to fill the field.
 * `lines[0]` is the description; further lines are meta (required,
 * default, placeholder, options). Renders nothing without lines.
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
