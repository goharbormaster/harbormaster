import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Loader2, Pin, X } from "lucide-react";
import { Logo } from "@/components/Logo";
import { useTheme } from "@/theme/ThemeProvider";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { PERMS, usePermissions } from "@/lib/perms";
import { cn } from "@/lib/utils";

/**
 * Hidden bottom console: hovering the bottom edge of the window
 * slides it up; typing runs `harbormaster` CLI subcommands
 * server-side (POST /api/console/exec) with the caller's credentials
 * forwarded, so backend RBAC enforces the same permissions as the
 * real CLI. Tab completes (common prefix first, then a suggestion
 * list — double-Tab style), ArrowUp/Down navigates suggestions or
 * command history. The grammar below mirrors internal/cmd
 * (completion subcommand) — keep the two in sync, except `serve`,
 * which is excluded from the web console (and blocked server-side).
 */

interface ConsoleEntry {
  id: number;
  command: string;
  output: string;
  error?: string;
  exitCode?: number;
  pending?: boolean;
  /** System boot line (no command echo; e.g. the Phosphor boot trace). */
  system?: boolean;
}

interface Suggestion {
  text: string;
  hint?: string;
}

interface SuggestionState {
  start: number;
  items: Suggestion[];
  selected: number;
}

const TOP_LEVEL = ["cluster", "drydock", "barrelman", "status", "version", "help"];

const SUBCOMMANDS: Record<string, string[]> = {
  cluster: ["list", "create", "delete", "kubeconfig"],
  drydock: ["list", "info", "fields", "install", "delete", "remove"],
  barrelman: ["list", "info", "fields", "install", "delete", "remove", "test"],
  completion: ["bash", "zsh", "fish", "powershell"],
};

const FLAGS: Record<string, string[]> = {
  cluster: ["--server", "--token", "-h", "--help"],
  "cluster list": ["--server", "--token", "-h", "--help"],
  "cluster create": ["-f", "--platform", "--conn", "--additional", "--force", "--wait", "--server", "--token", "-h", "--help"],
  "cluster delete": ["--name", "--wait", "--server", "--token", "-h", "--help"],
  "cluster kubeconfig": ["--name", "--out", "--server", "--token", "-h", "--help"],
  "drydock list": ["--server", "--token", "-h", "--help"],
  "drydock info": ["--server", "--token", "-h", "--help"],
  "drydock fields": ["--server", "--token", "-h", "--help"],
  "drydock install": ["--version", "--from-source", "--allow-unverified", "--server", "--token", "-h", "--help"],
  "drydock delete": ["--yes", "--server", "--token", "-h", "--help"],
  "drydock remove": ["--yes", "--server", "--token", "-h", "--help"],
  barrelman: ["--server", "--token", "-h", "--help"],
  "barrelman list": ["--server", "--token", "-h", "--help"],
  "barrelman info": ["--server", "--token", "-h", "--help"],
  "barrelman fields": ["--server", "--token", "-h", "--help"],
  "barrelman install": ["--name", "--readme", "--server", "--token", "-h", "--help"],
  "barrelman delete": ["--yes", "--server", "--token", "-h", "--help"],
  "barrelman remove": ["--yes", "--server", "--token", "-h", "--help"],
  "barrelman test": ["--severity", "--title", "--body", "--server", "--token", "-h", "--help"],
  status: ["--cluster", "--server", "--token", "-h", "--help"],
  completion: ["-h", "--help"],
};

/**
 * Undocumented console jokes, answered locally in the browser
 * (never sent to the server): sail/ahoy, coffee, sudo, vim.
 * Returns the output text, or null for real commands.
 */
