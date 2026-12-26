import { ApiError } from "@/lib/api";

/**
 * User-facing text for a failed API call: the server's error body when
 * it is JSON ({error} or {message}), the raw body otherwise, and the
 * fallback (when given) for anything that is not an API error.
 */
export function errText(err: unknown, fallback?: string): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string; message?: string };
      return parsed.error ?? parsed.message ?? (fallback ?? err.body);
    } catch {
      return err.body || fallback || `HTTP ${err.status}`;
    }
  }
  if (fallback !== undefined) return fallback;
  return err instanceof Error ? err.message : String(err);
}
