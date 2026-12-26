import { useState } from "react";
import { ExternalLink, Pencil, RefreshCw, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { StatusBadge } from "@/components/StatusBadge";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { useT } from "@/i18n";
import { errText } from "@/lib/errors";
import { appReleaseBadgeStatus } from "@/lib/cluster";
import type { CatalogApp, InstalledRelease, ManifestGroup } from "@/lib/apps";

const releaseKey = (r: InstalledRelease) => `${r.namespace}/${r.name}`;
const groupKey = (g: ManifestGroup) => `${g.appId}|${g.release}|${g.namespace}`;

function AccessLink({ urls }: { urls?: string[] }) {
  const { t } = useT();
  if (!urls || urls.length === 0) return null;
  return (
    <>
      {urls.map((url) => {
        let label = url;
        try {
          label = new URL(url).host || url;
        } catch {
          /* keep raw */
        }
        return (
          <a
            key={url}
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            title={t("apps.open.web.ui")}
            className="mt-0.5 flex w-fit items-center gap-1 text-sm text-primary hover:underline"
          >
            <ExternalLink className="h-3.5 w-3.5" />
            {label}
          </a>
        );
      })}
    </>
  );
}

/**
 * Installed applications of one cluster: Helm releases and
 * manifest/kustomize groups, with sortable headers, multi-select for bulk
 * uninstall/delete, and their row actions.
 */
export function InstalledAppsTables({
  releases,
  manifestGroups,
  byId,
  canUninstall,
  inspectable,
  releasesLoading,
  statusText,
  onRefresh,
  releasesError,
  manifestsLoading,
  manifestsError,
  onOpenNamespace,
  onUninstallRelease,
  onEditValues,
  onUninstallGroup,
  onBulkUninstall,
  onBulkDeleteGroups,
}: {
  releases: InstalledRelease[];
  manifestGroups: ManifestGroup[];
  byId: Map<string, CatalogApp>;
  canUninstall: boolean;
  inspectable: boolean;
  releasesLoading: boolean;
  statusText: string;
  onRefresh: () => void;
  releasesError?: unknown;
  manifestsLoading: boolean;
  manifestsError?: unknown;
  onOpenNamespace?: (namespace: string) => void;
  onUninstallRelease: (release: InstalledRelease) => void;
  onEditValues: (release: InstalledRelease) => void;
  onUninstallGroup: (group: ManifestGroup) => void;
  onBulkUninstall: (releases: InstalledRelease[]) => void;
  onBulkDeleteGroups: (groups: ManifestGroup[]) => void;
}) {
  const { t } = useT();
  const releaseSort = useTableSort<"name" | "namespace" | "chart" | "appVersion" | "status">("name");
  const groupSort = useTableSort<"app" | "release" | "namespace" | "objects">("app");
  const [selectedReleases, setSelectedReleases] = useState<Set<string>>(new Set());
  const [selectedGroups, setSelectedGroups] = useState<Set<string>>(new Set());

  const sortedReleases = sortRows(releases, releaseSort.sortDir, (r) => {
    switch (releaseSort.sortKey) {
      case "namespace":
        return r.namespace ?? "";
      case "chart":
        return r.chart ?? "";
      case "appVersion":
        return r.appVersion ?? "";
      case "status":
        return r.status ?? "";
      default:
        return r.name ?? "";
    }
  });
  const sortedGroups = sortRows(manifestGroups, groupSort.sortDir, (g) => {
    switch (groupSort.sortKey) {
      case "release":
        return g.release ?? "";
      case "namespace":
        return g.namespace ?? "";
      case "objects":
        return g.objects.length;
      default:
        return byId.get(g.appId)?.name ?? g.appId;
    }
  });

  const toggleRelease = (key: string, on: boolean) =>
    setSelectedReleases((prev) => {
      const next = new Set(prev);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });
  const toggleGroup = (key: string, on: boolean) =>
    setSelectedGroups((prev) => {
      const next = new Set(prev);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });
  const allReleasesSelected =
    sortedReleases.length > 0 && sortedReleases.every((r) => selectedReleases.has(releaseKey(r)));
  const allGroupsSelected =
    sortedGroups.length > 0 && sortedGroups.every((g) => selectedGroups.has(groupKey(g)));

  return (
    <>
      {/* Installed Helm releases */}
      <section className="mb-6">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-base font-semibold">{t("apps.installed.applications")}</h3>
          <div className="flex flex-wrap gap-2">
            {canUninstall && selectedReleases.size > 0 ? (
              <Button
                variant="destructive"
                size="sm"
                className="gap-1"
                onClick={() => {
                  onBulkUninstall(releases.filter((r) => selectedReleases.has(releaseKey(r))));
                  setSelectedReleases(new Set());
                }}
              >
                <Trash2 className="h-3.5 w-3.5" />
                {t("apps.uninstall.selected.action", { count: selectedReleases.size })}
              </Button>
            ) : null}
            <Button variant="outline" size="sm" className="gap-1" onClick={onRefresh}>
              <RefreshCw className="h-3.5 w-3.5" />
              Refresh
            </Button>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
              <TableRow>
                <TableHead className="w-8">
                  <Checkbox
                    checked={allReleasesSelected}
                    aria-label={t("inspector.select.all")}
                    onCheckedChange={(v) =>
                      setSelectedReleases(
                        v === true ? new Set(sortedReleases.map(releaseKey)) : new Set(),
                      )
                    }
                  />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.release")} sortKey="name" activeKey={releaseSort.sortKey} dir={releaseSort.sortDir} onSort={releaseSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.namespace")} sortKey="namespace" activeKey={releaseSort.sortKey} dir={releaseSort.sortDir} onSort={releaseSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.chart")} sortKey="chart" activeKey={releaseSort.sortKey} dir={releaseSort.sortDir} onSort={releaseSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.app.version")} sortKey="appVersion" activeKey={releaseSort.sortKey} dir={releaseSort.sortDir} onSort={releaseSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("update.status")} sortKey="status" activeKey={releaseSort.sortKey} dir={releaseSort.sortDir} onSort={releaseSort.toggleSort} />
                </TableHead>
                <TableHead className="text-right">{t("update.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!inspectable ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    {t("apps.cluster.is.installed.helm.releases.unavailable.status", {
                      status: statusText,
                    })}
                  </TableCell>
                </TableRow>
              ) : releasesLoading ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    {t("apps.loading.installed.releases")}
                  </TableCell>
                </TableRow>
              ) : releasesError !== undefined ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    {errText(releasesError, "Unable to fetch installed apps")}
                  </TableCell>
                </TableRow>
              ) : releases.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7} className="text-muted-foreground">
                    No applications installed in this cluster yet.
                  </TableCell>
                </TableRow>
              ) : (
                sortedReleases.map((r) => (
                  <TableRow key={releaseKey(r)}>
                    <TableCell>
                      <Checkbox
                        checked={selectedReleases.has(releaseKey(r))}
                        aria-label={r.name}
                        onCheckedChange={(v) => toggleRelease(releaseKey(r), v === true)}
                      />
                    </TableCell>
                    <TableCell>
                      <strong>{r.name}</strong>
                      <AccessLink urls={r.urls ?? (r.url ? [r.url] : [])} />
                    </TableCell>
                    <TableCell>
                      <button
                        type="button"
                        className="rounded-full bg-muted px-2 py-0.5 text-xs hover:bg-accent"
                        title={r.namespace}
                        onClick={() => onOpenNamespace?.(r.namespace)}
                      >
                        {r.namespace}
                      </button>
                    </TableCell>
                    <TableCell>{r.chart}</TableCell>
                    <TableCell className="text-muted-foreground">{r.appVersion || "—"}</TableCell>
                    <TableCell>
                      <StatusBadge status={appReleaseBadgeStatus(r.status)} label={r.status} />
                    </TableCell>
                    <TableCell>
                      <div className="flex justify-end gap-1">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          title={t("apps.values.edit")}
                          aria-label={t("apps.values.edit")}
                          onClick={() => onEditValues(r)}
                        >
                          <Pencil className="h-4 w-4" />
                        </Button>
                        {canUninstall ? (
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            className="text-destructive hover:text-destructive"
                            title="Uninstall"
                            aria-label="Uninstall"
                            onClick={() => onUninstallRelease(r)}
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        ) : null}
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>
      </section>

      {/* Installed manifest/kustomize apps */}
      <section className="mb-6">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-base font-semibold">{t("common.manifest.kustomize.apps")}</h3>
            <span className="text-sm text-muted-foreground">
              Objects installed from labeled manifests (<code>{t("apps.harbormaster.io.app")}</code>) —
              deletable by label.
            </span>
          </div>
          {canUninstall && selectedGroups.size > 0 ? (
            <Button
              variant="destructive"
              size="sm"
              className="gap-1"
              onClick={() => {
                onBulkDeleteGroups(manifestGroups.filter((g) => selectedGroups.has(groupKey(g))));
                setSelectedGroups(new Set());
              }}
            >
              <Trash2 className="h-3.5 w-3.5" />
              {t("inspector.delete.selected.action", { count: selectedGroups.size })}
            </Button>
          ) : null}
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
              <TableRow>
                <TableHead className="w-8">
                  <Checkbox
                    checked={allGroupsSelected}
                    aria-label={t("inspector.select.all")}
                    onCheckedChange={(v) =>
                      setSelectedGroups(
                        v === true ? new Set(sortedGroups.map(groupKey)) : new Set(),
                      )
                    }
                  />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.app")} sortKey="app" activeKey={groupSort.sortKey} dir={groupSort.sortDir} onSort={groupSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.release")} sortKey="release" activeKey={groupSort.sortKey} dir={groupSort.sortDir} onSort={groupSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.namespace")} sortKey="namespace" activeKey={groupSort.sortKey} dir={groupSort.sortDir} onSort={groupSort.toggleSort} />
                </TableHead>
                <TableHead>
                  <SortHeader label={t("apps.objects")} sortKey="objects" activeKey={groupSort.sortKey} dir={groupSort.sortDir} onSort={groupSort.toggleSort} />
                </TableHead>
                <TableHead className="text-right">{t("update.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!inspectable ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    {t("apps.cluster.is.manifest.apps.unavailable.status", { status: statusText })}
                  </TableCell>
                </TableRow>
              ) : manifestsLoading ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    {t("apps.loading.manifest.apps")}
                  </TableCell>
                </TableRow>
              ) : manifestsError !== undefined ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    {errText(manifestsError, "Unable to fetch manifest apps")}
                  </TableCell>
                </TableRow>
              ) : manifestGroups.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    No manifest or kustomize apps installed (no labeled objects found).
                  </TableCell>
                </TableRow>
              ) : (
                sortedGroups.map((g) => {
                  const dep = byId.get(g.appId);
                  const kinds = [...new Set(g.objects.map((o) => o.kind))].join(", ");
                  const gurl = (g.objects.find((o) => o.url) || {}).url || "";
                  return (
                    <TableRow key={groupKey(g)}>
                      <TableCell>
                        <Checkbox
                          checked={selectedGroups.has(groupKey(g))}
                          aria-label={g.appId}
                          onCheckedChange={(v) => toggleGroup(groupKey(g), v === true)}
                        />
                      </TableCell>
                      <TableCell>
                        {dep?.iconDataURL ? (
                          <img
                            src={dep.iconDataURL}
                            alt=""
                            className="mr-2 inline h-6 w-6 rounded-md object-cover align-[-6px]"
                          />
                        ) : null}
                        <strong>{dep?.name || g.appId}</strong>
                        <AccessLink urls={gurl ? [gurl] : []} />
                      </TableCell>
                      <TableCell>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{g.release}</span>
                      </TableCell>
                      <TableCell>
                        {g.namespace ? (
                          <button
                            type="button"
                            className="rounded-full bg-muted px-2 py-0.5 text-xs hover:bg-accent"
                            title={g.namespace}
                            onClick={() => onOpenNamespace?.(g.namespace)}
                          >
                            {g.namespace}
                          </button>
                        ) : (
                          <span className="rounded-full bg-muted px-2 py-0.5 text-xs">—</span>
                        )}
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {g.objects.length} ({kinds})
                      </TableCell>
                      <TableCell>
                        <div className="flex justify-end gap-1">
                          {canUninstall ? (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="text-destructive hover:text-destructive"
                              title={t("apps.delete")}
                              aria-label={t("apps.delete")}
                              onClick={() => onUninstallGroup(g)}
                            >
                              <Trash2 className="h-4 w-4" />
                            </Button>
                          ) : null}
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
    </>
  );
}