function jokeOutput(cmd: string, family: string): string | null {
  const tokens = cmd.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens[0] === "harbormaster") tokens.shift();
  const head = tokens[0] ?? "";
  if (head === "sail" || head === "ahoy") {
    return String.raw`
            |\
      | \
      |  \
      |___\
  ____|____|____
  \            /
~~~\__________/~~~~
Ahoy! Fair winds and following seas.`.trim();
  }
  if (head === "coffee") {
    return String.raw`
    ( (
     ) )
  ┌───────┐
  │       │]
  ∪───────∪
Here you go. No decaf on this ship.`.trim();
  }
  if (head === "sudo") {
    return cmd.toLowerCase().includes("sandwich")
      ? "okay. 🥪"
      : "Permission denied: nice try, sailor.";
  }
  if (head === "vim" || head === "vi") {
    return "vim: you're on your own. (The YAML editor is over there.)";
  }
  // Theme-gated flavor lines (undocumented): Neon Grid runner
  // slang under Neon Grid, Phosphor lines under Phosphor.
  const phrase = tokens.join(" ");
  if (family === "neongrid") {
    if (head === "chrome") {
      return "Chrome polished. Reflexes: nominal.";
    }
    if (phrase === "wake up") {
      return "Wake up, runner. We have a cluster to deploy.";
    }
    if (head === "streetdoc") {
      return "Street doc's closed. Come back when your chrome stops smoking.";
    }
    if (head === "medtech") {
      return "Medtech platinum expired. Good luck out there.";
    }
    if (head === "corp") {
      return "Corp compliance: this incident has been logged to your shard.";
    }
    if (phrase === "jack in") {
      return "Jacking in... ICE rating: none. Flatline risk: minimal.";
    }
  }
  if (family === "phosphor") {
    if (phrase.includes("follow the signal")) {
      return "Signal locked. Knock louder.";
    }
    if (phrase === "wake up") {
      return "The grid has you. Follow the signal.";
    }
    if (head === "operator") {
      return "Operator status: awake. Coffee status: pending.";
    }
    if (head === "agent") {
      return "Firewall agents: none detected. Carry on.";
    }
    if (head === "dodge") {
      return "Dodged. Latency: zero.";
    }
    if (head === "ghost") {
      return "Ghost in the machine — and in the logs too.";
    }
  }
  if (family === "neonsunset") {
    if (head === "wrecked") {
      return "Wrecked. Your clusters, however, are still running.";
    }
    if (phrase === "neon sunset" || head === "neonsunset") {
      return "Neon palms, pink skies, zero traffic laws. You're home.";
    }
    if (head === "coast") {
      return "The coast: loud sunsets, louder alerts.";
    }
    if (head === "driver") {
      return "Driver: we stick together — like requests and limits.";
    }
    if (head === "cruiser") {
      return "Cruiser: low on pods. Again.";
    }
    if (head === "wanted" || head === "stars") {
      return "Six stars. The whole lobby wants a word.";
    }
  }
  return null;
}

/** Permission required per subcommand phrase (mirrors backend console.go). */
const ACTION_PERM: Record<string, string> = {
  "cluster list": PERMS.clustersRead,
  "cluster create": PERMS.clustersDeploy,
  "cluster delete": PERMS.clustersDelete,
  "cluster kubeconfig": PERMS.clustersKubeconfig,
  "drydock list": PERMS.drydocksRead,
  "drydock info": PERMS.drydocksRead,
  "drydock fields": PERMS.drydocksRead,
  "drydock install": PERMS.drydocksManage,
  "drydock delete": PERMS.drydocksManage,
  "drydock remove": PERMS.drydocksManage,
  "barrelman list": PERMS.barrelmenRead,
  "barrelman info": PERMS.barrelmenRead,
  "barrelman fields": PERMS.barrelmenRead,
  "barrelman install": PERMS.barrelmenManage,
  "barrelman delete": PERMS.barrelmenManage,
  "barrelman remove": PERMS.barrelmenManage,
  "barrelman test": PERMS.barrelmenWrite,
  status: PERMS.clustersRead,
};

