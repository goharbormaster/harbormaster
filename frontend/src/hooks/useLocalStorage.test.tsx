import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { readLocal, removeLocal, useLocalStorage, writeLocal } from "@/hooks/useLocalStorage";

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

describe("safe localStorage helpers", () => {
  it("reads a stored value", () => {
    localStorage.setItem("k", "v");
    expect(readLocal("k")).toBe("v");
  });

  it("falls back when the key is missing", () => {
    expect(readLocal("missing", "default")).toBe("default");
  });

  it("swallows storage errors", () => {
    vi.stubGlobal("localStorage", {
      getItem() {
        throw new Error("blocked");
      },
      setItem() {
        throw new Error("blocked");
      },
      removeItem() {
        throw new Error("blocked");
      },
    });
    expect(readLocal("k", "default")).toBe("default");
    expect(() => writeLocal("k", "v")).not.toThrow();
    expect(() => removeLocal("k")).not.toThrow();
  });
});

describe("useLocalStorage", () => {
  it("seeds from storage and persists updates", () => {
    localStorage.setItem("hm-test", "a");
    const { result } = renderHook(() => useLocalStorage("hm-test", "z"));
    expect(result.current[0]).toBe("a");

    act(() => result.current[1]("b"));
    expect(result.current[0]).toBe("b");
    expect(localStorage.getItem("hm-test")).toBe("b");
  });
});
