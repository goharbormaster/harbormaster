import { useRef, useState } from "react";
import { Check, Eye, EyeOff, FolderOpen, KeyRound, Plus, Trash2, Wrench, Undo2, X } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { cn } from "@/lib/utils";

import { QuartermasterSelect } from "@/components/QuartermasterSelect";
export interface BareMetalHost {
  id: string;
  hostname: string;
  address: string;
  sshUser?: string;
  /** Write-only: "********" when a password is stored. */
  sshPassword?: string;
  /** Write-only: "********" when a key is stored. */
  sshKey?: string;
  sshPasswordQuartermasterId?: string;
  sshKeyQuartermasterId?: string;
  state: string;
  clusterId?: string;
  nodeName?: string;
  labels?: Record<string, string>;
  notes?: string;
  lastError?: string;
}

const STATE_STYLE: Record<string, string> = {
  free: "border-[color-mix(in_oklch,var(--success)_45%,transparent)] bg-[color-mix(in_oklch,var(--success)_16%,transparent)] text-[var(--success)]",
  reserved: "border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_16%,transparent)] text-[var(--warn)]",
  "in-use": "border-[color-mix(in_oklch,var(--accent-blue)_45%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_16%,transparent)] text-[var(--accent-blue)]",
  maintenance: "bg-[var(--surface-dark)] text-[var(--text)] border border-border",
  error: "border-[color-mix(in_oklch,var(--danger)_45%,transparent)] bg-[color-mix(in_oklch,var(--danger)_16%,transparent)] text-[var(--danger)]",
};

function parseLabels(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of text.split(",")) {
    const eq = part.indexOf("=");
    if (eq <= 0) continue;
    const k = part.slice(0, eq).trim();
    if (k) out[k] = part.slice(eq + 1).trim();
  }
  return out;
}

/**
 * Bare-metal host inventory (cluster Nodes tab): register
 * physical hosts with optional per-host SSH credentials (user /
 * password / PEM key overriding the cluster SSH config), watch
 * their allocation state, and hold them in maintenance. Hosts
 * are added to a cluster via the Nodes tab's Add bare-metal
 * host flow; the autoscaler never allocates them.
 */
