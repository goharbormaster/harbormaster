import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export interface UnderlineTabOption<T extends string = string> {
  value: T;
  label: ReactNode;
}

/**
 * Shared underline tab header used by Settings and Monitoring:
 * ghost buttons in a border-b row; the active tab gets the accent
 * background plus an inset primary underline.
 */
export function UnderlineTabs<T extends string = string>({
  options,
  value,
  onChange,
  ariaLabel,
  className,
}: {
  options: UnderlineTabOption<T>[];
  value: T;
  onChange: (value: T) => void;
  ariaLabel: string;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-wrap gap-1 border-b", className)} role="tablist" aria-label={ariaLabel}>
      {options.map((opt) => (
        <Button
          key={opt.value}
          role="tab"
          aria-selected={value === opt.value}
          variant="ghost"
          size="sm"
          className={cn(
            "rounded-b-none",
            value === opt.value &&
              "bg-accent text-accent-foreground shadow-[inset_0_-2px_0_var(--primary)]",
          )}
          onClick={() => onChange(opt.value)}
        >
          {opt.label}
        </Button>
      ))}
    </div>
  );
}
