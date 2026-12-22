import { useEffect, useState } from "react";
import {
  Activity,
  Anchor,
  BellRing,
  BookOpen,
  Boxes,
  Check,
  ChevronDown,
  Globe2,
  Info,
  KeyRound,
  ListChecks,
  LogOut,
  Moon,
  Network,
  Package,
  Plug,
  Server,
  Settings,
  Star,
  Sun,
  UserRound,
  type LucideIcon,
} from "lucide-react";
import { toast } from "sonner";
import { K8sWheel, Logo } from "@/components/Logo";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useAuth } from "@/auth/AuthProvider";
import { LoginPage } from "@/auth/LoginPage";
import { ClusterList } from "@/features/clusters/ClusterList";
import { BlueprintsView } from "@/features/blueprints/BlueprintsView";
import { JobsView } from "@/features/jobs/JobsView";
import { MonitoringView } from "@/features/monitoring/MonitoringView";
import { DrydocksView } from "@/features/drydocks/DrydocksView";
import { BarrelmenView } from "@/features/barrelmen/BarrelmenView";
import { AboutView } from "@/features/about/AboutView";
import { AppsCatalogView } from "@/features/apps/AppsCatalogView";
import { SettingsView } from "@/features/settings/SettingsView";
import { QuartermasterView } from "@/features/quartermaster/QuartermasterView";
import { DomainsView } from "@/features/domains/DomainsView";
import { NetworksView } from "@/features/networks/NetworksView";
import { DocsView } from "@/features/docs/DocsView";
import { ConsoleDrawer } from "@/features/console/ConsoleDrawer";
import { Tutorial } from "@/features/tutorial/Tutorial";
import { ClusterDetail } from "@/features/cluster-detail/ClusterDetail";
import { UserSettingsDialog } from "@/features/settings/UserSettingsDialog";
import { ProfileDialog } from "@/features/settings/ProfileDialog";
import { Avatar } from "@/components/Avatar";
import { useT } from "@/i18n";
import { useTheme } from "@/theme/ThemeProvider";
import { hasPermission, PERMS } from "@/lib/perms";
import type { ClusterBlueprint } from "@/lib/blueprints";
import { cn } from "@/lib/utils";

// Mirrors the legacy MENU_ITEMS (frontend/js/views.js): same view
// ids and the same i18n keys for labels. `perm` gates both the
// header pill and direct URL access to the view (backend routes
// enforce the same permissions; this is visibility only).
interface NavEntry {
  view: string;
  key: string;
  perm?: string;
  icon?: LucideIcon;
  children?: NavEntry[];
}

const NAV: NavEntry[] = [
  {
    view: "cluster",
    key: "ui.cluster.management",
    perm: PERMS.clustersRead,
    icon: Server,
    children: [
      { view: "cluster", key: "ui.cluster.list", perm: PERMS.clustersRead, icon: Server },
      { view: "blueprints", key: "ui.blueprints", perm: PERMS.blueprintsRead, icon: Boxes },
      { view: "domains", key: "domains.title", perm: PERMS.domainsRead, icon: Globe2 },
      { view: "networks", key: "networks.title", perm: PERMS.networksRead, icon: Network },
    ],
  },
  {
    view: "drydocks",
    key: "common.plugins",
    icon: Plug,
    children: [
      { view: "drydocks", key: "common.drydocks", perm: PERMS.drydocksRead, icon: Anchor },
      { view: "barrelmen", key: "barrelmen.title", perm: PERMS.barrelmenRead, icon: BellRing },
    ],
  },
  { view: "apps", key: "common.apps", perm: PERMS.appsRead, icon: Package },
  { view: "jobs", key: "jobs.jobs", perm: PERMS.jobsRead, icon: ListChecks },
  { view: "monitoring", key: "monitoring.title", perm: PERMS.clustersRead, icon: Activity },
  { view: "quartermaster", key: "quartermaster.title", perm: PERMS.quartermasterRead, icon: KeyRound },
  { view: "settings", key: "settings.settings", perm: PERMS.settingsRead, icon: Settings },
  { view: "docs", key: "about.documentation", icon: BookOpen },
  { view: "about", key: "common.about", icon: Info },
];

const VIEW_IDS = new Set(
  NAV.flatMap((n) => [n.view, ...(n.children ?? []).map((c) => c.view)]),
);

