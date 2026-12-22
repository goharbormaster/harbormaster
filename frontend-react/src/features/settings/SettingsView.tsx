import { useEffect, useRef, useState } from "react";
import { ChevronDown, Plus, X } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { NumberInput } from "@/components/ui/number-input";
import { useAuth } from "@/auth/AuthProvider";
import { Field } from "@/components/Field";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import type { CatalogApp } from "@/lib/apps";
import {
  DEFAULT_NODE_AUTOSCALER,
  type DrydockInfo,
  type NodeAutoscalerSpec,
} from "@/lib/deploy";
import { NodeAutoscalerFields } from "@/features/clusters/NodeAutoscalerFields";
import { StringListField } from "@/features/clusters/SchemaField";
import { BarrelmanScopeEditor } from "@/features/barrelmen/BarrelmanScopeEditor";
import { useQuartermasters } from "@/features/quartermaster/QuartermasterSelect";
import { UnderlineTabs } from "@/components/UnderlineTabs";
import { PERMS, hasPermission, usePermission } from "@/lib/perms";
import { UsersPanel } from "./UsersPanel";
import { TLSSettingsCard } from "./TLSSettingsCard";
import { splitList } from "@/lib/utils";

interface SettingsShape {
  server?: { addr?: string; logLevel?: string };
  storage?: { storeDSN?: string; jobsRetentionDays?: number | null };
  sessions?: {
    ttlMinutes?: number;
    redisURL?: string;
    redisKeyPrefix?: string;
    redisPingTimeoutSeconds?: number;
  };
  auth?: {
    tokenGroup?: string;
    defaultGroup?: string;
    groupMappings?: { external?: string; local?: string }[];
  };
  oidc?: {
    issuerURL?: string;
    clientID?: string;
    clientSecret?: string;
    redirectURL?: string;
    scopes?: string[];
    groupsClaim?: string;
    prompt?: string;
    usernameClaim?: string;
    requireMappedRole?: boolean;
  };
  ldap?: {
    url?: string;
    bindDN?: string;
    bindPassword?: string;
    baseDN?: string;
    userFilter?: string;
    usernameAttr?: string;
    emailAttr?: string;
    groupAttr?: string;
    groupBaseDN?: string;
    groupFilter?: string;
    groupNameAttr?: string;
    useStartTLS?: boolean;
    insecureSkipVerify?: boolean;
    requireMappedRole?: boolean;
  };
  repositories?: {
    helmRepositories?: { name: string; url: string }[];
    imageRegistryMirror?: string;
    defaultKubeVIPImage?: string;
  };
  updates?: { checkIntervalMinutes?: number };
  pluto?: { binPath?: string; allowDownload?: boolean };
  trivy?: { binPath?: string; allowDownload?: boolean };
  appRepositories?: { name?: string; source?: string; path?: string; branch?: string }[];
  nodeAutoscaler?: {
    enabled?: boolean;
    scaleDownEnabled?: boolean;
    pendingThresholdMinutes?: number;
    cooldownMinutes?: number;
    scaleUpUtilizationPercent?: number;
    scaleDownUtilizationPercent?: number;
  };
  metrics?: { enabled?: boolean };
  networks?: {
    autoCreateZones?: boolean;
    ptrRecords?: boolean;
    dnsAddr?: string;
    externalDnsToken?: string;
  };
  barrelmen?: {
    enabled?: boolean;
    configs?: Record<string, Record<string, string>>;
    rules?: BarrelmanRuleShape[];
    reminderIntervalMinutes?: number;
  };
  plugins?: Record<string, Record<string, string>>;
  localUser?: Record<string, unknown>;
}

interface SettingsResponse {
  settings?: SettingsShape;
  pluto?: BinaryStatus;
  trivy?: BinaryStatus;
  requiresRestart?: string[];
}

interface BinaryStatus {
  available?: boolean;
  version?: string;
  source?: string;
  path?: string;
}

/** Live byte counters of a running Pluto/Trivy binary download. */
interface DownloadProgress {
  active?: boolean;
  downloaded?: number;
  total?: number;
}

interface BarrelmanRuleShape {
  name?: string;
  events?: string[];
  actions?: string[];
  minSeverity?: string;
  clusters?: string[];
  domains?: string[];
  targets?: string[];
}

interface BarrelmanInfo {
  name: string;
  os?: string;
  arch?: string;
  path?: string;
  sizeBytes?: number;
  description?: string;
  schema?: { key: string; label?: string; labels?: Record<string, string>; type?: string; required?: boolean; placeholder?: string; default?: string | number | boolean; options?: (string | { value?: string; label?: string })[] }[];
  builtin?: boolean;
}

const OIDC_PRESETS: Record<string, { issuerPlaceholder: string; scopes: string; groupsClaim: string; hint: string }> = {
  custom: {
    issuerPlaceholder: "https://idp.example.com",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: "Any OpenID Connect provider using discovery (.well-known/openid-configuration).",
  },
  keycloak: {
    issuerPlaceholder: "https://keycloak.example.com/realms/<realm>",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: "Keycloak: use a confidential client, register <scheme>://<host>/auth/callback as a Valid Redirect URI, and add a groups claim mapper (ID token and/or userinfo; disable Full group path for top-level groups).",
  },
  authentik: {
    issuerPlaceholder: "https://authentik.example.com/application/o/<app-slug>/",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: 'Authentik: create an OAuth2/OpenID application, set the redirect URI to <scheme>://<host>/auth/callback, and add a Groups property-mapping claim named "groups".',
  },
  dex: {
    issuerPlaceholder: "https://dex.example.com",
    scopes: "openid, profile, email, groups",
    groupsClaim: "groups",
    hint: "Dex: request the groups scope; static/password and connector groups arrive in the groups claim.",
  },
  zitadel: {
    issuerPlaceholder: "https://<instance>.zitadel.cloud",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: "Zitadel: use a Web application in your project and grant project roles; ensure the groups/custom claims are included in the ID token or userinfo.",
  },
  google: {
    issuerPlaceholder: "https://accounts.google.com",
    scopes: "openid, profile, email",
    groupsClaim: "",
    hint: "Google issues no groups claim in basic tokens — map groups via a custom claim or keep Google users on the default group.",
  },
};

const TABS = [
  { id: "server", labelKey: "common.server.logging" },
  { id: "auth", labelKey: "common.authentication.roles" },
  { id: "sessions", labelKey: "settings.user.sessions" },
  { id: "networks", labelKey: "networks.title" },
  { id: "oidc", labelKey: "settings.oidc.provider.sso" },
  { id: "ldap", labelKey: "settings.ldap.directory" },
  { id: "users", labelKey: "common.users.groups" },
  { id: "repositories", labelKey: "settings.repositories" },
  { id: "drydocks", labelKey: "common.drydocks" },
  { id: "apps", labelKey: "common.apps" },
  { id: "updates", labelKey: "settings.updates" },
  { id: "pluto", labelKey: "settings.pluto" },
  { id: "trivy", labelKey: "settings.trivy" },
  { id: "barrelmen", labelKey: "settings.barrelmen" },
  { id: "autoscaler", labelKey: "settings.node.autoscaler", experimental: true },
] as const;

type TabId = (typeof TABS)[number]["id"];
type TabDef = (typeof TABS)[number];

/** Experimental settings tabs always sort last (stable sort). */
function isExperimentalTab(tb: TabDef): boolean {
  return "experimental" in tb && tb.experimental === true;
}

function joinList(list: string[] | undefined): string {
  return Array.isArray(list) ? list.join(", ") : "";
}

function GroupSelect({
  value,
  onChange,
  groups,
  placeholder,
  ariaLabel,
}: {
  value: string;
  onChange: (v: string) => void;
  groups: string[];
  placeholder?: string;
  ariaLabel: string;
}) {
  return (
    <Select value={value} onValueChange={(v) => { if (v !== null) onChange(v); }}>
      <SelectTrigger className="w-full" aria-label={ariaLabel}>
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {groups.map((name) => (
          <SelectItem key={name} value={name}>
            {name}
          </SelectItem>
        ))}
        {value && !groups.includes(value) ? <SelectItem value={value}>{value}</SelectItem> : null}
      </SelectContent>
    </Select>
  );
}

function ToggleRow({
  checked,
  onCheckedChange,
  title,
  sub,
}: {
  checked: boolean;
  onCheckedChange: (v: boolean) => void;
  title: string;
  sub?: string;
}) {
  return (
    <label className="mt-3 inline-flex cursor-pointer items-start gap-2.5 text-sm">
      <Checkbox
        checked={checked}
        className="mt-0.5"
        aria-label={title}
        onCheckedChange={(v) => onCheckedChange(v === true)}
      />
      <span>
        <span className="block font-medium">{title}</span>
        {sub ? <span className="block text-xs text-muted-foreground">{sub}</span> : null}
      </span>
    </label>
  );
}

