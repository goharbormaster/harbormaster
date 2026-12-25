import {
  Activity,
  Anchor,
  ArrowRight,
  BellRing,
  BookOpen,
  ChevronRight,
  Cloud,
  Download,
  FileCode2,
  Fingerprint,
  GitBranch,
  Globe2,
  KeyRound,
  Languages,
  Layers,
  Lock,
  Network,
  Package,
  Palette,
  Plug,
  RefreshCw,
  Rocket,
  Search,
  Server,
  Settings,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Terminal,
  Trash2,
  TrendingUp,
  User,
  Wrench,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { K8sWheel, Logo } from "@/components/Logo";
import { useT } from "@/i18n";
import { usePermission, PERMS } from "@/lib/perms";
import pkg from "../../../package.json";

// Release codename per major line (see RELEASES.md); the version
// itself comes from package.json, one of the three synced release
// version locations bumped at every release cut.
const MAJOR_CODENAMES: Record<number, string> = {
  1: "Maiden Voyage",
};

const major = Number.parseInt(pkg.version.split(".")[0] ?? "", 10);
const versionCodename = MAJOR_CODENAMES[major];
const versionLabel = `v${pkg.version}${versionCodename ? ` · ${versionCodename}` : ""}`;

const FLOW = [
  { icon: User, labelKey: "common.operator.2", descKey: "about.flow.operator.desc" },
  { icon: Anchor, labelKey: "common.drydock.plugin", descKey: "about.flow.drydock.desc" },
  { icon: Cloud, labelKey: "common.vms.infrastructure", descKey: "about.flow.infra.desc" },
  { icon: null, labelKey: "common.kubernetes.cluster", descKey: "about.flow.kubernetes.desc" },
  { icon: Package, labelKey: "common.apps", descKey: "about.flow.apps.desc" },
] as const;

const FEATURES = [
  {
    icon: Plug,
    titleKey: "common.drydocks.external.clusters",
    body: (
      <>
        Uses <code>go-plugin</code> binaries (
        <strong>drydocks</strong>) — 10 bundled for VMware, Proxmox, Hetzner, vSphere, EC2,
        OpenStack, Incus/libvirt, and Docker, community-extensible — to manage VMs
        anywhere, or imports any existing cluster via <code>kubeconfig</code>.
      </>
    ),
  },
  {
    icon: Wrench,
    titleKey: "common.cluster.bootstrapping",
    body: (
      <>
        Installs Kubernetes on Debian/Ubuntu, RHEL/Rocky/Fedora, and SUSE hosts with selectable
        versions, <strong>kube-vip</strong> HA endpoints, CNI plugins (<strong>Flannel</strong>,{" "}
        <strong>Calico</strong>, <strong>Cilium</strong>, <strong>Antrea</strong>,{" "}
        <strong>Kube-router</strong>, or custom manifests), container runtimes (
        <strong>containerd</strong> built-in, <strong>CRI-O</strong>,{" "}
        <strong>Docker via cri-dockerd</strong>), and storage drivers (
        <strong>CSI</strong> from the catalog: Longhorn, Rook-Ceph, OpenEBS, NFS/SMB,
        TopoLVM, Democratic-CSI, CDI).
      </>
    ),
  },
  {
    icon: Search,
    titleKey: "common.cluster.inspector.app.catalog",
    body: (
      <>
        Includes CPU/RAM usage charts, node cordon/drain/delete actions, CRD browsing, live YAML
        editing, container log streaming, and <code>.tgz</code> / <code>app.yaml</code> app packages.
      </>
    ),
  },
  {
    icon: Package,
    titleKey: "common.app.catalog.dependencies",
    body: "64 built-in apps plus your own: Helm charts, Kustomize bundles and plain manifests with dependency auto-install — hard requirements (including any-of alternatives) are installed first, manifest apps are tracked by label and uninstallable from the UI, and a structure preview shows what an install will create.",
  },
  {
    icon: Layers,
    titleKey: "bundles.title",
    body: "Curated, ordered app sets with alternatives (a|b), inheritance via extends, and a resolved install order. Browse builtin/uploaded/repository bundles, preview their structure graph, or install a whole bundle in one server-side job from the cluster Apps tab.",
  },
  {
    icon: Layers,
    titleKey: "about.feature.blueprints",
    body: "Save a complete cluster specification as a blueprint and start new clusters from it: form-driven editing with a live YAML spec, built-in starter blueprints, and a review-first create flow.",
  },
  {
    icon: TrendingUp,
    titleKey: "about.feature.autoscaler",
    body: "Placeholder-Pod demand, node pressure and sustained load scale drydock VM workers automatically (min/max bounds, cooldown); bare-metal hosts are manual inventory only.",
  },
  {
    icon: ShieldCheck,
    titleKey: "about.feature.updates",
    body: "In-place kubeadm Kubernetes upgrades guarded by Pluto deprecation scans, per-app updates, and Trivy CVE vulnerability scans with optional auto-scan intervals.",
  },
  {
    icon: Fingerprint,
    titleKey: "about.feature.oidc",
    body: "Brokered OIDC exec credentials for imported clusters, apiserver OIDC at provision time, HarborMaster webhook token authentication, and an optional bundled Dex (LDAP) via Helm.",
  },
  {
    icon: Globe2,
    titleKey: "about.feature.domains",
    body: "Group clusters by domain with per-domain inspection (clusters, apps, users), and sync external git/local app repositories into the catalog as read-only Remote apps.",
  },
  {
    icon: Network,
    titleKey: "networks.title",
    body: "Underlay address pools with live usage, authoritative DNS zones (forward and PTR) with generated and manual records, an embedded DNS server, an ExternalDNS webhook, per-cluster DNS settings, and an ingress relay for home labs.",
  },
  {
    icon: Lock,
    titleKey: "common.auth.rbac",
    body: "Local password, LDAP/LDAPS directory and external OIDC sign-in, with group-based permissions (admin/operator/user presets or custom) enforced per route — and mirrored in the UI's navigation and buttons.",
  },
  {
    icon: SlidersHorizontal,
    titleKey: "common.settings.plugins.themes",
    body: "Persisted settings with live apply, per-drydock operator settings rendered from plugin schemas, and pluggable frontend themes (passwords and tokens stay env-only).",
  },
  {
    icon: BellRing,
    titleKey: "settings.barrelmen",
    body: "Alerting plugins (log, Telegram, email, webhook) with routing rules, message templates, and independent global/domain/cluster scopes for jobs, scans, autoscaler, and lifecycle events.",
  },
  {
    icon: KeyRound,
    titleKey: "quartermaster.title",
    body: "Encrypted credential vault for SSH passwords and private keys: write-only over the API, referenced by name from SSH forms, and decrypted only at operation time.",
  },
  {
    icon: Activity,
    titleKey: "monitoring.title",
    body: "Fleet, domain, and cluster dashboards with capacity trends backed by stored metric history (up to 90 days, shared across HA replicas), job history with JSON/CSV audit export, and an authenticated Prometheus exporter at GET /metrics.",
  },
  {
    icon: Trash2,
    titleKey: "bilge.title",
    body: "Per-cluster garbage collector for completed/failed/evicted pods, finished jobs, orphans, unused CRDs/PVCs/PVs and empty namespaces: UID-matched deletion, per-type Safe/Dangerous rules, a protection window, and optional automatic cleanup of Safe items only.",
  },
  {
    icon: Terminal,
    titleKey: "docs.as-code.title",
    body: "Fleet specs as code: export live state redacted to harbor.yaml, plan drift in CI (exit 2 on changes), and apply reviewed changes from pull requests.",
  },
] as const;

// Documentation table of contents (mirrors docs/README.md); entries
// render as icon tiles and open the in-app Documentation view at
// that document.
const DOCS = [
  { icon: Download, labelKey: "common.installation", path: "INSTALL.md" },
  { icon: Terminal, labelKey: "docs.cli.title", path: "docs/cli.md" },
  { icon: Settings, labelKey: "settings.configuration", path: "docs/settings.md" },
  { icon: ShieldCheck, labelKey: "common.auth.rbac", path: "docs/security.md" },
  { icon: Fingerprint, labelKey: "docs.auth.guide", path: "docs/auth.md" },
  { icon: Layers, labelKey: "docs.architecture", path: "docs/architecture.md" },
  { icon: Anchor, labelKey: "common.drydocks", path: "docs/drydocks.md" },
  { icon: BellRing, labelKey: "barrelmen.title", path: "docs/barrelmen.md" },
  { icon: Layers, labelKey: "ui.blueprints", path: "docs/blueprints.md" },
  { icon: Package, labelKey: "common.app.catalog.dependencies", path: "docs/apps-structure.md" },
  { icon: Package, labelKey: "apps.installed.applications", path: "docs/apps-operations.md" },
  { icon: Layers, labelKey: "bundles.title", path: "docs/bundles.md" },
  { icon: GitBranch, labelKey: "docs.app.repositories", path: "docs/app-repositories.md" },
  { icon: RefreshCw, labelKey: "update.update", path: "docs/updates.md" },
  { icon: ShieldAlert, labelKey: "vuln.image.vulnerabilities", path: "docs/vulnerabilities.md" },
  { icon: TrendingUp, labelKey: "about.feature.autoscaler", path: "docs/node-autoscaling.md" },
  { icon: Globe2, labelKey: "domains.title", path: "docs/domains.md" },
  { icon: Network, labelKey: "networks.title", path: "docs/networks.md" },
  { icon: Server, labelKey: "networks.tab.dns", path: "docs/dns-server.md" },
  { icon: KeyRound, labelKey: "about.feature.oidc", path: "docs/oidc-clusters.md" },
  { icon: KeyRound, labelKey: "quartermaster.title", path: "docs/quartermaster.md" },
  { icon: Palette, labelKey: "docs.themes", path: "docs/themes.md" },
  { icon: Languages, labelKey: "docs.translations", path: "docs/translations.md" },
  { icon: FileCode2, labelKey: "docs.as-code.title", path: "docs/as-code.md" },
  { icon: Server, labelKey: "docs.ha.title", path: "docs/ha.md" },
  { icon: Activity, labelKey: "monitoring.title", path: "docs/monitoring.md" },
  { icon: Trash2, labelKey: "bilge.title", path: "docs/bilge.md" },
] as const;

/**
 * About view: hero with brand + version, how-it-works flow, feature
 * cards, stack, real CLI examples, and documentation entry points
 * into the repository docs (paths shown for self-hosted installs).
 */
export function AboutView({
  onNavigate,
  onOpenDoc,
}: {
  onNavigate: (view: string) => void;
  onOpenDoc: (path: string) => void;
}) {
  const { t } = useT();
  const canCreate = usePermission(PERMS.clustersCreate);
  const canApps = usePermission(PERMS.appsRead);
  const canQuartermaster = usePermission(PERMS.quartermasterRead);
  const canSettings = usePermission(PERMS.settingsRead);
  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <Card className="mb-5 text-center">
        <CardContent className="flex flex-col items-center px-7 pt-9 pb-7">
          <span className="mb-3.5 flex h-[72px] items-center justify-center rounded-[18px] bg-[var(--surface-dark)] px-5">
            <Logo className="h-10 w-24" />
          </span>
          <div className="flex flex-wrap items-center justify-center gap-3">
            <h1 className="text-2xl font-semibold">{t("common.about.harbormaster")}</h1>
            <span className="rounded-full border border-[color-mix(in_oklch,var(--success)_45%,transparent)] bg-[color-mix(in_oklch,var(--success)_16%,transparent)] px-2.5 py-0.5 text-xs font-semibold text-[var(--success)]">
              {versionLabel}
            </span>
          </div>
          <div className="mt-1 text-muted-foreground">
            {t("common.self.hosted.kubernetes.cluster.manager")}
          </div>
          <p className="mt-4 mb-5 max-w-[760px] leading-relaxed text-muted-foreground">
            <strong className="text-foreground">HarborMaster</strong> provisions, imports, and manages
            Kubernetes fleets anywhere — on local hypervisors, cloud providers, bare metal, and
            existing infrastructure — through pluggable drydock plugins written by the community
            (10 bundled drydocks from VMware and Proxmox to EC2 and Docker). Written in Go with an
            RPC plugin system and a React web UI, it handles VM lifecycle, cluster bootstrapping,
            app installation, updates, vulnerability scanning, node autoscaling, barrelman
            alerting, encrypted credentials (Quartermaster), monitoring, cluster blueprints,
            and live cluster inspection from one place — a flexible platform that adapts to your stack through its
            drydock and barrelman plugins, on Linux, macOS, and Windows.
          </p>
          <div className="flex flex-wrap justify-center gap-2.5">
            {canCreate ? (
              <Button onClick={() => onNavigate("cluster")}>
                <Rocket className="mr-1 h-4 w-4" />
                {t("common.create.cluster")}
              </Button>
            ) : null}
            {canApps ? (
              <Button variant="outline" onClick={() => onNavigate("apps")}>
                <Package className="mr-1 h-4 w-4" />
                {t("common.browse.apps")}
              </Button>
            ) : null}
            {canQuartermaster ? (
              <Button variant="outline" onClick={() => onNavigate("quartermaster")}>
                <KeyRound className="mr-1 h-4 w-4" />
                {t("quartermaster.title")}
              </Button>
            ) : null}
            {canSettings ? (
              <Button variant="outline" onClick={() => onNavigate("settings")}>
                <Settings className="mr-1 h-4 w-4" />
                {t("common.settings")}
              </Button>
            ) : null}
          </div>
        </CardContent>
      </Card>

      <Card className="mb-5">
        <CardHeader>
          <CardTitle>{t("common.how.it.works")}</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="hm-stagger flex flex-wrap items-stretch justify-center gap-2.5">
            {FLOW.map((step, i) => {
              const highlighted = step.icon === null;
              return (
                <div
                  key={step.labelKey}
                  className="flex flex-1 basis-[160px] items-center gap-2.5"
                >
                  <div
                    className={`relative flex-1 rounded-xl border px-3 py-4 text-center transition-transform duration-200 hover:-translate-y-0.5 ${
                      highlighted
                        ? "border-[color-mix(in_oklch,var(--primary)_45%,transparent)] bg-[color-mix(in_oklch,var(--primary)_8%,transparent)]"
                        : "bg-[color-mix(in_oklch,var(--foreground)_3%,transparent)] hover:border-[color-mix(in_oklch,var(--primary)_45%,transparent)]"
                    }`}
                  >
                    <span className="absolute top-2 left-2.5 font-mono text-[10px] font-semibold tracking-wider text-muted-foreground">
                      {String(i + 1).padStart(2, "0")}
                    </span>
                    <span
                      className={`mx-auto mb-2 flex h-11 w-11 items-center justify-center rounded-full ${
                        highlighted
                          ? "bg-[color-mix(in_oklch,var(--primary)_16%,transparent)]"
                          : "bg-[color-mix(in_oklch,var(--primary)_12%,transparent)] text-primary"
                      }`}
                    >
                      {step.icon ? (
                        <step.icon className="h-5 w-5" />
                      ) : (
                        <K8sWheel className="h-6 w-6" />
                      )}
                    </span>
                    <div className="text-sm font-bold">{t(step.labelKey)}</div>
                    <div className="mt-0.5 text-xs leading-snug text-muted-foreground">
                      {t(step.descKey)}
                    </div>
                  </div>
                  {i < FLOW.length - 1 ? (
                    <span className="hidden h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[color-mix(in_oklch,var(--primary)_14%,transparent)] text-primary md:flex">
                      <ArrowRight className="h-3.5 w-3.5" />
                    </span>
                  ) : null}
                </div>
              );
            })}
          </div>
        </CardContent>
      </Card>

      <div className="hm-stagger mb-5 grid gap-3 md:grid-cols-3">
        {FEATURES.map((f) => (
          <div key={f.titleKey} className="rounded-lg border bg-card p-3">
            <div className="mb-1.5 flex items-center gap-1.5 text-sm font-semibold text-foreground">
              <f.icon className="h-4 w-4 shrink-0 text-primary" />
              {t(f.titleKey)}
            </div>
            <p className="text-sm leading-relaxed text-muted-foreground">{f.body}</p>
          </div>
        ))}
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-1.5">
            <BookOpen className="h-4 w-4" />
            {t("about.documentation")}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            {DOCS.map((d) => (
              <button
                key={d.path}
                type="button"
                onClick={() => onOpenDoc(d.path)}
                className="group flex items-center gap-2.5 rounded-lg border bg-card px-3 py-2.5 text-left text-sm text-foreground transition-colors hover:border-[color-mix(in_oklch,var(--primary)_55%,transparent)] hover:bg-[color-mix(in_oklch,var(--foreground)_6%,transparent)]"
              >
                {/* Foreground-derived chip colors: --muted doubles as
                    a text color in the legacy palettes, so it cannot
                    back the icon (bg and stroke would collide). */}
                <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-[color-mix(in_oklch,var(--foreground)_9%,transparent)] text-[color-mix(in_oklch,var(--foreground)_62%,transparent)] transition-colors group-hover:text-primary">
                  <d.icon className="h-4 w-4" />
                </span>
                <span className="flex-1">{t(d.labelKey)}</span>
                <ChevronRight className="h-4 w-4 shrink-0 text-[color-mix(in_oklch,var(--foreground)_55%,transparent)] opacity-0 transition-opacity group-hover:opacity-100" />
              </button>
            ))}
          </div>
        </CardContent>
      </Card>
    </main>
  );
}
