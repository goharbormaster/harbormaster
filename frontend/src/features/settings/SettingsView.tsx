import { useEffect, useState } from "react";
import { Save } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/auth/AuthProvider";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { errText } from "@/lib/errors";
import {
  DEFAULT_NODE_AUTOSCALER,
  type DrydockInfo,
} from "@/lib/deploy";
import { useQuartermasters } from "@/components/QuartermasterSelect";
import type { BarrelmanInfo, SettingsShape } from "./types";
import { NetworksTab } from "./NetworksTab";
import { UpdatesTab } from "./UpdatesTab";
import { SessionsTab } from "./SessionsTab";
import { AutoscalerTab } from "./AutoscalerTab";
import { BarrelmenTab } from "./BarrelmenTab";
import { BinaryTab } from "./BinaryTab";
import { RepositoriesTab } from "./RepositoriesTab";
import { ServerTab } from "./ServerTab";
import { LdapTab } from "./LdapTab";
import { AuthTab } from "./AuthTab";
import { OIDCTab } from "./OIDCTab";
import { AppsTab } from "./AppsTab";
import { DrydocksTab } from "./DrydocksTab";
import { UnderlineTabs } from "@/components/UnderlineTabs";
import { PERMS, hasPermission, usePermission } from "@/lib/perms";
import { UsersPanel } from "./UsersPanel";


interface SettingsResponse {
  settings?: SettingsShape;
  pluto?: BinaryStatus;
  trivy?: BinaryStatus;
  requiresRestart?: string[];
}

/** Live byte counters of a running Pluto/Trivy binary download. */


import { collectPluginValues } from "@/features/settings/helpers";
import { TABS, isExperimentalTab, type TabId } from "@/features/settings/presets";
import type { BinaryStatus, DownloadProgress } from "@/features/settings/types";