/** Permission required to open each top-level view (about is public). */
const VIEW_PERMS: Record<string, string> = {
  "cluster-detail": PERMS.clustersRead,
  cluster: PERMS.clustersRead,
  blueprints: PERMS.blueprintsRead,
  domains: PERMS.domainsRead,
  networks: PERMS.networksRead,
  drydocks: PERMS.drydocksRead,
  barrelmen: PERMS.barrelmenRead,
  apps: PERMS.appsRead,
  jobs: PERMS.jobsRead,
  monitoring: PERMS.clustersRead,
  quartermaster: PERMS.quartermasterRead,
  settings: PERMS.settingsRead,
};

function currentView(): string {
  const params = new URLSearchParams(window.location.search);
  const fromUrl = params.get("view");
  if (fromUrl && VIEW_IDS.has(fromUrl)) return fromUrl;
  // Honor the legacy per-user default view (hm_default_view).
  const stored = localStorage.getItem("hm_default_view");
  if (stored && VIEW_IDS.has(stored)) return stored;
  return "cluster";
}

function navigate(view: string, params?: Record<string, string>) {
  const url = new URL(window.location.href);
  // A nav action starts the target view fresh: drop the previous view's
  // state (zone=, tab=, doc=, name=) so e.g. Networks does not reopen the
  // DNS zone visited before. Explicit params are re-applied below.
  url.pathname = "/";
  url.search = "";
  url.searchParams.set("view", view);
  for (const [key, value] of Object.entries(params ?? {})) {
    url.searchParams.set(key, value);
  }
  window.history.pushState(null, "", url);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

function navigateToDoc(path: string) {
  const url = new URL(window.location.href);
  url.pathname = "/";
  url.searchParams.delete("name");
  url.searchParams.set("view", "docs");
  url.searchParams.set("doc", path);
  window.history.pushState(null, "", url);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

function goHome() {
  window.history.pushState(null, "", "/");
  window.dispatchEvent(new PopStateEvent("popstate"));
}

/**
 * Header theme toggle: flips dark/light within the current family
 * (legacy parity). Picking a different family lives in the user
 * settings dialog.
 */
function ThemeToggle() {
  const { t } = useT();
  const theme = useTheme();
  return (
    <Button
      variant="ghost"
      size="icon"
      data-tutorial="theme-toggle"
      aria-label={t("ui.theme.family")}
      title={t("ui.theme.family")}
      onClick={theme.toggleMode}
    >
      {theme.mode === "dark" ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />}
    </Button>
  );
}

function LanguageMenu() {
  const { t, lang, setLang, languages } = useT();
  // Packs are discovered from the server (per-folder lang.json);
  // new community languages appear here automatically.
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button variant="ghost" size="sm" aria-label={t("ui.language")}>
            {lang.toUpperCase()}
            <ChevronDown className="h-3 w-3" />
          </Button>
        }
      />
      <DropdownMenuContent align="end">
        <DropdownMenuGroup>
          <DropdownMenuLabel>{t("ui.language")}</DropdownMenuLabel>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        {languages.map((opt) => (
          <DropdownMenuItem key={opt.code} onClick={() => setLang(opt.code)}>
            <span className="flex w-full items-center justify-between">
              <span>{opt.label}</span>
              {lang === opt.code ? <Check className="h-4 w-4" /> : null}
            </span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * Header user-icon menu: Profile (read-only summary), Settings
 * (user settings dialog), Log out (authenticated only) — mirroring
 * the legacy profile dropdown.
 */
function UserMenu({
  onOpenProfile,
  onOpenSettings,
}: {
  onOpenProfile: () => void;
  onOpenSettings: () => void;
}) {
  const { t } = useT();
  const { me, logout } = useAuth();
  const display = me?.displayName || me?.username || "";
  const authenticated = !!me?.username;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="ghost"
            size="icon"
            data-tutorial="profile-menu"
            aria-label={display ? `Profile menu for ${display}` : t("ui.profile")}
            title={display || t("ui.profile")}
          >
            <Avatar me={me} className="h-6 w-6 text-[11px]" />
          </Button>
        }
      />
      <DropdownMenuContent align="end">
        <DropdownMenuGroup>
          <DropdownMenuLabel>{display || t("ui.profile")}</DropdownMenuLabel>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={onOpenProfile}>
          <UserRound className="h-4 w-4" />
          {t("ui.profile")}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onOpenSettings}>
          <Settings className="h-4 w-4" />
          {t("ui.user.settings")}
        </DropdownMenuItem>
        {authenticated ? (
          <DropdownMenuItem onClick={() => void logout()}>
            <LogOut className="h-4 w-4" />
            {t("ui.logout")}
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// Neon Sunset only (undocumented): during Konami party mode a
// six-star wanted level pops into the top-right HUD, GTA-style.
// Visibility is CSS-gated on neonsunset + hm-konami-party.
function WantedStars() {
  return (
    <div className="hm-wanted-stars" aria-hidden="true">
      {[0, 1, 2, 3, 4, 5].map((i) => (
        <Star
          key={i}
          className="h-5 w-5 fill-amber-300 text-amber-300 drop-shadow-[0_0_6px_rgba(255,159,28,0.8)]"
        />
      ))}
    </div>
  );
}

function Header() {
  const { t } = useT();
  const { me } = useAuth();
  // Hide nav entries the signed-in user cannot use (auth-disabled
  // dev mode shows everything via hasPermission).
  const visibleNav = NAV.filter((item) =>
    item.children
      ? item.children.some((child) => !child.perm || hasPermission(me, child.perm))
      : !item.perm || hasPermission(me, item.perm),
  );
  const [profileOpen, setProfileOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const view = currentView();
  return (
    <header className="border-b">
      <div className="mx-auto flex h-14 max-w-[1600px] items-center gap-4 px-4">
        <button
          type="button"
          onClick={goHome}
          aria-label="HarborMaster — home"
          title="Home"
          className="flex items-center gap-2 font-semibold"
        >
          <Logo className="h-6 w-14" />
        </button>
        <nav className="hidden items-center gap-1 md:flex">
          {visibleNav.map((item) => {
            const children = (item.children ?? []).filter(
              (child) => !child.perm || hasPermission(me, child.perm),
            );
            const active = view === item.view || children.some((child) => child.view === view);
            if (children.length > 0) {
              return (
                <DropdownMenu key={item.view}>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        variant="ghost"
                        size="sm"
                        data-tutorial={`nav-${item.view}`}
                        className={cn("gap-1.5", active && "bg-accent text-accent-foreground")}
                      >
                        {item.icon ? <item.icon className="h-4 w-4 shrink-0" /> : null}
                        {t(item.key)}
                        <ChevronDown className="h-3 w-3" />
                      </Button>
                    }
                  />
                  <DropdownMenuContent align="start">
                    {children.map((child) => (
                      <DropdownMenuItem
                        key={child.view}
                        data-tutorial={`nav-${child.view}`}
                        onClick={() => navigate(child.view)}
                      >
                        {child.icon ? <child.icon className="h-4 w-4" /> : null}
                        {t(child.key)}
                        {view === child.view ? <Check className="ml-auto h-4 w-4" /> : null}
                      </DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              );
            }
            return (
              <Button
                key={item.view}
                variant="ghost"
                size="sm"
                data-tutorial={`nav-${item.view}`}
                className={cn("gap-1.5", view === item.view && "bg-accent text-accent-foreground")}
                onClick={() => navigate(item.view)}
              >
                {item.icon ? <item.icon className="h-4 w-4 shrink-0" /> : null}
                {t(item.key)}
              </Button>
            );
          })}
        </nav>
        <div className="ml-auto flex items-center gap-1">
          <WantedStars />
          <LanguageMenu />
          <ThemeToggle />
          <UserMenu
            onOpenProfile={() => setProfileOpen(true)}
            onOpenSettings={() => setSettingsOpen(true)}
          />
        </div>
      </div>
      <ProfileDialog open={profileOpen} onClose={() => setProfileOpen(false)} />
      <UserSettingsDialog open={settingsOpen} onClose={() => setSettingsOpen(false)} />
    </header>
  );
}

function LostAtSea() {
  return (
    <main className="mx-auto flex max-w-[1600px] justify-center px-4 py-16">
      <div className="flex flex-col items-center text-center">
        <K8sWheel className="h-20 w-20" />
        <h1 className="mt-4 text-xl font-semibold">Lost at sea</h1>
        <p className="mt-1 text-sm text-muted-foreground">You&rsquo;ve sailed off the chart.</p>
        <Button className="mt-5" onClick={goHome}>
          Back to harbor
        </Button>
      </div>
    </main>
  );
}

function AccessDenied() {
  const { t } = useT();
  return (
    <main className="mx-auto flex max-w-[1600px] justify-center px-4 py-10">
      <Card className="w-full max-w-xl">
        <CardHeader>
          <CardTitle>{t("common.no.permission.title")}</CardTitle>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          <p>{t("common.no.permission")}</p>
        </CardContent>
      </Card>
    </main>
  );
}

export default function App() {
  const { loading, needsLogin, me } = useAuth();
  // Blueprint chosen in the Blueprints view, handed to the cluster view so
  // the create dialog opens prefilled (review-first, never auto-deploys).
  const [blueprintPrefill, setBlueprintPrefill] = useState<ClusterBlueprint | null>(null);
  // Re-render on history navigation (nav buttons pushState +
  // dispatch popstate; without this the URL changed silently).
  const [, setRouteTick] = useState(0);
  useEffect(() => {
    const onPop = () => setRouteTick((n) => n + 1);
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  // Konami code (↑↑↓↓←→←→BA): party mode — every wheel spins.
  useEffect(() => {
    const SEQ = [
      "ArrowUp", "ArrowUp", "ArrowDown", "ArrowDown",
      "ArrowLeft", "ArrowRight", "ArrowLeft", "ArrowRight", "b", "a",
    ];
    let idx = 0;
    let timer: number | undefined;
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable)
      ) {
        return;
      }
      const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
      idx = key === SEQ[idx] ? idx + 1 : key === SEQ[0] ? 1 : 0;
      if (idx === SEQ.length) {
        idx = 0;
        document.documentElement.classList.add("hm-konami-party");
        window.clearTimeout(timer);
        timer = window.setTimeout(
          () => document.documentElement.classList.remove("hm-konami-party"),
          4000,
        );
        const activeTheme = document.documentElement.getAttribute("data-theme") ?? "";
        toast.success(
          activeTheme.startsWith("phosphor-")
            ? "The grid provides."
            : activeTheme.startsWith("neongrid-")
              ? "OVERDRIVE"
              : activeTheme.startsWith("neonsunset-")
                ? "Six stars — worth it."
                : "Maiden Voyage mode",
        );
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.clearTimeout(timer);
      document.documentElement.classList.remove("hm-konami-party");
    };
  }, []);

  if (loading) return null;
  if (needsLogin) return <LoginPage />;

  const isClusterPage = window.location.pathname.endsWith("/cluster");
  // An explicit ?view= wins over the /cluster pathname (e.g. after
  // in-app navigation or a hand-edited URL).
  const urlParams = new URLSearchParams(window.location.search);
  const hasViewParam = urlParams.has("view");
  // Unknown explicit view or unknown path: you're off the chart.
  const viewParam = urlParams.get("view");
  const path = window.location.pathname;
  const knownPath =
    path === "/" ||
    path.endsWith("/cluster") ||
    path.endsWith("/login") ||
    path.endsWith("/v2") ||
    path.endsWith("/v2/");
  const lost =
    !knownPath ||
    (viewParam !== null &&
      viewParam !== "" &&
      viewParam !== "cluster-detail" &&
      !VIEW_IDS.has(viewParam));
  const view = isClusterPage && !hasViewParam ? "cluster-detail" : currentView();
  const viewPerm = VIEW_PERMS[view];
  const denied = !!viewPerm && !hasPermission(me, viewPerm);
  // Per-user console visibility: local/managed users carry a
  // server-stored preference (me.showConsole); IdP/token/dev
  // identities fall back to the browser-local hm_show_console pref.
  // Unchecked = the console drawer (and its handle) is not rendered
  // for this user at all. The exec endpoint stays RBAC-gated.
  const showConsole =
    me?.provider === "local" || me?.provider === "managed"
      ? me.showConsole !== false
      : typeof localStorage === "undefined" || localStorage.getItem("hm_show_console") !== "0";

  return (
    <div className="min-h-screen">
      <Header />
      <div key={view} className="hm-view-enter">
      {lost ? (
        <LostAtSea />
      ) : denied ? (
        <AccessDenied />
      ) : view === "cluster-detail" ? (
        <ClusterDetail />
      ) : view === "cluster" ? (
        <ClusterList
          blueprintPrefill={blueprintPrefill}
          onBlueprintConsumed={() => setBlueprintPrefill(null)}
        />
      ) : view === "blueprints" ? (
        <BlueprintsView
          onUse={(bp) => {
            setBlueprintPrefill(bp);
            navigate("cluster");
          }}
        />
      ) : view === "jobs" ? (
        <JobsView />
      ) : view === "monitoring" ? (
        <MonitoringView />
      ) : view === "drydocks" ? (
        <DrydocksView />
      ) : view === "barrelmen" ? (
        <BarrelmenView />
      ) : view === "docs" ? (
        <DocsView />
      ) : view === "about" ? (
        <AboutView onNavigate={navigate} onOpenDoc={navigateToDoc} />
      ) : view === "apps" ? (
        <AppsCatalogView />
      ) : view === "quartermaster" ? (
        <QuartermasterView />
      ) : view === "settings" ? (
        <SettingsView onNavigate={navigate} />
      ) : view === "domains" ? (
        <DomainsView onNavigate={navigate} />
      ) : view === "networks" ? (
        <NetworksView />
      ) : (
        <LostAtSea />
      )}
      </div>
      {showConsole ? <ConsoleDrawer /> : null}
      <Tutorial />
    </div>
  );
}
