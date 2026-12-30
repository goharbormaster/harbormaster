import { useCallback, useEffect, useRef, useState } from "react";
import { X, ChevronLeft, ChevronRight, Check } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Logo } from "@/components/Logo";
import { useT } from "@/i18n";

const DONE_KEY = "hm_tutorial_done";
export const START_TUTORIAL_EVENT = "hm:start-tutorial";

interface TutorialStep {
  target?: string;
  titleKey: string;
  textKey: string;
}

const STEPS: TutorialStep[] = [
  { titleKey: "tutorial.welcome.title", textKey: "tutorial.welcome.text" },
  // Header navigation, left to right (About is skipped).
  { target: '[data-tutorial="nav-cluster"]', titleKey: "tutorial.clusters.title", textKey: "tutorial.clusters.text" },
  { target: '[data-tutorial="nav-drydocks"]', titleKey: "tutorial.plugins.title", textKey: "tutorial.plugins.text" },
  { target: '[data-tutorial="nav-apps"]', titleKey: "tutorial.apps.title", textKey: "tutorial.apps.text" },
  { target: '[data-tutorial="nav-jobs"]', titleKey: "tutorial.jobs.title", textKey: "tutorial.jobs.text" },
  { target: '[data-tutorial="nav-monitoring"]', titleKey: "tutorial.monitoring.title", textKey: "tutorial.monitoring.text" },
  { target: '[data-tutorial="nav-quartermaster"]', titleKey: "tutorial.quartermaster.title", textKey: "tutorial.quartermaster.text" },
  { target: '[data-tutorial="nav-settings"]', titleKey: "tutorial.settings.title", textKey: "tutorial.settings.text" },
  { target: '[data-tutorial="nav-docs"]', titleKey: "tutorial.docs.title", textKey: "tutorial.docs.text" },
  // Cluster actions (present only on the Clusters view).
  { target: '[data-tutorial="create-cluster"]', titleKey: "tutorial.create.title", textKey: "tutorial.create.text" },
  { target: '[data-tutorial="add-cluster"]', titleKey: "tutorial.add.title", textKey: "tutorial.add.text" },
  { target: '[data-tutorial="connect-oidc"]', titleKey: "tutorial.oidc.title", textKey: "tutorial.oidc.text" },
  // Header right side.
  { target: '[data-tutorial="theme-toggle"]', titleKey: "tutorial.theme.title", textKey: "tutorial.theme.text" },
  { target: '[data-tutorial="profile-menu"]', titleKey: "tutorial.profile.title", textKey: "tutorial.profile.text" },
  { target: '[data-tutorial="console-handle"]', titleKey: "tutorial.console.title", textKey: "tutorial.console.text" },
  { titleKey: "tutorial.finish.title", textKey: "tutorial.finish.text" },
];

interface Rect {
  top: number;
  left: number;
  width: number;
  height: number;
}

function resolveSteps(): TutorialStep[] {
  return STEPS.filter((s) => {
    if (!s.target) return true;
    const el = document.querySelector(s.target);
    if (!el) return false;
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  });
}

/**
 * First-run animated tutorial: a spotlight highlight travels
 * between key UI elements (header navigation, create-cluster,
 * theme/profile menus, the console handle) with a step card.
 * Shown once (localStorage `hm_tutorial_done`); the Skip button
 * (and Esc) dismisses it permanently, and User Settings can
 * replay it via the `hm:start-tutorial` window event.
 */
