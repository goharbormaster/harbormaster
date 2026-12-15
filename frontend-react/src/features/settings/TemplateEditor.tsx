import { useRef, type ReactNode } from "react";

/**
 * Go text/template editor with lightweight syntax highlighting:
 * a transparent textarea over a highlighted <pre> layer (scroll
 * synced), Tab inserts two spaces. Highlighting covers template
 * actions {{ ... }}, comments, strings, numbers, dot-fields,
 * keywords, and function names — enough to keep templates legible
 * while editing barrelman message templates in Settings.
 */

const ACTION_TOKEN_RE =
  /("(?:[^"\\]|\\.)*")|(\b\d+(?:\.\d+)?\b)|(\{\{|\}\}|\||\(|\))|(\.[A-Za-z_][\w.]*|\$[\w.]*)|(\b(?:if|else|end|range|with|template|block)\b)|([A-Za-z_][\w]*)/g;

function highlightAction(action: string, keyPrefix: string): ReactNode[] {
  if (/^\{\{-\s*\/\*/.test(action) || /^\{\{\s*\/\*/.test(action)) {
    return [
      <span key={keyPrefix} className="text-slate-500 italic">
        {action}
      </span>,
    ];
  }
  const out: ReactNode[] = [];
  let last = 0;
  let m: RegExpExecArray | null;
  let k = 0;
  ACTION_TOKEN_RE.lastIndex = 0;
  while ((m = ACTION_TOKEN_RE.exec(action)) !== null) {
    if (m.index > last) {
      out.push(<span key={`${keyPrefix}-${k++}`}>{action.slice(last, m.index)}</span>);
    }
    const cls = m[1]
      ? "text-amber-300"
      : m[2]
        ? "text-emerald-300"
        : m[3]
          ? "text-slate-500"
          : m[4]
            ? "text-sky-300"
            : m[5]
              ? "font-bold text-fuchsia-300"
              : "text-cyan-300";
    out.push(
      <span key={`${keyPrefix}-${k++}`} className={cls}>
        {m[0]}
      </span>,
    );
    last = m.index + m[0].length;
  }
  if (last < action.length) {
    out.push(<span key={`${keyPrefix}-${k}`}>{action.slice(last)}</span>);
  }
  return out;
}

function highlightTemplate(src: string): ReactNode[] {
  const out: ReactNode[] = [];
  let i = 0;
  let key = 0;
  while (i < src.length) {
    const start = src.indexOf("{{", i);
    if (start < 0) {
      out.push(<span key={key++}>{src.slice(i)}</span>);
      break;
    }
    if (start > i) {
      out.push(<span key={key++}>{src.slice(i, start)}</span>);
    }
    const end = src.indexOf("}}", start + 2);
    const actionEnd = end < 0 ? src.length : end + 2;
    out.push(
      <span key={key++} className="text-slate-200">
        {highlightAction(src.slice(start, actionEnd), `a${key}`)}
      </span>,
    );
    i = actionEnd;
  }
  return out;
}

export function TemplateEditor({
  value,
  onChange,
  disabled,
  placeholder,
  ariaLabel,
}: {
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
  placeholder?: string;
  ariaLabel?: string;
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
    <div className="focus-within:ring-ring relative overflow-hidden rounded-md border border-border bg-[var(--surface-code)] focus-within:ring-2">
      <pre
        ref={preRef}
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 overflow-hidden p-3 font-mono text-xs leading-5 whitespace-pre-wrap break-words text-slate-400"
      >
        {highlightTemplate(value)}
        {"\n"}
      </pre>
      <textarea
        ref={taRef}
        value={value}
        disabled={disabled}
        rows={6}
        spellCheck={false}
        onChange={(e) => onChange(e.target.value)}
        onScroll={syncScroll}
        onKeyDown={(e) => {
          if (e.key === "Tab") {
            e.preventDefault();
            const el = e.currentTarget;
            const { selectionStart: s, selectionEnd: en } = el;
            onChange(value.slice(0, s) + "  " + value.slice(en));
            requestAnimationFrame(() => {
              el.selectionStart = el.selectionEnd = s + 2;
            });
          }
        }}
        placeholder={placeholder}
        aria-label={ariaLabel}
        className="relative block min-h-[120px] w-full resize-y bg-transparent p-3 font-mono text-xs leading-5 text-transparent caret-slate-100 outline-none selection:bg-primary/30 placeholder:text-slate-500"
      />
    </div>
  );
}
