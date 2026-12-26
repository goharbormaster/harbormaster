/**
 * Elements dropped from rendered README/docs markdown.
 *
 * READMEs are rendered with rehype-raw, so any HTML in an uploaded app,
 * bundle, drydock or barrelman package becomes real DOM. react-markdown
 * sanitizes href/src URLs, but not attributes such as iframe `srcdoc`
 * or SVG `xlink:href`, so these tags are removed outright.
 *
 * ponytail: denylist, not a full allowlist sanitizer; swap for
 * rehype-sanitize if README HTML ever needs richer rendering.
 */
export const UNSAFE_MD_ELEMENTS = [
  "script",
  "style",
  "iframe",
  "object",
  "embed",
  "form",
  "base",
  "meta",
  "link",
  "svg",
  "math",
];
