import type { DrydockInfo } from "@/lib/deploy";
import { PluginsPanel } from "./PluginsPanel";

/** Settings → Drydocks: installed drydocks with their rendered plugin settings. */
export function DrydocksTab({
  drydocks,
  loading,
  values,
  onChange,
  readOnly,
  onOpenDrydocks,
}: {
  drydocks: DrydockInfo[];
  loading: boolean;
  values: Record<string, Record<string, string>>;
  onChange: (plugin: string, key: string, value: string) => void;
  readOnly: boolean;
  onOpenDrydocks: () => void;
}) {
  return (
    <PluginsPanel
      drydocks={drydocks}
      loading={loading}
      values={values}
      onChange={onChange}
      readOnly={readOnly}
      onOpenDrydocks={onOpenDrydocks}
    />
  );
}
