import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { cn } from "@/lib/utils";

/** Groups seeded at startup with role-driven grants (read-only checklist). */
const BUILTIN_GROUP_NAMES = new Set(["admin", "operator", "user"]);

export interface DirectoryUser {
  id: string;
  username: string;
  email?: string;
  displayName?: string;
  firstName?: string;
  lastName?: string;
  title?: string;
  bio?: string;
  disabled?: boolean;
  groups?: string[];
  lastLoginAt?: string;
}

export interface DirectoryGroup {
  name: string;
  description?: string;
  permissions?: string[];
  roles?: string[];
}

interface ApiToken {
  id: string;
  label?: string;
  createdAt?: string;
  lastUsedAt?: string;
  revoked?: boolean;
}

function errMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string; message?: string };
      return parsed.error ?? parsed.message ?? fallback;
    } catch {
      return err.body || fallback;
    }
  }
  return fallback;
}

function formatDate(iso: string | undefined, neverLabel: string): string {
  if (!iso) return neverLabel;
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

function Chips({ names }: { names: string[] }) {
  if (!names.length) return null;
  return (
    <div className="mt-1 flex flex-wrap gap-1">
      {names.map((n) => (
        <span
          key={n}
          className="rounded-full border border-border px-2 py-0.5 text-xs text-muted-foreground"
        >
          {n}
        </span>
      ))}
    </div>
  );
}

function CheckboxList({
  names,
  selected,
  onChange,
}: {
  names: string[];
  selected: string[];
  onChange: (next: string[]) => void;
}) {
  const toggle = (name: string, checked: boolean) =>
    onChange(checked ? [...selected, name] : selected.filter((s) => s !== name));
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1">
      {names.map((name) => (
        <label key={name} className="inline-flex cursor-pointer items-center gap-1.5 text-sm">
          <Checkbox
            checked={selected.includes(name)}
            aria-label={name}
            onCheckedChange={(v) => toggle(name, v === true)}
          />
          <span>{name}</span>
        </label>
      ))}
    </div>
  );
}

const PERMISSION_ORDER = ["*", "clusters", "nodes", "resources", "apps", "drydocks", "jobs", "server", "settings", "users"];

