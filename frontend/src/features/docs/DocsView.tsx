import {
  isValidElement,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeRaw from "rehype-raw";
import { UNSAFE_MD_ELEMENTS } from "@/lib/markdown";
import {
  BookOpen,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Link2,
  ListTree,
  Search,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import { useTheme } from "@/theme/ThemeProvider";
import { MermaidBlock } from "./MermaidBlock";

interface DocEntry {
  path: string;
  title: string;
}

interface DocBody {
  path: string;
  content: string;
}

interface HeadingItem {
  id: string;
  text: string;
  level: 2 | 3;
}

const REPO_RAW = "https://github.com/goharbormaster/harbormaster/raw/main";
const REPO_BLOB = "https://github.com/goharbormaster/harbormaster/blob/main";

/** GitHub-style heading slug, for in-page anchor scrolling. */
function slugify(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N} _-]/gu, "")
    .replace(/\s+/g, "-");
}

/** Normalize a relative path against the current doc's directory. */
function resolveRelative(currentDoc: string, rel: string): string {
  const clean = rel.split("#")[0].split("?")[0];
  const dir = currentDoc.includes("/")
    ? currentDoc.slice(0, currentDoc.lastIndexOf("/"))
    : "";
  const joined = dir ? `${dir}/${clean}` : clean;
  const parts: string[] = [];
  for (const seg of joined.split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") parts.pop();
    else parts.push(seg);
  }
  return parts.join("/");
}

function docFromUrl(): string {
  return new URLSearchParams(window.location.search).get("doc") || "";
}

/**
 * In-app documentation viewer: searchable, grouped table of contents
 * fed by GET /api/docs (embedded markdown), an "On this page" outline
 * with scrollspy tracking for the open document, and the same
 * markdown pipeline as app READMEs (raw HTML renders too). Relative
 * .md links between documents navigate inside the viewer (fragments
 * scroll to headings); relative images are served from the embedded
 * assets endpoint. Docs are immutable within a binary, so both
 * queries cache forever (staleTime: Infinity) and the rendered
 * markdown tree is memoized across re-renders.
 */
