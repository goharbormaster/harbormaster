import { Server } from "lucide-react";
import { LinkBadge } from "@/components/LinkBadge";

/**
 * Cluster link pill - opens the cluster's overview page. Shared by the
 * clusters, domains, jobs and monitoring tables.
 */
export function ClusterBadge({
  cluster,
  href,
  onClick,
  title,
  className,
}: {
  cluster: string;
  href?: string;
  onClick?: () => void;
  title?: string;
  className?: string;
}) {
  return (
    <LinkBadge
      icon={Server}
      label={cluster}
      href={href}
      onClick={onClick}
      title={title}
      className={className}
    />
  );
}
