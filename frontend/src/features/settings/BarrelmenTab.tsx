import { BarrelmanScopeEditor } from "@/features/barrelmen/BarrelmanScopeEditor";
import { useT } from "@/i18n";
import type { BarrelmanInfo, SettingsShape } from "./types";

type BarrelmenValue = NonNullable<SettingsShape["barrelmen"]>;

/**
 * Settings → Barrelmen: the global alert-routing scope (barrelman configs,
 * routing rules and message templates), with per-barrelman test sends.
 */
export function BarrelmenTab({
  value,
  onChange,
  barrelmen,
  canWrite,
  canTest,
  onTest,
  testingName,
}: {
  value: BarrelmenValue | undefined;
  onChange: (next: BarrelmenValue) => void;
  barrelmen: BarrelmanInfo[];
  canWrite: boolean;
  canTest: boolean;
  onTest: (name: string) => void;
  testingName: string | null;
}) {
  const { t } = useT();
  return (
    <div className="grid gap-4">
      <p className="text-xs text-muted-foreground">{t("settings.barrelmen.hint")}</p>
      <BarrelmanScopeEditor
        value={value ?? { enabled: false, configs: {}, rules: [] }}
        onChange={onChange}
        barrelmen={barrelmen}
        canWrite={canWrite}
        restrictToScope={false}
        onTest={canTest ? onTest : undefined}
        testingName={testingName}
      />
    </div>
  );
}
