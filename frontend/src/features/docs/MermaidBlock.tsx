import { useEffect, useRef, useState } from "react";
import { Minus, Plus, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { sanitizeSvg } from "./sanitizeSvg";

let mermaidSeq = 0;

/**
 * Renders a fenced ```mermaid block as an SVG diagram in the docs
 * viewer (GitHub renders these natively; the embedded viewer did
 * not). Mermaid is lazy-loaded so its weight only lands on docs
 * pages that actually contain diagrams. Falls back to the raw
 * code block when parsing fails. Zoom buttons scale the diagram
 * by width; panning is the container's own scrolling.
 */
export function MermaidBlock({ code, dark }: { code: string; dark: boolean }) {
  const { t } = useT();
  const ref = useRef<HTMLDivElement>(null);
  const [failed, setFailed] = useState(false);
  const [scale, setScale] = useState(1);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const mermaid = (await import("mermaid")).default;
        mermaid.initialize({
          startOnLoad: false,
          theme: dark ? "dark" : "default",
          securityLevel: "strict",
        });
        const id = `hm-mermaid-${++mermaidSeq}`;
        const { svg } = await mermaid.render(id, code);
        if (!cancelled && ref.current) {
          ref.current.innerHTML = sanitizeSvg(svg);
          setFailed(false);
        }
      } catch {
        if (!cancelled) setFailed(true);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [code, dark]);

  if (failed) {
    return (
      <pre className="my-4 overflow-x-auto rounded-lg border bg-[var(--surface-code)] p-3 text-xs">
        <code>{code}</code>
      </pre>
    );
  }

  const zoomButton =
    "size-7 rounded-md border border-border bg-[var(--card)] p-0 text-foreground/80 shadow-sm hover:bg-accent";
  return (
    <div className="hm-mermaid relative my-4 overflow-x-auto rounded-lg border bg-[var(--surface-code)] p-3">
      <div className="absolute top-2 right-2 z-10 flex items-center gap-1">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className={zoomButton}
          aria-label={t("docs.diagram.zoom.out")}
          title={t("docs.diagram.zoom.out")}
          disabled={scale <= 0.25}
          onClick={() => setScale((s) => Math.max(0.25, s / 1.25))}
        >
          <Minus className="size-3.5" />
        </Button>
        <span className="min-w-10 text-center font-mono text-[11px] text-muted-foreground tabular-nums">
          {Math.round(scale * 100)}%
        </span>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className={zoomButton}
          aria-label={t("docs.diagram.zoom.in")}
          title={t("docs.diagram.zoom.in")}
          disabled={scale >= 3}
          onClick={() => setScale((s) => Math.min(3, s * 1.25))}
        >
          <Plus className="size-3.5" />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className={zoomButton}
          aria-label={t("docs.diagram.zoom.reset")}
          title={t("docs.diagram.zoom.reset")}
          disabled={scale === 1}
          onClick={() => setScale(1)}
        >
          <RotateCcw className="size-3.5" />
        </Button>
      </div>
      <div
        ref={ref}
        style={{ width: `${scale * 100}%` }}
        className="mx-auto [&>svg]:h-auto [&>svg]:w-full"
      />
    </div>
  );
}
