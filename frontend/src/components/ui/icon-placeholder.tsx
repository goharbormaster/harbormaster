import { Check, ChevronDown, ChevronUp, X } from "lucide-react";

/**
 * Local stand-in for the registry demo's IconPlaceholder: registry
 * components reference icons by name across icon sets; we render
 * the Lucide equivalent for the handful of names in use.
 */
const LUCIDE: Record<string, typeof X> = {
  XIcon: X,
  CheckIcon: Check,
  ChevronDownIcon: ChevronDown,
  ChevronUpIcon: ChevronUp,
};

export function IconPlaceholder({
  lucide,
  className,
}: {
  lucide?: string;
  tabler?: string;
  hugeicons?: string;
  phosphor?: string;
  remixicon?: string;
  className?: string;
}) {
  const Icon = lucide ? LUCIDE[lucide] : undefined;
  if (!Icon) return null;
  return <Icon className={className} />;
}
