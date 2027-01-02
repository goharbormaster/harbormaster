import { createElement, type ReactElement } from "react";
import {
  Activity,
  Archive,
  Cpu,
  Database,
  Fingerprint,
  GitBranch,
  HardDrive,
  House,
  KeyRound,
  Layers,
  LayoutGrid,
  MessagesSquare,
  Rocket,
  Scaling,
  ScrollText,
  ShieldCheck,
  Waypoints,
  type LucideIcon,
} from "lucide-react";

/**
 * Bundle icon names (from the bundle YAML `icon:` field) mapped to Lucide
 * glyphs. Unknown or missing names fall back to Layers, so uploaded and
 * repository bundles without an icon still render a sensible tile.
 */
const BUNDLE_ICONS: Record<string, LucideIcon> = {
  activity: Activity,
  archive: Archive,
  cpu: Cpu,
  database: Database,
  fingerprint: Fingerprint,
  "git-branch": GitBranch,
  "hard-drive": HardDrive,
  house: House,
  "key-round": KeyRound,
  layers: Layers,
  "layout-grid": LayoutGrid,
  "messages-square": MessagesSquare,
  rocket: Rocket,
  scaling: Scaling,
  "scroll-text": ScrollText,
  "shield-check": ShieldCheck,
  waypoints: Waypoints,
};

export function bundleIcon(name?: string): LucideIcon {
  return BUNDLE_ICONS[(name ?? "").trim().toLowerCase()] ?? Layers;
}

/**
 * Render the named bundle icon. Goes through createElement so callers do not
 * assign a component variable during render (react-hooks/static-components).
 */
export function BundleIcon({
  name,
  className,
}: {
  name?: string;
  className?: string;
}): ReactElement {
  return createElement(bundleIcon(name), { className });
}
