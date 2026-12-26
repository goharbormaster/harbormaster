import { describe, expect, it } from "vitest";
import { sanitizeSvg } from "@/features/docs/sanitizeSvg";

const MALICIOUS = `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)">
  <script>alert(1)</script>
  <a href="javascript:alert(1)"><text>click</text></a>
  <path d="M0 0 L10 10" onclick="alert(1)" />
  <foreignObject width="100" height="20">
    <div xmlns="http://www.w3.org/1999/xhtml"><span onclick="alert(1)">label</span></div>
  </foreignObject>
</svg>`;

describe("sanitizeSvg", () => {
  it("strips scripts, event handlers and javascript: URLs", () => {
    const out = sanitizeSvg(MALICIOUS);
    expect(out).toContain("<svg");
    expect(out).not.toMatch(/script/i);
    expect(out).not.toMatch(/onload|onclick/i);
    expect(out).not.toMatch(/javascript:/i);
  });

  it("keeps shapes and foreignObject labels", () => {
    const out = sanitizeSvg(MALICIOUS);
    expect(out).toContain("<path");
    expect(out).toContain("foreignObject");
    expect(out).toContain("label");
  });

  it("keeps a plain svg in substance", () => {
    const out = sanitizeSvg(
      `<svg xmlns="http://www.w3.org/2000/svg"><g><text>hello</text></g></svg>`,
    );
    expect(out).toContain("<svg");
    expect(out).toContain("hello");
  });
});
