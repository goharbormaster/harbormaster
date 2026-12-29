import { act, render, renderHook, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TrendChart, useMounted } from "@/components/charts";

let queue: FrameRequestCallback[] = [];

const drain = (time = 0) => {
  const pending = queue;
  queue = [];
  for (const cb of pending) cb(time);
};

afterEach(() => {
  queue = [];
  vi.unstubAllGlobals();
});

describe("useMounted", () => {
  it("is false on the first render and true after two animation frames", () => {
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
      queue.push(cb);
      return queue.length;
    });
    vi.stubGlobal("cancelAnimationFrame", () => {});

    const { result } = renderHook(() => useMounted());
    expect(result.current).toBe(false);

    act(() => drain());
    expect(result.current).toBe(false);

    act(() => drain(16));
    expect(result.current).toBe(true);
  });
});

describe("TrendChart", () => {
  it("appends the chart unit to axis, legend and hover values", () => {
    const series = [
      { label: "CPU", color: "red", values: [10, 20] },
      { label: "GPU memory", color: "blue", unit: " MiB", values: [100, 200] },
    ];
    render(<TrendChart series={series} yMax={100} unit="%" />);
    // Axis bounds and the legend's latest value carry the unit.
    expect(screen.getByText("100%")).toBeTruthy();
    expect(screen.getByText("20%")).toBeTruthy();
    // A per-series unit overrides the chart-level one.
    expect(screen.getByText("200 MiB")).toBeTruthy();
  });
});