export function SettingsView({ onNavigate }: { onNavigate: (view: string) => void }) {
  const { t } = useT();
  const { me } = useAuth();
  const queryClient = useQueryClient();
  const [tab, setTab] = useState<TabId>("server");
  const [form, setForm] = useState<SettingsShape>({});
  const [helmRepos, setHelmRepos] = useState<{ name: string; url: string }[]>([{ name: "", url: "" }]);
  const [pluginValues, setPluginValues] = useState<Record<string, Record<string, string>>>({});
  const [localUser, setLocalUser] = useState<Record<string, unknown>>({});
  // Raw comma-list text for group/scope fields (split only on save,
  // so spaces and commas remain typeable while editing).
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

  const [seeded, setSeeded] = useState(false);
  const settingsResp = settingsQuery.data;
  if (settingsResp && !seeded) {
    setSeeded(true);
    const st = settingsResp.settings || {};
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
    setPluginValues(st.plugins || {});
    const repos = st.repositories?.helmRepositories || [];
    setHelmRepos(repos.length ? repos.map((r) => ({ name: r.name || "", url: r.url || "" })) : [{ name: "", url: "" }]);
    if (settingsResp.pluto) setPlutoStatus(settingsResp.pluto);
    if (settingsResp.trivy) setTrivyStatus(settingsResp.trivy);
  }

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
        groupMappings: (form.auth?.groupMappings || []).filter(
          (m) => (m.external || "").trim() && (m.local || "").trim(),
        ),
      },
      oidc: {
        issuerURL: (form.oidc?.issuerURL || "").trim(),
        clientID: (form.oidc?.clientID || "").trim(),
        clientSecret: form.oidc?.clientSecret || "",
        redirectURL: (form.oidc?.redirectURL || "").trim(),
        scopes: form.oidc?.scopes ?? [],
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
      metrics: { enabled: Boolean(form.metrics?.enabled), historyRetentionDays: form.metrics?.historyRetentionDays ?? 7 },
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
      // A failed/pending drydocks query must not wipe stored plugin
      // settings: keep the values seeded from the server.
      plugins: drydocksQuery.data
        ? collectPluginValues(pluginValues, drydocksQuery.data)
        : pluginValues,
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
      setSeeded(false);
      void queryClient.invalidateQueries({ queryKey: ["settings"] });
    },
    onError: (err) => {
      toast.error(errText(err, t("settings.failed.to.save.settings")));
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
    } catch (err) {
      toast.error(errText(err, t("common.failed")));
    } finally {
      setDownloading(null);
    }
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
            <ServerTab
              server={form.server}
              storage={form.storage}
              metrics={form.metrics}
              onServerChange={(next) => setSection("server", next)}
              onStorageChange={(next) => setSection("storage", next)}
              onMetricsChange={(next) => setSection("metrics", next)}
            />
          ) : null}

          {tab === "auth" ? (
            <AuthTab
              value={form.auth}
              groups={localGroupNames}
              canWrite={canWrite}
              onChange={(next) => setSection("auth", next)}
            />
          ) : null}

          {tab === "sessions" ? (
            <SessionsTab
              value={form.sessions}
              onChange={(next) => setSection("sessions", next)}
            />
          ) : null}

          {tab === "oidc" ? (
            <OIDCTab value={form.oidc} onChange={(next) => setSection("oidc", next)} />
          ) : null}

          {tab === "ldap" ? (
            <LdapTab value={form.ldap} onChange={(next) => setSection("ldap", next)} />
          ) : null}

          {tab === "repositories" ? (
            <RepositoriesTab
              value={form.repositories}
              helmRepos={helmRepos}
              onHelmReposChange={setHelmRepos}
              onChange={(next) => setSection("repositories", next)}
            />
          ) : null}
          {tab === "networks" ? (
            <NetworksTab
              value={form.networks}
              quartermasters={quartermasters}
              canReadQuartermaster={canReadQuartermaster}
              onChange={(next) => setSection("networks", next)}
            />
          ) : null}
          {tab === "updates" ? (
            <UpdatesTab value={form.updates} onChange={(next) => setSection("updates", next)} />
          ) : null}

          {tab === "pluto" ? (
            <BinaryTab
              kind="pluto"
              pathValue={form.pluto?.binPath || ""}
              onPathChange={(binPath) => setSection("pluto", { ...form.pluto, binPath })}
              allowDownload={form.pluto?.allowDownload !== false}
              onAllowChange={(allowDownload) => setSection("pluto", { ...form.pluto, allowDownload })}
              status={plutoStatus}
              downloading={downloading === "pluto"}
              progress={downloadProgress.pluto}
              onDownload={() => void downloadBinary("pluto")}
            />
          ) : null}

          {tab === "trivy" ? (
            <BinaryTab
              kind="trivy"
              pathValue={form.trivy?.binPath || ""}
              onPathChange={(binPath) => setSection("trivy", { ...form.trivy, binPath })}
              allowDownload={form.trivy?.allowDownload !== false}
              onAllowChange={(allowDownload) => setSection("trivy", { ...form.trivy, allowDownload })}
              status={trivyStatus}
              downloading={downloading === "trivy"}
              progress={downloadProgress.trivy}
              onDownload={() => void downloadBinary("trivy")}
            />
          ) : null}

          {tab === "autoscaler" ? (
            <AutoscalerTab
              value={form.nodeAutoscaler}
              canWrite={canWrite}
              onChange={(next) => setSection("nodeAutoscaler", next)}
            />
          ) : null}

          {tab === "barrelmen" ? (
            <BarrelmenTab
              value={form.barrelmen}
              barrelmen={barrelmenQuery.data ?? []}
              canWrite={canWrite}
              canTest={canWriteBarrelmen}
              onTest={(name) => void sendTestBarrelman(name)}
              testingName={testBarrelman}
              onChange={(next) => setSection("barrelmen", next)}
            />
          ) : null}
        </fieldset>

        {tab === "users" ? <UsersPanel canWrite={canWriteUsers} /> : null}

        {tab === "drydocks" ? (
          <DrydocksTab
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
          <AppsTab
            repositories={form.appRepositories ?? []}
            onRepositoriesChange={(repos) => setSection("appRepositories", repos)}
            canSync={canSyncApps}
          />
        ) : null}

        <div className="mt-5 flex justify-end border-t pt-4">
          <Button disabled={!canWrite || saveMutation.isPending} onClick={() => saveMutation.mutate()}><Save />
            {saveMutation.isPending ? t("cluster.saving") : t("settings.save.settings")}
          </Button>
        </div>
    </main>
  );
}
