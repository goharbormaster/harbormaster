import { act, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";

describe("sortRows", () => {
  const rows = [
    { name: "node-10", n: 10 },
    { name: "node-2", n: 2 },
    { name: "node-1", n: 1 },
  ];

  it("sorts strings numerically-aware ascending", () => {
    expect(sortRows(rows, "asc", (r) => r.name).map((r) => r.name)).toEqual([
      "node-1",
      "node-2",
      "node-10",
    ]);
  });

  it("sorts numbers descending", () => {
    expect(sortRows(rows, "desc", (r) => r.n).map((r) => r.n)).toEqual([10, 2, 1]);
  });

  it("does not mutate the input", () => {
    const input = [...rows];
    sortRows(input, "asc", (r) => r.n);
    expect(input).toEqual(rows);
  });
});

describe("useTableSort", () => {
  it("starts on the initial key and direction", () => {
    const { result } = renderHook(() => useTableSort("name", "desc"));
    expect(result.current.sortKey).toBe("name");
    expect(result.current.sortDir).toBe("desc");
  });

  it("flips direction when the active key is toggled", () => {
    const { result } = renderHook(() => useTableSort("name"));
    act(() => result.current.toggleSort("name"));
    expect(result.current.sortDir).toBe("desc");
    act(() => result.current.toggleSort("name"));
    expect(result.current.sortDir).toBe("asc");
  });

  it("resets to ascending when a new key is selected", () => {
    const { result } = renderHook(() => useTableSort<"name" | "status">("name", "desc"));
    act(() => result.current.toggleSort("status"));
    expect(result.current.sortKey).toBe("status");
    expect(result.current.sortDir).toBe("asc");
  });
});

describe("SortHeader", () => {
  it("reports the active sort direction", () => {
    render(
      <SortHeader label="Name" sortKey="name" activeKey="name" dir="desc" onSort={() => {}} />,
    );
    expect(screen.getByRole("button", { name: /name/i })).toHaveAttribute(
      "aria-sort",
      "descending",
    );
  });

  it("calls onSort with its own key", () => {
    const onSort = vi.fn();
    render(<SortHeader label="Status" sortKey="status" activeKey="name" dir="asc" onSort={onSort} />);
    fireEvent.click(screen.getByRole("button", { name: /status/i }));
    expect(onSort).toHaveBeenCalledWith("status");
  });
});
