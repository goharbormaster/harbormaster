import { useEffect, useRef, useState } from "react";

/** Ring-buffer size of the client-side trend history (2h at 10s). */
const HISTORY_MAX = 720;

export interface HistoryPoint {
  cpu: number;
  mem: number;
  /** GPU utilization percent (kept in the browser; server history has its own). */
  gpu?: number;
  ts: number;
}

/**
 * Live CPU/memory history for one cluster, fed by the quick-summary poll
 * (kept in the browser only; the server stores its own minute samples).
 * Resets when the selected cluster changes.
 */
export function useLiveHistory({
  clusterId,
  tick,
  liveAvailable,
  cpuPercent,
  memPercent,
  gpuPercent,
}: {
  clusterId: string;
  tick: number;
  liveAvailable: boolean;
  cpuPercent?: number;
  memPercent?: number;
  gpuPercent?: number;
}): HistoryPoint[] {
  const [history, setHistory] = useState<HistoryPoint[]>([]);
  const lastTick = useRef(0);
  const lastCluster = useRef(clusterId);

  useEffect(() => {
    if (lastCluster.current !== clusterId) {
      lastCluster.current = clusterId;
      lastTick.current = 0;
      setHistory([]);
      return;
    }
    if (!tick || tick === lastTick.current || !liveAvailable) return;
    lastTick.current = tick;
    setHistory((prev) =>
      [
        ...prev,
        {
          cpu: Math.round((cpuPercent ?? 0) * 10) / 10,
          mem: Math.round((memPercent ?? 0) * 10) / 10,
          gpu: Math.round((gpuPercent ?? 0) * 10) / 10,
          ts: Date.now(),
        },
      ].slice(-HISTORY_MAX),
    );
  }, [tick, clusterId, liveAvailable, cpuPercent, memPercent, gpuPercent]);

  return history;
}

/**
 * Capacity history for the whole/domain scopes (one point per overview
 * poll). Keyed by the scope selection: switching scope starts over.
 */
export function useCapacityHistory({
  scopeKey,
  scope,
  tick,
  cpu,
  memMB,
}: {
  scopeKey: string;
  scope: string;
  tick: number;
  cpu: number;
  memMB: number;
}): HistoryPoint[] {
  const [history, setHistory] = useState<HistoryPoint[]>([]);
  const lastScope = useRef(scopeKey);
  const lastTick = useRef(0);

  useEffect(() => {
    if (lastScope.current !== scopeKey) {
      lastScope.current = scopeKey;
      lastTick.current = 0;
      setHistory([]);
      return;
    }
    if (!tick || tick === lastTick.current || scope === "cluster") return;
    lastTick.current = tick;
    setHistory((prev) =>
      [...prev, { cpu, mem: Math.round(memMB / 1024), ts: Date.now() }].slice(-HISTORY_MAX),
    );
  }, [tick, scopeKey, scope, cpu, memMB]);

  return history;
}
