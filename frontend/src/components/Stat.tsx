/** Compact labelled value used in card stat grids (pools, domains, zones). */
export function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-[11px] tracking-wide text-muted-foreground uppercase">{label}</dt>
      <dd className="font-mono text-sm break-all tabular-nums">{value}</dd>
    </div>
  );
}
