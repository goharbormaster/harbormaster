import type { RefObject } from "react";
import { Eye, EyeOff, FolderOpen, Plus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { QuartermasterSelect } from "@/components/QuartermasterSelect";
import { SchemaField } from "@/components/SchemaField";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import type { CreateClusterForm, DrydockInfo, ExistingNodeSpec, SchemaField as SchemaFieldDef } from "@/lib/deploy";

/**
 * Drydock / connection block of the create form: either the existing-nodes
 * editor (import mode) or the platform picker plus the plugin's connection
 * and additional schema fields (with Quartermaster credential references).
 */
export function ClusterConnSection({
  form,
  set,
  connSchema,
  additionalSchema,
  onUpdateExistingNode,
  onAddExistingNode,
  onRemoveExistingNode,
  drydocks,
  onPlatformChange,
  shownNodePasswords,
  onToggleNodePassword,
  nodeKeyFileRef,
  onNodeSshKeyTarget,
  onNodeSshKeyFile,
}: {
  form: CreateClusterForm;
  set: <K extends keyof CreateClusterForm>(key: K, value: CreateClusterForm[K]) => void;
  connSchema: SchemaFieldDef[];
  additionalSchema: SchemaFieldDef[];
  onUpdateExistingNode: (index: number, patch: Partial<ExistingNodeSpec>) => void;
  onAddExistingNode: () => void;
  onRemoveExistingNode: (index: number) => void;
  drydocks: DrydockInfo[];
  onPlatformChange: (platform: string) => void;
  shownNodePasswords: Record<number, boolean>;
  onToggleNodePassword: (index: number, show: boolean) => void;
  nodeKeyFileRef: RefObject<HTMLInputElement | null>;
  onNodeSshKeyTarget: (index: number) => void;
  onNodeSshKeyFile: (file: File | undefined) => void | Promise<void>;
}) {
  const { t } = useT();
  return (
            <section className="border-t pt-4">
              <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t(form.existingMode ? "cluster.existing.nodes" : "common.drydock.connection.settings")}
              </h3>
              {form.existingMode ? (
                <div className="grid gap-2">
                  {form.existingNodes.map((row, i) => (
                    <div key={i} className="grid gap-1.5">
                      <div className="grid grid-cols-[1fr_1fr_auto_auto] items-end gap-2">
                      <Input
                        value={row.name}
                        placeholder={t("cluster.existing.node.name")}
                        aria-label={t("cluster.existing.node.name")}
                        onChange={(e) => onUpdateExistingNode(i, { name: e.target.value })}
                      />
                      <Input
                        value={row.ip}
                        placeholder="192.0.2.51"
                        aria-label={t("cluster.existing.node.ip")}
                        onChange={(e) => onUpdateExistingNode(i, { ip: e.target.value })}
                      />
                      <Select
                        value={row.role}
                        items={[
                          { value: "control-plane", label: "control-plane" },
                          { value: "worker", label: "worker" },
                          { value: "lb", label: "lb" },
                        ]}
                        onValueChange={(v) => v && onUpdateExistingNode(i, { role: v })}
                      >
                        <SelectTrigger className="w-36 shrink-0" aria-label={t("common.role")}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="control-plane">control-plane</SelectItem>
                          <SelectItem value="worker">worker</SelectItem>
                          <SelectItem value="lb">lb</SelectItem>
                        </SelectContent>
                      </Select>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        disabled={form.existingNodes.length <= 1}
                        aria-label={t("common.remove")}
                        onClick={() => onRemoveExistingNode(i)}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                      </div>
                      <div className="grid gap-2">
                        <div className="flex flex-wrap items-start gap-2">
                          <Select
                            value={row.sshSource ?? "cluster"}
                            items={[
                              { value: "cluster", label: t("ssh.source.cluster") },
                              { value: "node", label: t("nodes.ssh.source.node") },
                            ]}
                            onValueChange={(v) =>
                              v && onUpdateExistingNode(i, { sshSource: v as "cluster" | "node" })
                            }
                          >
                            <SelectTrigger className="w-52 shrink-0" aria-label={t("ssh.source")}>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="cluster">{t("ssh.source.cluster")}</SelectItem>
                              <SelectItem value="node">{t("nodes.ssh.source.node")}</SelectItem>
                            </SelectContent>
                          </Select>
                          {(row.sshSource ?? "cluster") === "node" ? (
                            <>
                              <Input
                                value={row.sshUser ?? ""}
                                placeholder="user"
                                aria-label={t("common.ssh.user")}
                                autoComplete="off"
                                className="min-w-[140px] flex-1"
                                onChange={(e) => onUpdateExistingNode(i, { sshUser: e.target.value })}
                              />
                              <div className="flex min-w-[170px] flex-1 gap-1">
                                <Input
                                  type={shownNodePasswords[i] ? "text" : "password"}
                                  value={row.sshPassword ?? ""}
                                  placeholder="••••••••"
                                  aria-label={t("common.ssh.password")}
                                  autoComplete="new-password"
                                  disabled={!!row.sshPasswordQuartermasterId}
                                  onChange={(e) => onUpdateExistingNode(i, { sshPassword: e.target.value })}
                                />
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="icon"
                                  aria-label={t("ui.show.password")}
                                  title={t("ui.show.password")}
                                  onClick={() =>
                                    onToggleNodePassword(i, !shownNodePasswords[i])
                                  }
                                >
                                  {shownNodePasswords[i] ? (
                                    <EyeOff className="h-4 w-4" />
                                  ) : (
                                    <Eye className="h-4 w-4" />
                                  )}
                                </Button>
                              </div>
                              <div className="min-w-[170px] flex-1">
                                <QuartermasterSelect
                                  kind="ssh-password"
                                  value={row.sshPasswordQuartermasterId ?? ""}
                                  ariaLabel={t("common.ssh.password")}
                                  onChange={(v) =>
                                    onUpdateExistingNode(i, { sshPasswordQuartermasterId: v || undefined })
                                  }
                                />
                              </div>
                            </>
                          ) : null}
                        </div>
                        {(row.sshSource ?? "cluster") === "node" ? (
                          <div className="flex items-start gap-2">
                            <div className="min-w-[170px] flex-1">
                              <QuartermasterSelect
                                kind="ssh-private-key"
                                value={row.sshKeyQuartermasterId ?? ""}
                                ariaLabel={t("common.ssh.private.key")}
                                onChange={(v) =>
                                  onUpdateExistingNode(i, { sshKeyQuartermasterId: v || undefined })
                                }
                              />
                            </div>
                            <Textarea
                              rows={2}
                              disabled={!!row.sshKeyQuartermasterId}
                              value={row.sshKey ?? ""}
                              placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                              aria-label={t("common.ssh.private.key")}
                              spellCheck={false}
                              className="min-w-0 flex-1 font-mono text-xs"
                              onChange={(e) => onUpdateExistingNode(i, { sshKey: e.target.value })}
                            />
                            <Button
                              type="button"
                              variant="outline"
                              size="icon"
                              className="shrink-0"
                              aria-label={t("common.load.key.file")}
                              title={t("common.load.key.file")}
                              onClick={() => {
                                onNodeSshKeyTarget(i);
                                nodeKeyFileRef.current?.click();
                              }}
                            >
                              <FolderOpen className="h-4 w-4" />
                            </Button>
                          </div>
                        ) : null}
                      </div>
                    </div>
                  ))}
                  <input
                    ref={nodeKeyFileRef}
                    type="file"
                    className="hidden"
                    aria-hidden="true"
                    tabIndex={-1}
                    onChange={(e) => {
                      void onNodeSshKeyFile(e.target.files?.[0]);
                      e.target.value = "";
                    }}
                  />
                  <p className="text-xs text-muted-foreground">{t("nodes.ssh.hint")}</p>
                  <div>
                    <Button type="button" variant="outline" size="sm" onClick={onAddExistingNode}>
                      <Plus className="mr-1 h-4 w-4" />
                      {t("nodes.add.node.3")}
                    </Button>
                  </div>
                </div>
              ) : null}
              {!form.existingMode ? (
              <>
              <div className="mb-2 grid grid-cols-2 gap-2">
                <div className="grid gap-1.5">
                  <Label>{t("common.drydock.platform")}</Label>
                  <Select
                    value={form.platform}
                    items={drydocks.map((d) => ({ value: d.name, label: d.name }))}
                    onValueChange={(v) => v && onPlatformChange(v)}
                  >
                    <SelectTrigger className="w-full" aria-label={t("common.drydock.platform")}>
                      <SelectValue placeholder="—" />
                    </SelectTrigger>
                    <SelectContent>
                      {drydocks.map((d) => (
                        <SelectItem key={d.name} value={d.name}>
                          {d.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("common.base.template")}</Label>
                  <Input
                    value={form.template}
                    placeholder="template-name"
                    aria-label={t("common.base.template")}
                    onChange={(e) => set("template", e.target.value)}
                  />
                </div>
              </div>
              <div className="grid gap-2">
                {connSchema.map((f) => (
                  <SchemaField
                    key={`conn-${f.key}`}
                    field={f}
                    kind="conn"
                    value={form.conn[f.key] ?? ""}
                    onChange={(v) => set("conn", { ...form.conn, [f.key]: v })}
                  />
                ))}
                {additionalSchema.map((f) => (
                  <SchemaField
                    key={`additional-${f.key}`}
                    field={f}
                    kind="additional"
                    value={form.additional[f.key] ?? ""}
                    onChange={(v) => set("additional", { ...form.additional, [f.key]: v })}
                  />
                ))}
              </div>
              </>
              ) : null}
            </section>
  );
}