function commonPrefix(items: Suggestion[]): string {
  if (!items.length) return "";
  let prefix = items[0].text;
  for (const item of items.slice(1)) {
    let i = 0;
    while (i < prefix.length && i < item.text.length && prefix[i] === item.text[i]) i++;
    prefix = prefix.slice(0, i);
    if (!prefix) break;
  }
  return prefix;
}

export function ConsoleDrawer() {
  const { t } = useT();
  const { family } = useTheme();
  const hasPerm = usePermissions();
  const [open, setOpen] = useState(false);
  const [pinned, setPinned] = useState(false);
  const [input, setInput] = useState("");
  const [entries, setEntries] = useState<ConsoleEntry[]>([]);
  const [history, setHistory] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState(-1);
  const [running, setRunning] = useState(false);
  const [suggest, setSuggest] = useState<SuggestionState | null>(null);

  const scrollRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const idRef = useRef(0);

  const visible = open || pinned;

  // Phosphor flavor: the first console open of the session under
  // the Phosphor theme prints a little boot trace (undocumented).
  const phosphorBootedRef = useRef(false);
  useEffect(() => {
    if (!visible || family !== "phosphor" || phosphorBootedRef.current) return;
    phosphorBootedRef.current = true;
    setEntries((es) =>
      es.length
        ? es
        : [
            {
              id: ++idRef.current,
              command: "",
              output: "Wake up, operator.\nThe grid has you.\nFollow the signal.",
              exitCode: 0,
              system: true,
            },
          ],
    );
  }, [visible, family]);

  // Neon Sunset flavor: the first console open of the session under
  // the Neon Sunset theme prints a welcome trace (undocumented).
  const neonsunsetBootedRef = useRef(false);
  useEffect(() => {
    if (!visible || family !== "neonsunset" || neonsunsetBootedRef.current) return;
    neonsunsetBootedRef.current = true;
    setEntries((es) =>
      es.length
        ? es
        : [
            {
              id: ++idRef.current,
              command: "",
              output: "Welcome back to the neon sunset.\nThe sunset is loud. Mind the wanted level.",
              exitCode: 0,
              system: true,
            },
          ],
    );
  }, [visible, family]);

  const clustersQuery = useQuery<{ id: string; name: string }[]>({
    queryKey: ["console-clusters"],
    queryFn: () => api.get<{ id: string; name: string }[]>("/api/clusters"),
    enabled: hasPerm(PERMS.clustersRead),
    staleTime: 30000,
  });
  const drydocksQuery = useQuery<{ name: string }[]>({
    queryKey: ["console-drydocks"],
    queryFn: () => api.get<{ name: string }[]>("/api/drydocks"),
    enabled: hasPerm(PERMS.drydocksRead),
    staleTime: 30000,
  });
  const barrelmenQuery = useQuery<{ name: string }[]>({
    queryKey: ["console-barrelmen"],
    queryFn: () => api.get<{ name: string }[]>("/api/barrelmen"),
    enabled: hasPerm(PERMS.barrelmenRead),
    staleTime: 30000,
  });
  const barrelmanSuggestions: Suggestion[] = (barrelmenQuery.data ?? []).map((d) => ({
    text: d.name,
  }));
  const clusterSuggestions: Suggestion[] = (clustersQuery.data ?? []).map((c) => ({
    text: c.id,
    hint: c.name,
  }));
  const drydockSuggestions: Suggestion[] = (drydocksQuery.data ?? []).map((d) => ({
    text: d.name,
  }));

  useEffect(() => {
    if (visible) inputRef.current?.focus();
  }, [visible]);

  // Autoscroll output unless the user scrolled up to read history.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el || !visible) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 100) {
      el.scrollTop = el.scrollHeight;
    }
  }, [entries, visible]);

  function match(items: Suggestion[], partial: string): Suggestion[] {
    const p = partial.toLowerCase();
    return items.filter((i) => i.text.toLowerCase().startsWith(p));
  }

  function flagSuggestions(context: string, partial: string): Suggestion[] {
    return match((FLAGS[context] ?? []).map((text) => ({ text })), partial);
  }

  /** Completion candidates for the word being typed at `cursor`. */
  function getSuggestions(line: string, cursor: number): SuggestionState | null {
    const before = line.slice(0, cursor);
    const lastSpace = before.lastIndexOf(" ");
    const partial = lastSpace >= 0 ? before.slice(lastSpace + 1) : before;
    const start = before.length - partial.length;
    const words = before.slice(0, start).trim().split(/\s+/).filter(Boolean);
    const done = (items: Suggestion[]): SuggestionState | null =>
      items.length ? { start, items, selected: -1 } : null;

    if (words.length === 0) {
      return done(match([{ text: "harbormaster" }, { text: "h10r" }], partial));
    }
    const bin = words[0];
    if (bin !== "harbormaster" && bin !== "h10r") return null;
    const rest = words.slice(1);

    if (rest.length === 0) {
      if (partial.startsWith("-")) return done(match([{ text: "-h" }, { text: "--help" }, { text: "-v" }, { text: "--version" }], partial));
      const items = TOP_LEVEL.filter((c) => {
        const perm = ACTION_PERM[c];
        return !perm || hasPerm(perm);
      }).map((text) => ({ text }));
      return done(match(items, partial));
    }

    const cmd = rest[0];
    const baseCmd = cmd;
    if (baseCmd === "cluster" || baseCmd === "drydock" || baseCmd === "barrelman") {
      if (rest.length === 1) {
        if (partial.startsWith("-")) return done(flagSuggestions(baseCmd, partial));
        const items = (SUBCOMMANDS[baseCmd] ?? [])
          .filter((sub) => {
            const perm = ACTION_PERM[`${baseCmd} ${sub}`];
            return !perm || hasPerm(perm);
          })
          .map((text) => ({ text }));
        return done(match(items, partial));
      }
      const key = `${baseCmd} ${rest[1]}`;
      const prev = rest[rest.length - 1];
      if (partial.startsWith("-")) return done(flagSuggestions(FLAGS[key] ? key : baseCmd, partial));
      if (prev === "--name" && (key === "cluster delete" || key === "cluster kubeconfig")) {
        return done(match(clusterSuggestions, partial));
      }
      if (prev === "--platform" && key === "cluster create") {
        return done(match(drydockSuggestions, partial));
      }
      if (
        (key === "drydock info" || key === "drydock delete" || key === "drydock remove") &&
        rest.length === 2
      ) {
        return done(match(drydockSuggestions, partial));
      }
      if (
        (key === "barrelman info" ||
          key === "barrelman delete" ||
          key === "barrelman remove" ||
          key === "barrelman test") &&
        rest.length === 2
      ) {
        return done(match(barrelmanSuggestions, partial));
      }
      return null;
    }
    if (cmd === "status") {
      if (partial.startsWith("-")) return done(flagSuggestions("status", partial));
      if (rest[rest.length - 1] === "--cluster") return done(match(clusterSuggestions, partial));
      return null;
    }
    if (cmd === "completion" && rest.length === 1) {
      return done(match((SUBCOMMANDS.completion ?? []).map((text) => ({ text })), partial));
    }
    return null;
  }

  function applySuggestion(item: Suggestion, addSpace = true) {
    const el = inputRef.current;
    const cursor = el?.selectionStart ?? input.length;
    const end = el?.selectionEnd ?? cursor;
    const next = input.slice(0, (suggest?.start ?? cursor)) + item.text + (addSpace ? " " : "") + input.slice(end);
    setInput(next);
    const pos = (suggest?.start ?? cursor) + item.text.length + (addSpace ? 1 : 0);
    requestAnimationFrame(() => {
      const node = inputRef.current;
      if (node) {
        node.focus();
        node.setSelectionRange(pos, pos);
      }
    });
    setSuggest(null);
  }

  function refreshSuggestions(value: string, cursor: number) {
    if (!value.trim()) {
      setSuggest(null);
      return;
    }
    setSuggest(getSuggestions(value, cursor));
  }

  async function run() {
    const cmd = input.trim();
    if (!cmd || running) return;
    setHistory((h) => [cmd, ...h.filter((x) => x !== cmd)].slice(0, 50));
    setHistIdx(-1);
    setInput("");
    setSuggest(null);
    const joke = jokeOutput(cmd, family);
    if (joke !== null) {
      const jid = ++idRef.current;
      setEntries((es) => [
        ...es.slice(-100),
        { id: jid, command: cmd, output: joke, exitCode: 0, pending: false },
      ]);
      inputRef.current?.focus();
      return;
    }
    const id = ++idRef.current;
    setEntries((es) => [...es.slice(-100), { id, command: cmd, output: "", pending: true }]);
    setRunning(true);
    try {
      const resp = await api.post<{ output: string; exitCode: number }>("/api/console/exec", {
        command: cmd,
      });
      setEntries((es) =>
        es.map((e) => (e.id === id ? { ...e, output: resp.output, exitCode: resp.exitCode, pending: false } : e)),
      );
    } catch (err) {
      setEntries((es) =>
        es.map((e) =>
          e.id === id
            ? { ...e, error: err instanceof ApiError ? err.body : String(err), pending: false }
            : e,
        ),
      );
    } finally {
      setRunning(false);
      inputRef.current?.focus();
    }
  }

  function onKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    const cursor = e.currentTarget.selectionStart ?? input.length;
    if (e.key === "Tab") {
      e.preventDefault();
      const cur = getSuggestions(input, cursor);
      if (!cur?.items.length) return;
      if (cur.items.length === 1) {
        setSuggest(cur);
        applySuggestion(cur.items[0]);
        return;
      }
      const prefix = commonPrefix(cur.items);
      const partial = input.slice(cur.start, cursor);
      if (prefix.length > partial.length) {
        // Extend to the common prefix and keep the list open.
        const next = input.slice(0, cur.start) + prefix + input.slice(cursor);
        setInput(next);
        const pos = cur.start + prefix.length;
        requestAnimationFrame(() => inputRef.current?.setSelectionRange(pos, pos));
        setSuggest(getSuggestions(next, pos));
      } else if (suggest && suggest.items.length) {
        // Double-Tab: cycle the highlight through the open list.
        setSuggest({ ...suggest, selected: (suggest.selected + 1) % suggest.items.length });
      } else {
        setSuggest({ ...cur, selected: 0 });
      }
      return;
    }
    if (e.key === "ArrowDown") {
      if (suggest?.items.length) {
        e.preventDefault();
        setSuggest({ ...suggest, selected: (suggest.selected + 1) % suggest.items.length });
        return;
      }
    }
    if (e.key === "ArrowUp") {
      if (suggest?.items.length && suggest.selected >= 0) {
        e.preventDefault();
        setSuggest({
          ...suggest,
          selected: (suggest.selected - 1 + suggest.items.length) % suggest.items.length,
        });
        return;
      }
      if (history.length) {
        e.preventDefault();
        const idx = Math.min(histIdx + 1, history.length - 1);
        setHistIdx(idx);
        setInput(history[idx]);
      }
      return;
    }
    if (e.key === "ArrowDown" && histIdx > 0) {
      e.preventDefault();
      const idx = histIdx - 1;
      setHistIdx(idx);
      setInput(history[idx]);
      return;
    }
    if (e.key === "Escape") {
      if (suggest) setSuggest(null);
      return;
    }
    if (e.key === "Enter") {
      e.preventDefault();
      if (suggest && suggest.selected >= 0 && suggest.items[suggest.selected]) {
        applySuggestion(suggest.items[suggest.selected]);
        return;
      }
      void run();
    }
  }

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-0 z-40" onMouseLeave={() => { if (!pinned) setOpen(false); }}>
      <section
        aria-label={t("console.title")}
        className={cn(
          "pointer-events-auto mx-3 flex h-[340px] max-h-[75vh] flex-col overflow-hidden rounded-t-2xl border border-b-0 bg-card shadow-[0_-12px_40px_rgba(0,0,0,0.45)] transition-transform duration-300 ease-out",
          visible ? "translate-y-0" : "translate-y-[calc(100%+1rem)]",
        )}
      >
        <div className="flex items-center gap-2.5 border-b bg-gradient-to-r from-primary/15 via-transparent to-transparent px-4 py-2.5">
          <span className="flex h-6 items-center justify-center rounded-md bg-primary/15 px-1.5">
            <Logo className="h-3.5 w-auto text-primary" />
          </span>
          <span className="font-mono text-[13px] font-bold tracking-wide">{t("console.title")}</span>
          <span className="hidden min-w-0 flex-1 truncate text-xs text-muted-foreground sm:block">{t("console.hint")}</span>
          <span className="min-w-0 flex-1 sm:hidden" />
          <button
            type="button"
            aria-pressed={pinned}
            title={pinned ? t("console.unpin") : t("console.pin")}
            aria-label={pinned ? t("console.unpin") : t("console.pin")}
            onClick={() => setPinned((p) => !p)}
            className={cn("rounded-lg p-1.5 transition hover:bg-accent", pinned && "bg-primary/15 text-primary")}
          >
            <Pin className="h-4 w-4" />
          </button>
          <button
            type="button"
            title={t("console.close")}
            aria-label={t("console.close")}
            onClick={() => {
              setPinned(false);
              setOpen(false);
            }}
            className="rounded-lg p-1.5 transition hover:bg-accent"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div
          ref={scrollRef}
          className={cn(
            "min-h-0 flex-1 overflow-y-auto bg-[var(--surface-code)] px-4 py-3",
            family === "neongrid" && "hm-scanlines",
            family === "phosphor" && "hm-phosphor-rain",
            family === "neonsunset" && "hm-neonsunset-stripes",
          )}
        >
          {entries.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center gap-3 text-center">
              <span className="flex items-center justify-center rounded-2xl bg-muted px-4 py-2.5 ring-1 ring-border">
                <Logo className="h-5 w-auto text-primary" />
              </span>
              <p className="max-w-sm text-sm text-muted-foreground">{t("console.empty")}</p>
              <div className="flex flex-wrap justify-center gap-1.5">
                {[
                  "harbormaster help",
                  "harbormaster cluster list",
                  ...(hasPerm(PERMS.clustersRead) ? ["harbormaster status"] : []),
                ].map((example) => (
                  <button
                    key={example}
                    type="button"
                    onMouseDown={(ev) => {
                      ev.preventDefault();
                      setInput(example);
                      inputRef.current?.focus();
                    }}
                    className="rounded-full border border-border bg-muted px-2.5 py-1 font-mono text-[11px] text-foreground/80 transition hover:border-primary/50 hover:text-foreground"
                  >
                    {example}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="grid">
              {entries.map((e) => (
                <div key={e.id} className="mb-3 border-b border-border/70 pb-3 last:mb-0 last:border-b-0">
                  {!e.system ? (
                    <p className="font-mono text-[13px] text-foreground">
                      <span className="mr-1.5 font-bold text-primary">›</span>
                      <span className="font-semibold">{e.command}</span>
                      {e.pending ? (
                        <Loader2 className="ml-2 inline h-3.5 w-3.5 animate-spin text-primary" />
                      ) : null}
                    </p>
                  ) : null}
                  {e.output ? (
                    <pre
                      className="mt-1 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words text-foreground/80"
                      style={{
                        fontFamily:
                          "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
                      }}
                    >
                      {e.output}
                    </pre>
                  ) : null}
                  {e.error ? <p className="mt-1 text-xs text-destructive">{e.error}</p> : null}
                  {e.exitCode !== undefined && e.exitCode !== 0 && !e.pending ? (
                    <p className="mt-1">
                      <span className="inline-flex rounded-full bg-destructive/15 px-2 py-0.5 font-mono text-[10px] font-semibold text-destructive">
                        exit {e.exitCode}
                      </span>
                    </p>
                  ) : null}
                </div>
              ))}
            </div>
          )}
        </div>

        <form
          className="relative border-t border-border bg-[var(--surface-code)] px-4 py-2.5"
          onSubmit={(ev) => {
            ev.preventDefault();
            void run();
          }}
        >
          {suggest && suggest.items.length > 0 ? (
            <div
              id="hm-console-suggestions"
              role="listbox"
              className="absolute right-4 bottom-full left-4 z-10 mb-2 max-h-56 overflow-y-auto rounded-xl border border-border bg-[var(--surface-code)] p-1 shadow-2xl"
            >
              {suggest.items.map((item, i) => (
                <button
                  key={`${item.text}-${i}`}
                  type="button"
                  role="option"
                  aria-selected={i === suggest.selected}
                  className={cn(
                    "flex w-full items-baseline gap-2 rounded-lg px-2.5 py-1.5 text-left font-mono text-sm text-foreground transition hover:bg-accent",
                    i === suggest.selected && "bg-primary/20 font-semibold text-foreground",
                  )}
                  onMouseDown={(ev) => {
                    ev.preventDefault();
                    applySuggestion(item);
                  }}
                  onMouseEnter={() => setSuggest({ ...suggest, selected: i })}
                >
                  <span>{item.text}</span>
                  {item.hint ? <span className="ml-auto text-xs text-muted-foreground">{item.hint}</span> : null}
                </button>
              ))}
            </div>
          ) : null}
          <div className="flex items-center gap-2.5">
            <span className="rounded-md bg-primary/15 px-2 py-0.5 font-mono text-[11px] font-bold text-primary select-none">
              {family === "neongrid"
                ? "[runner@grid]"
                : family === "phosphor"
                  ? "[operator@mainframe]"
                  : family === "neonsunset"
                    ? "[cruiser@sunsetstrip]"
                    : "harbormaster>"}
            </span>
            <input
              ref={inputRef}
              value={input}
              onChange={(e) => {
                setInput(e.target.value);
                setHistIdx(-1);
                refreshSuggestions(e.target.value, e.currentTarget.selectionStart ?? e.target.value.length);
              }}
              onKeyDown={onKeyDown}
              onFocus={(e) => refreshSuggestions(e.currentTarget.value, e.currentTarget.selectionStart ?? e.currentTarget.value.length)}
              onBlur={() => setSuggest(null)}
              placeholder={t("console.placeholder")}
              aria-label={t("console.placeholder")}
              aria-expanded={!!suggest?.items.length}
              aria-controls="hm-console-suggestions"
              autoComplete="off"
              spellCheck={false}
              className="hm-console-input min-w-0 flex-1 bg-transparent font-mono text-sm text-foreground outline-none placeholder:text-muted-foreground"
            />
            {running ? <Loader2 className="h-4 w-4 shrink-0 animate-spin text-primary" /> : null}
          </div>
        </form>
      </section>
      <div
        data-tutorial="console-handle"
        className="pointer-events-auto flex h-4 cursor-pointer items-end justify-center"
        onMouseEnter={() => {
          if (!pinned) setOpen(true);
        }}
        onClick={() => {
          setPinned((p) => !p);
          setOpen(true);
        }}
        aria-hidden="true"
      >
        <div
          className={cn(
            "mb-0.5 h-1.5 w-28 rounded-full bg-border transition-all hover:bg-primary/70",
            visible && "bg-primary",
          )}
        />
      </div>
    </div>
  );
}
