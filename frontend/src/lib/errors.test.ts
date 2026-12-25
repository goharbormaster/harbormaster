import { describe, expect, it } from "vitest";
import { ApiError } from "@/lib/api";
import { errText } from "@/lib/errors";

describe("errText", () => {
  it("prefers the JSON error field", () => {
    expect(errText(new ApiError(400, JSON.stringify({ error: "bad", message: "worse" })))).toBe("bad");
  });

  it("falls back to the JSON message field", () => {
    expect(errText(new ApiError(400, JSON.stringify({ message: "worse" })))).toBe("worse");
  });

  it("uses the fallback when JSON has neither field", () => {
    expect(errText(new ApiError(500, "{}"), "fallback")).toBe("fallback");
  });

  it("returns the raw body for non-JSON errors", () => {
    expect(errText(new ApiError(502, "bad gateway"))).toBe("bad gateway");
  });

  it("returns the HTTP status for an empty body", () => {
    expect(errText(new ApiError(503, ""))).toBe("HTTP 503");
  });

  it("returns the message of a plain Error", () => {
    expect(errText(new Error("boom"))).toBe("boom");
  });

  it("uses the fallback for non-Error values", () => {
    expect(errText("nope", "fallback")).toBe("fallback");
    expect(errText(42)).toBe("42");
  });
});
