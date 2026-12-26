import { useEffect, useRef } from "react";
import { cn } from "@/lib/utils";

const LEVEL_STYLES: Record<string, string> = {
  DEBUG: "border-border text-muted-foreground",
  INFO: "border-[color-mix(in_oklch,var(--accent-blue)_45%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_14%,transparent)] text-[var(--accent-blue)]",
  WARN: "border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_14%,transparent)] text-[var(--warn)]",
  WARNING:
    "border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_14%,transparent)] text-[var(--warn)]",
  ERROR:
    "border-[color-mix(in_oklch,var(--danger)_45%,transparent)] bg-[color-mix(in_oklch,var(--danger)_14%,transparent)] text-[var(--danger)]",
};

interface ParsedLine {
  time?: string;
  level?: string;
  message: string;
  attrs?: string;
}

function parseLine(raw: string): ParsedLine {
  let rest = raw;
  let time: string | undefined;
  const timeMatch = rest.match(/^\[(\d{2}:\d{2}:\d{2})\]\s*/);
  if (timeMatch) {
    time = timeMatch[1];
    rest = rest.slice(timeMatch[0].length);
  }
  let level: string | undefined;
  const levelMatch = rest.match(/^\[(DEBUG|INFO|WARN|WARNING|ERROR)\]\s*/);
  if (levelMatch) {
    level = levelMatch[1];
    rest = rest.slice(levelMatch[0].length);
  }
  // Trailing parenthesized attribute list: "message (key=value, ...)".
  let message = rest;
  let attrs: string | undefined;
  const attrStart = rest.lastIndexOf(" (");
  if (attrStart > 0 && rest.endsWith(")") && /=/.test(rest.slice(attrStart))) {
    message = rest.slice(0, attrStart);
    attrs = rest.slice(attrStart + 2, -1);
  }
  return { time, level, message, attrs };
}

/**
 * Structured log viewer: [time] [LEVEL chip] message, with the
 * trailing key=value attribute list dimmed. Falls back to plain
 * text for unstructured lines.
 *
 * Auto-scroll (live tail): new text scrolls the view to the
 * bottom unless the user scrolled manually within the last
 * 5 seconds (wheel/touch/scrollbar/keys). Programmatic scrolls
 * are suppressed so they don't count as manual interaction.
 */
const MANUAL_SCROLL_PAUSE_MS = 5000;

export function LogLines({
  text,
  className,
  emptyText,
}: {
  text: string;
  className?: string;
  emptyText?: string;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const lastManualScrollRef = useRef(0);
  const suppressScrollRef = useRef(false);
  const lines = text ? text.split("\n") : [];

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    if (Date.now() - lastManualScrollRef.current < MANUAL_SCROLL_PAUSE_MS) {
      return;
    }
    suppressScrollRef.current = true;
    el.scrollTop = el.scrollHeight;
    // The scroll event from the assignment above consumes the
    // suppression flag; clear it as a fallback in case the
    // browser coalesces/no-ops the event.
    window.setTimeout(() => {
      suppressScrollRef.current = false;
    }, 100);
  }, [text]);

  const markManualScroll = () => {
    lastManualScrollRef.current = Date.now();
  };

  return (
    <div
      ref={containerRef}
      className={cn(
        "overflow-auto rounded-lg bg-[var(--surface-code)] p-2 font-mono text-xs leading-relaxed",
        className,
      )}
      onScroll={() => {
        if (suppressScrollRef.current) {
          suppressScrollRef.current = false;
          return;
        }
        markManualScroll();
      }}
      onWheel={markManualScroll}
      onTouchStart={markManualScroll}
    >
      {lines.length === 0 ? (
        <div className="px-1.5 py-1 text-[var(--muted)]">{emptyText || "—"}</div>
      ) : (
        lines.map((raw, i) => {
          const parsed = parseLine(raw);
          return (
            <div
              key={i}
              className="flex items-baseline gap-2 px-1.5 py-0.5 whitespace-pre-wrap break-words hover:bg-[var(--text)]/5"
            >
              {parsed.time ? (
                <span className="shrink-0 text-[var(--muted)]">{parsed.time}</span>
              ) : null}
              {parsed.level ? (
                <span
                  className={cn(
                    "shrink-0 rounded border px-1.5 py-px text-[10px] font-semibold tracking-wide",
                    LEVEL_STYLES[parsed.level] || LEVEL_STYLES.DEBUG,
                  )}
                >
                  {parsed.level}
                </span>
              ) : null}
              <span className="min-w-0">
                <span className="text-[var(--text)]">{parsed.message}</span>
                {parsed.attrs ? (
                  <span className="text-[var(--muted)]"> ({parsed.attrs})</span>
                ) : null}
              </span>
            </div>
          );
        })
      )}
    </div>
  );
}