/**
 * Global Settings view (legacy js/settings/settings.js parity):
 * categorized persisted settings with live apply, read-only mode
 * for groups without settings:write, OIDC provider presets, Helm
 * repository overrides, per-plugin operator settings rendered
 * from plugin schemas, read-only drydock/app panels, Pluto/Trivy
 * binary status + download, and the Users & Groups panel.
 */
export function SettingsView({ onNavigate }: { onNavigate: (view: string) => void }) {
  const { t } = useT();
  const { me } = useAuth();
  const queryClient = useQueryClient();
  const [tab, setTab] = useState<TabId>("server");
  const [form, setForm] = useState<SettingsShape>({});
  const [helmRepos, setHelmRepos] = useState<{ name: string; url: string }[]>([{ name: "", url: "" }]);
  const [pluginValues, setPluginValues] = useState<Record<string, Record<string, string>>>({});
  const [localUser, setLocalUser] = useState<Record<string, unknown>>({});
  const [preset, setPreset] = useState("custom");
  // Raw comma-list text for group/scope fields (split only on save,
  // so spaces and commas remain typeable while editing).
  const [listTexts, setListTexts] = useState({
    scopes: "",
  });
  const [plutoStatus, setPlutoStatus] = useState<BinaryStatus | null>(null);
  const [trivyStatus, setTrivyStatus] = useState<BinaryStatus | null>(null);
  const [downloading, setDownloading] = useState<"pluto" | "trivy" | null>(null);
  // Polled while a download runs so its button can show real progress.
  const [downloadProgress, setDownloadProgress] = useState<Partial<Record<"pluto" | "trivy", DownloadProgress>>>({});

  const canWrite = hasPermission(me, PERMS.settingsWrite);
  const canReadUsers = hasPermission(me, PERMS.usersRead);
  const canWriteUsers = hasPermission(me, PERMS.usersWrite);
  const canSyncApps = hasPermission(me, PERMS.appsCatalog);

  const settingsQuery = useQuery<SettingsResponse>({
    queryKey: ["settings"],
    queryFn: () => api.get<SettingsResponse>("/api/settings"),
  });
  // Quartermaster entries can back the ExternalDNS token (qm:<id>).
  const canReadQuartermaster = hasPermission(me, PERMS.quartermasterRead);
  const quartermastersQuery = useQuartermasters(canReadQuartermaster);
  const quartermasters = quartermastersQuery.data ?? [];
  // Managed groups are the targets of the OIDC/LDAP group mapping editor.
  const localGroupsQuery = useQuery<{ groups?: { name: string }[] }>({
    queryKey: ["groups"],
    queryFn: () => api.get<{ groups?: { name: string }[] }>("/api/groups"),
    enabled: canReadUsers,
  });
  const localGroupNames = (localGroupsQuery.data?.groups || []).map((g) => g.name);
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
  });
  const barrelmenQuery = useQuery<BarrelmanInfo[]>({
    queryKey: ["barrelmen"],
    queryFn: () => api.get<BarrelmanInfo[]>("/api/barrelmen"),
  });
  const canWriteBarrelmen = usePermission(PERMS.barrelmenWrite);
  const [testBarrelman, setTestBarrelman] = useState<string | null>(null);

  async function sendTestBarrelman(name: string) {
    setTestBarrelman(name);
    try {
      await api.post(`/api/barrelmen/${encodeURIComponent(name)}/test`, {});
      toast.success(t("settings.barrelmen.testSent"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.body : String(err));
    } finally {
      setTestBarrelman(null);
    }
  }

  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });

  const loadedRef = useRefLoaded();
  useEffect(() => {
    const resp = settingsQuery.data;
    if (!resp || loadedRef.current) return;
    loadedRef.current = true;
    const st = resp.settings || {};
    setForm({
      server: st.server,
      storage: st.storage,
      auth: st.auth,
      oidc: st.oidc,
      ldap: st.ldap,
      repositories: st.repositories,
      updates: st.updates,
      pluto: st.pluto,
      trivy: st.trivy,
      nodeAutoscaler: st.nodeAutoscaler,
      barrelmen: st.barrelmen,
      metrics: st.metrics,
      networks: st.networks,
      appRepositories: st.appRepositories,
    });
    setLocalUser(st.localUser || {});
    setListTexts({
      scopes: joinList(st.oidc?.scopes),
    });
    setPluginValues(st.plugins || {});
    const repos = st.repositories?.helmRepositories || [];
    setHelmRepos(repos.length ? repos.map((r) => ({ name: r.name || "", url: r.url || "" })) : [{ name: "", url: "" }]);
    if (resp.pluto) setPlutoStatus(resp.pluto);
    if (resp.trivy) setTrivyStatus(resp.trivy);
  }, [settingsQuery.data, loadedRef]);

  // Binary status refresh when its tab activates (legacy parity).
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        if (tab === "pluto") {
          const status = await api.get<BinaryStatus>("/api/pluto/status");
          if (!cancelled) setPlutoStatus(status);
        } else if (tab === "trivy") {
          const status = await api.get<BinaryStatus>("/api/trivy/status");
          if (!cancelled) setTrivyStatus(status);
        }
      } catch {
        /* status line stays as-is */
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tab]);

  // While a binary download runs, poll its byte counters so the button's
  // progress ring reflects the real download instead of spinning blindly.
  useEffect(() => {
    if (!downloading) return;
    let cancelled = false;
    const kind = downloading;
    const tick = async () => {
      try {
        const p = await api.get<DownloadProgress>(`/api/${kind}/download/progress`);
        if (!cancelled) setDownloadProgress((prev) => ({ ...prev, [kind]: p }));
      } catch {
        /* keep the last known progress */
      }
    };
    void tick();
    const timer = window.setInterval(() => void tick(), 400);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
      setDownloadProgress((prev) => ({ ...prev, [kind]: undefined }));
    };
  }, [downloading]);

  const setSection = <K extends keyof SettingsShape>(section: K, value: SettingsShape[K]) =>
    setForm((prev) => ({ ...prev, [section]: value }));

  const collectPayload = (): Record<string, unknown> => {
    const retentionRaw = String(form.storage?.jobsRetentionDays ?? "").trim();
    const retentionNum = retentionRaw === "" ? null : parseInt(retentionRaw, 10);
    return {
      version: 1,
      server: {
        addr: (form.server?.addr || "").trim(),
        logLevel: form.server?.logLevel || "info",
      },
      storage: {
        storeDSN: (form.storage?.storeDSN || "").trim(),
        jobsRetentionDays:
          retentionNum !== null && Number.isFinite(retentionNum) && retentionNum >= 0
            ? retentionNum
            : null,
      },
      auth: {
        tokenGroup: (form.auth?.tokenGroup || "").trim(),
        defaultGroup: (form.auth?.defaultGroup || "").trim(),
        groupMappings: form.auth?.groupMappings || [],
      },
      oidc: {
        issuerURL: (form.oidc?.issuerURL || "").trim(),
        clientID: (form.oidc?.clientID || "").trim(),
        clientSecret: form.oidc?.clientSecret || "",
        redirectURL: (form.oidc?.redirectURL || "").trim(),
        scopes: splitList(listTexts.scopes),
        groupsClaim: (form.oidc?.groupsClaim || "").trim(),
        prompt: (form.oidc?.prompt || "").trim(),
        usernameClaim: (form.oidc?.usernameClaim || "").trim(),
        requireMappedRole: Boolean(form.oidc?.requireMappedRole),
      },
      ldap: {
        url: (form.ldap?.url || "").trim(),
        bindDN: (form.ldap?.bindDN || "").trim(),
        bindPassword: form.ldap?.bindPassword || "",
        baseDN: (form.ldap?.baseDN || "").trim(),
        userFilter: (form.ldap?.userFilter || "").trim(),
        usernameAttr: (form.ldap?.usernameAttr || "").trim(),
        emailAttr: (form.ldap?.emailAttr || "").trim(),
        groupAttr: (form.ldap?.groupAttr || "").trim(),
        groupBaseDN: (form.ldap?.groupBaseDN || "").trim(),
        groupFilter: (form.ldap?.groupFilter || "").trim(),
        groupNameAttr: (form.ldap?.groupNameAttr || "").trim(),
        useStartTLS: Boolean(form.ldap?.useStartTLS),
        insecureSkipVerify: Boolean(form.ldap?.insecureSkipVerify),
        requireMappedRole: Boolean(form.ldap?.requireMappedRole),
      },
      repositories: {
        helmRepositories: helmRepos
          .map((r) => ({ name: r.name.trim(), url: r.url.trim() }))
          .filter((r) => r.name && r.url),
        imageRegistryMirror: (form.repositories?.imageRegistryMirror || "").trim(),
        defaultKubeVIPImage: (form.repositories?.defaultKubeVIPImage || "").trim(),
      },
      updates: {
        checkIntervalMinutes: parseInt(String(form.updates?.checkIntervalMinutes ?? 30), 10) || 0,
      },
      pluto: {
        binPath: (form.pluto?.binPath || "").trim(),
        allowDownload: form.pluto?.allowDownload !== false,
      },
      trivy: {
        binPath: (form.trivy?.binPath || "").trim(),
        allowDownload: form.trivy?.allowDownload !== false,
      },
      appRepositories: (form.appRepositories ?? [])
        .map((r) => ({
          name: (r.name || "").trim(),
          source: (r.source || "").trim(),
          path: (r.path || "").trim(),
          branch: (r.branch || "").trim(),
        }))
        .filter((r) => r.source !== ""),
      nodeAutoscaler: {
        enabled: Boolean(form.nodeAutoscaler?.enabled),
        scaleDownEnabled: Boolean(form.nodeAutoscaler?.scaleDownEnabled),
        pendingThresholdMinutes:
          parseInt(String(form.nodeAutoscaler?.pendingThresholdMinutes ?? DEFAULT_NODE_AUTOSCALER.pendingThresholdMinutes), 10) || 0,
        cooldownMinutes:
          parseInt(String(form.nodeAutoscaler?.cooldownMinutes ?? DEFAULT_NODE_AUTOSCALER.cooldownMinutes), 10) || 0,
        scaleUpUtilizationPercent:
          parseInt(String(form.nodeAutoscaler?.scaleUpUtilizationPercent ?? DEFAULT_NODE_AUTOSCALER.scaleUpUtilizationPercent), 10) || 0,
        scaleDownUtilizationPercent:
          parseInt(String(form.nodeAutoscaler?.scaleDownUtilizationPercent ?? DEFAULT_NODE_AUTOSCALER.scaleDownUtilizationPercent), 10) || 0,
      },
      sessions: {
        ttlMinutes: parseInt(String(form.sessions?.ttlMinutes ?? 720), 10) || 0,
        redisURL: (form.sessions?.redisURL || "").trim(),
        redisKeyPrefix: (form.sessions?.redisKeyPrefix || "").trim(),
        redisPingTimeoutSeconds:
          parseInt(String(form.sessions?.redisPingTimeoutSeconds ?? 5), 10) || 0,
      },
      metrics: { enabled: Boolean(form.metrics?.enabled) },
      networks: {
        autoCreateZones: form.networks?.autoCreateZones !== false,
        ptrRecords: Boolean(form.networks?.ptrRecords),
        ...(form.networks?.dnsAddr !== undefined ? { dnsAddr: form.networks.dnsAddr } : {}),
        ...(form.networks?.externalDnsToken !== undefined
          ? { externalDnsToken: form.networks.externalDnsToken }
          : {}),
      },
      barrelmen: {
        enabled: Boolean(form.barrelmen?.enabled),
        configs: form.barrelmen?.configs ?? {},
        rules: (form.barrelmen?.rules ?? []).map((r) => ({
          name: (r.name || "").trim(),
          events: r.events ?? [],
          actions: r.actions ?? [],
          minSeverity: r.minSeverity || "",
          clusters: r.clusters ?? [],
          domains: r.domains ?? [],
          targets: r.targets ?? [],
        })),
        reminderIntervalMinutes:
          parseInt(String(form.barrelmen?.reminderIntervalMinutes ?? 0), 10) || 0,
      },
      plugins: collectPluginValues(pluginValues, drydocksQuery.data ?? []),
      localUser,
    };
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      const payload = collectPayload();
      // localUser is owned by the header user-settings dialog: always
      // round-trip the server's current value (legacy parity).
      try {
        const current = await api.get<SettingsResponse>("/api/settings");
        if (current?.settings?.localUser) payload.localUser = current.settings.localUser;
      } catch {
        /* keep cached localUser */
      }
      return api.put<{ requiresRestart?: string[] }>("/api/settings", payload);
    },
    onSuccess: (resp) => {
      const restart = resp?.requiresRestart || [];
      if (restart.length > 0) {
        toast.warning(
          t("settings.settings.saved.restart.required.for.items", { items: restart.join(", ") }),
        );
      } else {
        toast.success(t("settings.settings.saved.and.applied"));
      }
      window.dispatchEvent(new CustomEvent("km:update-check-settings"));
      loadedRef.current = false;
      void queryClient.invalidateQueries({ queryKey: ["settings"] });
    },
    onError: (err) => {
      console.error("Failed to save settings:", err);
    },
  });

  const downloadBinary = async (kind: "pluto" | "trivy") => {
    setDownloading(kind);
    try {
      const status = await api.post<BinaryStatus>(`/api/${kind}/download`);
      if (kind === "pluto") {
        setPlutoStatus(status);
        toast.success(t("settings.pluto.downloaded.version", { version: status?.version || "" }));
      } else {
        setTrivyStatus(status);
        toast.success(t("settings.trivy.downloaded.version", { version: status?.version || "" }));
      }
    } catch {
      /* api error already surfaced by mutation caller pattern */
    } finally {
      setDownloading(null);
    }
  };

  const applyPreset = (name: string) => {
    setPreset(name);
    const p = OIDC_PRESETS[name] || OIDC_PRESETS.custom;
    setListTexts((prev) => ({ ...prev, scopes: p.scopes }));
    setForm((prev) => ({
      ...prev,
      oidc: {
        ...(prev.oidc || {}),
        groupsClaim: p.groupsClaim,
      },
    }));
  };

  const requiresRestart = settingsQuery.data?.requiresRestart || [];
  const notice = !canWrite
    ? t("settings.your.role.cannot.change.settings.settings")
    : requiresRestart.length > 0
      ? t("settings.persisted.values.differ.from.the.running.items", {
          items: requiresRestart.join(", "),
        })
      : null;

  const visibleTabs = TABS.filter((tb) => tb.id !== "users" || canReadUsers).sort(
    (a, b) => Number(isExperimentalTab(a)) - Number(isExperimentalTab(b)),
  );
  const resolvedPreset = OIDC_PRESETS[preset] || OIDC_PRESETS.custom;

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("settings.settings")}</h1>
      </div>
      <p className="mb-4 text-sm text-muted-foreground">
        Global HarborMaster configuration, persisted to <code>settings.json</code> in the data
        directory. Auth, OIDC, LDAP, RBAC and log changes apply immediately; address and
        store require a restart.
      </p>

        {notice ? (
          <p className="mb-4 rounded-md border border-[var(--warn)]/50 bg-[color-mix(in_oklch,var(--warn)_10%,transparent)] px-3 py-2 text-sm">
            {notice}
          </p>
        ) : null}

        <UnderlineTabs
          ariaLabel={t("common.settings.categories")}
          className="mb-4"
          value={tab}
          onChange={setTab}
          options={visibleTabs.map((tb) => ({
            value: tb.id,
            label: (
              <>
                {t(tb.labelKey)}
                {isExperimentalTab(tb) ? (
                  <span className="ml-1.5 rounded-full border border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_18%,transparent)] px-1.5 py-px text-[10px] font-semibold text-[var(--warn)]">
                    {t("autoscaler.experimental")}
                  </span>
                ) : null}
              </>
            ),
          }))}
        />

        {tab !== "auth" && tab !== "sessions" ? (
          <div className="mb-4 rounded-lg border p-3">
            <div className="mb-1 text-sm font-semibold">
              {t(TABS.find((tb) => tb.id === tab)?.labelKey || "")}
            </div>
            <p className="text-sm text-muted-foreground">{t(`settings.tab.${tab}.body`)}</p>
          </div>
        ) : null}

        <fieldset key={tab} disabled={!canWrite} className="hm-view-enter grid gap-4">
          {tab === "server" ? (
            <>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label="Listen address" badge hint={t("settings.non.loopback.binds.need.authentication.configured")}>
                <Input
                  value={form.server?.addr || ""}
                  placeholder="127.0.0.1:8080 or :8080"
                  aria-label="Listen address"
                  onChange={(e) => setSection("server", { ...form.server, addr: e.target.value })}
                />
              </Field>
              <Field label={t("settings.log.level")} hint={t("settings.applies.immediately")}>
                <Select
                  value={form.server?.logLevel || "info"}
                  items={["debug", "info", "warn", "error"].map((v) => ({ value: v, label: v }))}
                  onValueChange={(v) => v && setSection("server", { ...form.server, logLevel: v })}
                >
                  <SelectTrigger className="w-full" aria-label={t("settings.log.level")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["debug", "info", "warn", "error"].map((v) => (
                      <SelectItem key={v} value={v}>
                        {v}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label="Cluster store DSN" badge hint={t("settings.file.path.or.database.url")}>
                <Input
                  value={form.storage?.storeDSN || ""}
                  placeholder="harbormaster.db, postgres://…, mysql://…"
                  aria-label="Cluster store DSN"
                  onChange={(e) => setSection("storage", { ...form.storage, storeDSN: e.target.value })}
                />
              </Field>
              <Field label={t("settings.job.history.retention.days")} hint={t("settings.how.long.finished.job.records.are")}>
                <NumberInput
                  min={0}
                  step={1}
                  value={form.storage?.jobsRetentionDays ?? ""}
                  placeholder="30"
                  aria-label={t("settings.job.history.retention.days")}
                  onChange={(v) =>
                    setSection("storage", { ...form.storage, jobsRetentionDays: v })
                  }
                />
              </Field>
            </div>
            <div className="rounded-lg border p-3">
              <div className="mb-1 text-sm font-semibold">
                {t("settings.cli.connection.title")}
              </div>
              <p className="text-sm text-muted-foreground">
                {t("settings.cli.connection.body")}
              </p>
              <pre className="mt-2 overflow-x-auto rounded-lg bg-[var(--surface-code)] p-3 font-mono text-xs leading-relaxed text-foreground/90">{`harbormaster config set-context home --server ${window.location.origin} --token <your-api-token> --current\nharbormaster config use-context home\nharbormaster cluster list\nharbormaster export -o harbor.yaml\nharbormaster plan -f harbor.yaml`}</pre>
            </div>
            <div className="rounded-lg border p-3">
              <div className="mb-1 text-sm font-semibold">{t("settings.metrics")}</div>
              <ToggleRow
                checked={Boolean(form.metrics?.enabled)}
                title={t("settings.metrics.enableExporter")}
                sub={t("settings.metrics.hint")}
                onCheckedChange={(v) => setSection("metrics", { enabled: v })}
              />
              <div className="mt-4 max-w-sm">
                <Field label={t("settings.metrics.endpoint")}>
                  <Input value="/metrics" readOnly />
                </Field>
              </div>
              <p className="mt-3 text-xs text-muted-foreground">
                {t("settings.metrics.scrapeHint")}
              </p>
            </div>
            <TLSSettingsCard />
            </>
          ) : null}

          {tab === "auth" ? (
            <div className="grid gap-4">
              <div className="rounded-lg border p-3">
                <div className="mb-1 text-sm font-semibold">
                  {t("settings.auth.roles.summary.title")}
                </div>
                <p className="text-sm text-muted-foreground">
                  {t("settings.auth.roles.summary.body")}
                </p>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("settings.bearer.token.group")} hint={t("settings.role.granted.to.the.static.api")}>
                  <GroupSelect
                    value={form.auth?.tokenGroup || ""}
                    onChange={(v) => setSection("auth", { ...form.auth, tokenGroup: v })}
                    groups={localGroupNames}
                    placeholder="admin"
                    ariaLabel={t("settings.bearer.token.group")}
                  />
                </Field>
                <Field label={t("settings.default.group.unmapped.users")} hint={t("settings.applies.to.oidc.ldap.users.whose")}>
                  <GroupSelect
                    value={form.auth?.defaultGroup || ""}
                    onChange={(v) => setSection("auth", { ...form.auth, defaultGroup: v })}
                    groups={localGroupNames}
                    placeholder="user"
                    ariaLabel={t("settings.default.group.unmapped.users")}
                  />
                </Field>
              </div>
              <div className="grid gap-2 rounded-lg border p-3">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <div className="text-sm font-semibold">{t("settings.group.mapping")}</div>
                    <p className="text-xs text-muted-foreground">{t("settings.group.mapping.hint")}</p>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!canWrite}
                    onClick={() =>
                      setSection("auth", {
                        ...form.auth,
                        groupMappings: [...(form.auth?.groupMappings || []), { external: "", local: "" }],
                      })
                    }
                  >
                    <Plus className="mr-1 h-4 w-4" />
                    {t("settings.group.mapping.add")}
                  </Button>
                </div>
                {(form.auth?.groupMappings || []).length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("settings.group.mapping.empty")}</p>
                ) : (
                  (form.auth?.groupMappings || []).map((row, i) => {
                    const rows = form.auth?.groupMappings || [];
                    const update = (patch: { external?: string; local?: string }) => {
                      const next = [...rows];
                      next[i] = { ...next[i], ...patch };
                      setSection("auth", { ...form.auth, groupMappings: next });
                    };
                    return (
                      <div key={i} className="flex items-center gap-2">
                        <Input
                          className="flex-1"
                          value={row.external || ""}
                          placeholder="keycloak-admins"
                          aria-label={t("settings.group.mapping.external")}
                          onChange={(e) => update({ external: e.target.value })}
                        />
                        <span className="text-muted-foreground" aria-hidden="true">→</span>
                        <div className="flex-1">
                          <Select value={row.local || ""} onValueChange={(v) => update({ local: v ?? "" })}>
                            <SelectTrigger className="w-full" aria-label={t("settings.group.mapping.local")}>
                              <SelectValue placeholder={t("settings.group.mapping.pick")} />
                            </SelectTrigger>
                            <SelectContent>
                              {localGroupNames.map((name) => (
                                <SelectItem key={name} value={name}>{name}</SelectItem>
                              ))}
                              {row.local && !localGroupNames.includes(row.local) ? (
                                <SelectItem value={row.local}>{row.local}</SelectItem>
                              ) : null}
                            </SelectContent>
                          </Select>
                        </div>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          aria-label={t("settings.group.mapping.remove")}
                          onClick={() =>
                            setSection("auth", { ...form.auth, groupMappings: rows.filter((_, j) => j !== i) })
                          }
                        >
                          <X className="h-4 w-4" />
                        </Button>
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          ) : null}

          {tab === "sessions" ? (
            <div className="grid gap-4">
              <div className="rounded-lg border p-3">
                <div className="mb-1 text-sm font-semibold">
                  {t("settings.sessions.title")}
                </div>
                <p className="text-sm text-muted-foreground">
                  {t("settings.sessions.body")}
                </p>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("settings.sessions.ttl")} hint={t("settings.sessions.ttl.hint")}>
                  <NumberInput
                    min={1}
                    step={1}
                    value={form.sessions?.ttlMinutes ?? ""}
                    placeholder="720"
                    aria-label={t("settings.sessions.ttl")}
                    onChange={(v) => setSection("sessions", { ...form.sessions, ttlMinutes: v })}
                  />
                </Field>
                <Field label={t("settings.sessions.redis.ping")} badge hint={t("settings.sessions.redis.ping.hint")}>
                  <NumberInput
                    min={0}
                    step={1}
                    value={form.sessions?.redisPingTimeoutSeconds ?? ""}
                    placeholder="5"
                    aria-label={t("settings.sessions.redis.ping")}
                    onChange={(v) =>
                      setSection("sessions", { ...form.sessions, redisPingTimeoutSeconds: v })
                    }
                  />
                </Field>
                <Field label={t("settings.sessions.redis.url")} badge hint={t("settings.sessions.redis.url.hint")}>
                  <Input
                    type="password"
                    value={form.sessions?.redisURL || ""}
                    placeholder="redis://127.0.0.1:6379/0"
                    aria-label={t("settings.sessions.redis.url")}
                    onChange={(e) => setSection("sessions", { ...form.sessions, redisURL: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.sessions.redis.prefix")} badge hint={t("settings.sessions.redis.prefix.hint")}>
                  <Input
                    value={form.sessions?.redisKeyPrefix || ""}
                    placeholder="hm:session:"
                    aria-label={t("settings.sessions.redis.prefix")}
                    onChange={(e) =>
                      setSection("sessions", { ...form.sessions, redisKeyPrefix: e.target.value })
                    }
                  />
                </Field>
              </div>
            </div>
          ) : null}

          {tab === "oidc" ? (
            <div>
              <div className="grid items-start gap-3 sm:grid-cols-2">
                <Field label={t("settings.provider.preset")} hint={resolvedPreset.hint}>
                  <Select
                    value={preset}
                    items={Object.keys(OIDC_PRESETS).map((k) => ({
                      value: k,
                      label: presetLabel(k, t),
                    }))}
                    onValueChange={(v) => v && applyPreset(v)}
                  >
                    <SelectTrigger className="w-full" aria-label={t("settings.provider.preset")}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {Object.keys(OIDC_PRESETS).map((k) => (
                        <SelectItem key={k} value={k}>
                          {presetLabel(k, t)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <Field label={t("settings.issuer.url")} hint={t("settings.discovery.well.known.openid.configuration.is")}>
                  <Input
                    value={form.oidc?.issuerURL || ""}
                    placeholder={resolvedPreset.issuerPlaceholder}
                    aria-label={t("settings.issuer.url")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, issuerURL: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.client.id")} hint={t("settings.client.id.hint")}>
                  <Input
                    value={form.oidc?.clientID || ""}
                    placeholder="harbormaster"
                    aria-label={t("settings.client.id")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, clientID: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.client.secret.write.only")} hint={t("settings.stored.in.settings.json.0600.never")}>
                  <Input
                    type="password"
                    autoComplete="new-password"
                    value={form.oidc?.clientSecret || ""}
                    placeholder={t("common.leave.redacted.value.to.keep.existing")}
                    aria-label={t("settings.client.secret.write.only")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, clientSecret: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.redirect.url.optional")} hint={t("settings.register.this.exact.uri.with.the")}>
                  <Input
                    value={form.oidc?.redirectURL || ""}
                    placeholder={t("common.derived.scheme.host.auth.callback")}
                    aria-label={t("settings.redirect.url.optional")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, redirectURL: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.groups.claim.name")} hint={t("settings.id.token.userinfo.claim.carrying.group")}>
                  <Input
                    value={form.oidc?.groupsClaim || ""}
                    placeholder="groups"
                    aria-label={t("settings.groups.claim.name")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, groupsClaim: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.username.claim")} hint={t("settings.falls.back.to.email.then.name")}>
                  <Input
                    value={form.oidc?.usernameClaim || ""}
                    placeholder="preferred_username"
                    aria-label={t("settings.username.claim")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, usernameClaim: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.prompt.parameter")} hint={t("settings.e.g.select.account.login.consent")}>
                  <Input
                    value={form.oidc?.prompt || ""}
                    placeholder="(provider default)"
                    aria-label={t("settings.prompt.parameter")}
                    onChange={(e) => setSection("oidc", { ...form.oidc, prompt: e.target.value })}
                  />
                </Field>
              </div>
              <div className="mt-3">
                <StringListField
                  field={{
                    key: "scopes",
                    label: t("settings.scopes.comma.separated"),
                    type: "stringlist",
                    placeholder: "openid",
                  }}
                  labelText={t("settings.scopes.comma.separated")}
                  value={listTexts.scopes}
                  onChange={(v) => setListTexts((p) => ({ ...p, scopes: v }))}
                />
              </div>
              <ToggleRow
                checked={Boolean(form.oidc?.requireMappedRole)}
                title={t("settings.require.a.mapped.role")}
                sub={t("settings.deny.oidc.logins.whose.groups.map")}
                onCheckedChange={(v) => setSection("oidc", { ...form.oidc, requireMappedRole: v })}
              />
            </div>
          ) : null}

          {tab === "ldap" ? (
            <div>
              <div className="grid items-start gap-3 sm:grid-cols-2">
                <Field label={t("settings.server.url.s")} hint={t("settings.ldap.or.ldaps.comma.separate.multiples")}>
                  <Input
                    value={form.ldap?.url || ""}
                    placeholder="ldaps://ldap.example.com:636"
                    aria-label={t("settings.server.url.s")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, url: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.base.dn.user.search")} hint={t("settings.base.dn.hint")}>
                  <Input
                    value={form.ldap?.baseDN || ""}
                    placeholder="dc=example,dc=com"
                    aria-label={t("settings.base.dn.user.search")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, baseDN: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.bind.dn.optional")} hint={t("settings.service.account.for.searches.empty.anonymous")}>
                  <Input
                    value={form.ldap?.bindDN || ""}
                    placeholder="cn=readonly,dc=example,dc=com"
                    aria-label={t("settings.bind.dn.optional")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, bindDN: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.bind.password.write.only")} hint={t("settings.stored.in.settings.json.0600.never")}>
                  <Input
                    type="password"
                    autoComplete="new-password"
                    value={form.ldap?.bindPassword || ""}
                    placeholder={t("common.leave.redacted.value.to.keep.existing")}
                    aria-label={t("settings.bind.password.write.only")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, bindPassword: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.user.filter")} hint={t("settings.s.is.replaced.with.the.escaped")}>
                  <Input
                    value={form.ldap?.userFilter || ""}
                    placeholder="(|(uid=%s)(mail=%s)(sAMAccountName=%s))"
                    aria-label={t("settings.user.filter")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, userFilter: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.username.attribute")} hint={t("settings.username.attribute.hint")}>
                  <Input
                    value={form.ldap?.usernameAttr || ""}
                    placeholder="uid"
                    aria-label={t("settings.username.attribute")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, usernameAttr: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.email.attribute")} hint={t("settings.email.attribute.hint")}>
                  <Input
                    value={form.ldap?.emailAttr || ""}
                    placeholder="mail"
                    aria-label={t("settings.email.attribute")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, emailAttr: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.group.attribute.on.user")} hint={t("settings.group.dns.or.names.both.the")}>
                  <Input
                    value={form.ldap?.groupAttr || ""}
                    placeholder="memberOf"
                    aria-label={t("settings.group.attribute.on.user")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, groupAttr: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.group.search.base.dn.optional")} hint={t("settings.set.to.also.discover.groups.by")}>
                  <Input
                    value={form.ldap?.groupBaseDN || ""}
                    placeholder="ou=groups,dc=example,dc=com"
                    aria-label={t("settings.group.search.base.dn.optional")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, groupBaseDN: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.group.filter")} hint={t("settings.s.is.replaced.with.the.escaped.2")}>
                  <Input
                    value={form.ldap?.groupFilter || ""}
                    placeholder="(member=%s)"
                    aria-label={t("settings.group.filter")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, groupFilter: e.target.value })}
                  />
                </Field>
                <Field label={t("settings.group.name.attribute")} hint={t("settings.group.name.attribute.hint")}>
                  <Input
                    value={form.ldap?.groupNameAttr || ""}
                    placeholder="cn"
                    aria-label={t("settings.group.name.attribute")}
                    onChange={(e) => setSection("ldap", { ...form.ldap, groupNameAttr: e.target.value })}
                  />
                </Field>
              </div>
              <div className="grid items-start gap-3 sm:grid-cols-3">
                <ToggleRow
                  checked={Boolean(form.ldap?.useStartTLS)}
                  title={t("settings.use.starttls")}
                  sub={t("settings.upgrade.ldap.connections.to.tls.not")}
                  onCheckedChange={(v) => setSection("ldap", { ...form.ldap, useStartTLS: v })}
                />
                <ToggleRow
                  checked={Boolean(form.ldap?.insecureSkipVerify)}
                  title={t("settings.skip.tls.certificate.verification")}
                  sub={t("settings.lab.only.prefer.a.directory.certificate")}
                  onCheckedChange={(v) => setSection("ldap", { ...form.ldap, insecureSkipVerify: v })}
                />
                <ToggleRow
                  checked={Boolean(form.ldap?.requireMappedRole)}
                  title={t("settings.require.a.mapped.role")}
                  sub={t("settings.deny.ldap.logins.whose.groups.map")}
                  onCheckedChange={(v) => setSection("ldap", { ...form.ldap, requireMappedRole: v })}
                />
              </div>
            </div>
          ) : null}

          {tab === "repositories" ? (
            <div>
              <Field label={t("settings.helm.repository.overrides")} hint={t("settings.by.repo.name.wins.over.the")}>
                <div className="grid gap-2">
                  {helmRepos.map((repo, i) => (
                    <div key={i} className="flex items-center gap-2">
                      <Input
                        value={repo.name}
                        placeholder="argo"
                        aria-label="Repository name"
                        className="max-w-44"
                        onChange={(e) =>
                          setHelmRepos((rows) => rows.map((r, idx) => (idx === i ? { ...r, name: e.target.value } : r)))
                        }
                      />
                      <Input
                        value={repo.url}
                        placeholder="https://example.com/charts"
                        aria-label="Repository URL"
                        className="flex-1"
                        onChange={(e) =>
                          setHelmRepos((rows) => rows.map((r, idx) => (idx === i ? { ...r, url: e.target.value } : r)))
                        }
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-8 w-8 shrink-0"
                        title="Remove repository"
                        aria-label="Remove repository"
                        onClick={() => setHelmRepos((rows) => rows.filter((_, idx) => idx !== i))}
                      >
                        <X className="h-4 w-4" />
                      </Button>
                    </div>
                  ))}
                </div>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="mt-2 w-fit"
                  onClick={() => setHelmRepos((rows) => [...rows, { name: "", url: "" }])}
                >
                  <Plus className="mr-1 h-3.5 w-3.5" />
                  {t("settings.add.repository")}
                </Button>
              </Field>
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                <Field label={t("settings.container.image.registry.mirror")} hint={`Injected as global.imageRegistry on Helm installs.`}>
                  <Input
                    value={form.repositories?.imageRegistryMirror || ""}
                    placeholder="harbor.local/proxy (empty = off)"
                    aria-label={t("settings.container.image.registry.mirror")}
                    onChange={(e) =>
                      setSection("repositories", { ...form.repositories, imageRegistryMirror: e.target.value })
                    }
                  />
                </Field>
                <Field label={t("settings.default.kube.vip.image")} hint={t("settings.applied.to.new.deploys.when.the")}>
                  <Input
                    value={form.repositories?.defaultKubeVIPImage || ""}
                    placeholder="ghcr.io/kube-vip/kube-vip:v0.8.7"
                    aria-label={t("settings.default.kube.vip.image")}
                    onChange={(e) =>
                      setSection("repositories", { ...form.repositories, defaultKubeVIPImage: e.target.value })
                    }
                  />
                </Field>
              </div>
            </div>
          ) : null}

          {tab === "networks" ? (
            <section className="rounded-lg border p-4">
              <div className="mb-1 text-sm font-semibold">{t("networks.title")}</div>
              <ToggleRow
                checked={form.networks?.autoCreateZones !== false}
                title={t("networks.settings.autoZones")}
                sub={t("networks.settings.autoZones.hint")}
                onCheckedChange={(v) =>
                  setSection("networks", { ...form.networks, autoCreateZones: v })
                }
              />
              <ToggleRow
                checked={Boolean(form.networks?.ptrRecords)}
                title={t("networks.settings.ptr")}
                sub={t("networks.settings.ptr.hint")}
                onCheckedChange={(v) =>
                  setSection("networks", { ...form.networks, ptrRecords: v })
                }
              />
              <ToggleRow
                checked={form.networks?.dnsAddr !== undefined && form.networks?.dnsAddr !== ""}
                title={t("networks.settings.dns")}
                sub={t("networks.settings.dns.hint")}
                onCheckedChange={(v) =>
                  setSection("networks", {
                    ...form.networks,
                    dnsAddr: v ? form.networks?.dnsAddr || "127.0.0.1:53" : "",
                  })
                }
              />
              <div className="mt-2 max-w-sm">
                <Field label={t("networks.settings.dns.addr")}>
                  <Input
                    value={form.networks?.dnsAddr ?? ""}
                    placeholder="127.0.0.1:53"
                    onChange={(e) =>
                      setSection("networks", { ...form.networks, dnsAddr: e.target.value })
                    }
                  />
                </Field>
              </div>
              <div className="mt-4 grid max-w-xl gap-2">
                <Field
                  label={t("networks.settings.externalDnsToken")}
                  hint={t("networks.settings.externalDnsToken.hint")}
                >
                  <Input
                    type="password"
                    autoComplete="off"
                    value={form.networks?.externalDnsToken ?? ""}
                    placeholder={t("networks.settings.externalDnsToken.placeholder")}
                    onChange={(e) =>
                      setSection("networks", { ...form.networks, externalDnsToken: e.target.value })
                    }
                  />
                </Field>
                {canReadQuartermaster && quartermasters.some((q) => q.kind === "generic-secret") ? (
                  <Field label={t("networks.settings.externalDnsToken.pick")}>
                    <Select
                      value=""
                      onValueChange={(v) =>
                        v &&
                        setSection("networks", { ...form.networks, externalDnsToken: "qm:" + v })
                      }
                    >
                      <SelectTrigger className="w-full">
                        <SelectValue placeholder={t("networks.settings.externalDnsToken.pick")} />
                      </SelectTrigger>
                      <SelectContent>
                        {quartermasters
                          .filter((q) => q.kind === "generic-secret")
                          .map((q) => (
                            <SelectItem key={q.id} value={q.id}>
                              {q.name} ({q.kind})
                            </SelectItem>
                          ))}
                      </SelectContent>
                    </Select>
                  </Field>
                ) : null}
              </div>
            </section>
          ) : null}

          {tab === "updates" ? (
            <div className="grid max-w-md gap-3">
              <Field label={t("settings.update.check.interval")} hint={t("settings.checks.github.releases.for.a.newer")}>
                <Select
                  value={String(form.updates?.checkIntervalMinutes ?? 30)}
                  items={[
                    { value: "0", label: t("settings.off") },
                    { value: "30", label: t("settings.30.minutes") },
                    { value: "60", label: t("settings.1.hour") },
                  ]}
                  onValueChange={(v) =>
                    v !== null && setSection("updates", { checkIntervalMinutes: Number(v) || 0 })
                  }
                >
                  <SelectTrigger className="w-full" aria-label={t("settings.update.check.interval")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="0">{t("settings.off")}</SelectItem>
                    <SelectItem value="30">{t("settings.30.minutes")}</SelectItem>
                    <SelectItem value="60">{t("settings.1.hour")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
            </div>
          ) : null}

          {tab === "pluto" ? (
            <BinaryPanel
              kind="pluto"
              pathValue={form.pluto?.binPath || ""}
              onPathChange={(v) => setSection("pluto", { ...form.pluto, binPath: v })}
              allowDownload={form.pluto?.allowDownload !== false}
              onAllowChange={(v) => setSection("pluto", { ...form.pluto, allowDownload: v })}
              status={plutoStatus}
              downloading={downloading === "pluto"}
              progress={downloadProgress.pluto}
              onDownload={() => void downloadBinary("pluto")}
            />
          ) : null}

          {tab === "trivy" ? (
            <BinaryPanel
              kind="trivy"
              pathValue={form.trivy?.binPath || ""}
              onPathChange={(v) => setSection("trivy", { ...form.trivy, binPath: v })}
              allowDownload={form.trivy?.allowDownload !== false}
              onAllowChange={(v) => setSection("trivy", { ...form.trivy, allowDownload: v })}
              status={trivyStatus}
              downloading={downloading === "trivy"}
              progress={downloadProgress.trivy}
              onDownload={() => void downloadBinary("trivy")}
            />
          ) : null}

          {tab === "autoscaler" ? (
            <section className="rounded-lg border p-4">
              <NodeAutoscalerFields
                disabled={!canWrite}
                enabledLabelKey="autoscaler.enabled.default"
                hideWorkerBounds
                value={{
                  enabled: Boolean(form.nodeAutoscaler?.enabled),
                  minWorkers: DEFAULT_NODE_AUTOSCALER.minWorkers,
                  maxWorkers: DEFAULT_NODE_AUTOSCALER.maxWorkers,
                  scaleDownEnabled: Boolean(form.nodeAutoscaler?.scaleDownEnabled),
                  pendingThresholdMinutes: form.nodeAutoscaler?.pendingThresholdMinutes ?? DEFAULT_NODE_AUTOSCALER.pendingThresholdMinutes,
                  cooldownMinutes: form.nodeAutoscaler?.cooldownMinutes ?? DEFAULT_NODE_AUTOSCALER.cooldownMinutes,
                  scaleUpUtilizationPercent: form.nodeAutoscaler?.scaleUpUtilizationPercent ?? DEFAULT_NODE_AUTOSCALER.scaleUpUtilizationPercent,
                  scaleDownUtilizationPercent: form.nodeAutoscaler?.scaleDownUtilizationPercent ?? DEFAULT_NODE_AUTOSCALER.scaleDownUtilizationPercent,
                }}
                onChange={(patch: Partial<NodeAutoscalerSpec>) =>
                  setSection("nodeAutoscaler", {
                    ...form.nodeAutoscaler,
                    ...patch,
                  })
                }
              />
              <p className="mt-3 text-xs text-muted-foreground">
                {t("autoscaler.global.hint")}
              </p>
            </section>
          ) : null}

          {tab === "barrelmen" ? (
            <div className="grid gap-4">
              <p className="text-xs text-muted-foreground">
                {t("settings.barrelmen.hint")}
              </p>
              <BarrelmanScopeEditor
                value={form.barrelmen ?? { enabled: false, configs: {}, rules: [] }}
                onChange={(v) => setSection("barrelmen", v)}
                barrelmen={barrelmenQuery.data ?? []}
                canWrite={canWrite}
                restrictToScope={false}
                onTest={canWriteBarrelmen ? (name) => void sendTestBarrelman(name) : undefined}
                testingName={testBarrelman}
              />
            </div>
          ) : null}
        </fieldset>

        {tab === "users" ? <UsersPanel canWrite={canWriteUsers} /> : null}

        {tab === "drydocks" ? (
          <PluginsPanel
            drydocks={drydocksQuery.data ?? []}
            loading={drydocksQuery.isPending}
            values={pluginValues}
            onChange={(plugin, key, value) =>
              setPluginValues((prev) => ({
                ...prev,
                [plugin]: { ...(prev[plugin] || {}), [key]: value },
              }))
            }
            readOnly={!canWrite}
            onOpenDrydocks={() => onNavigate("drydocks")}
          />
        ) : null}

        {tab === "apps" ? (
          <AppsPanel
            apps={appsQuery.data ?? []}
            loading={appsQuery.isPending}
            onOpenApps={() => onNavigate("apps")}
            repositories={form.appRepositories ?? []}
            onRepositoriesChange={(repos) => setSection("appRepositories", repos)}
            canSync={canSyncApps}
          />
        ) : null}

        <div className="mt-5 flex justify-end border-t pt-4">
          <Button disabled={!canWrite || saveMutation.isPending} onClick={() => saveMutation.mutate()}>
            {saveMutation.isPending ? t("cluster.saving") : t("settings.save.settings")}
          </Button>
        </div>
    </main>
  );
}

function presetLabel(k: string, t: (key: string) => string): string {
  switch (k) {
    case "custom":
      return t("settings.custom.oidc.provider");
    case "keycloak":
      return "Keycloak";
    case "authentik":
      return "Authentik";
    case "dex":
      return "Dex";
    case "zitadel":
      return "Zitadel";
    case "google":
      return "Google";
    default:
      return k;
  }
}

function useRefLoaded() {
  const ref = useRef(false);
  return ref;
}

function collectPluginValues(
  values: Record<string, Record<string, string>>,
  drydocks: DrydockInfo[],
): Record<string, Record<string, string>> {
  const out: Record<string, Record<string, string>> = {};
  for (const d of drydocks) {
    const schema = d.settingsSchema || [];
    const pluginVals = values[d.name] || {};
    for (const field of schema) {
      const raw = pluginVals[field.key];
      if (raw === undefined) continue;
      const type = String(field.type || "text").toLowerCase();
      if (type === "checkbox" || type === "bool" || type === "boolean") {
        out[d.name] = { ...(out[d.name] || {}), [field.key]: raw === "true" ? "true" : "false" };
      } else if (type !== "password" && String(raw).trim() === "") {
        continue;
      } else {
        out[d.name] = { ...(out[d.name] || {}), [field.key]: raw };
      }
    }
  }
  return out;
}

function BinaryPanel({
  kind,
  pathValue,
  onPathChange,
  allowDownload,
  onAllowChange,
  status,
  downloading,
  progress,
  onDownload,
}: {
  kind: "pluto" | "trivy";
  pathValue: string;
  onPathChange: (v: string) => void;
  allowDownload: boolean;
  onAllowChange: (v: boolean) => void;
  status: BinaryStatus | null;
  downloading: boolean;
  progress?: DownloadProgress;
  onDownload: () => void;
}) {
  const { t } = useT();
  const isPluto = kind === "pluto";
  // Real percentage when the server reported a Content-Length, else null
  // (the ring falls back to an indeterminate spinner).
  const percent =
    progress && progress.total && progress.total > 0
      ? Math.min(100, Math.round(((progress.downloaded || 0) / progress.total) * 100))
      : null;
  const statusText = status?.available
    ? status.version
      ? isPluto
        ? t("settings.pluto.version.source.path", {
            version: status.version,
            source: status.source || "",
            path: status.path || "",
          })
        : t("settings.trivy.version.source.path", {
            version: status.version,
            source: status.source || "",
            path: status.path || "",
          })
      : isPluto
        ? t("settings.pluto.found.source.path", { source: status.source || "", path: status.path || "" })
        : t("settings.trivy.found.source.path", { source: status.source || "", path: status.path || "" })
    : isPluto
      ? t("settings.no.pluto.binary.found.scans.will")
      : t("settings.no.trivy.binary.found.scans.will");

  return (
    <div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field
          label={isPluto ? t("settings.pluto.binary.path") : t("settings.trivy.binary.path")}
          hint={
            isPluto
              ? t("settings.explicit.path.to.a.pluto.binary")
              : t("settings.explicit.path.to.a.trivy.binary")
          }
        >
          <Input
            value={pathValue}
            placeholder={t("common.auto.detect.path.then.download.cache")}
            aria-label={isPluto ? t("settings.pluto.binary.path") : t("settings.trivy.binary.path")}
            onChange={(e) => onPathChange(e.target.value)}
          />
        </Field>
        <Field label={isPluto ? t("settings.resolved.pluto.binary") : t("settings.resolved.trivy.binary")} hint={t("settings.binary.resolved.hint")}>
          <p className="py-1.5 text-sm text-muted-foreground">{statusText}</p>
        </Field>
      </div>
      <ToggleRow
        checked={allowDownload}
        title={
          isPluto
            ? t("settings.auto.download.pluto.when.missing")
            : t("settings.auto.download.trivy.when.missing")
        }
        sub={
          isPluto
            ? t("common.downloads.the.latest.fairwinds.pluto.release")
            : t("common.downloads.the.latest.trivy.release.sha")
        }
        onCheckedChange={onAllowChange}
      />
      <div className="mt-3.5 flex items-center gap-2">
        <Button variant="outline" disabled={downloading} onClick={onDownload}>
          {downloading ? (
            <>
              <CircularProgress
                value={percent ?? 0}
                indeterminate={percent === null}
                className="mr-1.5 h-4 w-4"
              />
              {isPluto ? t("settings.downloading.pluto") : t("settings.downloading.trivy")}
              {percent !== null ? ` ${percent}%` : ""}
            </>
          ) : isPluto ? (
            t("settings.download.latest.pluto")
          ) : (
            t("settings.download.latest.trivy")
          )}
        </Button>
        <span className="text-xs text-muted-foreground">
          {isPluto
            ? t("settings.fetches.the.newest.pluto.release.into")
            : t("settings.fetches.the.newest.trivy.release.into")}
        </span>
      </div>
    </div>
  );
}

/** Small circular progress ring shown inside the binary download buttons. */
function CircularProgress({
  value,
  indeterminate,
  className,
}: {
  value: number;
  indeterminate?: boolean;
  className?: string;
}) {
  const radius = 8;
  const circumference = 2 * Math.PI * radius;
  const clamped = Math.max(0, Math.min(100, value));
  return (
    <svg viewBox="0 0 20 20" className={className} aria-hidden="true">
      <circle cx="10" cy="10" r={radius} fill="none" strokeWidth="2.5" className="stroke-muted-foreground/30" />
      {indeterminate ? (
        <circle
          cx="10"
          cy="10"
          r={radius}
          fill="none"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeDasharray={`${circumference * 0.3} ${circumference}`}
          className="origin-center animate-spin stroke-current"
        />
      ) : (
        <circle
          cx="10"
          cy="10"
          r={radius}
          fill="none"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeDasharray={`${(circumference * clamped) / 100} ${circumference}`}
          transform="rotate(-90 10 10)"
          className="stroke-current transition-[stroke-dasharray] duration-300"
        />
      )}
    </svg>
  );
}

function PluginsPanel({
  drydocks,
  loading,
  values,
  onChange,
  readOnly,
  onOpenDrydocks,
}: {
  drydocks: DrydockInfo[];
  loading: boolean;
  values: Record<string, Record<string, string>>;
  onChange: (plugin: string, key: string, value: string) => void;
  readOnly: boolean;
  onOpenDrydocks: () => void;
}) {
  const { t, lang } = useT();
  // Per-drydock plugin-settings cards start collapsed (the tab lists
  // every installed drydock); click a card header to show/hide its
  // fields. Keyed by drydock name.
  const [openCards, setOpenCards] = useState<Record<string, boolean>>({});
  const toggleCard = (name: string) =>
    setOpenCards((p) => ({ ...p, [name]: !(p[name] === true) }));
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold">{t("common.drydocks")}</h2>
          <p className="text-sm text-muted-foreground">
            {t("settings.installed.drydock.binaries.and.the.connection")}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={onOpenDrydocks}>
          {t("settings.open.drydocks")}
        </Button>
      </div>
      {loading ? (
        <p className="text-sm text-muted-foreground">{t("settings.loading.drydocks")}</p>
      ) : drydocks.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t("settings.no.drydock.plugins.installed.for.this")}
        </p>
      ) : (
        <div className="grid gap-4">
          {drydocks.map((d) => {
            const connKeys = (d.connSchema || []).map((f) => f.key).join(", ") || "—";
            const addKeys = (d.additionalSchema || []).map((f) => f.key).join(", ") || "—";
            const schema = (d as any).settingsSchema as any[] | undefined;
            const saved = values[d.name] || {};
            const isOpen = openCards[d.name] === true;
            return (
              <div key={d.name}>
                <div className="flex flex-wrap items-baseline gap-2 border-b py-2">
                  <strong>{d.name}</strong>
                  <span className="text-xs text-muted-foreground">
                    ({d.os}/{d.arch}) connection fields: {connKeys} · additional fields: {addKeys}
                  </span>
                </div>
                {Array.isArray(schema) && schema.length > 0 ? (
                  <div className="mt-2 rounded-lg border p-3">
                    {/* Show/hide toggle for this drydock's settings.
                        A div (not a button) so it stays clickable for
                        read-only users inside the disabled fieldset. */}
                    <div
                      role="button"
                      tabIndex={0}
                      aria-expanded={isOpen}
                      className="flex cursor-pointer items-center gap-2 text-sm font-semibold"
                      onClick={() => toggleCard(d.name)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          toggleCard(d.name);
                        }
                      }}
                    >
                      <ChevronDown
                        className={`h-4 w-4 shrink-0 transition-transform duration-200 ${isOpen ? "" : "-rotate-90"}`}
                      />
                      <span>{t("settings.plugin.settings.name", { name: d.name })}</span>
                      <span className="ml-auto text-xs font-normal text-muted-foreground">
                        {t("drydocks.fields.count", { count: schema.length })} ·{" "}
                        {isOpen ? t("common.hide") : t("common.show")}
                      </span>
                    </div>
                    {isOpen ? (
                    <div className="mt-3 grid gap-3 sm:grid-cols-2">
                      {schema.map((field: any) => {
                        const labelText = field.labels?.[lang] || field.label || field.key;
                        const hintText =
                          field.hints?.[lang] ||
                          field.hint ||
                          field.descriptions?.[lang] ||
                          field.description ||
                          (field.default ? `Default: ${field.default}` : "");
                        const current = saved[field.key] ?? "";
                        const type = String(field.type || "text").toLowerCase();
                        return (
                          <Field key={field.key} label={labelText} hint={hintText || undefined}>
                            {type === "select" ? (
                              <Select
                                value={current || field.default || ""}
                                items={(Array.isArray(field.options) ? field.options : []).map((o: any) => ({
                                  value: String(o),
                                  label: String(o),
                                }))}
                                disabled={readOnly}
                                onValueChange={(v) => v !== null && onChange(d.name, field.key, v)}
                              >
                                <SelectTrigger className="w-full" aria-label={labelText}>
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  {(Array.isArray(field.options) ? field.options : []).map((o: any) => (
                                    <SelectItem key={String(o)} value={String(o)}>
                                      {String(o)}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            ) : type === "checkbox" || type === "bool" || type === "boolean" ? (
                              <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
                                <Checkbox
                                  checked={
                                    current === "true" ||
                                    (current === "" && String(field.default ?? "") === "true")
                                  }
                                  disabled={readOnly}
                                  aria-label={labelText}
                                  onCheckedChange={(v) =>
                                    onChange(d.name, field.key, v === true ? "true" : "false")
                                  }
                                />
                                {labelText}
                              </label>
                            ) : (
                              <Input
                                type={type === "password" || type === "number" ? type : "text"}
                                value={current}
                                placeholder={
                                  type === "password" ? "" : field.placeholder || field.default || ""
                                }
                                disabled={readOnly}
                                aria-label={labelText}
                                onChange={(e) => onChange(d.name, field.key, e.target.value)}
                              />
                            )}
                          </Field>
                        );
                      })}
                    </div>
                    ) : null}
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

interface AppRepoStatus {
  name: string;
  source: string;
  path: string;
  branch?: string;
  state: string;
  apps: number;
  lastSyncedAt?: string;
  lastError?: string;
}

type AppRepoRow = { name?: string; source?: string; path?: string; branch?: string };

function AppsPanel({
  apps,
  loading,
  onOpenApps,
  repositories,
  onRepositoriesChange,
  canSync,
}: {
  apps: CatalogApp[];
  loading: boolean;
  onOpenApps: () => void;
  repositories: AppRepoRow[];
  onRepositoriesChange: (repos: AppRepoRow[]) => void;
  canSync: boolean;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();

  const statusQuery = useQuery<AppRepoStatus[]>({
    queryKey: ["app-repo-status"],
    queryFn: () => api.get<AppRepoStatus[]>("/api/apps/repositories/status"),
  });
  const statuses = statusQuery.data ?? [];

  const syncMutation = useMutation({
    mutationFn: async () =>
      api.post<AppRepoStatus[]>("/api/apps/repositories/sync", {}),
    onSuccess: (list) => {
      toast.success(t("settings.app.repo.synced"));
      void queryClient.invalidateQueries({ queryKey: ["app-repo-status"] });
      void queryClient.invalidateQueries({ queryKey: ["apps"] });
      void list;
    },
    onError: (err) =>
      toast.error(
        err instanceof ApiError ? err.body : t("settings.app.repo.state.error"),
      ),
  });

  const setRepo = (i: number, patch: Partial<AppRepoRow>) =>
    onRepositoriesChange(
      repositories.map((r, idx) => (idx === i ? { ...r, ...patch } : r)),
    );

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold">{t("settings.app.catalog")}</h2>
          <p className="text-sm text-muted-foreground">
            {t("settings.built.in.and.custom.apps.with")}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={onOpenApps}>
          {t("settings.open.apps")}
        </Button>
      </div>

      <div className="mb-4 grid gap-3 rounded-lg border p-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold">{t("settings.app.repositories")}</h3>
            <p className="text-xs text-muted-foreground">
              {t("settings.app.repositories.hint")}
            </p>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={!canSync || syncMutation.isPending}
            onClick={() => syncMutation.mutate()}
          >
            {t("settings.app.repo.sync")}
          </Button>
        </div>

        <div className="grid gap-2">
          {repositories.map((repo, i) => {
            const st = statuses[i];
            return (
              <div key={i} className="grid gap-2 rounded-md border p-2">
                <div className="grid gap-2 sm:grid-cols-2">
                  <div className="grid content-start gap-1.5">
                    <Label>{t("settings.app.repo.name")}</Label>
                    <Input
                      value={repo.name || ""}
                      placeholder="my-apps"
                      aria-label={t("settings.app.repo.name")}
                      onChange={(e) => setRepo(i, { name: e.target.value })}
                    />
                  </div>
                  <div className="grid content-start gap-1.5">
                    <Label>{t("settings.app.repo.source")}</Label>
                    <Input
                      value={repo.source || ""}
                      placeholder="https://github.com/org/apps.git or C:\apps"
                      aria-label={t("settings.app.repo.source")}
                      onChange={(e) => setRepo(i, { source: e.target.value })}
                    />
                  </div>
                  <div className="grid content-start gap-1.5">
                    <Label>{t("settings.app.repo.path")}</Label>
                    <Input
                      value={repo.path || ""}
                      placeholder="apps"
                      aria-label={t("settings.app.repo.path")}
                      onChange={(e) => setRepo(i, { path: e.target.value })}
                    />
                  </div>
                  <div className="grid content-start gap-1.5">
                    <Label>{t("settings.app.repo.branch")}</Label>
                    <Input
                      value={repo.branch || ""}
                      placeholder="main"
                      aria-label={t("settings.app.repo.branch")}
                      onChange={(e) => setRepo(i, { branch: e.target.value })}
                    />
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() =>
                      onRepositoriesChange(
                        repositories.filter((_, idx) => idx !== i),
                      )
                    }
                  >
                    {t("settings.app.repo.remove")}
                  </Button>
                  {st ? (
                    <span className="text-xs text-muted-foreground">
                      {t(`settings.app.repo.state.${st.state}`)} ·{" "}
                      {t("settings.app.repo.apps", { count: st.apps })}
                      {st.lastSyncedAt
                        ? ` · ${t("settings.app.repo.last.synced")}: ${new Date(st.lastSyncedAt).toLocaleString()}`
                        : ""}
                    </span>
                  ) : null}
                </div>
                {st?.state === "error" && st.lastError ? (
                  <p className="break-words text-xs text-destructive">{st.lastError}</p>
                ) : null}
              </div>
            );
          })}
        </div>

        <div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              onRepositoriesChange([
                ...repositories,
                { name: "", source: "", path: "", branch: "" },
              ])
            }
          >
            {t("settings.app.repo.add")}
          </Button>
        </div>
      </div>
      {loading ? (
        <p className="text-sm text-muted-foreground">{t("settings.loading.apps")}</p>
      ) : apps.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("settings.no.apps.in.the.catalog")}</p>
      ) : (
        <div>
          {apps.map((app) => (
            <div key={app.id} className="flex flex-wrap items-baseline gap-2 border-b py-2">
              <strong>{app.name || app.id}</strong>
              <span className="text-xs text-muted-foreground">
                (
                {app.builtIn
                  ? "built-in"
                  : app.source
                    ? `remote ${app.source.replace(/^repo:/, "")}`
                    : "custom"}
                , {app.type || "app"}
                {app.category ? `, ${app.category}` : ""})
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