export function Tutorial() {
  const { t } = useT();
  const [active, setActive] = useState(false);
  const [steps, setSteps] = useState<TutorialStep[]>(STEPS);
  const [idx, setIdx] = useState(0);
  const [rect, setRect] = useState<Rect | null>(null);
  const cardRef = useRef<HTMLDivElement>(null);

  const start = useCallback(() => {
    const resolved = resolveSteps();
    setSteps(resolved.length >= 2 ? resolved : STEPS);
    setIdx(0);
    setRect(null);
    setActive(true);
  }, []);

  const finish = useCallback(() => {
    try {
      localStorage.setItem(DONE_KEY, "1");
    } catch {
      /* storage unavailable: tour just closes for this session */
    }
    setActive(false);
  }, []);

  // First-run auto-start (only inside the authenticated shell,
  // which is where this component mounts).
  useEffect(() => {
    let done: boolean;
    try {
      done = localStorage.getItem(DONE_KEY) === "1";
    } catch {
      done = false;
    }
    if (done) return;
    const id = window.setTimeout(start, 700);
    return () => window.clearTimeout(id);
  }, [start]);

  // Replay (User Settings → "Replay tutorial").
  useEffect(() => {
    const onStart = () => start();
    window.addEventListener(START_TUTORIAL_EVENT, onStart);
    return () => window.removeEventListener(START_TUTORIAL_EVENT, onStart);
  }, [start]);

  const step = steps[Math.min(idx, steps.length - 1)];

  const measure = useCallback(() => {
    if (!active || !step?.target) {
      setRect(null);
      return;
    }
    const el = document.querySelector(step.target);
    if (!el) {
      setRect(null);
      return;
    }
    const r = el.getBoundingClientRect();
    setRect({ top: r.top, left: r.left, width: r.width, height: r.height });
  }, [active, step]);

  useEffect(() => {
    measure();
    if (!active) return;
    const raf = requestAnimationFrame(measure);
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
    };
  }, [active, idx, measure]);

  const next = useCallback(() => {
    if (idx >= steps.length - 1) {
      finish();
    } else {
      setIdx(idx + 1);
    }
  }, [idx, steps.length, finish]);

  const back = useCallback(() => {
    if (idx > 0) setIdx(idx - 1);
  }, [idx]);

  useEffect(() => {
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") finish();
      else if (e.key === "ArrowRight" || e.key === "Enter") next();
      else if (e.key === "ArrowLeft") back();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active, next, back, finish]);

  if (!active || !step) return null;

  const isFirst = idx === 0;
  const isLast = idx === steps.length - 1;
  const centered = !rect;

  // Tooltip position: below the spotlight when it fits, else
  // above; horizontally clamped to the viewport. Centered steps
  // (welcome/finish) use a centered card instead.
  const cardW = 320;
  let cardStyle: React.CSSProperties;
  if (centered) {
    cardStyle = {
      position: "fixed",
      left: "50%",
      top: "50%",
      transform: "translate(-50%, -50%)",
      width: cardW,
      maxWidth: "calc(100vw - 2rem)",
    };
  } else {
    const below = rect.top + rect.height + 14 + 190 < window.innerHeight;
    const top = below ? rect.top + rect.height + 14 : rect.top - 14;
    const left = Math.min(
      Math.max(12, rect.left + rect.width / 2 - cardW / 2),
      window.innerWidth - cardW - 12,
    );
    cardStyle = {
      position: "fixed",
      left,
      top,
      width: cardW,
      maxWidth: "calc(100vw - 2rem)",
      transform: below ? undefined : "translateY(-100%)",
    };
  }

  return (
    <div className="fixed inset-0 z-[70]" role="dialog" aria-modal="true" aria-label={t(step.titleKey)}>
      {centered ? (
        <div className="absolute inset-0 bg-black/60 backdrop-blur-[1px]" />
      ) : (
        <div
          className="pointer-events-none fixed rounded-xl transition-all duration-300 ease-out"
          style={{
            top: rect.top - 6,
            left: rect.left - 6,
            width: rect.width + 12,
            height: rect.height + 12,
            boxShadow: "0 0 0 9999px rgba(2, 6, 23, 0.62)",
          }}
        >
          <div className="hm-tutorial-ring absolute inset-0 rounded-xl border-2 border-primary" />
        </div>
      )}

      <div
        ref={cardRef}
        key={idx}
        style={cardStyle}
        className="animate-in fade-in slide-in-from-bottom-2 z-[71] rounded-xl border bg-card p-5 shadow-2xl duration-200"
      >
        <div className="mb-2 flex items-center gap-2">
          <Logo className="h-4 w-auto text-primary" />
          <span className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
            {t("tutorial.badge")}
          </span>
          <span className="ml-auto text-[11px] text-muted-foreground">
            {idx + 1} / {steps.length}
          </span>
        </div>
        <h3 className="text-base font-bold">{t(step.titleKey)}</h3>
        <p className="mt-1.5 text-sm leading-relaxed text-muted-foreground">{t(step.textKey)}</p>
        <div className="mt-4 flex items-center gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={finish}><X />
            {t("tutorial.skip")}
          </Button>
          <div className="ml-auto flex gap-2">
            {!isFirst ? (
              <Button type="button" variant="outline" size="sm" onClick={back}><ChevronLeft />
                {t("tutorial.back")}
              </Button>
            ) : null}
            <Button type="button" size="sm" onClick={next}>
              {isLast ? <Check /> : <ChevronRight />}
              {isLast ? t("tutorial.finish") : t("tutorial.next")}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
