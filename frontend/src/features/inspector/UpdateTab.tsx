import { useEffect, useMemo, useRef, useState } from "react";
import { CircleCheck, RefreshCw, Rocket } from "lucide-react";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useT } from "@/i18n";
import { usePermission, PERMS } from "@/lib/perms";
import { api } from "@/lib/api";
import type { AppJobStatus } from "@/lib/apps";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { StatusBadge } from "@/components/StatusBadge";
import { errText } from "@/lib/errors";

interface K8sOverview {
  currentVersion?: string;
  storedVersion?: string;
  upgradeSupported?: boolean;
}

interface PlutoInfo {
  available?: boolean;
  version?: string;
  source?: string;
}

interface PlutoFinding {
  kind?: string;
  name?: string;
  namespace?: string;
  filePath?: string;
  apiVersion?: string;
  removed?: boolean;
  removedIn?: string;
  deprecatedIn?: string;
  replacementApi?: string;
  catalogAppId?: string;
  catalogAppName?: string;
  release?: string;
  appNamespace?: string;
}

interface PlutoScanData {
  available?: boolean;
  error?: string;
  version?: string;
  source?: string;
  items?: PlutoFinding[];
}

interface UpdateAppRow {
  appId: string;
  appName?: string;
  kind?: string;
  release?: string;
  namespace?: string;
  installedVersion?: string;
  installedAppVersion?: string;
  latestVersion?: string;
  inCatalog?: boolean;
  updateAvailable?: boolean;
  note?: string;
}

interface UpdatesOverview {
  k8s?: K8sOverview;
  pluto?: PlutoInfo;
  external?: boolean;
  apps?: UpdateAppRow[];
}

function parseVer(v: string | undefined) {
  const m = /^v?(\d+)\.(\d+)(?:\.(\d+))?/.exec(String(v || "").trim());
  if (!m) return null;
  return { maj: Number(m[1]), min: Number(m[2]), pat: Number(m[3] || 0) };
}

function cmpVer(a: string | undefined, b: string | undefined): number {
  const pa = parseVer(a);
  const pb = parseVer(b);
  if (!pa && !pb) return 0;
  if (!pa) return -1;
  if (!pb) return 1;
  if (pa.maj !== pb.maj) return pa.maj < pb.maj ? -1 : 1;
  if (pa.min !== pb.min) return pa.min < pb.min ? -1 : 1;
  if (pa.pat !== pb.pat) return pa.pat < pb.pat ? -1 : 1;
  return 0;
}

/**
 * Cluster Update tab (legacy inspector/update.js parity): in-place
 * kubeadm K8s upgrade guarded by an automatic Pluto scan (started
 * only when a newer target is selected), ack for removed
 * apiVersions, stepwise (one minor) enforcement, plus per-app
 * updates for Helm/Kustomize/manifest apps with job polling.
 */
