import type { ReactNode } from "react";
import { FieldHint } from "@/components/FieldHint";
import { Label } from "@/components/ui/label";

/**
 * Form field wrapper: a label row (optional Restart badge and hint popover)
 * above the control. Shared by the Settings and Networks forms.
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
  return (
    <div className="grid content-start gap-1.5">
      <div className="flex min-h-5 items-center gap-1.5">
        <Label>
          {label}{" "}
          {badge ? (
            <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] font-semibold tracking-wide uppercase">
              Restart
            </span>
          ) : null}
        </Label>
        {hint ? <FieldHint lines={[hint]} /> : null}
      </div>
      {children}
    </div>
  );
}
