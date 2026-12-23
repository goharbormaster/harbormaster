import { useCallback, useState } from "react";

/**
 * Safe localStorage access: a blocked/full storage must never break the
 * UI, so reads fall back and writes are best effort.
 */
export function readLocal(key: string, fallback = ""): string {
  try {
    return localStorage.getItem(key) ?? fallback;
  } catch {
    return fallback;
  }
}

export function writeLocal(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* storage unavailable - keep the in-memory value */
  }
}

export function removeLocal(key: string): void {
  try {
    localStorage.removeItem(key);
  } catch {
    /* ignore */
  }
}

/** State mirrored into localStorage (typed string variant). */
export function useLocalStorage(key: string, initial = ""): [string, (value: string) => void] {
  const [value, setValue] = useState(() => readLocal(key, initial));
  const set = useCallback(
    (next: string) => {
      setValue(next);
      writeLocal(key, next);
    },
    [key],
  );
  return [value, set];
}
