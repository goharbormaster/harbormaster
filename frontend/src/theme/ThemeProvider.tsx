import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, type ThemeFamily } from "@/lib/api";
import { readLocal, writeLocal } from "@/hooks/useLocalStorage";

const STORAGE_KEY = "hm_theme";
const DEFAULT_THEME = "default-dark";

interface ThemeValue {
  themeId: string;
  family: string;
  mode: "dark" | "light";
  families: ThemeFamily[];
  setTheme: (id: string) => void;
  toggleMode: () => void;
}

const ThemeContext = createContext<ThemeValue | null>(null);

function splitThemeId(id: string): { family: string; mode: "dark" | "light" } {
  const idx = id.lastIndexOf("-");
  const maybeMode = idx > 0 ? id.slice(idx + 1) : "";
  if (maybeMode === "dark" || maybeMode === "light") {
    return { family: id.slice(0, idx), mode: maybeMode };
  }
  return { family: id, mode: "dark" };
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [themeId, setThemeId] = useState<string>(
    () => readLocal(STORAGE_KEY, DEFAULT_THEME),
  );

  const { data: families } = useQuery<ThemeFamily[]>({
    queryKey: ["themes"],
    queryFn: () => api.get<ThemeFamily[]>("/api/themes"),
    staleTime: 60_000,
  });

  const { family, mode } = useMemo(() => splitThemeId(themeId), [themeId]);

  // Undocumented activation toasts when switching INTO the Phosphor /
  // Neon Grid / Neon Sunset families (not on load already selected).
  const prevFamilyRef = useRef(family);
  useEffect(() => {
    if (prevFamilyRef.current !== family) {
      if (family === "neongrid") {
        toast.success("Wake up, runner — we have a cluster to deploy.", { duration: 4500 });
      } else if (family === "phosphor") {
        toast.success("Jack in. Mind the grid.", { duration: 4500 });
      } else if (family === "neonsunset") {
        toast.success("Welcome to Neon Sunset.", { duration: 4500 });
      }
      prevFamilyRef.current = family;
    }
  }, [family]);

  // Apply <html data-theme> + .dark and persist (shared key with the
  // legacy UI, so switching UIs keeps the chosen theme).
  useEffect(() => {
    const root = document.documentElement;
    root.setAttribute("data-theme", themeId);
    root.classList.toggle("dark", mode === "dark");
    writeLocal(STORAGE_KEY, themeId);
  }, [themeId, mode]);

  // Stored preferences for removed families fall back to Default
  // (same mode) once the server family list is known.
  const [prevFamilies, setPrevFamilies] = useState(families);
  if (families !== prevFamilies) {
    setPrevFamilies(families);
    if (families?.length && !families.some((f) => f.id === family)) {
      setThemeId(`default-${mode}`);
    }
  }

  // Runtime (non-embedded) themes ship their CSS from the server;
  // inject it when selected so their legacy palette vars override
  // the built-in tokens.
  useEffect(() => {
    const linkId = "hm-runtime-theme-css";
    document.getElementById(linkId)?.remove();
    const fam = families?.find((f) => f.id === family);
    if (fam && !fam.embedded && fam.cssUrl) {
      const link = document.createElement("link");
      link.id = linkId;
      link.rel = "stylesheet";
      link.href = fam.cssUrl;
      document.head.appendChild(link);
    }
  }, [families, family]);

  const setTheme = useCallback((id: string) => setThemeId(id), []);
  const toggleMode = useCallback(() => {
    setThemeId(`${family}-${mode === "dark" ? "light" : "dark"}`);
  }, [family, mode]);

  const value = useMemo<ThemeValue>(
    () => ({ themeId, family, mode, families: families ?? [], setTheme, toggleMode }),
    [themeId, family, mode, families, setTheme, toggleMode],
  );

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used within ThemeProvider");
  return ctx;
}
