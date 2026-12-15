import { useState } from "react";
import { ArrowLeft, Globe, Plus, Settings, Trash2 } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useAuth } from "@/auth/AuthProvider";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { statusLabelKey } from "@/lib/cluster";
import { usePermission, PERMS } from "@/lib/perms";
import { StringListField } from "@/features/clusters/SchemaField";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { ScopedBarrelmenSection } from "@/features/barrelmen/ScopedBarrelmenSection";

function errText(err: unknown): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string };
      return parsed.error ?? err.body;
    } catch {
      return err.body;
    }
  }
  return err instanceof Error ? err.message : String(err);
}

interface DomainCluster {
  id: string;
  name: string;
  status: string;
  platform: string;
  kubernetesVersion?: string;
  nodeCount: number;
  nodes?: string[];
  domain: string;
}

interface DomainSummary {
  domain: string;
  description?: string;
  managed: boolean;
  users?: string[];
  groups?: string[];
  localGroups?: string[];
  clusterCount: number;
  nodeCount: number;
  clusters: DomainCluster[];
}

interface DomainApp {
  clusterId: string;
  clusterName: string;
  kind: string;
  name: string;
  namespace: string;
  chart?: string;
  chartVersion?: string;
  appVersion?: string;
  status?: string;
  url?: string;
}

interface DomainUser {
  username: string;
  subject?: string;
  provider?: string;
  groups?: string[];
  jobs: number;
  lastActiveAt?: string;
}

interface DomainError {
  clusterId: string;
  clusterName: string;
  error: string;
}

interface DomainDetail {
  domain: string;
  description?: string;
  managed: boolean;
  clusters: DomainCluster[];
  apps: DomainApp[];
  users: DomainUser[];
  assignedUsers?: string[];
  members?: string[];
  groups?: string[];
  localGroups?: string[];
  errors?: DomainError[];
}