export function BareMetalHostsPanel({ readOnly }: { readOnly?: boolean }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [hostname, setHostname] = useState("");
  const [address, setAddress] = useState("");
  const [sshUser, setSshUser] = useState("");
  const [sshPassword, setSshPassword] = useState("");
  const [sshKey, setSshKey] = useState("");
  const [addSshPasswordCredId, setAddSshPasswordCredId] = useState("");
  const [addSshKeyCredId, setAddSshKeyCredId] = useState("");
  const [sshSource, setSshSource] = useState<"cluster" | "host">("cluster");
  const [showAddPassword, setShowAddPassword] = useState(false);
  const [showCredPassword, setShowCredPassword] = useState(false);
  const addKeyFileRef = useRef<HTMLInputElement>(null);
  const credKeyFileRef = useRef<HTMLInputElement>(null);

  const onAddKeyFile = async (file: File | undefined) => {
    if (!file) return;
    setSshKey(await file.text());
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };
  const onCredKeyFile = async (file: File | undefined) => {
    if (!file) return;
    setCredKey(await file.text());
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };
  const [labelsText, setLabelsText] = useState("");
  const [notes, setNotes] = useState("");
  // Per-host credential editor (host id being edited + fields).
  const [credHostId, setCredHostId] = useState<string | null>(null);
  const [credUser, setCredUser] = useState("");
  const [credPassword, setCredPassword] = useState("");
  const [credKey, setCredKey] = useState("");
  const [credPasswordCredId, setCredPasswordCredId] = useState("");
  const [credKeyCredId, setCredKeyCredId] = useState("");
  const [credSource, setCredSource] = useState<"cluster" | "host">("cluster");
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const hostsQuery = useQuery<BareMetalHost[]>({
    queryKey: ["baremetal-hosts"],
    queryFn: () => api.get<BareMetalHost[]>("/api/baremetal-hosts"),
  });
  const hosts = hostsQuery.data ?? [];
  // Hosts store the cluster ID; the inventory shows the cluster name.
  const clustersQuery = useQuery<{ id: string; name: string }[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<{ id: string; name: string }[]>("/api/clusters"),
  });
  const clusterName = (id?: string) =>
    id ? (clustersQuery.data?.find((c) => c.id === id)?.name ?? id) : "—";

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ["baremetal-hosts"] });

  const errToast = (err: unknown, fallbackKey: string) =>
    toast.error(err instanceof ApiError ? err.body : t(fallbackKey));

  const createMutation = useMutation({
    mutationFn: async () =>
      api.post<BareMetalHost>("/api/baremetal-hosts", {
        hostname: hostname.trim(),
        address: address.trim(),
        sshUser: sshSource === "host" ? sshUser.trim() : "",
        sshPassword: sshSource === "host" && !addSshPasswordCredId ? sshPassword : "",
        sshKey: sshSource === "host" && !addSshKeyCredId ? sshKey.trim() : "",
        sshPasswordQuartermasterId: sshSource === "host" ? addSshPasswordCredId : "",
        sshKeyQuartermasterId: sshSource === "host" ? addSshKeyCredId : "",
        labels: parseLabels(labelsText),
        notes: notes.trim(),
      }),
    onSuccess: (host) => {
      toast.success(t("baremetal.added", { name: host.hostname }));
      setHostname("");
      setAddress("");
      setSshUser("");
      setSshPassword("");
      setSshKey("");
      setAddSshPasswordCredId("");
      setAddSshKeyCredId("");
      setSshSource("cluster");
      setLabelsText("");
      setNotes("");
      invalidate();
    },
    onError: (err) => errToast(err, "baremetal.added"),
  });

  const updateMutation = useMutation({
    mutationFn: async (vars: { id: string; state: string }) =>
      api.put<BareMetalHost>(`/api/baremetal-hosts/${encodeURIComponent(vars.id)}`, {
        state: vars.state,
      }),
    onSuccess: () => {
      toast.success(t("baremetal.updated"));
      invalidate();
    },
    onError: (err) => errToast(err, "baremetal.updated"),
  });

  // Per-host SSH credentials: empty password/key fields keep the
  // stored values (backend preserve semantics).
  const credsMutation = useMutation({
    mutationFn: async (id: string) =>
      api.put<BareMetalHost>(
        `/api/baremetal-hosts/${encodeURIComponent(id)}`,
        credSource === "cluster"
          ? { sshUser: "", clearSSHCredentials: true }
          : {
              sshUser: credUser.trim(),
              ...(!credPasswordCredId && credPassword ? { sshPassword: credPassword } : {}),
              ...(!credKeyCredId && credKey.trim() ? { sshKey: credKey.trim() } : {}),
              sshPasswordQuartermasterId: credPasswordCredId,
              sshKeyQuartermasterId: credKeyCredId,
            },
      ),
    onSuccess: () => {
      toast.success(t("baremetal.updated"));
      setCredHostId(null);
      invalidate();
    },
    onError: (err) => errToast(err, "baremetal.updated"),
  });

  const openCredEditor = (host: BareMetalHost) => {
    if (credHostId === host.id) {
      setCredHostId(null);
      return;
    }
    setCredHostId(host.id);
    setCredUser(host.sshUser || "");
    setCredPassword("");
    setCredKey("");
    setCredPasswordCredId(host.sshPasswordQuartermasterId || "");
    setCredKeyCredId(host.sshKeyQuartermasterId || "");
    setCredSource(
      host.sshUser ||
        host.sshPassword === "********" ||
        host.sshKey === "********" ||
        host.sshPasswordQuartermasterId ||
        host.sshKeyQuartermasterId
        ? "host"
        : "cluster",
    );
  };

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      api.del(`/api/baremetal-hosts/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("baremetal.deleted"));
      invalidate();
    },
    onError: (err) => errToast(err, "baremetal.deleted"),
  });

  const askDelete = (host: BareMetalHost) => {
    setConfirm({
      title: t("baremetal.delete"),
      message: t("baremetal.delete.confirm", { name: host.hostname }),
      confirmText: t("baremetal.delete"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteMutation.mutateAsync(host.id);
      },
    });
  };

  const canSubmit =
    !readOnly &&
    hostname.trim() !== "" &&
    address.trim() !== "" &&
    !createMutation.isPending;

  return (
    <div className="grid gap-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex flex-wrap items-center gap-2">
            {t("baremetal.title")}
            <Badge
              variant="outline"
              className="border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_18%,transparent)] text-[var(--warn)]"
            >
              {t("autoscaler.experimental")}
            </Badge>
          </CardTitle>
          <CardDescription>{t("baremetal.description")}</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label>{t("baremetal.hostname")}</Label>
            <Input
              value={hostname}
              disabled={readOnly}
              placeholder="bm-worker-01.k8s.local"
              aria-label={t("baremetal.hostname")}
              onChange={(e) => setHostname(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("baremetal.address")}</Label>
            <Input
              value={address}
              disabled={readOnly}
              placeholder="192.0.2.161"
              aria-label={t("baremetal.address")}
              onChange={(e) => setAddress(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5 sm:col-span-2">
            <Label>{t("ssh.source")}</Label>
            <Select
              value={sshSource}
              items={[
                { value: "cluster", label: t("ssh.source.cluster") },
                { value: "host", label: t("baremetal.ssh.source.host") },
              ]}
              disabled={readOnly}
              onValueChange={(v) => v && setSshSource(v as "cluster" | "host")}
            >
              <SelectTrigger aria-label={t("ssh.source")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="cluster">{t("ssh.source.cluster")}</SelectItem>
                <SelectItem value="host">{t("baremetal.ssh.source.host")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {sshSource === "host" ? (
            <>
          <div className="grid gap-1.5">
            <Label>{t("baremetal.ssh.user")}</Label>
            <Input
              value={sshUser}
              disabled={readOnly}
              placeholder="user"
              aria-label={t("baremetal.ssh.user")}
              onChange={(e) => setSshUser(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("baremetal.ssh.password")}</Label>
            <div className="flex gap-1">
              <Input
                type={showAddPassword ? "text" : "password"}
                autoComplete="new-password"
                placeholder="••••••••"
                value={sshPassword}
                disabled={readOnly || !!addSshPasswordCredId}
                aria-label={t("baremetal.ssh.password")}
                onChange={(e) => setSshPassword(e.target.value)}
              />
              <Button
                type="button"
                variant="outline"
                size="icon"
                disabled={readOnly}
                aria-label={t("ui.show.password")}
                title={t("ui.show.password")}
                onClick={() => setShowAddPassword((s) => !s)}
              >
                {showAddPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </Button>
            </div>
            <QuartermasterSelect
              kind="ssh-password"
              value={addSshPasswordCredId}
              disabled={readOnly}
              ariaLabel={t("baremetal.ssh.password")}
              onChange={setAddSshPasswordCredId}
            />
          </div>
            </>
          ) : null}
          <div className="grid gap-1.5">
            <Label>{t("baremetal.labels")}</Label>
            <Input
              value={labelsText}
              disabled={readOnly}
              placeholder="pool=worker, site=lab"
              aria-label={t("baremetal.labels")}
              onChange={(e) => setLabelsText(e.target.value)}
            />
            <p className="min-h-4 text-xs text-muted-foreground">
              {t("baremetal.labels.hint")}
            </p>
          </div>
        {sshSource === "host" ? (
        <div className="grid gap-1.5 sm:col-span-2">
          <div className="flex items-center justify-between gap-2">
            <Label>{t("baremetal.ssh.key")}</Label>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1"
              disabled={readOnly}
              onClick={() => addKeyFileRef.current?.click()}
            >
              <FolderOpen className="h-3.5 w-3.5" />
              {t("common.load.key.file")}
            </Button>
            <input
              ref={addKeyFileRef}
              type="file"
              className="hidden"
              aria-hidden="true"
              tabIndex={-1}
              onChange={(e) => {
                void onAddKeyFile(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </div>
          <QuartermasterSelect
            kind="ssh-private-key"
            value={addSshKeyCredId}
            disabled={readOnly}
            ariaLabel={t("baremetal.ssh.key")}
            onChange={setAddSshKeyCredId}
          />
          <Textarea
            rows={4}
            spellCheck={false}
            value={sshKey}
            disabled={readOnly || !!addSshKeyCredId}
            className="font-mono text-xs"
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
            aria-label={t("baremetal.ssh.key")}
            onChange={(e) => setSshKey(e.target.value)}
          />
        </div>
        ) : null}
        <div className="grid gap-1.5 sm:col-span-2">
          <Label>{t("baremetal.notes")}</Label>
          <Textarea
            rows={2}
            value={notes}
            disabled={readOnly}
            aria-label={t("baremetal.notes")}
            onChange={(e) => setNotes(e.target.value)}
          />
        </div>
        </CardContent>
        <CardFooter className="justify-end">
          <Button className="gap-1" disabled={!canSubmit} onClick={() => createMutation.mutate()}>
            <Plus className="h-4 w-4" />
            {t("baremetal.add.host")}
          </Button>
        </CardFooter>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            {t("baremetal.hosts")}
            <Badge variant="secondary">{hosts.length}</Badge>
          </CardTitle>
        </CardHeader>
        <CardContent>
        {hostsQuery.isPending ? (
          <p className="text-sm text-muted-foreground">…</p>
        ) : hostsQuery.isError ? (
          <p className="text-sm text-destructive">
            {hostsQuery.error instanceof ApiError
              ? hostsQuery.error.body
              : String(hostsQuery.error)}
          </p>
        ) : hosts.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("baremetal.empty")}</p>
        ) : (
          <div className="grid gap-3">
            {hosts.map((host) => (
              <div
                key={host.id}
                className="rounded-lg border bg-muted/20 p-3"
              >
                <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="font-semibold">{host.hostname}</div>
                  <div className="text-xs text-muted-foreground">
                    {host.address}
                    {host.sshUser ? ` · ssh:${host.sshUser}` : ""}
                    {host.sshPassword || host.sshKey || host.sshPasswordQuartermasterId || host.sshKeyQuartermasterId ? (
                      <span className="ml-1 inline-flex items-center gap-1 align-middle">
                        <KeyRound className="h-3 w-3" />
                        {t("baremetal.ssh.credentials")}
                      </span>
                    ) : null}
                    {host.labels && Object.keys(host.labels).length > 0
                      ? ` · ${Object.entries(host.labels)
                          .map(([k, v]) => `${k}=${v}`)
                          .join(", ")}`
                      : ""}
                  </div>
                  {host.state === "error" && host.lastError ? (
                    <div className="mt-1 max-w-xl break-words text-xs text-destructive">
                      {host.lastError}
                    </div>
                  ) : null}
                  {host.notes ? (
                    <div className="mt-1 text-xs text-muted-foreground">{host.notes}</div>
                  ) : null}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {(host.state === "reserved" || host.state === "in-use") && (
                    <span className="text-xs text-muted-foreground">
                      {t("baremetal.cluster")}: {clusterName(host.clusterId)}
                      {host.nodeName ? ` · ${t("baremetal.node")}: ${host.nodeName}` : ""}
                    </span>
                  )}
                  <span
                    className={cn(
                      "rounded-full px-2 py-0.5 text-[11px] font-semibold",
                      STATE_STYLE[host.state] || STATE_STYLE.maintenance,
                    )}
                  >
                    {t(`baremetal.state.${host.state}`)}
                  </span>
                  {!readOnly ? (
                    <Button
                      variant="outline"
                      size="sm"
                      className="gap-1"
                      disabled={credsMutation.isPending}
                      onClick={() => openCredEditor(host)}
                    >
                      <KeyRound className="h-3.5 w-3.5" />
                      {t("baremetal.ssh.credentials")}
                    </Button>
                  ) : null}
                  {!readOnly &&
                  (host.state === "free" || host.state === "error") ? (
                    <Button
                      variant="outline"
                      size="sm"
                      className="gap-1"
                      disabled={updateMutation.isPending}
                      onClick={() =>
                        updateMutation.mutate({ id: host.id, state: "maintenance" })
                      }
                    >
                      <Wrench className="h-3.5 w-3.5" />
                      {t("baremetal.maintenance")}
                    </Button>
                  ) : null}
                  {!readOnly &&
                  (host.state === "maintenance" || host.state === "error") ? (
                    <Button
                      variant="outline"
                      size="sm"
                      className="gap-1"
                      disabled={updateMutation.isPending}
                      onClick={() =>
                        updateMutation.mutate({ id: host.id, state: "free" })
                      }
                    >
                      <Undo2 className="h-3.5 w-3.5" />
                      {t("baremetal.restore")}
                    </Button>
                  ) : null}
                  {!readOnly &&
                  host.state !== "reserved" &&
                  host.state !== "in-use" ? (
                    <Button
                      variant="destructive"
                      size="sm"
                      className="gap-1"
                      disabled={deleteMutation.isPending}
                      onClick={() => askDelete(host)}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      {t("baremetal.delete")}
                    </Button>
                  ) : null}
                </div>
                {credHostId === host.id ? (
                  <div className="mt-3 grid gap-3 border-t pt-3 sm:grid-cols-2">
                    <div className="grid gap-1.5 sm:col-span-2">
                      <Label>{t("ssh.source")}</Label>
                      <Select
                        value={credSource}
                        items={[
                          { value: "cluster", label: t("ssh.source.cluster") },
                          { value: "host", label: t("baremetal.ssh.source.host") },
                        ]}
                        onValueChange={(v) => v && setCredSource(v as "cluster" | "host")}
                      >
                        <SelectTrigger aria-label={t("ssh.source")}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="cluster">{t("ssh.source.cluster")}</SelectItem>
                          <SelectItem value="host">{t("baremetal.ssh.source.host")}</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                    {credSource === "host" ? (
                      <>
                    <div className="grid gap-1.5">
                      <Label>{t("baremetal.ssh.user")}</Label>
                      <Input
                        value={credUser}
                        placeholder="user"
                        aria-label={t("baremetal.ssh.user")}
                        onChange={(e) => setCredUser(e.target.value)}
                      />
                    </div>
                    <div className="grid gap-1.5">
                      <Label>{t("baremetal.ssh.password")}</Label>
                      <div className="flex gap-1">
                        <Input
                          type={showCredPassword ? "text" : "password"}
                          autoComplete="new-password"
                          value={credPassword}
                          placeholder={host.sshPassword ? "********" : ""}
                          disabled={!!credPasswordCredId}
                          aria-label={t("baremetal.ssh.password")}
                          onChange={(e) => setCredPassword(e.target.value)}
                        />
                        <Button
                          type="button"
                          variant="outline"
                          size="icon"
                          aria-label={t("ui.show.password")}
                          title={t("ui.show.password")}
                          onClick={() => setShowCredPassword((s) => !s)}
                        >
                          {showCredPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                        </Button>
                      </div>
                      <QuartermasterSelect
                        kind="ssh-password"
                        value={credPasswordCredId}
                        ariaLabel={t("baremetal.ssh.password")}
                        onChange={setCredPasswordCredId}
                      />
                    </div>
                      </>
                    ) : null}
                    {credSource === "host" ? (
                    <div className="grid gap-1.5 sm:col-span-2">
                      <div className="flex items-center justify-between gap-2">
                        <Label>{t("baremetal.ssh.key")}</Label>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="gap-1"
                          onClick={() => credKeyFileRef.current?.click()}
                        >
                          <FolderOpen className="h-3.5 w-3.5" />
                          {t("common.load.key.file")}
                        </Button>
                        <input
                          ref={credKeyFileRef}
                          type="file"
                          className="hidden"
                          aria-hidden="true"
                          tabIndex={-1}
                          onChange={(e) => {
                            void onCredKeyFile(e.target.files?.[0]);
                            e.target.value = "";
                          }}
                        />
                      </div>
                      <QuartermasterSelect
                        kind="ssh-private-key"
                        value={credKeyCredId}
                        ariaLabel={t("baremetal.ssh.key")}
                        onChange={setCredKeyCredId}
                      />
                      <Textarea
                        rows={4}
                        spellCheck={false}
                        disabled={!!credKeyCredId}
                        className="font-mono text-xs"
                        value={credKey}
                        placeholder={
                          host.sshKey
                            ? "********"
                            : "-----BEGIN OPENSSH PRIVATE KEY-----"
                        }
                        aria-label={t("baremetal.ssh.key")}
                        onChange={(e) => setCredKey(e.target.value)}
                      />
                      <p className="text-xs text-muted-foreground">
                        {t("baremetal.ssh.keep.hint")}
                      </p>
                    </div>
                    ) : null}
                    <div className="flex justify-end gap-2 sm:col-span-2">
                      <Button
                        variant="outline"
                        size="sm"
                        className="gap-1"
                        onClick={() => setCredHostId(null)}
                      >
                        <X className="h-3.5 w-3.5" />
                        {t("settings.cancel")}
                      </Button>
                      <Button
                        size="sm"
                        className="gap-1"
                        disabled={credsMutation.isPending}
                        onClick={() => credsMutation.mutate(host.id)}
                      >
                        <Check className="h-3.5 w-3.5" />
                        {t("baremetal.ssh.save")}
                      </Button>
                    </div>
                  </div>
                ) : null}
                </div>
              </div>
            ))}
          </div>
        )}
        </CardContent>
      </Card>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}
