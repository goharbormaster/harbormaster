import { useState } from "react";
import { Download, Eye, Globe, Plus, Server, Trash2, X, Save } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Field } from "@/components/Field";
import { Stat } from "@/components/Stat";
import { EmptyState, EmptyNote } from "@/components/EmptyState";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { Pill } from "@/features/networks/shared";
import { ZoneDetail } from "@/features/networks/ZoneDetail";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { downloadText, type DNSOverview } from "@/lib/networks";
import { CARD_GRID } from "@/lib/styles";

export function DNSPanel({
  canWrite,
  selected,
  onSelect,
}: {
  canWrite: boolean;
  selected: string | null;
  onSelect: (domain: string | null) => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [createOpen, setCreateOpen] = useState(false);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [search, setSearch] = useState("");
  const overviewQuery = useQuery<DNSOverview>({
    queryKey: ["dns-zones"],
    queryFn: () => api.get<DNSOverview>("/api/dns/zones"),
  });
  const deleteZone = useMutation({
    mutationFn: (domain: string) => api.del(`/api/dns/zones/${encodeURIComponent(domain)}`),
    onSuccess: (_data, domain) => {
      toast.success(t("networks.dns.zone.deleted", { name: domain }));
      void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
    },
    onError: (err) => toast.error(errText(err)),
  });
  const overview = overviewQuery.data;
  const q = search.trim().toLowerCase();
  const visibleZones = (overview?.zones ?? []).filter(
    (zone) =>
      !q || [zone.domain, zone.primaryNs ?? ""].join(" ").toLowerCase().includes(q),
  );
  if (selected) {
    return (
      <ZoneDetail
        domain={selected}
        canWrite={canWrite}
        onBack={() => onSelect(null)}
      />
    );
  }
  return (
    <section className="mt-4 grid gap-4">
      {overviewQuery.isError ? (
        <p className="text-sm text-destructive">{errText(overviewQuery.error)}</p>
      ) : null}
      <DNSServerBanner overview={overview} />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">
          {t("networks.dns.zones")} ({overview?.zones.length ?? 0})
        </h2>
        {canWrite ? (
          <Button onClick={() => setCreateOpen(true)}>
            <Plus className="mr-1 h-4 w-4" />
            {t("networks.dns.zone.add")}
          </Button>
        ) : null}
      </div>
      <p className="text-sm text-muted-foreground">{t("networks.dns.hint")}</p>
      <div className="max-w-md">
        <Input
          type="search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={t("networks.dns.search")}
          aria-label={t("networks.dns.search")}
        />
      </div>
      {overviewQuery.isPending ? (
        <p className="text-sm text-muted-foreground">…</p>
      ) : overview && overview.zones.length === 0 ? (
        <EmptyState icon={Globe}>{t("networks.dns.zones.empty")}</EmptyState>
      ) : visibleZones.length === 0 ? (
        <EmptyNote>{t("networks.noResults")}</EmptyNote>
      ) : (
        <div className={CARD_GRID}>
          {visibleZones.map((zone) => (
            <div key={zone.domain} className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4">
              <div>
                <div className="mb-2.5 flex items-center gap-3">
                  <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
                    <Globe className="h-6 w-6" />
                  </span>
                  <div className="min-w-0">
                    <div className="truncate text-base font-bold">{zone.domain}</div>
                    <div className="mt-1 flex flex-wrap gap-1.5">
                      <Pill>
                        {zone.kind === "reverse" ? t("networks.dns.zone.type.ptr") : t("networks.dns.zone.type.forward")}
                      </Pill>
                      {zone.ptrEnabled ? <Pill>PTR</Pill> : null}
                    </div>
                  </div>
                </div>
                <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-3">
                  {zone.kind === "reverse" ? (
                    <>
                      <Stat label={t("domains.dns.generated.records")} value={String(zone.generatedRecords)} />
                      <Stat label={t("domains.dns.manual.records")} value={String(zone.manualRecords)} />
                    </>
                  ) : (
                    <>
                      <Stat label={t("domains.clusters")} value={String(zone.clusters)} />
                      <Stat label={t("domains.dns.manual.records")} value={String(zone.manualRecords)} />
                    </>
                  )}
                </dl>
              </div>
              <div className="flex items-center justify-between gap-2 border-t pt-2.5">
        <span className="text-xs text-muted-foreground" />
                <div className="flex flex-wrap items-center gap-2">
                  <Button size="sm" onClick={() => onSelect(zone.domain)}>
                    <Eye className="h-3.5 w-3.5" />
                    {t("networks.dns.open")}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                      void downloadText(
                        `/api/dns/zones/${encodeURIComponent(zone.domain)}/export`,
                        `${zone.domain}.zone`,
                      ).catch((err) => toast.error(errText(err)))
                    }
                  >
                    <Download className="h-3.5 w-3.5" />
                    {t("networks.dns.export")}
                  </Button>
                  {canWrite && zone.stored !== false ? (
                    <Button
                      size="sm"
                      variant="destructive"
                      className="ml-auto"
                      onClick={() =>
                        setConfirm({
                          title: t("networks.dns.zone.delete"),
                          message: t("networks.dns.zone.delete.confirm", { name: zone.domain }),
                          confirmText: t("networks.dns.zone.delete"),
                          variant: "danger",
                          onConfirm: () => {
                            setConfirm(null);
                            deleteZone.mutate(zone.domain);
                          },
                        })
                      }
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      {t("networks.dns.zone.delete")}
                    </Button>
                  ) : null}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
      {createOpen ? <CreateZoneDialog onClose={() => setCreateOpen(false)} /> : null}
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </section>
  );
}

function DNSServerBanner({ overview }: { overview?: DNSOverview }) {
  const { t } = useT();
  if (!overview) return null;
  if (overview.serverRunning) {
    return (
      <div className="flex items-start gap-2 rounded-lg border border-[var(--warn)]/40 p-3 text-sm">
        <Server className="mt-0.5 h-4 w-4" />
        <div>
          <p className="font-medium">{t("networks.dns.server.running", { addr: overview.serverAddr ?? "" })}</p>
          <p className="text-xs text-muted-foreground">{t("networks.dns.server.running.hint")}</p>
          {overview.ingressRunning ? (
            <p className="text-xs text-muted-foreground">
              {t("networks.dns.ingress.running", { addr: overview.ingressAddr ?? "" })}
            </p>
          ) : null}
        </div>
      </div>
    );
  }
  return (
    <div className="flex items-start gap-2 rounded-lg border border-[var(--warn)]/40 p-3 text-sm">
      <Server className="mt-0.5 h-4 w-4" />
      <div className="grid gap-1">
        <p className="font-medium">{t("networks.dns.server.off")}</p>
        <p className="text-xs text-muted-foreground">{t("networks.dns.server.off.hint")}</p>
        <code className="rounded bg-muted px-2 py-1 text-xs">harbormaster serve --dns-addr :53</code>
        <code className="rounded bg-muted px-2 py-1 text-xs">HARBORMASTER_DNS_ADDR=:53</code>
      </div>
    </div>
  );
}

function CreateZoneDialog({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [domain, setDomain] = useState("");
  const createMutation = useMutation({
    mutationFn: () => api.post("/api/dns/zones", { domain: domain.trim() }),
    onSuccess: () => {
      toast.success(t("networks.dns.zone.created", { name: domain.trim() }));
      void queryClient.invalidateQueries({ queryKey: ["dns-zones"] });
      onClose();
    },
    onError: (err) => toast.error(errText(err)),
  });
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t("networks.dns.zone.add")}</DialogTitle>
        </DialogHeader>
        <Field label={t("networks.dns.zone.domain")}>
          <Input
            value={domain}
            placeholder="prod.example.com"
            autoFocus
            onChange={(e) => setDomain(e.target.value)}
          />
        </Field>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button disabled={!domain.trim() || createMutation.isPending} onClick={() => createMutation.mutate()}><Save />
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
