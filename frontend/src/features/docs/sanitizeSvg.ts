import DOMPurify from "dompurify";

/**
 * Sanitize a mermaid-rendered SVG before injecting it as HTML.
 *
 * Mermaid's strict security level already escapes labels, but the result is
 * still raw markup going into `innerHTML`, so DOMPurify removes scripts,
 * event handlers, javascript: URLs and other active content as a second line.
 * The SVG/HTML profiles keep mermaid's shapes and styles; `foreignObject` is
 * declared an HTML integration point so its HTML labels survive sanitizing.
 */
export function sanitizeSvg(svg: string): string {
  return DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true, html: true },
    ADD_TAGS: ["foreignObject"],
    HTML_INTEGRATION_POINTS: { foreignobject: true },
  });
}