/** Permission checklist grouped by prefix, "*" (full access) first. */
function PermissionPicker({
  permissions,
  selected,
  onChange,
  disabled,
}: {
  permissions: string[];
  selected: string[];
  onChange: (next: string[]) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const byPrefix = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const perm of permissions) {
      const prefix = perm === "*" ? "*" : perm.split(":")[0];
      if (!map.has(prefix)) map.set(prefix, []);
      map.get(prefix)!.push(perm);
    }
    const keys = [...map.keys()].sort((a, b) => {
      const ia = PERMISSION_ORDER.indexOf(a);
      const ib = PERMISSION_ORDER.indexOf(b);
      return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib) || a.localeCompare(b);
    });
    return keys.map((k) => ({ prefix: k, names: map.get(k)! }));
  }, [permissions]);

  const toggle = (name: string, checked: boolean) =>
    onChange(checked ? [...selected, name] : selected.filter((s) => s !== name));

  return (
    <div>
      {byPrefix.map(({ prefix, names }) => (
        <div key={prefix}>
          <div className="mt-2.5 mb-1 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
            {prefix === "*" ? t("settings.full.access") : `${prefix}:*`}
          </div>
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            {names.map((name) => (
              <label
                key={name}
                className={cn(
                  "inline-flex items-center gap-1.5 text-sm",
                  !disabled && "cursor-pointer",
                )}
              >
                <Checkbox
                  checked={selected.includes(name)}
                  disabled={disabled}
                  aria-label={name === "*" ? t("settings.full.access") : name}
                  onCheckedChange={(v) => toggle(name, v === true)}
                />
                <span>{name === "*" ? `${t("settings.full.access")} (*)` : name}</span>
              </label>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

interface UserForm {
  username: string;
  email: string;
  password: string;
  displayName: string;
  firstName: string;
  lastName: string;
  title: string;
  bio: string;
  disabled: boolean;
  groups: string[];
  domains: string[];
}

function emptyUserForm(): UserForm {
  return {
    username: "",
    email: "",
    password: "",
    displayName: "",
    firstName: "",
    lastName: "",
    title: "",
    bio: "",
    disabled: false,
    groups: [],
    domains: [],
  };
}

/**
 * Settings → Users & Groups panel (legacy js/settings/users.js
 * parity): managed users, groups with permission grants, group
 * memberships and per-user API tokens. All changes apply
 * immediately (no Save button); identical queries are shared with
 * the Jobs user-info enrichment.
 */
export function UsersPanel({ canWrite }: { canWrite: boolean }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [editingUserId, setEditingUserId] = useState<string | null>(null);
  const [editingGroupName, setEditingGroupName] = useState<string | null>(null);
  const [tokensForUserId, setTokensForUserId] = useState<string | null>(null);
  const [userForm, setUserForm] = useState<UserForm>(emptyUserForm);
  const [groupForm, setGroupForm] = useState({ name: "", description: "", permissions: [] as string[] });
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const canReadDomains = usePermission(PERMS.domainsRead);
  const domainsQuery = useQuery<{ domain: string; users?: string[]; groups?: string[]; localGroups?: string[]; managed?: boolean }[]>({
    queryKey: ["domains"],
    queryFn: () => api.get<{ domain: string; users?: string[]; groups?: string[]; localGroups?: string[]; managed?: boolean }[]>("/api/domains"),
    enabled: canReadDomains,
    retry: false,
  });

  const managedDomainNames = (domainsQuery.data ?? [])
    .filter((d) => d.managed)
    .map((d) => d.domain);
  const derivedDomainNames = (domainsQuery.data ?? [])
    .filter(
      (d) =>
        d.managed &&
        !userForm.domains.includes(d.domain) &&
        d.localGroups?.some((g) => userForm.groups.includes(g)),
    )
    .map((d) => d.domain);

  const usersQuery = useQuery<{ users?: DirectoryUser[] }>({
    queryKey: ["users"],
    queryFn: () => api.get<{ users?: DirectoryUser[] }>("/api/users"),
  });
  const groupsQuery = useQuery<{ groups?: DirectoryGroup[] }>({
    queryKey: ["groups"],
    queryFn: () => api.get<{ groups?: DirectoryGroup[] }>("/api/groups"),
  });
  const permsQuery = useQuery<{ permissions?: string[] }>({
    queryKey: ["permissions"],
    queryFn: () => api.get<{ permissions?: string[] }>("/api/permissions"),
  });
  const rolesQuery = useQuery<{ roles?: { name: string; permissions: string[] }[] }>({
    queryKey: ["roles"],
    queryFn: () =>
      api.get<{ roles?: { name: string; permissions: string[] }[] }>("/api/roles"),
  });
  const tokensQuery = useQuery<{ tokens?: ApiToken[] }>({
    queryKey: ["user-tokens", tokensForUserId],
    queryFn: () =>
      api.get<{ tokens?: ApiToken[] }>(
        `/api/users/${encodeURIComponent(tokensForUserId ?? "")}/tokens`,
      ),
    enabled: tokensForUserId !== null,
  });

  const users = usersQuery.data?.users ?? [];
  const groups = groupsQuery.data?.groups ?? [];
  const permissionNames = permsQuery.data?.permissions ?? [];
  const tokensList = tokensQuery.data?.tokens ?? [];
  const loadError = usersQuery.error
    ? errMessage(usersQuery.error, t("settings.failed.to.load.users"))
    : undefined;

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["users"] });
    void queryClient.invalidateQueries({ queryKey: ["groups"] });
  };

  const saveUser = useMutation({
    mutationFn: async () => {
      const payload = { ...userForm };
      if (editingUserId) {
        return api.put(`/api/users/${encodeURIComponent(editingUserId)}`, payload);
      }
      return api.post("/api/users", payload);
    },
    onSuccess: () => {
      toast.success(t("settings.user.saved"));
      setEditingUserId(null);
      invalidate();
    },
    onError: (err) => toast.error(errMessage(err, t("settings.failed.to.save.user"))),
  });

  const deleteUser = useMutation({
    mutationFn: async (user: DirectoryUser) =>
      api.del(`/api/users/${encodeURIComponent(user.id)}`),
    onSuccess: (_data, user) => {
      toast.success(t("settings.user.deleted"));
      if (editingUserId === user.id) setEditingUserId(null);
      if (tokensForUserId === user.id) setTokensForUserId(null);
      invalidate();
    },
    onError: (err) => toast.error(errMessage(err, t("settings.failed.to.delete.user"))),
  });

  const saveGroup = useMutation({
    mutationFn: async () => {
      const editing = editingGroupName
        ? groups.find((g) => g.name === editingGroupName)
        : null;
      const payload = {
        name: groupForm.name.trim(),
        description: groupForm.description.trim(),
        // Legacy role grants are preserved untouched on edit.
        roles: editing?.roles || [],
        permissions: groupForm.permissions,
      };
      if (editing) {
        return api.put(`/api/groups/${encodeURIComponent(editing.name)}`, payload);
      }
      return api.post("/api/groups", payload);
    },
    onSuccess: () => {
      toast.success(t("settings.group.saved"));
      setEditingGroupName(null);
      invalidate();
    },
    onError: (err) => toast.error(errMessage(err, t("settings.failed.to.save.group"))),
  });

  const deleteGroup = useMutation({
    mutationFn: async (group: DirectoryGroup) =>
      api.del(`/api/groups/${encodeURIComponent(group.name)}`),
    onSuccess: (_data, group) => {
      toast.success(t("settings.group.deleted"));
      if (editingGroupName === group.name) setEditingGroupName(null);
      invalidate();
    },
    onError: (err) => toast.error(errMessage(err, t("settings.failed.to.delete.group"))),
  });

  const revokeToken = useMutation({
    mutationFn: async (token: ApiToken) =>
      api.del(
        `/api/users/${encodeURIComponent(tokensForUserId ?? "")}/tokens/${encodeURIComponent(token.id)}`,
      ),
    onSuccess: () => {
      toast.success(t("settings.token.revoked"));
      void queryClient.invalidateQueries({ queryKey: ["user-tokens", tokensForUserId] });
    },
    onError: (err) => toast.error(errMessage(err, t("settings.failed.to.revoke.token"))),
  });

  const openNewUser = () => {
    setUserForm(emptyUserForm());
    setEditingUserId("");
  };
  const openEditUser = (user: DirectoryUser) => {
    setUserForm({
      username: user.username || "",
      email: user.email || "",
      password: "",
      displayName: user.displayName || "",
      firstName: user.firstName || "",
      lastName: user.lastName || "",
      title: user.title || "",
      bio: user.bio || "",
      disabled: Boolean(user.disabled),
      groups: user.groups || [],
      domains: (domainsQuery.data ?? [])
        .filter((d) => d.users?.includes(user.id))
        .map((d) => d.domain),
    });
    setEditingUserId(user.id);
  };
  const openNewGroup = () => {
    setGroupForm({ name: "", description: "", permissions: [] });
    setEditingGroupName("");
  };
  const openEditGroup = (group: DirectoryGroup) => {
    setGroupForm({
      name: group.name || "",
      description: group.description || "",
      permissions: group.permissions || [],
    });
    setEditingGroupName(group.name);
  };

  if (loadError) {
    return <p className="text-sm text-muted-foreground">{loadError}</p>;
  }
  if (usersQuery.isPending) {
    return <p className="text-sm text-muted-foreground">{t("settings.loading.users")}</p>;
  }

  const editingGroup = editingGroupName
    ? groups.find((g) => g.name === editingGroupName)
    : undefined;

  // Builtin groups (admin/operator/user) expose their effective,
  // role-derived permissions as read-only marked checkboxes.
  const isBuiltinGroup =
    !!editingGroup && BUILTIN_GROUP_NAMES.has(editingGroup.name);
  const effectiveGroupPerms = (() => {
    const eff = new Set<string>(groupForm.permissions);
    for (const roleName of editingGroup?.roles ?? []) {
      const def = (rolesQuery.data?.roles ?? []).find((r) => r.name === roleName);
      for (const p of def?.permissions ?? []) eff.add(p);
      if (roleName === "admin") eff.add("*");
    }
    return [...eff];
  })();

  return (
    <div>
      {/* Groups */}
      <div className="mb-1 flex items-center justify-between gap-3">
        <h3 className="text-base font-semibold">{t("jobs.groups")}</h3>
        {canWrite ? (
          <Button size="sm" onClick={openNewGroup}>
            {t("settings.add.group")}
          </Button>
        ) : null}
      </div>
      {groups.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("settings.no.groups.yet.create.one.to")}</p>
      ) : null}
      {groups.map((group) => {
        const memberCount = users.filter((u) => (u.groups || []).includes(group.name)).length;
        return (
          <div
            key={group.name}
            className="flex items-start justify-between gap-3 border-b py-2.5"
          >
            <div className="min-w-0">
              <div className="font-semibold">{group.name}</div>
              <div className="text-sm text-muted-foreground">
                {group.description || ""}
                {group.description ? " · " : ""}
                {memberCount} {t("settings.members")}
              </div>
              <Chips names={[...(group.permissions || []), ...(group.roles || [])]} />
            </div>
            {canWrite ? (
              <div className="flex shrink-0 gap-2">
                <Button variant="outline" size="sm" onClick={() => openEditGroup(group)}>
                  {t("settings.edit")}
                </Button>
                <Button
                  variant="destructive"
                  size="sm"
                  onClick={() =>
                    setConfirm({
                      title: t("settings.delete.group"),
                      message: t("settings.delete.group.members.will.lose.this.name", {
                        name: group.name,
                      }),
                      confirmText: t("apps.delete"),
                      variant: "danger",
                      onConfirm: async () => {
                        setConfirm(null);
                        await deleteGroup.mutateAsync(group);
                      },
                    })
                  }
                >
                  {t("apps.delete")}
                </Button>
              </div>
            ) : null}
          </div>
        );
      })}

      {editingGroupName !== null ? (
        <div className="my-2.5 rounded-lg border p-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label>{t("settings.group.name")}</Label>
              <Input
                value={groupForm.name}
                disabled={!!editingGroup}
                aria-label={t("settings.group.name")}
                onChange={(e) => setGroupForm((f) => ({ ...f, name: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("vuln.description")}</Label>
              <Input
                value={groupForm.description}
                placeholder={t("settings.description.optional")}
                aria-label={t("vuln.description")}
                onChange={(e) => setGroupForm((f) => ({ ...f, description: e.target.value }))}
              />
            </div>
          </div>
          <div className="mt-2.5 grid gap-1.5">
            <Label>{t("jobs.permissions")}</Label>
            <PermissionPicker
              permissions={permissionNames}
              selected={isBuiltinGroup ? effectiveGroupPerms : groupForm.permissions}
              disabled={isBuiltinGroup}
              onChange={(perms) => setGroupForm((f) => ({ ...f, permissions: perms }))}
            />
            {isBuiltinGroup ? (
              <p className="text-xs text-muted-foreground">
                {t("settings.builtin.group.permissions.hint")}
              </p>
            ) : null}
          </div>
          <div className="mt-3 flex gap-2">
            <Button disabled={saveGroup.isPending} onClick={() => saveGroup.mutate()}>
              {t("settings.save.group")}
            </Button>
            <Button variant="outline" onClick={() => setEditingGroupName(null)}>
              {t("settings.cancel")}
            </Button>
          </div>
        </div>
      ) : null}

      {/* Users */}
      <div className="mt-5 mb-1 flex items-center justify-between gap-3">
        <h3 className="text-base font-semibold">{t("settings.users")}</h3>
        {canWrite ? (
          <Button size="sm" onClick={openNewUser}>
            {t("settings.add.user")}
          </Button>
        ) : null}
      </div>
      {users.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("settings.no.managed.users.yet.create.one")}</p>
      ) : null}
      {users.map((user) => {
        const titleParts = [
          user.displayName && user.displayName !== user.username
            ? `${user.displayName} (${user.username})`
            : user.username,
        ];
        if (user.disabled) titleParts.push(`— ${t("jobs.disabled")}`);
        const metaBits: string[] = [];
        if (user.email) metaBits.push(user.email);
        if (user.lastLoginAt)
          metaBits.push(`${t("settings.last.login")}: ${formatDate(user.lastLoginAt, t("settings.never.used"))}`);
        return (
          <div key={user.id} className="border-b py-2.5">
            <div className="flex items-start justify-between gap-3">
              <div className="min-w-0">
                <div className="font-semibold">{titleParts.join(" ")}</div>
                {metaBits.length ? (
                  <div className="text-sm text-muted-foreground">{metaBits.join(" · ")}</div>
                ) : null}
                <Chips names={user.groups || []} />
              </div>
              <div className="flex shrink-0 gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={tokensQuery.isFetching && tokensForUserId === user.id}
                  onClick={() =>
                    setTokensForUserId((cur) => (cur === user.id ? null : user.id))
                  }
                >
                  {t("settings.api.tokens")}
                </Button>
                {canWrite ? (
                  <>
                    <Button variant="outline" size="sm" onClick={() => openEditUser(user)}>
                      {t("settings.edit")}
                    </Button>
                    <Button
                      variant="destructive"
                      size="sm"
                      onClick={() =>
                        setConfirm({
                          title: t("settings.delete.user"),
                          message: t("settings.delete.user.their.api.tokens.will.name", {
                            name: user.username,
                          }),
                          confirmText: t("apps.delete"),
                          variant: "danger",
                          onConfirm: async () => {
                            setConfirm(null);
                            await deleteUser.mutateAsync(user);
                          },
                        })
                      }
                    >
                      {t("apps.delete")}
                    </Button>
                  </>
                ) : null}
              </div>
            </div>
            {tokensForUserId === user.id ? (
              <div className="my-2.5 rounded-lg border p-3">
                <div className="mb-2 font-medium">
                  {t("settings.api.tokens.for.name", { name: user.username })}
                </div>
                {tokensQuery.isPending ? (
                  <p className="text-sm text-muted-foreground">…</p>
                ) : tokensList.length === 0 ? (
                  <p className="text-sm text-muted-foreground">
                    {t("settings.no.api.tokens.for.this.user")}
                  </p>
                ) : (
                  tokensList.map((token) => (
                    <div
                      key={token.id}
                      className="flex items-start justify-between gap-3 border-b py-2 last:border-b-0"
                    >
                      <div>
                        <div
                          className="font-semibold"
                          style={{ color: token.revoked ? "var(--muted)" : undefined }}
                        >
                          {token.label || token.id}
                        </div>
                        <div className="text-sm text-muted-foreground">
                          {t("settings.created")}: {formatDate(token.createdAt, t("settings.never.used"))} ·{" "}
                          {t("settings.last.used")}: {formatDate(token.lastUsedAt, t("settings.never.used"))}
                          {token.revoked ? ` · ${t("settings.revoked")}` : ""}
                        </div>
                      </div>
                      {canWrite && !token.revoked ? (
                        <Button
                          variant="destructive"
                          size="sm"
                          disabled={revokeToken.isPending}
                          onClick={() => revokeToken.mutate(token)}
                        >
                          {t("settings.revoke")}
                        </Button>
                      ) : null}
                    </div>
                  ))
                )}
              </div>
            ) : null}
          </div>
        );
      })}

      {editingUserId !== null ? (
        <div className="my-2.5 rounded-lg border p-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label>{t("jobs.username")}</Label>
              <Input
                value={userForm.username}
                aria-label={t("jobs.username")}
                onChange={(e) => setUserForm((f) => ({ ...f, username: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("jobs.email")}</Label>
              <Input
                type="email"
                value={userForm.email}
                placeholder={t("settings.email.optional")}
                aria-label={t("jobs.email")}
                onChange={(e) => setUserForm((f) => ({ ...f, email: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>
                {editingUserId ? t("settings.new.password.optional") : t("settings.password")}
              </Label>
              <Input
                type="password"
                autoComplete="new-password"
                value={userForm.password}
                placeholder={
                  editingUserId
                    ? t("settings.leave.empty.to.keep.current.password")
                    : t("settings.password.min.8.characters")
                }
                aria-label={t("settings.password")}
                onChange={(e) => setUserForm((f) => ({ ...f, password: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("jobs.display.name")}</Label>
              <Input
                value={userForm.displayName}
                aria-label={t("jobs.display.name")}
                onChange={(e) => setUserForm((f) => ({ ...f, displayName: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("settings.first.name")}</Label>
              <Input
                value={userForm.firstName}
                aria-label={t("settings.first.name")}
                onChange={(e) => setUserForm((f) => ({ ...f, firstName: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("settings.last.name")}</Label>
              <Input
                value={userForm.lastName}
                aria-label={t("settings.last.name")}
                onChange={(e) => setUserForm((f) => ({ ...f, lastName: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("settings.job.title")}</Label>
              <Input
                value={userForm.title}
                aria-label={t("settings.job.title")}
                onChange={(e) => setUserForm((f) => ({ ...f, title: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("settings.bio")}</Label>
              <Textarea
                rows={2}
                value={userForm.bio}
                aria-label={t("settings.bio")}
                onChange={(e) => setUserForm((f) => ({ ...f, bio: e.target.value }))}
              />
            </div>
          </div>
          <div className="mt-2.5 grid gap-1.5">
            <Label>{t("settings.group.memberships")}</Label>
            <CheckboxList
              names={groups.map((g) => g.name)}
              selected={userForm.groups}
              onChange={(next) => setUserForm((f) => ({ ...f, groups: next }))}
            />
          </div>
          {canReadDomains ? (
            <div className="mt-2.5 grid gap-1.5">
              <Label>{t("user.domains")}</Label>
              <CheckboxList
                names={managedDomainNames}
                selected={userForm.domains}
                onChange={(next) => setUserForm((f) => ({ ...f, domains: next }))}
              />
              {derivedDomainNames.length > 0 ? (
                <p className="text-xs text-muted-foreground">
                  {t("user.domains.via.groups", {
                    domains: derivedDomainNames.join(", "),
                  })}
                </p>
              ) : null}
            </div>
          ) : null}
          <label className="mt-2.5 inline-flex cursor-pointer items-center gap-2 text-sm">
            <Checkbox
              checked={userForm.disabled}
              aria-label={t("settings.disabled.block.sign.in.and.tokens")}
              onCheckedChange={(v) => setUserForm((f) => ({ ...f, disabled: v === true }))}
            />
            {t("settings.disabled.block.sign.in.and.tokens")}
          </label>
          <div className="mt-3 flex gap-2">
            <Button disabled={saveUser.isPending} onClick={() => saveUser.mutate()}>
              {t("settings.save.user")}
            </Button>
            <Button variant="outline" onClick={() => setEditingUserId(null)}>
              {t("settings.cancel")}
            </Button>
          </div>
        </div>
      ) : null}

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}
