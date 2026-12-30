import type { Dispatch, SetStateAction } from "react";
import type { NetworkSpec, SchemaField as SchemaFieldDef } from "@/lib/deploy";
import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { NetworkInterfacesField } from "@/features/clusters/NetworkInterfacesField";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NumberInput } from "@/components/ui/number-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { SchemaField } from "@/components/SchemaField";
import { useT } from "@/i18n";

export interface AddNodeDisk {
  sizeGB: number;
  params: Record<string, string>;
}

export interface AddNodeForm {
  role: string;
  cpu: number;
  ram: number;
  template: string;
  disks: AddNodeDisk[];
  networks: NetworkSpec[];
}

export const ADD_NODE_ROLES = [
  { value: "worker", labelKey: "nodes.worker" },
  { value: "control-plane", labelKey: "nodes.control.plane" },
  { value: "lb", labelKey: "nodes.load.balancer" },
] as const;


/**
 * Add-node dialogs (VM and bare-metal host). Presentational: the parent
 * owns the form state, the per-node schemas and the submit mutations.
 */
export function AddNodeDialog({
  open,
  onOpenChange,
  form,
  onFormChange,
  onRoleChange,
  diskSchema,
  networkSchema,
  bmOpen,
  onBmOpenChange,
  bmHostId,
  onBmHostIdChange,
  freeBmHosts,
  onSubmitVm,
  submittingVm,
  onSubmitBaremetal,
  submittingBm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  form: AddNodeForm;
  onFormChange: Dispatch<SetStateAction<AddNodeForm>>;
  onRoleChange: (role: string) => void;
  diskSchema: SchemaFieldDef[];
  networkSchema: SchemaFieldDef[];
  bmOpen: boolean;
  onBmOpenChange: (open: boolean) => void;
  bmHostId: string;
  onBmHostIdChange: (id: string) => void;
  freeBmHosts: { id: string; hostname: string; address: string }[];
  onSubmitVm: () => void;
  submittingVm: boolean;
  onSubmitBaremetal: () => void;
  submittingBm: boolean;
}) {
  const { t } = useT();

  return (
    <>
      <Dialog open={open} onOpenChange={(next) => !next && onOpenChange(false)}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("nodes.add.node")}</DialogTitle>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="grid gap-1.5">
              <Label>{t("nodes.node.role")}</Label>
              <Select
                value={form.role}
                items={ADD_NODE_ROLES.map((r) => ({ value: r.value, label: t(r.labelKey) }))}
                onValueChange={(v) => v && onRoleChange(v)}
              >
                <SelectTrigger className="w-full" aria-label={t("nodes.node.role")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ADD_NODE_ROLES.map((r) => (
                    <SelectItem key={r.value} value={r.value}>
                      {t(r.labelKey)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="grid gap-1.5">
                <Label>{t("nodes.cpu.vcpus")}</Label>
                <NumberInput
                  min={1}
                  step={1}
                  value={form.cpu}
                  aria-label={t("nodes.cpu.vcpus")}
                  onChange={(v) => onFormChange((f) => ({ ...f, cpu: v }))}
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("nodes.ram.mb")}</Label>
                <NumberInput
                  min={256}
                  step={512}
                  value={form.ram}
                  aria-label={t("nodes.ram.mb")}
                  onChange={(v) => onFormChange((f) => ({ ...f, ram: v }))}
                />
              </div>
            </div>
            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <Label>{t("nodes.disks")}</Label>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    onFormChange((f) => ({
                      ...f,
                      disks: [...f.disks, { sizeGB: 0, params: {} }],
                    }))
                  }
                >
                  <Plus className="mr-1 h-4 w-4" />
                  {t("common.add.disk")}
                </Button>
              </div>
              <div className="grid gap-2 sm:grid-cols-2">
                {form.disks.map((disk, i) => (
                  <div key={i} className="grid gap-1.5 rounded-md border p-2">
                    <div className="flex items-center justify-between">
                      <Label>{i === 0 ? "Disk (GB)" : `Disk ${i + 1} (GB)`}</Label>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6"
                        title="Remove disk"
                        aria-label="Remove disk"
                        onClick={() =>
                          onFormChange((f) => ({
                            ...f,
                            disks: f.disks.filter((_, idx) => idx !== i),
                          }))
                        }
                      >
                        <X className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                    <NumberInput
                      min={1}
                      step={1}
                      value={disk.sizeGB === 0 ? "" : disk.sizeGB}
                      placeholder="Disk size, GB (e.g. 20)"
                      aria-label={i === 0 ? "Disk (GB)" : `Disk ${i + 1} (GB)`}
                      onChange={(v) =>
                        onFormChange((f) => ({
                          ...f,
                          disks: f.disks.map((d, idx) =>
                            idx === i ? { ...d, sizeGB: v } : d,
                          ),
                        }))
                      }
                    />
                    {diskSchema.map((field) => (
                      <SchemaField
                        key={field.key}
                        field={field}
                        kind="pernode"
                        value={disk.params?.[field.key] ?? String(field.default ?? "")}
                        onChange={(v) =>
                          onFormChange((prev) => ({
                            ...prev,
                            disks: prev.disks.map((d, idx) =>
                              idx === i
                                ? {
                                    ...d,
                                    params: { ...(d.params ?? {}), [field.key]: v },
                                  }
                                : d,
                            ),
                          }))
                        }
                      />
                    ))}
                  </div>
                ))}
              </div>
            </div>
            <NetworkInterfacesField
              value={form.networks}
              onChange={(networks) => onFormChange((f) => ({ ...f, networks }))}
              schema={networkSchema}
            />
            <div className="grid gap-1.5">
              <Label>{t("nodes.template.optional")}</Label>
              <Input
                value={form.template}
                placeholder={t("common.leave.empty.for.the.pool.default")}
                aria-label={t("nodes.template.optional")}
                onChange={(e) => onFormChange((f) => ({ ...f, template: e.target.value }))}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => onOpenChange(false)}><X />
              {t("settings.cancel")}
            </Button>
            <Button onClick={onSubmitVm} disabled={submittingVm}><Plus />
              {t("nodes.add.node.2")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={bmOpen}
        onOpenChange={(next) => {
          if (!next) onBmOpenChange(false);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t("nodes.add.baremetal")}</DialogTitle>
          </DialogHeader>
          <div className="grid gap-3">
            <p className="text-sm text-muted-foreground">
              {t("nodes.baremetal.description")}
            </p>
            {freeBmHosts.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t("nodes.baremetal.none.free")}
              </p>
            ) : (
              <div className="grid gap-1.5">
                <Label>{t("nodes.baremetal.select")}</Label>
                <Select
                  value={bmHostId}
                  items={freeBmHosts.map((h) => ({
                    value: h.id,
                    label: `${h.hostname} (${h.address})`,
                  }))}
                  onValueChange={(v) => v && onBmHostIdChange(v)}
                >
                  <SelectTrigger
                    className="w-full"
                    aria-label={t("nodes.baremetal.select")}
                  >
                    <SelectValue placeholder={t("nodes.baremetal.select")} />
                  </SelectTrigger>
                  <SelectContent>
                    {freeBmHosts.map((h) => (
                      <SelectItem key={h.id} value={h.id}>
                        {h.hostname} ({h.address})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => onBmOpenChange(false)}><X />
              {t("settings.cancel")}
            </Button>
            <Button
              disabled={!bmHostId || submittingBm}
              onClick={() => onSubmitBaremetal()}
            ><Plus />
              {t("nodes.add.baremetal")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
