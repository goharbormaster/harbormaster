import { useState } from "react";
import { UnderlineTabs } from "@/components/UnderlineTabs";
import { DNSPanel } from "@/features/networks/DNSTab";
import { PoolsPanel } from "@/features/networks/PoolsTab";
import { useT } from "@/i18n";
import { usePermission, PERMS } from "@/lib/perms";

export function NetworksView() {
  const { t } = useT();
  const canWrite = usePermission(PERMS.networksWrite);
  // Deep links from the Domains view: ?tab=dns&zone=<domain>.
  const params = new URLSearchParams(window.location.search);
  const [tab, setTab] = useState<"pools" | "dns">(params.get("tab") === "dns" ? "dns" : "pools");
  const [zone, setZone] = useState<string | null>(params.get("zone"));
  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("networks.title")}</h1>
      </div>
      <p className="mb-4 text-sm text-muted-foreground">{t("networks.subtitle")}</p>
      <UnderlineTabs
        ariaLabel={t("networks.title")}
        value={tab}
        onChange={setTab}
        options={[
          { value: "pools", label: t("networks.tab.pools") },
          { value: "dns", label: t("networks.tab.dns") },
        ]}
      />
      {tab === "pools" ? (
        <PoolsPanel canWrite={canWrite} />
      ) : (
        <DNSPanel canWrite={canWrite} selected={zone} onSelect={setZone} />
      )}
    </main>
  );
}

// --- pools ---
