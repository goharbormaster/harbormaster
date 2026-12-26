import { Globe2 } from "lucide-react";
import { LinkBadge } from "@/components/LinkBadge";

/**
 * Domain link pill - the standard badge that opens a domain (Domains view
 * or a domain's detail). Shared by the clusters, jobs and monitoring tables.
 */
export function DomainBadge({
  domain,
  onClick,
  title,
  className,
}: {
  domain: string;
  onClick?: () => void;
  title?: string;
  className?: string;
}) {
  return (
    <LinkBadge icon={Globe2} label={domain} onClick={onClick} title={title} className={className} />
  );
}