export function UpdateTab({
  refLabel,
  onOpenNamespace,
}: {
  refLabel: string;
  onOpenNamespace?: (namespace: string) => void;
}) {
  const { t } = useT();
  const canDeploy = usePermission(PERMS.clustersDeploy);
  const canInstall = usePermission(PERMS.appsInstall);
  const queryClient = useQueryClient();
  const [selectedTarget, setSelectedTarget] = useState("");
  const [scanResult, setScanResult] = useState<{ target: string; data: PlutoScanData } | null>(null);
  const [scanning, setScanning] = useState(false);
  const [ackRemoved, setAckRemoved] = useState(false);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const pollTimerRef = useRef<number | undefined>(undefined);

  const overviewQuery = useQuery<UpdatesOverview>({
    queryKey: ["cluster-updates", refLabel],
    queryFn: () =>
      api.get<UpdatesOverview>(`/api/clusters/${encodeURIComponent(refLabel)}/updates`),
  });
  const overview = overviewQuery.data;

  const currentVersion = overview?.k8s?.currentVersion || overview?.k8s?.storedVersion || "";
  const parsedCurrent = parseVer(currentVersion);
  const targetOptions = useMemo(() => {
    if (!parsedCurrent) return [];
    return [
      { value: `v${parsedCurrent.maj}.${parsedCurrent.min}`, label: `v${parsedCurrent.maj}.${parsedCurrent.min} (${t("update.latest.patch")})` },
      ...[1, 2, 3].map((d) => ({
        value: `v${parsedCurrent.maj}.${parsedCurrent.min + d}`,
        label: `v${parsedCurrent.maj}.${parsedCurrent.min + d}`,
      })),
    ];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [currentVersion]);

  useEffect(() => {
    if (selectedTarget && !targetOptions.some((o) => o.value === selectedTarget)) {
      setSelectedTarget("");
      setScanResult(null);
    }
  }, [targetOptions, selectedTarget]);

  const removedFindings = (scanResult?.data?.items || []).filter((f) => f.removed);
  const scanReady = !!scanResult && scanResult.target === selectedTarget && !scanning;
  const isNewer = !!selectedTarget && cmpVer(selectedTarget, currentVersion) > 0;
  const supported = !!overview?.k8s?.upgradeSupported;

  const stepwiseHint = (() => {
    const cur = parseVer(currentVersion);
    const sel = parseVer(selectedTarget);
    if (!cur || !sel) return "";
    if (sel.maj !== cur.maj) return t("update.major.version.changes.are.not.supported");
    if (sel.min - cur.min > 1) {
      return t("update.kubernetes.upgrades.go.one.minor.version.maj.next", {
        maj: cur.maj,
        next: cur.min + 1,
      });
    }
    return "";
  })();

  const hint = overview?.external
    ? t("update.external.cluster.in.place.kubernetes.upgrade")
    : stepwiseHint ||
      (selectedTarget
        ? t("update.selecting.a.newer.target.automatically.runs")
        : t("update.select.a.newer.target.version.a"));

  const plutoStatus = (() => {
    const p = overview?.pluto || {};
    const scan = scanResult?.data;
    if (scan?.available) {
      return t("update.pluto.version.source", {
        version: scan.version || p.version || "",
        source: scan.source || p.source || "",
      });
    }
    if (p.available) {
      return t("update.pluto.ready.version.source", {
        version: p.version || "",
        source: p.source || "",
      });
    }
    return t("update.pluto.will.be.downloaded.automatically.on");
  })();

  const hasRemoved = removedFindings.length > 0;
  const acked = !hasRemoved || ackRemoved;
  const upgradeDisabled = !(supported && isNewer && scanReady && !stepwiseHint && acked);
  const upgradeTitle = !supported
    ? t("update.in.place.kubernetes.upgrade.is.not")
    : !isNewer
      ? t("update.select.a.newer.target.kubernetes.version")
      : !scanReady
        ? t("update.wait.for.the.pluto.scan.of")
        : stepwiseHint || (!acked ? t("update.acknowledge.the.removed.apiversions.above.to") : "");

  const startScan = async (target: string) => {
    setScanning(true);
    setScanResult(null);
    try {
      const data = await api.post<PlutoScanData>(
        `/api/clusters/${encodeURIComponent(refLabel)}/updates/pluto-scan`,
        { targetVersion: target },
      );
      setScanResult({ target, data });
      if (!data.available) {
        toast.warning(t("update.pluto.scan.unavailable.message", { message: data.error || "" }));
      }
    } catch (err) {
      setScanResult({
        target,
        data: { available: false, error: errText(err, ""), items: [] },
      });
      toast.error(t("update.pluto.scan.failed.message", { message: errText(err, "") }));
    } finally {
      setScanning(false);
    }
  };

  const onSelectTarget = (value: string | null) => {
    const target = value || "";
    setSelectedTarget(target);
    setScanResult(null);
    setAckRemoved(false);
    if (target && cmpVer(target, currentVersion) > 0) {
      void startScan(target);
    }
  };

  const stopPolling = () => {
    if (pollTimerRef.current) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = undefined;
    }
  };

  const startJobPolling = () => {
    stopPolling();
    pollTimerRef.current = window.setInterval(async () => {
      try {
        const st = await api.get<AppJobStatus>(
          `/api/clusters/${encodeURIComponent(refLabel)}/apps/status`,
        );
        if (!st || st.state === "running") return;
        stopPolling();
        if (st.state === "completed") {
          toast.success(t("update.operation.completed.refreshing"));
        } else if (st.state === "failed") {
          toast.error(
            t("update.operation.failed.message", {
              message: st.error || st.stage || "",
            }),
          );
        }
        setScanResult(null);
        setSelectedTarget("");
        void queryClient.invalidateQueries({ queryKey: ["cluster-updates", refLabel] });
      } catch {
        /* keep polling on transient errors */
      }
    }, 2500);
  };

  useEffect(() => stopPolling, []);

  // Resume watching a still-running job on mount (best effort).
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const st = await api.get<AppJobStatus>(
          `/api/clusters/${encodeURIComponent(refLabel)}/apps/status`,
        );
        if (!cancelled && st?.state === "running") startJobPolling();
      } catch {
        /* best effort */
      }
    })();
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refLabel]);

  const k8sUpgradeMutation = useMutation({
    mutationFn: async (target: string) =>
      api.post(`/api/clusters/${encodeURIComponent(refLabel)}/updates/kubernetes`, {
        targetVersion: target,
      }),
    onSuccess: (_data, target) => {
      toast.success(t("update.kubernetes.upgrade.to.started.progress.in.tgt", { tgt: target }));
      startJobPolling();
    },
    onError: (err) =>
      toast.error(errText(err, t("update.failed.to.start.kubernetes.upgrade"))),
  });

  const askK8sUpgrade = () => {
    const target = selectedTarget;
    if (!target) return;
    setConfirm({
      title: t("update.upgrade.kubernetes"),
      message: t("update.upgrade.cluster.kubernetes.from.to.in.cur.tgt", {
        cur: currentVersion,
        tgt: target,
      }),
      confirmText: t("update.upgrade.kubernetes"),
      variant: "warn",
      onConfirm: async () => {
        setConfirm(null);
        await k8sUpgradeMutation.mutateAsync(target);
      },
    });
  };

  const appUpdateMutation = useMutation({
    mutationFn: async (input: { appId: string; release: string; namespace: string }) =>
      api.post(`/api/clusters/${encodeURIComponent(refLabel)}/updates/app`, input),
    onSuccess: (_data, vars) => {
      toast.success(
        t("update.updating.progress.in.the.logs.tab.app", { app: vars.appId }),
      );
      startJobPolling();
    },
    onError: (err) => toast.error(errText(err, t("update.failed.to.start.app.update"))),
  });

  const askUpdateApp = (input: {
    appId: string;
    appName?: string;
    release?: string;
    namespace?: string;
    latest?: string;
  }) => {
    const appName = input.appName || input.appId;
    setConfirm({
      title: t("update.update.application"),
      message: input.latest
        ? t("update.update.release.to.version.existing.helm.app.rel", {
            app: appName,
            rel: input.release || "",
            ver: input.latest,
          })
        : t("update.update.release.to.the.latest.catalog.app.rel", {
            app: appName,
            rel: input.release || "",
          }),
      confirmText: t("update.update"),
      variant: "primary",
      onConfirm: async () => {
        setConfirm(null);
        await appUpdateMutation.mutateAsync({
          appId: input.appId,
          release: input.release || "",
          namespace: input.namespace || "",
        });
      },
    });
  };

  const scanItems = scanResult?.data?.items || [];
  const removedCount = scanItems.filter((f) => f.removed).length;
  const deprecatedCount = scanItems.length - removedCount;

  return (
    <div>
      <section className="mb-6">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-base font-semibold">{t("update.kubernetes.upgrade")}</h3>
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            onClick={() => void overviewQuery.refetch()}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </Button>
        </div>
        <p className="text-sm text-muted-foreground">
          {t("update.in.place.kubeadm.upgrade.one.minor")}
        </p>

        <div className="mt-3 grid max-w-3xl gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label>{t("update.current.kubernetes.version")}</Label>
            <Input readOnly value={currentVersion || "—"} aria-label={t("update.current.kubernetes.version")} />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("update.target.kubernetes.version")}</Label>
            <Select
              value={selectedTarget}
              items={[
                { value: "", label: t("update.select.target.version") },
                ...targetOptions,
              ]}
              disabled={!supported || scanning}
              onValueChange={onSelectTarget}
            >
              <SelectTrigger className="w-full" aria-label={t("update.target.kubernetes.version")}>
                <SelectValue placeholder={t("update.select.target.version")} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="">{t("update.select.target.version")}</SelectItem>
                {targetOptions.map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <p className="mt-2 text-sm text-muted-foreground">{hint}</p>
        <p className="mt-1 text-sm text-muted-foreground">{overview ? plutoStatus : ""}</p>

        <div className="mt-3">
          {selectedTarget && scanning ? (
            <p className="text-sm text-muted-foreground">
              {t("update.scanning.with.pluto.against.kubernetes.the.tgt", { tgt: selectedTarget })}
            </p>
          ) : scanResult && scanResult.target === selectedTarget ? (
            scanResult.data.available ? (
              <div>
                <p className="mb-2 text-sm text-muted-foreground">
                  {t("update.pluto.scan.against.kubernetes.deprecated.removed.tgt.dep", {
                    tgt: selectedTarget,
                    dep: deprecatedCount,
                    rem: removedCount,
                  })}
                </p>
                {scanItems.length === 0 ? (
                  <p className="flex items-center gap-1.5 text-sm">
                    <CircleCheck className="size-4 shrink-0 text-[var(--success)]" />
                    {t("update.no.deprecated.or.removed.apiversions.found.tgt", { tgt: selectedTarget })}
                  </p>
                ) : (
                  <div className="rounded-lg border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t("update.resource")}</TableHead>
                          <TableHead>{t("update.current.apiversion")}</TableHead>
                          <TableHead>{t("update.status")}</TableHead>
                          <TableHead>{t("update.suggested.correction")}</TableHead>
                          <TableHead className="text-right">{t("update.actions")}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {scanItems.map((f, i) => {
                          const suggestionParts: string[] = [];
                          if (f.replacementApi) {
                            suggestionParts.push(
                              t("update.change.apiversion.from.to.from.to", {
                                from: f.apiVersion || "",
                                to: f.replacementApi,
                              }),
                            );
                          } else {
                            suggestionParts.push(t("update.no.replacement.apiversion.is.known.the"));
                          }
                          if (f.catalogAppId) {
                            suggestionParts.push(
                              t("update.or.update.app.to.its.latest.app", {
                                app: f.catalogAppName || f.catalogAppId,
                              }),
                            );
                          }
                          return (
                            <TableRow key={i}>
                              <TableCell>
                                <strong>{f.kind || "—"}</strong> {f.name || ""}
                                {f.namespace ? (
                                  <>
                                    <br />
                                    <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{f.namespace}</span>
                                  </>
                                ) : null}
                                {f.filePath ? (
                                  <>
                                    <br />
                                    <span className="text-xs text-muted-foreground">{f.filePath}</span>
                                  </>
                                ) : null}
                              </TableCell>
                              <TableCell>
                                <code className="text-xs">{f.apiVersion || "—"}</code>
                              </TableCell>
                              <TableCell>
                                <StatusBadge
                                  status={f.removed ? "failed" : "running"}
                                  label={
                                    f.removed
                                      ? t("update.removed.in.v", { v: f.removedIn || "?" })
                                      : t("update.deprecated.in.v", { v: f.deprecatedIn || "?" })
                                  }
                                />
                              </TableCell>
                              <TableCell className="text-sm text-muted-foreground">
                                {suggestionParts.join(" ")}
                              </TableCell>
                              <TableCell>
                                <div className="flex justify-end">
                                  {f.catalogAppId && canInstall ? (
                                    <Button
                                      size="sm"
                                      onClick={() =>
                                        askUpdateApp({
                                          appId: f.catalogAppId as string,
                                          appName: f.catalogAppName,
                                          release: f.release || "",
                                          namespace: f.appNamespace || "",
                                        })
                                      }
                                    >
                                      {t("update.apply.update")}
                                    </Button>
                                  ) : (
                                    <span className="text-sm text-muted-foreground">
                                      {t("update.manual.fix.required")}
                                    </span>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          );
                        })}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </div>
            ) : (
              <p className="text-sm text-destructive">
                {t("update.pluto.scan.unavailable.message", {
                  message: scanResult.data.error || t("update.binary.not.available"),
                })}
              </p>
            )
          ) : null}
        </div>

        {canDeploy && hasRemoved && isNewer ? (
          <label className="mt-3 inline-flex cursor-pointer items-center gap-2 text-sm">
            <Checkbox
              checked={ackRemoved}
              aria-label={t("update.upgrade.anyway.cluster.contains.resources.using")}
              onCheckedChange={(v) => setAckRemoved(v === true)}
            />
            {t("update.upgrade.anyway.cluster.contains.resources.using")}
          </label>
        ) : null}

        {canDeploy ? (
          <div className="mt-3.5">
            <Button disabled={upgradeDisabled} title={upgradeTitle} onClick={askK8sUpgrade}>
              <Rocket className="mr-1 h-4 w-4" />
              {t("update.upgrade.kubernetes")}
            </Button>
          </div>
        ) : null}
      </section>

      <section>
        <div className="mb-2">
          <h3 className="text-base font-semibold">{t("update.application.updates")}</h3>
          <span className="text-sm text-muted-foreground">
            {t("update.installed.helm.charts.kustomize.bundles.and")}
          </span>
        </div>
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("apps.app")}</TableHead>
                <TableHead>{t("apps.release")}</TableHead>
                <TableHead>{t("apps.namespace")}</TableHead>
                <TableHead>{t("update.installed.version")}</TableHead>
                <TableHead>{t("update.latest.version")}</TableHead>
                <TableHead>{t("update.status")}</TableHead>
                <TableHead className="text-right">{t("update.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {overviewQuery.isPending ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    {t("update.loading.update.information")}
                  </TableCell>
                </TableRow>
              ) : overviewQuery.isError ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    {errText(overviewQuery.error, t("update.failed.to.load.update.information"))}
                  </TableCell>
                </TableRow>
              ) : !(overview?.apps || []).length ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    {t("update.no.installed.applications.found.in.this")}
                  </TableCell>
                </TableRow>
              ) : (
                (overview?.apps || []).map((a) => {
                  const installed =
                    [a.installedVersion, a.installedAppVersion && a.installedAppVersion !== a.installedVersion ? `(${a.installedAppVersion})` : ""]
                      .filter(Boolean)
                      .join(" ") || "—";
                  return (
                    <TableRow key={`${a.appId}|${a.release}|${a.namespace}`}>
                      <TableCell>
                        <strong>{a.appName || a.appId}</strong>
                        <br />
                        <span className="text-xs text-muted-foreground">
                          {a.appId} • {String(a.kind || "").toUpperCase()}
                        </span>
                        {a.note ? (
                          <>
                            <br />
                            <span className="text-xs text-muted-foreground">{a.note}</span>
                          </>
                        ) : null}
                      </TableCell>
                      <TableCell>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{a.release || "—"}</span>
                      </TableCell>
                      <TableCell>
                        {a.namespace ? (
                          <button
                            type="button"
                            className="rounded-full bg-muted px-2 py-0.5 text-xs hover:bg-accent"
                            title={a.namespace}
                            onClick={() => onOpenNamespace?.(a.namespace ?? "")}
                          >
                            {a.namespace}
                          </button>
                        ) : (
                          <span className="rounded-full bg-muted px-2 py-0.5 text-xs">—</span>
                        )}
                      </TableCell>
                      <TableCell>{installed}</TableCell>
                      <TableCell>{a.latestVersion || "—"}</TableCell>
                      <TableCell>
                        {!a.inCatalog ? (
                          <StatusBadge status="unknown" label={t("update.not.in.catalog")} />
                        ) : a.updateAvailable ? (
                          <StatusBadge status="running" label={t("update.update.available")} />
                        ) : a.latestVersion ? (
                          <StatusBadge status="ready" label={t("update.up.to.date")} />
                        ) : (
                          <StatusBadge status="unknown" label={t("update.unknown")} />
                        )}
                      </TableCell>
                      <TableCell>
                        <div className="flex justify-end">
                          {a.inCatalog && canInstall ? (
                            <Button
                              size="sm"
                              disabled={!a.updateAvailable || appUpdateMutation.isPending}
                              onClick={() =>
                                askUpdateApp({
                                  appId: a.appId,
                                  appName: a.appName,
                                  release: a.release || "",
                                  namespace: a.namespace || "",
                                  latest: a.latestVersion || "",
                                })
                              }
                            >
                              {t("update.update")}
                            </Button>
                          ) : (
                            <span className="text-muted-foreground">—</span>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })
              )}
            </TableBody>
          </Table>
        </div>
      </section>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}
