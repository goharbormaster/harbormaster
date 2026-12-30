import { useEffect, useRef, useState } from "react";
import { ArrowLeft, Download, Globe, Pencil, Plus, Trash2, Save, X } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Field } from "@/components/Field";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { SourceBadge, entryValue } from "@/features/networks/shared";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import {
  DNS_RECORD_TYPES,
  REVERSE_RECORD_TYPES,
  downloadText,
  isReverseZone,
  type DNSRecord,
  type DNSZoneDetail,
} from "@/lib/networks";

export function ZoneDetail({
  domain,
  canWrite,
  onBack,
}: {
  domain: string;
  canWrite: boolean;
  onBack: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [soa, setSoa] = useState<{
    primaryNs: string;
    adminEmail: string;
    refresh: number;
    retry: number;
    expire: number;
    minimum: number;
    ptrEnabled: boolean;
  } | null>(null);
  const [recordEditor, setRecordEditor] = useState<{ record: DNSRecord | null } | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [selectedRecords, setSelectedRecords] = useState<Set<string>>(new Set());
  const entrySort = useTableSort<"name" | "type" | "value" | "ttl" | "source">("name");
  const recordSort = useTableSort<"name" | "type" | "value" | "ttl">("name");
  const detailQuery = useQuery<DNSZoneDetail>({
    queryKey: ["dns-zone", domain],
    queryFn: () => api.get<DNSZoneDetail>(`/api/dns/zones/${encodeURIComponent(domain)}`),
  });
  const detail = detailQuery.data;

  // Seed the SOA form once per zone: a background refetch (window focus,
  // another admin's edit) must not overwrite values being typed.
  const soaSeededFor = useRef<string | null>(null);
  useEffect(() => {
    if (!detail || soaSeededFor.current === domain) return;
    soaSeededFor.current = domain;
    setSoa({
      primaryNs: detail.zone.primaryNs ?? "",
      adminEmail: detail.zone.adminEmail ?? "",
      refresh: detail.zone.refresh ?? 3600,
      retry: detail.zone.retry ?? 600,
      expire: detail.zone.expire ?? 86400,
      minimum: detail.zone.minimum ?? 60,
      ptrEnabled: Boolean(detail.zone.ptrEnabled),
    });
  }, [detail, domain]);

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["dns-zone", domain] });
    void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
    // The reverse-records panel keeps its own cross-zone record list.
    void queryClient.invalidateQueries({ queryKey: ["dns-records"] });
  };

  const saveSOA = useMutation({
    mutationFn: () =>
      api.put(`/api/dns/zones/${encodeURIComponent(domain)}`, {
        primaryNs: soa?.primaryNs,
        adminEmail: soa?.adminEmail,
        refresh: soa?.refresh,
        retry: soa?.retry,
        expire: soa?.expire,
        minimum: soa?.minimum,
        ptrEnabled: soa?.ptrEnabled,
      }),
    onSuccess: () => {
      toast.success(t("networks.dns.zone.saved"));
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const saveRecord = useMutation({
    mutationFn: async (payload: Partial<DNSRecord>) => {
      if (recordEditor?.record) {
        return api.put(`/api/dns/records/${encodeURIComponent(recordEditor.record.id)}`, payload);
      }
      return api.post("/api/dns/records", payload);
    },
    onSuccess: () => {
      toast.success(t("networks.dns.record.saved"));
      setRecordEditor(null);
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteRecord = useMutation({
    mutationFn: (id: string) => api.del(`/api/dns/records/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("networks.dns.record.deleted"));
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteSelected = useMutation({
    mutationFn: async (ids: string[]) => {
      for (const id of ids) {
        await api.del(`/api/dns/records/${encodeURIComponent(id)}`);
      }
    },
    onSuccess: () => {
      toast.success(t("networks.dns.records.deleted"));
      setSelectedRecords(new Set());
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const deleteZone = useMutation({
    mutationFn: () => api.del(`/api/dns/zones/${encodeURIComponent(domain)}`),
    onSuccess: () => {
      toast.success(t("networks.dns.zone.deleted", { name: domain }));
      void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
      onBack();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const doExport = async (path: string, filename: string) => {
    try {
      await downloadText(path, filename);
    } catch (err) {
      toast.error(errText(err));
    }
  };

  const sortedRecords = sortRows(detail?.records ?? [], recordSort.sortDir, (rec) => {
    switch (recordSort.sortKey) {
      case "type":
        return rec.type;
      case "value":
        return rec.value;
      case "ttl":
        return rec.ttl ?? 60;
      default:
        return rec.name;
    }
  });
  const allSelected = sortedRecords.length > 0 && sortedRecords.every((r) => selectedRecords.has(r.id));
  const toggleAll = (checked: boolean) =>
    setSelectedRecords(checked ? new Set(sortedRecords.map((r) => r.id)) : new Set());
  const toggleOne = (id: string, checked: boolean) =>
    setSelectedRecords((prev) => {
      const next = new Set(prev);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });

  return (
    <section className="mt-4 grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" className="gap-1" onClick={onBack}>
          <ArrowLeft className="h-4 w-4" />
          {t("networks.dns.back")}
        </Button>
        <Globe className="h-5 w-5" />
        <h1 className="text-lg font-semibold">{domain}</h1>
        <div className="ml-auto flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            onClick={() => doExport(`/api/dns/zones/${encodeURIComponent(domain)}/export`, `${domain}.zone`)}
          >
            <Download className="h-4 w-4" />
            {t("networks.dns.export")}
          </Button>
          {canWrite ? (
            <Button
              variant="destructive"
              size="sm"
              className="gap-1"
              onClick={() =>
                setConfirm({
                  title: t("networks.dns.zone.delete"),
                  message: t("networks.dns.zone.delete.confirm", { name: domain }),
                  confirmText: t("networks.dns.zone.delete"),
                  variant: "danger",
                  onConfirm: () => {
                    setConfirm(null);
                    deleteZone.mutate();
                  },
                })
              }
            >
              <Trash2 className="h-4 w-4" />
              {t("networks.dns.zone.delete")}
            </Button>
          ) : null}
        </div>
      </div>

      {detailQuery.isError ? (
        <p className="text-sm text-destructive">{errText(detailQuery.error)}</p>
      ) : null}

      {soa ? (
        <div className="rounded-lg border p-4">
          <h2 className="mb-3 text-sm font-semibold">{t("networks.dns.soa")}</h2>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <Field label={t("networks.dns.primaryNs")}>
              <Input
                value={soa.primaryNs}
                disabled={!canWrite}
                onChange={(e) => setSoa({ ...soa, primaryNs: e.target.value })}
              />
            </Field>
            <Field label={t("networks.dns.adminEmail")}>
              <Input
                value={soa.adminEmail}
                disabled={!canWrite}
                onChange={(e) => setSoa({ ...soa, adminEmail: e.target.value })}
              />
            </Field>
            <Field label={t("networks.dns.refresh")}>
              <NumberInput
                value={soa.refresh}
                min={1}
                max={86400}
                disabled={!canWrite}
                aria-label={t("networks.dns.refresh")}
                onChange={(v) => setSoa({ ...soa, refresh: v })}
              />
            </Field>
            <Field label={t("networks.dns.retry")}>
              <NumberInput
                value={soa.retry}
                min={1}
                max={86400}
                disabled={!canWrite}
                aria-label={t("networks.dns.retry")}
                onChange={(v) => setSoa({ ...soa, retry: v })}
              />
            </Field>
            <Field label={t("networks.dns.expire")}>
              <NumberInput
                value={soa.expire}
                min={1}
                max={2419200}
                disabled={!canWrite}
                aria-label={t("networks.dns.expire")}
                onChange={(v) => setSoa({ ...soa, expire: v })}
              />
            </Field>
            <Field label={t("networks.dns.minimum")}>
              <NumberInput
                value={soa.minimum}
                min={0}
                max={86400}
                disabled={!canWrite}
                aria-label={t("networks.dns.minimum")}
                onChange={(v) => setSoa({ ...soa, minimum: v })}
              />
            </Field>
            <label className="flex items-center gap-2 text-sm sm:col-span-2">
              <Checkbox
                checked={soa.ptrEnabled}
                disabled={!canWrite}
                aria-label={t("networks.dns.zone.ptr")}
                onCheckedChange={(v) => setSoa({ ...soa, ptrEnabled: v === true })}
              />
              {t("networks.dns.zone.ptr")}
            </label>
          </div>
          {canWrite ? (
            <div className="mt-3 flex justify-end">
              <Button size="sm" disabled={saveSOA.isPending} onClick={() => saveSOA.mutate()}><Save />
                {t("networks.save")}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}

      <div className="rounded-lg border">
        <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
          <h2 className="text-sm font-semibold">{t("networks.dns.entries")}</h2>
          <span className="text-xs text-muted-foreground">{t("networks.dns.entries.hint")}</span>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b bg-muted/50 text-xs">
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.name")} sortKey="name" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.type")} sortKey="type" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.value")} sortKey="value" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.ttl")} sortKey="ttl" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
                <th className="px-3 py-2">
                  <SortHeader label={t("networks.dns.source")} sortKey="source" activeKey={entrySort.sortKey} dir={entrySort.sortDir} onSort={entrySort.toggleSort} />
                </th>
              </tr>
            </thead>
            <tbody>
              {sortRows(detail?.entries ?? [], entrySort.sortDir, (e) => {
                switch (entrySort.sortKey) {
                  case "type": return e.type;
                  case "value": return e.value;
                  case "ttl": return e.ttl;
                  case "source": return e.source;
                  default: return e.name;
                }
              }).map((e, i) => (
                <tr key={`${e.name}-${e.type}-${e.value}-${i}`} className="border-b last:border-0">
                  <td className="px-3 py-2 font-mono">{e.name}</td>
                  <td className="px-3 py-2">{e.type}</td>
                  <td className="max-w-[420px] truncate px-3 py-2 font-mono" title={e.value}>
                    {detail ? entryValue(e, detail.zone) : e.value}
                  </td>
                  <td className="px-3 py-2">{e.ttl}</td>
                  <td className="px-3 py-2">
                    <SourceBadge source={e.source} />
                    {e.cluster ? (
                      <span className="ml-1 text-xs text-muted-foreground">{e.cluster}</span>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="rounded-lg border">
        <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
          <h2 className="text-sm font-semibold">{t("networks.dns.records")}</h2>
          <span className="text-xs text-muted-foreground">{t("networks.dns.records.hint")}</span>
          <div className="ml-auto flex items-center gap-2">
            {canWrite && selectedRecords.size > 0 ? (
              <Button
                size="sm"
                variant="destructive"
                className="gap-1"
                disabled={deleteSelected.isPending}
                onClick={() => deleteSelected.mutate([...selectedRecords])}
              >
                <Trash2 className="h-4 w-4" />
                {t("networks.dns.delete.selected")} ({selectedRecords.size})
              </Button>
            ) : null}
            {canWrite ? (
              <Button size="sm" className="gap-1" onClick={() => setRecordEditor({ record: null })}>
                <Plus className="h-4 w-4" />
                {t("networks.dns.record.add")}
              </Button>
            ) : null}
          </div>
        </div>
        {(detail?.records ?? []).length === 0 ? (
          <p className="px-4 py-3 text-sm text-muted-foreground">{t("networks.dns.records.empty")}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b bg-muted/50 text-xs">
                  <th className="w-8 px-3 py-2">
                    <Checkbox
                      checked={allSelected}
                      aria-label={t("networks.dns.select.all")}
                      onCheckedChange={(v) => toggleAll(v === true)}
                    />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.name")} sortKey="name" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.type")} sortKey="type" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.value")} sortKey="value" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2">
                    <SortHeader label={t("networks.dns.ttl")} sortKey="ttl" activeKey={recordSort.sortKey} dir={recordSort.sortDir} onSort={recordSort.toggleSort} />
                  </th>
                  <th className="px-3 py-2" />
                </tr>
              </thead>
              <tbody>
                {sortedRecords.map((rec) => (
                  <tr
                    key={rec.id}
                    className={canWrite ? "cursor-pointer border-b last:border-0 hover:bg-muted/40" : "border-b last:border-0"}
                    onClick={() => canWrite && setRecordEditor({ record: rec })}
                  >
                    <td className="px-3 py-2" onClick={(e) => e.stopPropagation()}>
                      <Checkbox
                        checked={selectedRecords.has(rec.id)}
                        aria-label={rec.name}
                        onCheckedChange={(v) => toggleOne(rec.id, v === true)}
                      />
                    </td>
                    <td className="px-3 py-2 font-mono">{rec.name}</td>
                    <td className="px-3 py-2">{rec.type}</td>
                    <td className="max-w-[420px] truncate px-3 py-2 font-mono" title={rec.value}>
                      {rec.value}
                    </td>
                    <td className="px-3 py-2">{rec.ttl || 60}</td>
                    <td className="px-3 py-2">
                      {canWrite ? (
                        <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
                          <Button
                            variant="ghost"
                            size="sm"
                            aria-label={t("networks.dns.record.edit")}
                            onClick={() => setRecordEditor({ record: rec })}
                          >
                            <Pencil className="h-4 w-4" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            aria-label={t("networks.dns.record.delete")}
                            onClick={() => deleteRecord.mutate(rec.id)}
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        </div>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {recordEditor ? (
        <RecordDialog
          domain={domain}
          record={recordEditor.record}
          types={isReverseZone(domain) ? [...REVERSE_RECORD_TYPES] : undefined}
          initialType={isReverseZone(domain) ? "PTR" : undefined}
          onSubmit={(payload) => saveRecord.mutate(payload)}
          onClose={() => setRecordEditor(null)}
        />
      ) : null}
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </section>
  );
}

function isValidIPv4(v: string): boolean {
  const parts = v.split(".");
  return (
    parts.length === 4 &&
    parts.every((p) => /^\d{1,3}$/.test(p) && Number(p) <= 255)
  );
}

function isValidIPv6(v: string): boolean {
  try {
    // The URL parser validates the bracketed host as an IPv6 literal.
    new URL(`http://[${v}]`);
    return true;
  } catch {
    return false;
  }
}

function RecordDialog({
  domain,
  record,
  initialType,
  allowDomain,
  types,
  onSubmit,
  onClose,
}: {
  domain: string;
  record: DNSRecord | null;
  initialType?: string;
  allowDomain?: boolean;
  types?: string[];
  onSubmit: (payload: Partial<DNSRecord>) => void;
  onClose: () => void;
}) {
  const { t } = useT();
  const recordTypes = types ?? DNS_RECORD_TYPES;
  const [form, setForm] = useState(() => ({
    domain: record?.domain ?? domain,
    name: record?.name ?? "",
    type: record?.type ?? initialType ?? "A",
    value: record?.value ?? "",
    ttl: record?.ttl ? String(record.ttl) : "",
    priority: record?.priority ? String(record.priority) : "",
    weight: record?.weight ? String(record.weight) : "",
    port: record?.port ? String(record.port) : "",
    flags: record?.flags ? String(record.flags) : "",
    tag: record?.tag ?? "issue",
  }));
  const set = (key: keyof typeof form, value: string) =>
    setForm((prev) => ({ ...prev, [key]: value }));
  const trimmedValue = form.value.trim();
  // A/AAAA values are addresses: reject malformed ones before the server.
  const valueError =
    trimmedValue && form.type === "A" && !isValidIPv4(trimmedValue)
      ? t("networks.dns.value.invalid.ip", { type: "A" })
      : trimmedValue && form.type === "AAAA" && !isValidIPv6(trimmedValue)
        ? t("networks.dns.value.invalid.ip", { type: "AAAA" })
        : "";
  const submit = () => {
    onSubmit({
      domain: form.domain.trim(),
      name: form.name.trim() || "@",
      type: form.type,
      value: form.value.trim(),
      ttl: Number(form.ttl) || 0,
      priority: Number(form.priority) || 0,
      weight: Number(form.weight) || 0,
      port: Number(form.port) || 0,
      flags: Number(form.flags) || 0,
      tag: form.tag,
    });
  };
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {record ? t("networks.dns.record.edit") : t("networks.dns.record.add")} · {form.domain}
          </DialogTitle>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          {allowDomain ? (
            <Field label={t("networks.dns.zone.domain")}>
              <Input
                value={form.domain}
                className="font-mono"
                onChange={(e) => set("domain", e.target.value)}
              />
            </Field>
          ) : null}
          <Field label={t("networks.dns.name")}>
            <Input
              value={form.name}
              placeholder="@ / api / *.apps"
              autoFocus
              onChange={(e) => set("name", e.target.value)}
            />
          </Field>
          <Field label={t("networks.dns.type")}>
            <Select value={form.type} onValueChange={(v) => v && set("type", v)}>
              <SelectTrigger className="w-full" aria-label={t("networks.dns.type")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {recordTypes.map((typ) => (
                  <SelectItem key={typ} value={typ}>
                    {typ}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("networks.dns.value")}>
            <Input
              value={form.value}
              aria-invalid={valueError ? true : undefined}
              className={valueError ? "border-destructive" : undefined}
              onChange={(e) => set("value", e.target.value)}
            />
            {valueError ? (
              <p className="text-xs text-destructive">{valueError}</p>
            ) : null}
          </Field>
          <Field label={t("networks.dns.ttl")}>
            <Input
              value={form.ttl}
              inputMode="numeric"
              placeholder="60"
              onChange={(e) => set("ttl", e.target.value)}
            />
          </Field>
          {form.type === "MX" ? (
            <Field label={t("networks.dns.priority")}>
              <Input value={form.priority} inputMode="numeric" onChange={(e) => set("priority", e.target.value)} />
            </Field>
          ) : null}
          {form.type === "SRV" ? (
            <>
              <Field label={t("networks.dns.priority")}>
                <Input value={form.priority} inputMode="numeric" onChange={(e) => set("priority", e.target.value)} />
              </Field>
              <Field label={t("networks.dns.weight")}>
                <Input value={form.weight} inputMode="numeric" onChange={(e) => set("weight", e.target.value)} />
              </Field>
              <Field label={t("networks.dns.port")}>
                <Input value={form.port} inputMode="numeric" onChange={(e) => set("port", e.target.value)} />
              </Field>
            </>
          ) : null}
          {form.type === "CAA" ? (
            <>
              <Field label={t("networks.dns.flags")}>
                <Input value={form.flags} inputMode="numeric" onChange={(e) => set("flags", e.target.value)} />
              </Field>
              <Field label={t("networks.dns.tag")}>
                <Select value={form.tag} onValueChange={(v) => v && set("tag", v)}>
                  <SelectTrigger className="w-full" aria-label={t("networks.dns.tag")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["issue", "issuewild", "iodef"].map((tag) => (
                      <SelectItem key={tag} value={tag}>
                        {tag}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button disabled={!form.value.trim() || !!valueError} onClick={submit}><Save />
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
