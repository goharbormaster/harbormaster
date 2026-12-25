import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useMounted } from "@/components/charts";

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
