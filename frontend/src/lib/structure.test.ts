import { describe, expect, it } from "vitest";
import { fitText, objectHealth, wheelZoomFactor, type ObjectItem } from "@/lib/structure";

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

describe("fitText", () => {
  it("keeps short text unchanged", () => {
    expect(fitText("Pod", 100, 13)).toBe("Pod");
  });

  it("truncates long text with an ellipsis", () => {
    const out = fitText("nvidia-gpu-operator-node-feature-discovery-gc-6bdf7d76f-hzpm4", 180, 13);
    expect(out.endsWith("…")).toBe(true);
    expect(out.length).toBeLessThan("nvidia-gpu-operator-node-feature-discovery-gc-6bdf7d76f-hzpm4".length);
  });
});

describe("objectHealth", () => {
  const item = (status: string): ObjectItem => ({ name: "cluster-policy", kind: "ClusterPolicy", status });

  it("treats a False negative condition as a pass", () => {
    expect(objectHealth(item("Error=False"))).toBe("healthy");
    expect(objectHealth(item("Error=True"))).toBe("failed");
  });

  it("treats Ready=False as not healthy", () => {
    expect(objectHealth(item("Ready=True"))).toBe("healthy");
    expect(objectHealth(item("Ready=False"))).toBe("progressing");
  });

  it("only marks a workload rollup healthy when every replica is ready", () => {
    expect(objectHealth(item("Ready: 1/1"))).toBe("healthy");
    expect(objectHealth(item("Ready: 0/1"))).toBe("progressing");
  });
});
