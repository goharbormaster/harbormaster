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

/**
 * Structured deep clone via a JSON round-trip (drops undefined values
 * and functions, matching what the API payloads contain). undefined
 * passes through unchanged.
 */
export function deepClone<T>(value: T): T {
  return value === undefined ? value : (JSON.parse(JSON.stringify(value)) as T);
}

/** First defined (non-null) value among the given aliases (??-like). */
export function pick<T = unknown>(obj: unknown, ...keys: string[]): T | undefined {
  if (!obj || typeof obj !== "object") return undefined;
  const bag = obj as Record<string, unknown>;
  for (const key of keys) {
    const value = bag[key];
    if (value !== undefined && value !== null) return value as T;
  }
  return undefined;
}

/** First truthy value among the given aliases (||-like). */
export function pickTruthy<T = unknown>(obj: unknown, ...keys: string[]): T | undefined {
  if (!obj || typeof obj !== "object") return undefined;
  const bag = obj as Record<string, unknown>;
  for (const key of keys) {
    const value = bag[key];
    if (value) return value as T;
  }
  return undefined;
}
