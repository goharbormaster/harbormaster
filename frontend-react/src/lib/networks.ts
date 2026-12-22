/** Typed client shapes for the network inventory API (/api/networks, /api/dns). */

export interface NetworkPool {
  id: string;
  name: string;
  domain?: string;
  cidr: string;
  gateway?: string;
  vlan?: number;
  range?: string;
  excluded?: string[];
  dns?: string[];
  labels?: Record<string, string>;
  createdAt?: string;
  updatedAt?: string;
}

export interface PoolAddressUse {
  address: string;
  clusterId?: string;
  cluster: string;
  purpose: string;
}

export interface PoolUsage {
  poolId: string;
  cidr: string;
  capacity: number;
  used: number;
  free: number;
  next?: string;
  usedBy?: PoolAddressUse[];
}

export interface DNSZone {
  domain: string;
  primaryNs?: string;
  adminEmail?: string;
  serial: number;
  refresh?: number;
  retry?: number;
  expire?: number;
  minimum?: number;
  ptrEnabled?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface DNSRecord {
  id: string;
  domain: string;
  name: string;
  type: string;
  value: string;
  ttl?: number;
  priority?: number;
  weight?: number;
  port?: number;
  flags?: number;
  tag?: string;
  clusterId?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface DNSEntry {
  name: string;
  type: string;
  value: string;
  ttl: number;
  source: string;
  cluster?: string;
  priority?: number;
  weight?: number;
  port?: number;
  flags?: number;
  tag?: string;
}

export interface DNSZoneSummary extends DNSZone {
  kind: "forward" | "reverse";
  stored?: boolean;
  clusters: number;
  manualRecords: number;
  generatedRecords: number;
}

export interface DNSOverview {
  zones: DNSZoneSummary[];
  serverAddr?: string;
  serverRunning: boolean;
  ingressAddr?: string;
  ingressRunning?: boolean;
  autoCreateZones: boolean;
  ptrRecords: boolean;
}

export interface DNSZoneDetail {
  zone: DNSZone;
  entries: DNSEntry[];
  records: DNSRecord[];
  serverAddr?: string;
  serverRunning: boolean;
}

export interface ReverseZonePreview {
  zone: string;
  targets: { address: string; host: string; cluster?: string }[];
  entries: DNSEntry[];
}

/** Creatable record types (mirrors model.DNSRecordTypes). */
export const DNS_RECORD_TYPES = ["A", "AAAA", "CNAME", "TXT", "PTR", "MX", "SRV", "CAA", "NS"] as const;

/** Record types a reverse (PTR) zone accepts; its SOA is generated. */
export const REVERSE_RECORD_TYPES = ["PTR", "CNAME", "NS"] as const;

/** Reverse zone check (in-addr.arpa / ip6.arpa), trailing dot tolerated. */
export function isReverseZone(domain: string): boolean {
  const d = domain.trim().toLowerCase().replace(/\.$/, "");
  return (
    d === "in-addr.arpa" ||
    d.endsWith(".in-addr.arpa") ||
    d === "ip6.arpa" ||
    d.endsWith(".ip6.arpa")
  );
}

/** Fetch a text endpoint (zone export) and save it as a file. */
export async function downloadText(path: string, filename: string): Promise<void> {
  const res = await fetch(path, { credentials: "same-origin" });
  const text = await res.text();
  if (!res.ok) throw new Error(text || `HTTP ${res.status}`);
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
