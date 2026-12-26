import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";

describe("Field", () => {
  it("associates its label with a single control", () => {
    render(
      <Field label="Cluster name">
        <Input />
      </Field>,
    );
    expect(screen.getByLabelText("Cluster name")).toBeInstanceOf(HTMLInputElement);
  });

  it("reuses an id already set on the control", () => {
    render(
      <Field label="Cluster name">
        <Input id="cluster-name" />
      </Field>,
    );
    expect(screen.getByLabelText("Cluster name")).toHaveAttribute("id", "cluster-name");
  });

  it("does not associate composite children", () => {
    render(
      <Field label="Password">
        <div>
          <Input />
          <button type="button">show</button>
        </div>
      </Field>,
    );
    expect(screen.queryByLabelText("Password")).toBeNull();
  });
});
