import { describe, expect, it } from "vitest";
import { wheelZoomFactor } from "@/lib/structure";

describe("wheelZoomFactor", () => {
  it("zooms faster than the old 10% step", () => {
    expect(wheelZoomFactor(-100)).toBeGreaterThan(1.2);
    expect(wheelZoomFactor(100)).toBeLessThan(0.83);
  });

  it("clamps one event so it never jumps too far", () => {
    expect(wheelZoomFactor(-10_000)).toBe(1.5);
    expect(wheelZoomFactor(10_000)).toBe(0.67);
  });

  it("normalizes line-mode deltas to pixels", () => {
    expect(wheelZoomFactor(-3, 1)).toBeCloseTo(wheelZoomFactor(-48));
  });
});
