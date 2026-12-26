import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { QuickInspect } from "@/lib/cluster";

/**
 * One-shot quick inspection of a cluster
 * (GET /api/clusters/{ref}/quick): compute/network/platform summary plus
 * live node stats. Disabled while no cluster is selected.
 */
export function useQuickInspect(clusterRef: string | null) {
  return useQuery<QuickInspect>({
    queryKey: ["quick-inspect", clusterRef],
    queryFn: () =>
      api.get<QuickInspect>(`/api/clusters/${encodeURIComponent(clusterRef ?? "")}/quick`),
    enabled: clusterRef !== null,
    retry: false,
  });
}
