import { describe, expect, it } from "vitest";
import { deepClone, pick, pickTruthy, splitList } from "@/lib/utils";

describe("splitList", () => {
  it("splits on commas and whitespace, dropping empties", () => {
    expect(splitList(" a, b  c ,, d ")).toEqual(["a", "b", "c", "d"]);
  });

  it("returns [] for empty input", () => {
    expect(splitList("")).toEqual([]);
    expect(splitList(undefined as unknown as string)).toEqual([]);
  });
});

describe("deepClone", () => {
  it("passes undefined through", () => {
    expect(deepClone(undefined)).toBeUndefined();
  });

  it("clones and drops undefined object fields", () => {
    const src = { a: 1, b: undefined, c: { d: [1, 2] } };
    const out = deepClone(src);
    expect(out).toEqual({ a: 1, c: { d: [1, 2] } });
    expect(out).not.toBe(src);
    expect(out.c).not.toBe(src.c);
  });
});

describe("pick", () => {
  it("returns the first defined value, skipping null and undefined", () => {
    expect(pick({ a: null, b: undefined, c: 0, d: 1 }, "a", "b", "c", "d")).toBe(0);
  });

  it("returns undefined for non-objects", () => {
    expect(pick(null, "a")).toBeUndefined();
    expect(pick("x", "a")).toBeUndefined();
  });
});

describe("pickTruthy", () => {
  it("skips falsy values", () => {
    expect(pickTruthy({ a: "", b: 0, c: "x", d: "y" }, "a", "b", "c", "d")).toBe("x");
  });
});