export function DocsView() {
  const { t } = useT();
  const { mode } = useTheme();
  const [doc, setDoc] = useState<string>(docFromUrl);
  const [pendingAnchor, setPendingAnchor] = useState<string | null>(null);
  const [filter, setFilter] = useState("");
  const [tocOpen, setTocOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const [headings, setHeadings] = useState<HeadingItem[]>([]);
  const [activeId, setActiveId] = useState<string | null>(null);
  const contentRef = useRef<HTMLDivElement>(null);

  const scrollToAnchor = useCallback((raw: string) => {
    const slug = slugify(decodeURIComponent(raw));
    const root = contentRef.current;
    if (!root) return;
    const heads = root.querySelectorAll("h1,h2,h3,h4,h5,h6");
    for (const h of heads) {
      if (h.id === slug) {
        h.scrollIntoView({ behavior: "smooth", block: "start" });
        return;
      }
    }
    for (const h of heads) {
      if (slugify(h.textContent || "") === slug) {
        h.scrollIntoView({ behavior: "smooth", block: "start" });
        return;
      }
    }
  }, []);

  const openDoc = useCallback((path: string) => {
    setPendingAnchor(null);
    setDoc(path);
    setTocOpen(false);
    const url = new URL(window.location.href);
    url.searchParams.set("view", "docs");
    url.searchParams.set("doc", path);
    window.history.replaceState(null, "", url);
  }, []);

  // Deep links (?view=docs&doc=…) and browser back/forward.
  useEffect(() => {
    const onPop = () => setDoc(docFromUrl());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const indexQuery = useQuery<DocEntry[]>({
    queryKey: ["docs-index"],
    queryFn: () => api.get<DocEntry[]>("/api/docs"),
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const entries = useMemo(() => indexQuery.data ?? [], [indexQuery.data]);

  // Land on INSTALL.md when no doc was requested.
  const [prevDocState, setPrevDocState] = useState({ entries, doc });
  if (prevDocState.entries !== entries || prevDocState.doc !== doc) {
    setPrevDocState({ entries, doc });
    if (!doc && entries.length) {
      const preferred = entries.find((e) => e.path === "INSTALL.md") ?? entries[0];
      setDoc(preferred.path);
    }
  }

  const bodyQuery = useQuery<DocBody>({
    queryKey: ["doc", doc],
    queryFn: () => api.get<DocBody>(`/api/docs/${encodeURI(doc)}`),
    enabled: !!doc,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const content = bodyQuery.data?.content ?? "";

  const currentIndex = entries.findIndex((e) => e.path === doc);
  const currentEntry = currentIndex >= 0 ? entries[currentIndex] : undefined;
  const prevEntry = currentIndex > 0 ? entries[currentIndex - 1] : undefined;
  const nextEntry =
    currentIndex >= 0 && currentIndex < entries.length - 1
      ? entries[currentIndex + 1]
      : undefined;

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter(
      (e) => e.title.toLowerCase().includes(q) || e.path.toLowerCase().includes(q),
    );
  }, [entries, filter]);
  const rootEntries = filtered.filter((e) => !e.path.startsWith("docs/"));
  const guideEntries = filtered.filter((e) => e.path.startsWith("docs/"));

  // Stable link/image renderers (recreated only when the open doc or
  // navigation callbacks change) so ReactMarkdown does not re-render
  // the whole tree on unrelated re-renders.
  const components = useMemo<Components>(
    () => ({
      // Fenced mermaid blocks render as diagrams; everything else
      // keeps the default <pre> treatment.
      pre: ({ children }) => {
        const child = Array.isArray(children) ? children[0] : children;
        if (isValidElement(child)) {
          const props = child.props as { className?: string; children?: ReactNode };
          if (props.className?.includes("language-mermaid")) {
            const code = String(props.children ?? "").replace(/\n$/, "");
            return <MermaidBlock code={code} dark={mode === "dark"} />;
          }
        }
        return <pre>{children}</pre>;
      },
      a: ({ href, children }) => {
        if (!href) return <a>{children}</a>;
        // In-page fragment: scroll to the heading.
        if (href.startsWith("#")) {
          return (
            <a
              href={href}
              onClick={(e) => {
                e.preventDefault();
                scrollToAnchor(href.slice(1));
              }}
            >
              {children}
            </a>
          );
        }
        if (/^https?:\/\//.test(href) || href.startsWith("mailto:")) {
          return (
            <a href={href} target="_blank" rel="noreferrer">
              {children}
            </a>
          );
        }
        const [pathPart, frag] = href.split("#");
        const target = resolveRelative(doc, pathPart);
        if (target.endsWith(".md")) {
          return (
            <a
              href="#"
              onClick={(e) => {
                e.preventDefault();
                openDoc(target);
                if (frag) setPendingAnchor(decodeURIComponent(frag));
              }}
            >
              {children}
            </a>
          );
        }
        // Other relative files/dirs: repository page.
        return (
          <a href={`${REPO_BLOB}/${target}`} target="_blank" rel="noreferrer">
            {children}
          </a>
        );
      },
      // Markdown logos use <picture> for GitHub's color-scheme
      // media; in-app the active UI theme chooses the variant, so
      // unwrap the picture and drop its <source> (the img renderer
      // below swaps in the -dark asset in dark mode).
      picture: ({ children }) => <>{children}</>,
      source: () => null,
      img: ({ node, src, alt, ...rest }) => {
        void node;
        let resolvedSrc = src;
        if (src && typeof src === "string" && !/^https?:\/\//.test(src) && !src.startsWith("data:")) {
          const resolved = resolveRelative(doc, src.split("#")[0].split("?")[0]);
          // Embedded assets are served by the API (the GitHub repo may
          // not be reachable/pushed); anything else falls back to the
          // raw file.
          resolvedSrc = resolved.startsWith("assets/")
            ? `/api/docs/assets/${encodeURI(resolved.slice("assets/".length))}`
            : `${REPO_RAW}/${encodeURI(resolved)}`;
          // The wordglyph letters are navy (#1E293B) — invisible on
          // dark themes. Serve the light-letter -dark variant there.
          if (mode === "dark" && /\/logos\/(icons\/)?logo[^/]*\.png$/.test(resolvedSrc)) {
            resolvedSrc = resolvedSrc.replace(/\.png$/, "-dark.png");
          }
        }
        const { className, ...restProps } = rest as {
          className?: string;
          [key: string]: unknown;
        };
        return (
          <img
            {...restProps}
            src={resolvedSrc}
            alt={alt as string | undefined}
            loading="lazy"
            decoding="async"
            className={cn("max-w-full", className)}
          />
        );
      },
    }),
    [doc, mode, openDoc, scrollToAnchor],
  );

  const markdown = useMemo(
    () => (
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeRaw]}
        disallowedElements={UNSAFE_MD_ELEMENTS}
        components={components}
      >
        {content}
      </ReactMarkdown>
    ),
    [content, components],
  );

  // Assign stable ids to headings (for anchors + outline) and collect
  // the h2/h3 outline for the open document.
  useEffect(() => {
    const root = contentRef.current;
    if (!root || !bodyQuery.data) {
      setHeadings([]);
      setActiveId(null);
      return;
    }
    const seen = new Map<string, number>();
    const items: HeadingItem[] = [];
    root.querySelectorAll("h1,h2,h3,h4,h5,h6").forEach((h) => {
      const text = (h.textContent || "").trim();
      if (!text) return;
      const base = slugify(text) || "section";
      const n = seen.get(base) ?? 0;
      seen.set(base, n + 1);
      const id = n === 0 ? base : `${base}-${n}`;
      h.id = id;
      if (h.tagName === "H2" || h.tagName === "H3") {
        items.push({ id, text, level: h.tagName === "H2" ? 2 : 3 });
      }
    });
    setHeadings(items);
    setActiveId(items[0]?.id ?? null);
  }, [bodyQuery.data]);

  // Scrollspy: highlight the outline entry for the heading currently
  // near the top of the viewport.
  useEffect(() => {
    if (!headings.length) return;
    const root = contentRef.current;
    if (!root) return;
    const wanted = new Set(headings.map((h) => h.id));
    const targets = [...root.querySelectorAll("h1,h2,h3,h4,h5,h6")].filter((h) =>
      wanted.has(h.id),
    );
    if (!targets.length) return;
    const obs = new IntersectionObserver(
      (es) => {
        for (const e of es) {
          if (e.isIntersecting) setActiveId(e.target.id);
        }
      },
      { rootMargin: "-72px 0px -70% 0px", threshold: 0 },
    );
    targets.forEach((el) => obs.observe(el));
    return () => obs.disconnect();
  }, [headings]);

  // Cross-document anchor links: scroll once the target doc renders.
  useEffect(() => {
    if (!pendingAnchor || !bodyQuery.data) return;
    const frag = pendingAnchor;
    setPendingAnchor(null);
    requestAnimationFrame(() => scrollToAnchor(frag));
  }, [bodyQuery.data, pendingAnchor, headings, scrollToAnchor]);

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(window.location.href);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      // Clipboard unavailable (permissions/insecure context): no-op.
    }
  };

  const renderDocList = (list: DocEntry[]) => (
    <ul className="grid gap-0.5 text-sm">
      {list.map((e) => (
        <li key={e.path}>
          <button
            type="button"
            aria-current={doc === e.path ? "page" : undefined}
            onClick={() => openDoc(e.path)}
            className={cn(
              "w-full rounded-md px-2 py-1 text-left hover:bg-accent",
              doc === e.path && "bg-accent font-semibold text-accent-foreground",
            )}
          >
            {e.title}
          </button>
        </li>
      ))}
    </ul>
  );

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="grid items-start gap-4 lg:grid-cols-[300px_1fr]">
        <aside className="min-w-0">
          <div className="space-y-4 lg:sticky lg:top-4 lg:max-h-[calc(100vh-2rem)] lg:overflow-y-auto lg:pr-1 lg:pb-2">
            <Card>
              <CardHeader>
                <div className="flex items-center justify-between">
                  <CardTitle className="flex items-center gap-1.5">
                    <BookOpen className="h-4 w-4" />
                    {t("about.documentation")}
                  </CardTitle>
                  <button
                    type="button"
                    aria-expanded={tocOpen}
                    aria-label={t("about.documentation")}
                    onClick={() => setTocOpen((v) => !v)}
                    className="rounded-md p-1 hover:bg-accent lg:hidden"
                  >
                    <ChevronDown
                      className={cn("h-4 w-4 transition-transform", tocOpen && "rotate-180")}
                    />
                  </button>
                </div>
              </CardHeader>
              <CardContent>
                <div className={cn(tocOpen ? "block" : "hidden", "lg:block")}>
                  <div className="relative mb-3">
                    <Search className="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                    <Input
                      value={filter}
                      onChange={(e) => setFilter(e.target.value)}
                      placeholder={t("docs.searchDocs")}
                      aria-label={t("docs.searchDocs")}
                      className="pl-8"
                    />
                  </div>
                  {indexQuery.isPending ? (
                    <div className="grid gap-2" aria-hidden="true">
                      {[72, 56, 80, 64, 48].map((w, i) => (
                        <div
                          key={i}
                          className="h-4 animate-pulse rounded bg-muted"
                          style={{ width: `${w}%` }}
                        />
                      ))}
                    </div>
                  ) : filtered.length === 0 ? (
                    <p className="px-2 py-1 text-sm text-muted-foreground">{t("docs.noResults")}</p>
                  ) : (
                    <div className="grid gap-1">
                      {rootEntries.length > 0 && (
                        <div>
                          <p className="px-2 pt-1 pb-1 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                            {t("docs.gettingStarted")}
                          </p>
                          {renderDocList(rootEntries)}
                        </div>
                      )}
                      {guideEntries.length > 0 && (
                        <div>
                          <p className="px-2 pt-2 pb-1 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                            {t("docs.guides")}
                          </p>
                          {renderDocList(guideEntries)}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>

            {headings.length > 1 && (
              <Card className="hidden lg:block">
                <CardHeader>
                  <CardTitle className="flex items-center gap-1.5 text-sm">
                    <ListTree className="h-4 w-4" />
                    {t("docs.onThisPage")}
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <div className="grid gap-0.5">
                    {headings.map((h) => (
                      <button
                        key={h.id}
                        type="button"
                        aria-current={activeId === h.id ? "true" : undefined}
                        onClick={() => scrollToAnchor(h.id)}
                        className={cn(
                          "rounded-md px-2 py-1 text-left text-[13px] hover:bg-accent",
                          h.level === 3 && "pl-5",
                          activeId === h.id && "bg-accent font-semibold text-accent-foreground",
                        )}
                      >
                        {h.text}
                      </button>
                    ))}
                  </div>
                </CardContent>
              </Card>
            )}
          </div>
        </aside>

        <Card className="min-w-0">
          <CardContent className="pt-4">
            {bodyQuery.isPending ? (
              <div className="grid gap-2.5" aria-hidden="true">
                <div className="h-6 w-1/3 animate-pulse rounded bg-muted" />
                <div className="h-4 w-full animate-pulse rounded bg-muted" />
                <div className="h-4 w-5/6 animate-pulse rounded bg-muted" />
                <div className="h-4 w-full animate-pulse rounded bg-muted" />
                <div className="h-4 w-2/3 animate-pulse rounded bg-muted" />
              </div>
            ) : bodyQuery.isError ? (
              <div className="grid justify-items-start gap-3">
                <p className="text-sm text-destructive">
                  {bodyQuery.error instanceof Error ? bodyQuery.error.message : "—"}
                </p>
                <Button size="sm" variant="outline" onClick={() => void bodyQuery.refetch()}>
                  {t("docs.retry")}
                </Button>
              </div>
            ) : (
              <>
                <div className="mb-4 flex flex-wrap items-center gap-2 border-b pb-3">
                  <div className="min-w-0 flex-1">
                    <h1 className="truncate text-lg font-semibold">
                      {currentEntry?.title ?? doc}
                    </h1>
                    <p className="truncate font-mono text-xs text-muted-foreground">{doc}</p>
                  </div>
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={!prevEntry}
                    onClick={() => prevEntry && openDoc(prevEntry.path)}
                  >
                    <ChevronLeft className="h-4 w-4" />
                    <span className="hidden sm:inline">{t("docs.previous")}</span>
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={!nextEntry}
                    onClick={() => nextEntry && openDoc(nextEntry.path)}
                  >
                    <span className="hidden sm:inline">{t("docs.next")}</span>
                    <ChevronRight className="h-4 w-4" />
                  </Button>
                  <button
                    type="button"
                    title={t("docs.copyLink")}
                    aria-label={copied ? t("docs.copied") : t("docs.copyLink")}
                    onClick={() => void copyLink()}
                    className="inline-flex h-8 w-8 items-center justify-center rounded-md hover:bg-accent"
                  >
                    {copied ? <Check className="h-4 w-4" /> : <Link2 className="h-4 w-4" />}
                  </button>
                  <a
                    href={`${REPO_BLOB}/${doc}`}
                    target="_blank"
                    rel="noreferrer"
                    title={t("docs.openOnGitHub")}
                    aria-label={t("docs.openOnGitHub")}
                    className="inline-flex h-8 w-8 items-center justify-center rounded-md hover:bg-accent"
                  >
                    <ExternalLink className="h-4 w-4" />
                  </a>
                </div>
                <div ref={contentRef} className="markdown-body break-words text-sm leading-relaxed">
                  {markdown}
                </div>
              </>
            )}
          </CardContent>
        </Card>
      </div>
    </main>
  );
}
