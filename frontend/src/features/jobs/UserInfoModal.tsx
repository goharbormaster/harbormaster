import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/i18n";
import type { DirectoryGroup, DirectoryUser, JobRecord } from "./types";
import { usePermission, PERMS } from "@/lib/perms";
import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";

export function UserInfoModal({ job, onClose }: { job: JobRecord | null; onClose: () => void }) {
  const { t } = useT();
  const usersQuery = useQuery<{ users?: DirectoryUser[] }>({
    queryKey: ["users"],
    queryFn: () => api.get<{ users?: DirectoryUser[] }>("/api/users"),
    enabled: job !== null,
    retry: false,
  });
  const groupsQuery = useQuery<{ groups?: DirectoryGroup[] }>({
    queryKey: ["groups"],
    queryFn: () => api.get<{ groups?: DirectoryGroup[] }>("/api/groups"),
    enabled: job !== null,
    retry: false,
  });

  const canReadDomains = usePermission(PERMS.domainsRead);
  const domainsQuery = useQuery<{ domain: string; users?: string[]; groups?: string[]; localGroups?: string[] }[]>({
    queryKey: ["domains"],
    queryFn: () => api.get<{ domain: string; users?: string[]; groups?: string[]; localGroups?: string[] }[]>("/api/domains"),
    enabled: job !== null && canReadDomains,
    retry: false,
  });

  const users = usersQuery.data?.users ?? [];
  const groupsList = groupsQuery.data?.groups ?? [];
  const managedID = job?.subject?.startsWith("user:") ? job.subject.slice("user:".length) : "";
  const directoryUser =
    job
      ? users.find((u) => (managedID && u.id === managedID) || u.username === job.user) ?? null
      : null;

  const memberGroupSet = new Set(
    (directoryUser?.groups ?? job?.groups ?? []).map((g) => g.toLowerCase()),
  );
  const memberDomains = (domainsQuery.data ?? [])
    .filter((d) =>
      directoryUser
        ? d.users?.includes(directoryUser.id) ||
          d.localGroups?.some((g) => memberGroupSet.has(g.toLowerCase()))
        : d.groups?.some((g) => memberGroupSet.has(g.toLowerCase())),
    )
    .map((d) => d.domain);

  const displayName = directoryUser?.displayName || "";
  const fullName = [directoryUser?.firstName, directoryUser?.lastName].filter(Boolean).join(" ");
  const groups = directoryUser?.groups?.length ? directoryUser.groups : job?.groups || [];
  const permissions = useMemo(() => {
    if (!directoryUser || !groupsList.length) return [] as string[];
    const byName = new Map(groupsList.map((g) => [g.name, g]));
    const out: string[] = [];
    for (const gname of directoryUser.groups || []) {
      for (const p of byName.get(gname)?.permissions || []) {
        if (!out.includes(p)) out.push(p);
      }
    }
    return out;
  }, [directoryUser, groupsList]);

  const rows: [string, string][] = job
    ? ([
        [t("jobs.username"), directoryUser?.username || job.user || ""],
        [t("jobs.display.name"), displayName || fullName],
        [t("jobs.email"), directoryUser?.email || ""],
        [t("vuln.title"), directoryUser?.title || ""],
        [t("jobs.provider"), job.provider || (directoryUser ? "managed" : "")],
        [t("jobs.subject"), job.subject || ""],
        [t("jobs.groups"), groups.length ? groups.join(", ") : ""],
        [t("user.domains"), memberDomains.join(", ")],
        [t("jobs.permissions"), permissions.length ? permissions.join(", ") : ""],
        [t("jobs.disabled"), directoryUser ? String(Boolean(directoryUser.disabled)) : ""],
      ] as [string, string][]).filter(([, v]) => v !== "")
    : [];

  return (
    <Dialog
      open={job !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("jobs.user.information")}</DialogTitle>
        </DialogHeader>
        <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[140px_1fr]">
          {rows.map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}:</dt>
              <dd className="break-words">{value}</dd>
            </div>
          ))}
        </dl>
        {!directoryUser && job ? (
          <p className="text-sm text-muted-foreground">
            {t("jobs.no.directory.record.available.external.identity")}
          </p>
        ) : null}
        <DialogFooter>
          <Button onClick={onClose}>{t("jobs.close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

