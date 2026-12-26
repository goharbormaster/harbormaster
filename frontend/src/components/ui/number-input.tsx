import { Minus, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

interface NumberInputProps {
  value: number | "";
  onChange: (value: number) => void;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  placeholder?: string;
  className?: string;
  "aria-label"?: string;
}

/**
 * Themed numeric input: a standard shadcn Input shell (same
 * border, radius, height and focus ring) with −/+ stepper buttons
 * inside it, replacing the native OS spinner arrows. The wrapper
 * carries the border/ring so the whole control reads as one input.
 */
export function NumberInput({
  value,
  onChange,
  min,
  max,
  step = 1,
  disabled,
  placeholder,
  className,
  "aria-label": ariaLabel,
}: NumberInputProps) {
  const clamp = (n: number) => {
    let v = n;
    if (min !== undefined) v = Math.max(min, v);
    if (max !== undefined) v = Math.min(max, v);
    return v;
  };
  const stepBy = (delta: number) => {
    const current = typeof value === "number" && Number.isFinite(value) ? value : 0;
    onChange(clamp(current + delta));
  };

  return (
    <div
      className={cn(
        "flex h-8 w-full items-stretch overflow-hidden rounded-lg border border-input bg-transparent transition-colors outline-none dark:bg-input/30",
        "focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50",
        disabled && "pointer-events-none bg-input/50 opacity-50 dark:bg-input/80",
        className,
      )}
    >
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="h-full w-8 shrink-0 rounded-none px-0 hover:bg-accent"
        disabled={disabled || (min !== undefined && typeof value === "number" && value <= min)}
        aria-label="Decrease"
        onClick={() => stepBy(-step)}
      >
        <Minus className="h-3.5 w-3.5" />
      </Button>
      <Input
        type="text"
        inputMode="numeric"
        value={value}
        placeholder={placeholder}
        disabled={disabled}
        aria-label={ariaLabel}
        className="h-full min-w-0 flex-1 rounded-none border-0 bg-transparent px-1 text-center shadow-none focus-visible:border-transparent focus-visible:ring-0 dark:bg-transparent"
        onChange={(e) => {
          const raw = e.target.value;
          if (raw === "") {
            onChange(0);
            return;
          }
          const n = Number(raw);
          if (!Number.isFinite(n)) return;
          onChange(Number.isFinite(n) ? clamp(n) : 0);
        }}
      />
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="h-full w-8 shrink-0 rounded-none px-0 hover:bg-accent"
        disabled={disabled || (max !== undefined && typeof value === "number" && value >= max)}
        aria-label="Increase"
        onClick={() => stepBy(step)}
      >
        <Plus className="h-3.5 w-3.5" />
      </Button>
    </div>
  );
}
