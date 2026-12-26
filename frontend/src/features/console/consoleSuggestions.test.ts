import { describe, expect, it } from "vitest";
import { commonPrefix, matchSuggestions } from "@/features/console/consoleSuggestions";

describe("commonPrefix", () => {
  it("returns empty for no items", () => {
    expect(commonPrefix([])).toBe("");
  });

  it("returns the single item", () => {
    expect(commonPrefix([{ text: "cluster" }])).toBe("cluster");
  });

  it("returns the shared prefix", () => {
    expect(
      commonPrefix([{ text: "cluster list" }, { text: "cluster get" }, { text: "clusters" }]),
    ).toBe("cluster");
  });

  it("returns empty when items diverge immediately", () => {
    expect(commonPrefix([{ text: "apps" }, { text: "clusters" }])).toBe("");
  });
});

describe("matchSuggestions", () => {
  const items = [{ text: "Cluster" }, { text: "cluster get" }, { text: "apps" }];

  it("matches case-insensitively by prefix", () => {
    expect(matchSuggestions(items, "clu")).toEqual([{ text: "Cluster" }, { text: "cluster get" }]);
  });

  it("matches everything for an empty partial", () => {
    expect(matchSuggestions(items, "")).toHaveLength(3);
  });

  it("returns nothing when no prefix matches", () => {
    expect(matchSuggestions(items, "zzz")).toEqual([]);
  });
});
