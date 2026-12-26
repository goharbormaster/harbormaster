import type { ReactNode } from "react";
import { MUTED_BADGE } from "@/lib/styles";
import type { DNSEntry, DNSZone } from "@/lib/networks";

export function Pill({ children }: { children: ReactNode }) {
  return <span className={`inline-flex w-fit items-center gap-1 ${MUTED_BADGE}`}>{children}</span>;
}

/**
 * Networks view: the underlay address pools (Anchorage) and the DNS zones
 * (per domain) with their records, exports and reverse-zone generator.
 */

export function SourceBadge({ source }: { source: string }) {
  const cls =
    source === "manual"
      ? "border-[var(--accent-blue-light)] text-[var(--accent-blue-light)]"
      : source === "cluster"
        ? "border-[var(--ok)] text-[var(--ok)]"
        : "border-border text-muted-foreground";
  return (
    <span className={`rounded-full border px-2 py-0.5 text-[10px] uppercase ${cls}`}>{source}</span>
  );
}

export function entryValue(e: DNSEntry, zone: DNSZone): string {
  switch (e.type) {
    case "SOA":
      return `${zone.primaryNs ?? ""} · serial ${zone.serial}`;
    case "MX":
      return `${e.priority ?? 0} ${e.value}`;
    case "SRV":
      return `${e.priority ?? 0} ${e.weight ?? 0} ${e.port ?? 0} ${e.value}`;
    case "CAA":
      return `${e.flags ?? 0} ${e.tag ?? ""} "${e.value}"`;
    default:
      return e.value;
  }
}
