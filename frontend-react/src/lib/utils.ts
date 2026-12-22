import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

/** Split a free-form comma/whitespace list into trimmed, non-empty items. */
export function splitList(text: string): string[] {
  return String(text || "")
    .split(/[\s,]+/)
    .map((part) => part.trim())
    .filter(Boolean);
}
