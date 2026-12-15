import { useRef, type ReactNode } from "react";

/**
 * YAML editor with lightweight syntax highlighting: a transparent
 * textarea over a highlighted <pre> layer (scroll synced), the same
 * overlay technique as the Go-template editor. Highlighting covers
 * keys, quoted strings, numbers, booleans/null, comments, anchors/
 * aliases/tags, document markers, and list dashes — enough to keep
 * large Kubernetes manifests legible while editing. Rendered on the
 * dark code surface (--surface-code) in every theme.
 */

const YAML_TOKEN_RE =
  /("(?:[^"\\]|\\.)*"|'(?:[^']|'')*')|(#[^\n]*)|(\b\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?\b)|(\b(?:true|false|null|True|False|TRUE|FALSE|Null|NULL|~)\b)|([A-Za-z0-9_.\-/]+)(?=:(?:\s|$|[,}\]]))|([&*!][A-Za-z0-9_-]+)|(\b(?:---|\.\.\.)\b)|(:)|(-(?=\s))/g;

function highlightLine(line: string, keyPrefix: string): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  let k = 0;
  YAML_TOKEN_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = YAML_TOKEN_RE.exec(line)) !== null) {
    if (m.index > last) {
      out.push(<span key={`${keyPrefix}-${k++}`}>{line.slice(last, m.index)}</span>);
    }
    const cls = m[1]
      ? "text-amber-300" // quoted string
      : m[2]
        ? "text-slate-500 italic" // comment
        : m[3]
          ? "text-emerald-300" // number
          : m[4]
            ? "text-fuchsia-300" // boolean / null
            : m[5]
              ? "text-sky-300" // mapping key
              : m[6]
                ? "text-cyan-300" // anchor / alias / tag
                : "text-slate-500"; // document marker, colon, list dash
    out.push(
      <span key={`${keyPrefix}-${k++}`} className={cls}>
        {m[0]}
      </span>,
    );
    last = m.index + m[0].length;
    if (m[0].length === 0) YAML_TOKEN_RE.lastIndex++;
  }
  if (last < line.length) {
    out.push(<span key={`${keyPrefix}-${k++}`}>{line.slice(last)}</span>);
  }
  return out;
}

function highlightYaml(src: string): ReactNode[] {
  const lines = src.split("\n");
  const out: ReactNode[] = [];
  lines.forEach((line, i) => {
    if (i > 0) out.push("\n");
    out.push(<span key={`l${i}`}>{highlightLine(line, `l${i}`)}</span>);
  });
  return out;
}

/** Read-only highlighted YAML block (detail panel preview). */
export function HighlightedYaml({ code, className }: { code: string; className?: string }) {
  return (
    <pre
      className={
        className ??
        "max-h-80 overflow-auto rounded-md bg-[var(--surface-code)] p-3 font-mono text-[11px] leading-relaxed text-slate-300"
      }
    >
      {highlightYaml(code)}
      {"\n"}
    </pre>
  );
}

export function YamlEditor({
  value,
  onChange,
  readOnly,
  disabled,
  ariaLabel,
  className,
}: {
  value: string;
  onChange: (v: string) => void;
  readOnly?: boolean;
  disabled?: boolean;
  ariaLabel?: string;
  className?: string;
}) {
  const preRef = useRef<HTMLPreElement>(null);
  const taRef = useRef<HTMLTextAreaElement>(null);

  const syncScroll = () => {
    const ta = taRef.current;
    const pre = preRef.current;
    if (ta && pre) {
      pre.scrollTop = ta.scrollTop;
      pre.scrollLeft = ta.scrollLeft;
    }
  };

  return (
    <div
      className={`focus-within:ring-ring relative min-h-0 overflow-hidden rounded-md border border-border bg-[var(--surface-code)] focus-within:ring-2 ${className ?? ""}`}
    >
      <pre
        ref={preRef}
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 overflow-hidden p-3 font-mono text-xs leading-5 whitespace-pre text-slate-300"
      >
        {highlightYaml(value)}
        {"\n"}
      </pre>
      <textarea
        ref={taRef}
        rows={22}
        value={value}
        readOnly={readOnly}
        disabled={disabled}
        spellCheck={false}
        aria-label={ariaLabel}
        onChange={(e) => onChange(e.target.value)}
        onScroll={syncScroll}
        className="relative block h-full min-h-[240px] w-full resize-none overflow-auto bg-transparent p-3 font-mono text-xs leading-5 whitespace-pre text-transparent caret-slate-100 outline-none selection:bg-primary/30"
      />
    </div>
  );
}
