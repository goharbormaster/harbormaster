import { describe, expect, it } from "vitest";
import { formatDuration, formatStarted, localMidnightISO } from "@/features/jobs/format";
import type { JobRecord } from "@/features/jobs/types";

const job = (startedAt?: string, finishedAt?: string) =>
  ({ startedAt, finishedAt }) as JobRecord;

describe("formatStarted", () => {
  it("returns a dash when missing", () => {
    expect(formatStarted(undefined, (k) => k)).toBe("—");
  });

  it("returns the raw value when it is not a date", () => {
    expect(formatStarted("not-a-date", (k) => k)).toBe("not-a-date");
  });

  it("formats a valid ISO timestamp", () => {
    const iso = "2026-01-02T03:04:05Z";
    expect(formatStarted(iso, (k) => k)).toBe(new Date(iso).toLocaleString());
  });
});

describe("formatDuration", () => {
  it("returns empty when a timestamp is missing", () => {
    expect(formatDuration(job("2026-01-01T00:00:00Z"))).toBe("");
    expect(formatDuration(job())).toBe("");
  });

  it("formats seconds, minutes and hours", () => {
    expect(formatDuration(job("2026-01-01T00:00:00Z", "2026-01-01T00:00:45Z"))).toBe("45s");
    expect(formatDuration(job("2026-01-01T00:00:00Z", "2026-01-01T00:02:05Z"))).toBe("2m 5s");
    expect(formatDuration(job("2026-01-01T00:00:00Z", "2026-01-01T01:05:00Z"))).toBe("1h 5m");
  });

  it("returns empty for negative or invalid spans", () => {
    expect(formatDuration(job("2026-01-01T00:01:00Z", "2026-01-01T00:00:00Z"))).toBe("");
    expect(formatDuration(job("nope", "2026-01-01T00:00:00Z"))).toBe("");
  });
});

describe("localMidnightISO", () => {
  it("parses a date and shifts by days", () => {
    expect(localMidnightISO("2026-03-04", 0)).toBe(new Date(2026, 2, 4).toISOString());
    expect(localMidnightISO("2026-03-04", 1)).toBe(new Date(2026, 2, 5).toISOString());
  });

  it("returns null for malformed input", () => {
    expect(localMidnightISO("2026-03", 0)).toBeNull();
    expect(localMidnightISO("2026-ab-04", 0)).toBeNull();
  });
});