function formatTime(iso: string | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

/**
 * Domains view: clusters grouped by domain. Selecting a domain
 * inspects it — its clusters, the applications installed on them,
 * and the users who operate them (from job history).
 */
export function DomainsView() {
  const { t } = useT();
  const { me } = useAuth();
  const queryClient = useQueryClient();
  const [selected, setSelected] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [newDescription, setNewDescription] = useState("");
  const [newUserIDs, setNewUserIDs] = useState<string[]>([]);
  const [newGroups, setNewGroups] = useState("");
  const [newLocalGroups, setNewLocalGroups] = useState<string[]>([]);
  const [settingsTarget, setSettingsTarget] = useState<{
    domain: string;
    description?: string;
    users?: string[];
    groups?: string[];
    localGroups?: string[];
    managed: boolean;
  } | null>(null);
  const [editDescription, setEditDescription] = useState("");
  const [editUserIDs, setEditUserIDs] = useState<string[]>([]);
  const [editGroups, setEditGroups] = useState("");
  const [editLocalGroups, setEditLocalGroups] = useState<string[]>([]);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const canWrite = usePermission(PERMS.domainsWrite);
  const canReadDomainBarrelmen = usePermission(PERMS.barrelmenDomainRead);
  const canWriteDomainBarrelmen = usePermission(PERMS.barrelmenDomainWrite);
  const canReadUsers = usePermission(PERMS.usersRead);

  const domainsQuery = useQuery<DomainSummary[]>({
    queryKey: ["domains"],
    queryFn: () => api.get<DomainSummary[]>("/api/domains"),
  });
  const detailQuery = useQuery<DomainDetail>({
    queryKey: ["domain", selected],
    queryFn: () =>
      api.get<DomainDetail>(`/api/domains/${encodeURIComponent(selected || "")}`),
    enabled: selected !== null,
  });
  const usersQuery = useQuery<{
    users?: { id: string; username: string; groups?: string[] }[];
  }>({
    queryKey: ["users"],
    queryFn: () =>
      api.get<{ users?: { id: string; username: string; groups?: string[] }[] }>("/api/users"),
    enabled: canReadUsers,
    retry: false,
  });
  const directoryUsers = usersQuery.data?.users ?? [];
  const groupsQuery = useQuery<{
    groups?: { name: string; description?: string }[];
  }>({
    queryKey: ["groups"],
    queryFn: () =>
      api.get<{ groups?: { name: string; description?: string }[] }>("/api/groups"),
    enabled: canReadUsers,
    retry: false,
  });
  const directoryGroups = groupsQuery.data?.groups ?? [];

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["domains"] });
    void queryClient.invalidateQueries({ queryKey: ["domain"] });
  };

  const createMutation = useMutation({
    mutationFn: async () =>
      api.post<{ name: string }>("/api/domains", {
        name: newName.trim(),
        description: newDescription.trim(),
        users: newUserIDs,
        groups: newGroups
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean),
        localGroups: newLocalGroups,
      }),
    onSuccess: (resp) => {
      toast.success(t("domains.created", { name: resp.name }));
      setCreateOpen(false);
      setNewName("");
      setNewDescription("");
      setNewUserIDs([]);
      setNewGroups("");
      setNewLocalGroups([]);
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteMutation = useMutation({
    mutationFn: async (name: string) =>
      api.del(`/api/domains/${encodeURIComponent(name)}`),
    onSuccess: (_data, name) => {
      toast.success(t("domains.deleted", { name }));
      setSelected(null);
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const openSettings = (target: {
    domain: string;
    description?: string;
    users?: string[];
    groups?: string[];
    localGroups?: string[];
    managed: boolean;
  }) => {
    setSettingsTarget(target);
    setEditDescription(target.description ?? "");
    setEditUserIDs(target.users ?? []);
    setEditGroups((target.groups ?? []).join(", "));
    setEditLocalGroups(target.localGroups ?? []);
  };

  const updateMutation = useMutation({
    mutationFn: async () =>
      api.put(`/api/domains/${encodeURIComponent(settingsTarget?.domain ?? "")}`, {
        description: editDescription.trim(),
        users: editUserIDs,
        groups: editGroups
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean),
        localGroups: editLocalGroups,
      }),
    onSuccess: () => {
      toast.success(t("domains.settings.saved", { name: settingsTarget?.domain ?? "" }));
      setSettingsTarget(null);
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const askDelete = (name: string) => {
    setConfirm({
      title: t("domains.delete"),
      message: t("domains.delete.confirm", { name }),
      confirmText: t("domains.delete"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteMutation.mutateAsync(name);
      },
    });
  };

  const createDialog = (
    <>
      <Dialog
        open={createOpen}
        onOpenChange={(next) => {
          if (!next) setCreateOpen(false);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t("domains.new")}</DialogTitle>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="grid gap-1.5">
              <Label>{t("domains.name")}</Label>
              <Input
                value={newName}
                placeholder="prod.k8s.local"
                aria-label={t("domains.name")}
                onChange={(e) => setNewName(e.target.value)}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("domains.description.label")}</Label>
              <Textarea
                rows={2}
                value={newDescription}
                aria-label={t("domains.description.label")}
                onChange={(e) => setNewDescription(e.target.value)}
              />
            </div>
            {canReadUsers ? (
              <div className="grid gap-1.5">
                <Label>{t("domains.users.label")}</Label>
                <p className="text-xs text-muted-foreground">{t("domains.users.hint")}</p>
                {directoryUsers.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.users.empty")}</p>
                ) : (
                <div className="max-h-40 space-y-1 overflow-y-auto rounded-md border p-2">
                    {directoryUsers.map((u) => (
                      <label key={u.id} className="flex cursor-pointer items-center gap-2 text-sm">
                        <Checkbox
                          checked={newUserIDs.includes(u.id)}
                          aria-label={u.username}
                          onCheckedChange={(v) =>
                            setNewUserIDs((prev) =>
                              v === true ? [...prev, u.id] : prev.filter((x) => x !== u.id),
                            )
                          }
                        />
                        <span>{u.username}</span>
                        {u.groups && u.groups.length > 0 ? (
                          <span className="text-xs text-muted-foreground">
                            {u.groups.join(", ")}
                          </span>
                        ) : null}
                      </label>
                    ))}
                </div>
                )}
              </div>
            ) : null}
            <div className="grid gap-1.5">
              <p className="text-xs text-muted-foreground">{t("domains.groups.hint")}</p>
              <StringListField
                field={{
                  key: "groups",
                  label: t("domains.groups.label"),
                  type: "stringlist",
                  placeholder: "prod-team",
                }}
                labelText={t("domains.groups.label")}
                value={newGroups}
                onChange={setNewGroups}
              />
            </div>
            {canReadUsers ? (
              <div className="grid gap-1.5">
                <Label>{t("domains.local.groups.label")}</Label>
                <p className="text-xs text-muted-foreground">{t("domains.local.groups.hint")}</p>
                {directoryGroups.length === 0 ? (
                  <p className="text-sm text-muted-foreground">—</p>
                ) : (
                  <div className="max-h-40 space-y-1 overflow-y-auto rounded-md border p-2">
                    {directoryGroups.map((g) => (
                      <label key={g.name} className="flex cursor-pointer items-center gap-2 text-sm">
                        <Checkbox
                          checked={newLocalGroups.includes(g.name)}
                          aria-label={g.name}
                          onCheckedChange={(v) =>
                            setNewLocalGroups((prev) =>
                              v === true ? [...prev, g.name] : prev.filter((x) => x !== g.name),
                            )
                          }
                        />
                        <span>{g.name}</span>
                        {g.description ? (
                          <span className="text-xs text-muted-foreground">{g.description}</span>
                        ) : null}
                      </label>
                    ))}
                  </div>
                )}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>
              {t("settings.cancel")}
            </Button>
            <Button
              disabled={!newName.trim() || createMutation.isPending}
              onClick={() => createMutation.mutate()}
            >
              {t("domains.create")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </>
  );

  const settingsDialog = settingsTarget ? (
    <Dialog
      open={settingsTarget !== null}
      onOpenChange={(next) => {
        if (!next) setSettingsTarget(null);
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t("domains.settings.title")} — {settingsTarget.domain}
          </DialogTitle>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label>{t("domains.description.label")}</Label>
            <Textarea
              rows={2}
              value={editDescription}
              aria-label={t("domains.description.label")}
              onChange={(e) => setEditDescription(e.target.value)}
            />
          </div>
          {canReadUsers ? (
            <div className="grid gap-1.5">
              <Label>{t("domains.users.label")}</Label>
              <p className="text-xs text-muted-foreground">{t("domains.users.hint")}</p>
              {directoryUsers.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t("domains.users.empty")}</p>
              ) : (
                <div className="max-h-40 space-y-1 overflow-y-auto rounded-md border p-2">
                  {directoryUsers.map((u) => (
                    <label key={u.id} className="flex cursor-pointer items-center gap-2 text-sm">
                      <Checkbox
                        checked={editUserIDs.includes(u.id)}
                        aria-label={u.username}
                        onCheckedChange={(v) =>
                          setEditUserIDs((prev) =>
                            v === true ? [...prev, u.id] : prev.filter((x) => x !== u.id),
                          )
                        }
                      />
                      <span>{u.username}</span>
                      {u.groups && u.groups.length > 0 ? (
                        <span className="text-xs text-muted-foreground">
                          {u.groups.join(", ")}
                        </span>
                      ) : null}
                    </label>
                  ))}
                </div>
              )}
            </div>
          ) : null}
          <div className="grid gap-1.5">
            <p className="text-xs text-muted-foreground">{t("domains.groups.hint")}</p>
            <StringListField
              field={{
                key: "groups",
                label: t("domains.groups.label"),
                type: "stringlist",
                placeholder: "prod-team",
              }}
              labelText={t("domains.groups.label")}
              value={editGroups}
              onChange={setEditGroups}
            />
          </div>
          {canReadUsers ? (
            <div className="grid gap-1.5">
              <Label>{t("domains.local.groups.label")}</Label>
              <p className="text-xs text-muted-foreground">{t("domains.local.groups.hint")}</p>
              {directoryGroups.length === 0 ? (
                <p className="text-sm text-muted-foreground">—</p>
              ) : (
                <div className="max-h-40 space-y-1 overflow-y-auto rounded-md border p-2">
                  {directoryGroups.map((g) => (
                    <label key={g.name} className="flex cursor-pointer items-center gap-2 text-sm">
                      <Checkbox
                        checked={editLocalGroups.includes(g.name)}
                        aria-label={g.name}
                        onCheckedChange={(v) =>
                          setEditLocalGroups((prev) =>
                            v === true ? [...prev, g.name] : prev.filter((x) => x !== g.name),
                          )
                        }
                      />
                      <span>{g.name}</span>
                      {g.description ? (
                        <span className="text-xs text-muted-foreground">{g.description}</span>
                      ) : null}
                    </label>
                  ))}
                </div>
              )}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setSettingsTarget(null)}>
            {t("settings.cancel")}
          </Button>
          <Button
            disabled={updateMutation.isPending}
            onClick={() => updateMutation.mutate()}
          >
            {t("domains.settings.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  ) : null;

  if (selected) {
    const detail = detailQuery.data;
    return (
      <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
        <div className="rounded-lg border bg-card p-5">
          <div className="mb-4 flex flex-wrap items-center gap-3">
            <Button variant="outline" size="sm" className="gap-1" onClick={() => setSelected(null)}>
              <ArrowLeft className="h-4 w-4" />
              {t("domains.back")}
            </Button>
            <h1 className="flex items-center gap-2 text-lg font-semibold">
              <Globe className="h-5 w-5" />
              {selected}
            </h1>
            {canWrite && detail?.managed ? (
              <Button
                variant="outline"
                size="sm"
                className="ml-auto gap-1"
                onClick={() =>
                  openSettings({
                    domain: detail.domain,
                    description: detail.description,
                    users: detail.assignedUsers,
                    groups: detail.groups,
                    localGroups: detail.localGroups,
                    managed: detail.managed,
                  })
                }
              >
                <Settings className="h-4 w-4" />
                {t("domains.settings.button")}
              </Button>
            ) : null}
            {canWrite && detail?.managed && detail.clusters.length === 0 ? (
              <Button
                variant="destructive"
                size="sm"
                className="gap-1"
                disabled={deleteMutation.isPending}
                onClick={() => askDelete(detail.domain)}
              >
                <Trash2 className="h-4 w-4" />
                {t("domains.delete")}
              </Button>
            ) : null}
          </div>
          {detail?.description ? (
            <p className="mb-4 text-sm text-muted-foreground">{detail.description}</p>
          ) : null}

          {detailQuery.isPending ? (
            <p className="text-sm text-muted-foreground">…</p>
          ) : detailQuery.isError ? (
            <p className="text-sm text-destructive">
              {detailQuery.error instanceof Error ? detailQuery.error.message : ""}
            </p>
          ) : detail ? (
            <div className="grid gap-6">
              {detail.errors && detail.errors.length > 0 ? (
                <section className="rounded-lg border border-[var(--danger)] p-4">
                  <h2 className="mb-2 text-sm font-semibold text-[var(--danger)]">
                    {t("domains.inspection.errors")}
                  </h2>
                  <ul className="grid gap-1 text-sm">
                    {detail.errors.map((e, i) => (
                      <li key={i}>
                        <span className="font-medium">{e.clusterName}</span>:{" "}
                        <span className="break-words text-muted-foreground">{e.error}</span>
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.clusters")} ({detail.clusters.length})
                </h2>
                <div className="grid gap-3">
                  {detail.clusters.map((c) => {
                    const key = statusLabelKey(c.status);
                    return (
                      <div key={c.id} className="rounded-md border p-3">
                        <div className="flex flex-wrap items-center gap-2">
                          <a
                            className="font-semibold text-[var(--accent-blue-light)] hover:underline"
                            href={`/cluster?name=${encodeURIComponent(c.id)}`}
                          >
                            {c.name}
                          </a>
                          <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold">
                            {key ? t(key) : c.status}
                          </span>
                          <span className="text-xs text-muted-foreground">{c.platform}</span>
                          {c.kubernetesVersion ? (
                            <span className="text-xs text-muted-foreground">{c.kubernetesVersion}</span>
                          ) : null}
                          <span className="text-xs text-muted-foreground">
                            {t("domains.nodes")}: {c.nodeCount}
                          </span>
                        </div>
                        {c.nodes && c.nodes.length > 0 ? (
                          <div className="mt-2 flex flex-wrap gap-1.5">
                            {c.nodes.map((n) => (
                              <span
                                key={n}
                                className="rounded-full border border-border px-2 py-0.5 text-[11px]"
                              >
                                {n}
                              </span>
                            ))}
                          </div>
                        ) : null}
                      </div>
                    );
                  })}
                </div>
              </section>

              {canReadDomainBarrelmen ? (
                <section>
                  <h2 className="mb-1 text-base font-semibold">
                    {t("barrelmen.domainScopeTitle")}
                  </h2>
                  <p className="mb-3 text-xs text-muted-foreground">
                    {t("barrelmen.domainScopeHint")}
                  </p>
                  <ScopedBarrelmenSection
                    key={`domain:${detail.domain}`}
                    getPath={`/api/domains/${encodeURIComponent(detail.domain)}/barrelmen`}
                    putPath={`/api/domains/${encodeURIComponent(detail.domain)}/barrelmen`}
                    testPathBase={`/api/domains/${encodeURIComponent(detail.domain)}/barrelmen`}
                    canWrite={canWriteDomainBarrelmen}
                  />
                </section>
              ) : null}

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.installed.apps")} ({detail.apps.length})
                </h2>
                {detail.apps.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.apps")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <table className="w-full text-left text-sm">
                      <thead>
                        <tr className="border-b bg-muted/50 text-xs uppercase">
                          <th className="px-3 py-2">{t("domains.cluster")}</th>
                          <th className="px-3 py-2">{t("domains.app")}</th>
                          <th className="px-3 py-2">{t("domains.kind")}</th>
                          <th className="px-3 py-2">{t("domains.namespace")}</th>
                          <th className="px-3 py-2">{t("domains.chart")}</th>
                          <th className="px-3 py-2">{t("domains.version")}</th>
                          <th className="px-3 py-2">{t("domains.status")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {detail.apps.map((app, i) => (
                          <tr key={i} className="border-b last:border-0">
                            <td className="px-3 py-2">{app.clusterName}</td>
                            <td className="px-3 py-2 font-medium">
                              {app.url ? (
                                <a
                                  className="text-[var(--accent-blue-light)] hover:underline"
                                  href={app.url}
                                  target="_blank"
                                  rel="noreferrer"
                                >
                                  {app.name}
                                </a>
                              ) : (
                                app.name
                              )}
                            </td>
                            <td className="px-3 py-2">{app.kind}</td>
                            <td className="px-3 py-2">{app.namespace}</td>
                            <td className="px-3 py-2">{app.chart || "—"}</td>
                            <td className="px-3 py-2">
                              {app.chartVersion || app.appVersion || "—"}
                            </td>
                            <td className="px-3 py-2">{app.status || "—"}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>

              {detail.members && detail.members.length > 0 ? (
                <section className="mb-6">
                  <h2 className="mb-2 text-base font-semibold">
                    {t("domains.members")} ({detail.members.length})
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    {detail.members.map((id) => (
                      <span
                        key={id}
                        title={id}
                        className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-xs font-medium"
                      >
                        {directoryUsers.find((u) => u.id === id)?.username ?? id.slice(0, 8)}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}

              {detail.groups && detail.groups.length > 0 ? (
                <section className="mb-6">
                  <h2 className="mb-2 text-base font-semibold">
                    {t("domains.mapped.groups")} ({detail.groups.length})
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    {detail.groups.map((g) => (
                      <span
                        key={g}
                        className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 font-mono text-xs"
                      >
                        {g}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}

              {detail.localGroups && detail.localGroups.length > 0 ? (
                <section className="mb-6">
                  <h2 className="mb-2 text-base font-semibold">
                    {t("domains.local.groups.label")} ({detail.localGroups.length})
                  </h2>
                  <div className="flex flex-wrap gap-1.5">
                    {detail.localGroups.map((g) => (
                      <span
                        key={g}
                        className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-xs font-medium"
                      >
                        {g}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}

              <section>
                <h2 className="mb-2 text-base font-semibold">
                  {t("domains.operating.users")} ({detail.users.length})
                </h2>
                {detail.users.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t("domains.no.users")}</p>
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <table className="w-full text-left text-sm">
                      <thead>
                        <tr className="border-b bg-muted/50 text-xs uppercase">
                          <th className="px-3 py-2">{t("jobs.username")}</th>
                          <th className="px-3 py-2">{t("jobs.provider")}</th>
                          <th className="px-3 py-2">{t("jobs.groups")}</th>
                          <th className="px-3 py-2">{t("domains.jobs")}</th>
                          <th className="px-3 py-2">{t("domains.last.active")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {detail.users.map((u) => (
                          <tr key={u.subject || u.username} className="border-b last:border-0">
                            <td className="px-3 py-2 font-medium">{u.username}</td>
                            <td className="px-3 py-2">{u.provider || "—"}</td>
                            <td className="px-3 py-2">
                              {u.groups && u.groups.length > 0 ? u.groups.join(", ") : "—"}
                            </td>
                            <td className="px-3 py-2">{u.jobs}</td>
                            <td className="px-3 py-2">{formatTime(u.lastActiveAt)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            </div>
          ) : null}
        </div>
        {createDialog}
        {settingsDialog}
      </main>
    );
  }

  const domains = domainsQuery.data ?? [];
  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="rounded-lg border bg-card p-5">
        <div className="mb-4 flex flex-wrap items-start justify-between gap-2">
          <div>
            <h1 className="text-lg font-semibold">{t("domains.title")}</h1>
            <span className="text-sm text-muted-foreground">{t("domains.description")}</span>
          </div>
          {canWrite ? (
            <Button onClick={() => setCreateOpen(true)}>
              <Plus className="mr-1 h-4 w-4" />
              {t("domains.new")}
            </Button>
          ) : null}
        </div>

        {domainsQuery.isPending ? (
          <p className="text-sm text-muted-foreground">…</p>
        ) : domainsQuery.isError ? (
          <p className="text-sm text-destructive">
            {domainsQuery.error instanceof Error ? domainsQuery.error.message : ""}
          </p>
        ) : domains.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("domains.empty")}</p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {domains.map((d) => (
              <div key={d.domain} className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4">
                <div>
                  <div className="flex items-center gap-2">
                    <Globe className="h-5 w-5 shrink-0" />
                    <span className="break-all text-base font-bold">{d.domain}</span>
                    {d.managed ? (
                      <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
                        {t("domains.managed")}
                      </span>
                    ) : null}
                  </div>
                  {d.description ? (
                    <p className="mt-1 text-sm text-muted-foreground">{d.description}</p>
                  ) : null}
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold">
                      {t("domains.clusters")}: {d.clusterCount}
                    </span>
                    <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold">
                      {t("domains.nodes")}: {d.nodeCount}
                    </span>
                  </div>
                  <div className="mt-3 flex flex-wrap gap-1.5">
                    {d.clusters.map((c) => (
                      <span
                        key={c.id}
                        className="rounded-full border border-border px-2 py-0.5 text-[11px]"
                      >
                        {c.name}
                      </span>
                    ))}
                  </div>
                </div>
                <div className="flex items-center justify-between border-t pt-2.5">
                  <span className="flex items-center gap-2">
                    <Button variant="outline" size="sm" onClick={() => setSelected(d.domain)}>
                      {t("domains.inspected")}
                    </Button>
                    {canWrite && d.managed ? (
                      <Button
                        variant="outline"
                        size="sm"
                        className="gap-1"
                        onClick={() =>
                          openSettings({
                            domain: d.domain,
                            description: d.description,
                            users: d.users,
                            groups: d.groups,
                            localGroups: d.localGroups,
                            managed: d.managed,
                          })
                        }
                      >
                        <Settings className="h-3.5 w-3.5" />
                        {t("domains.settings.button")}
                      </Button>
                    ) : null}
                  </span>
                  <span>
                    {canWrite && d.managed && d.clusterCount === 0 ? (
                      <Button
                        variant="destructive"
                        size="sm"
                        className="gap-1"
                        disabled={deleteMutation.isPending}
                        onClick={() => askDelete(d.domain)}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                        {t("domains.delete")}
                      </Button>
                    ) : null}
                  </span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
      {createDialog}
      {settingsDialog}
    </main>
  );
}
