import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { STRINGS as EN_STATIC } from "./en";
import { api } from "@/lib/api";
import { readLocal, writeLocal } from "@/hooks/useLocalStorage";

/**
 * Key-based i18n with the same semantics as the legacy UI core
 * (frontend/js/i18n/i18n.js): t(key, params) with {param}
 * substitution, current-language pack -> English fallback -> key.
 *
 * Language packs are pluggable and shared with the legacy UI: each
 * pack folder (js/i18n/<dir>/) carries its own lang.json metadata
 * ({id, label}) next to its index.js STRINGS module, and the server
 * discovers them at GET /api/i18n/languages. This provider fetches
 * that list and dynamically imports every pack from
 * /js/i18n/<dir>/index.js, so adding a folder makes the language
 * appear in the switcher with no code changes. English is bundled
 * statically as the instant first-render base and fallback, then
 * replaced by the fetched English pack (same source of truth).
 */
export type Lang = string;

export interface LanguageOption {
  code: string;
  label: string;
  dir: string;
}

type Pack = Record<string, string>;

const STORAGE_KEY = "hm_lang";
// Pre-rename storage key: read once as a fallback so existing
// browser preferences survive the rename, then hm_lang takes over.
const LEGACY_STORAGE_KEY = "km_lang";
const FALLBACK_LANG = "en";

interface LanguagesResponseItem {
  id: string;
  label: string;
  dir: string;
}

// Legacy packs prefix some labels with an emoji glyph (⚙️, 📥, 🚀,
// ☸️, …) that the old CSS/HTML rendered as the icon. The React UI
// uses Lucide icons instead, so strip a leading pictograph cluster
// from translated text to avoid doubled glyphs. Applies to every
// pack (community packs follow the same legacy convention).
// eslint-disable-next-line no-misleading-character-class -- the class intentionally lists emoji joiners (ZWJ, VS16)
const LEADING_ICON_RE = /^(\p{Extended_Pictographic}|[\u200D+\uFE0F\u2022\u00B7\u00BB\u203A\u2192\u2190\u2191\u2193\u2713\u2714\u2716\u2717])+[ \u00A0]*/u;

export function stripLeadingIcon(text: string): string {
  return text.replace(LEADING_ICON_RE, "");
}

function translateWith(
  packs: Record<string, Pack>,
  lang: Lang,
  key: string,
  params?: Record<string, string | number>,
): string {
  const base = packs[lang] ?? packs[FALLBACK_LANG];
  // Static English is the last resort: a runtime English pack loaded from
  // /js/i18n can lag behind keys added in the React UI.
  let text =
    base?.[key] ?? packs[FALLBACK_LANG]?.[key] ?? (EN_STATIC as Pack)[key] ?? key;
  if (params) {
    for (const [name, value] of Object.entries(params)) {
      text = text.split(`{${name}}`).join(String(value));
    }
  }
  return stripLeadingIcon(text);
}

interface I18nValue {
  lang: Lang;
  setLang: (lang: Lang) => void;
  languages: LanguageOption[];
  t: (key: string, params?: Record<string, string | number>) => string;
}

const I18nContext = createContext<I18nValue | null>(null);

async function importPack(dir: string): Promise<Pack> {
  // Absolute URL into the legacy static tree; excluded from the
  // bundle on purpose (runtime-pluggable packs).
  const mod = (await import(/* @vite-ignore */ `/js/i18n/${dir}/index.js`)) as {
    STRINGS?: Pack;
  };
  return mod.STRINGS ?? {};
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [packs, setPacks] = useState<Record<string, Pack>>({
    [FALLBACK_LANG]: EN_STATIC as Pack,
  });
  const [languages, setLanguages] = useState<LanguageOption[]>([
    { code: FALLBACK_LANG, label: "English", dir: "en" },
  ]);
  const [lang, setLangState] = useState<Lang>(() => {
    const stored = readLocal(STORAGE_KEY) || readLocal(LEGACY_STORAGE_KEY);
    return stored ? stored.toLowerCase().split("-")[0] : FALLBACK_LANG;
  });
  // Discover packs from the server and load them all (they are
  // small); new folders appear in the switcher automatically.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const list = await api.get<LanguagesResponseItem[]>("/api/i18n/languages");
        if (cancelled || !Array.isArray(list) || list.length === 0) return;
        const options = list.map((l) => ({ code: l.id, label: l.label, dir: l.dir }));
        setLanguages(options);
        for (const opt of options) {
          try {
            const pack = await importPack(opt.dir);
            if (cancelled) return;
            if (Object.keys(pack).length > 0) {
              setPacks((prev) => ({ ...prev, [opt.code]: pack }));
            }
          } catch {
            // Pack failed to load; English fallback covers it.
          }
        }
        // If the stored language is not among the discovered packs,
        // fall back to English.
        setLangState((current) =>
          options.some((o) => o.code === current) ? current : FALLBACK_LANG,
        );
      } catch {
        // Discovery unavailable (e.g. dev without backend): stay
        // with the bundled English pack.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const setLang = useCallback(
    (next: Lang) => {
      const normalized = languages.some((o) => o.code === next) ? next : FALLBACK_LANG;
      setLangState(normalized);
      writeLocal(STORAGE_KEY, normalized);
    },
    [languages],
  );

  const value = useMemo<I18nValue>(
    () => ({
      lang,
      setLang,
      languages,
      t: (key, params) => translateWith(packs, lang, key, params),
    }),
    [lang, setLang, languages, packs],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useT(): I18nValue {
  const ctx = useContext(I18nContext);
  if (!ctx) throw new Error("useT must be used within I18nProvider");
  return ctx;
}
