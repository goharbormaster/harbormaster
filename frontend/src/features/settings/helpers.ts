import { useRef } from "react";
import type { DrydockInfo } from "@/lib/deploy";

export function useRefLoaded() {
  const ref = useRef(false);
  return ref;
}

export function collectPluginValues(
  values: Record<string, Record<string, string>>,
  drydocks: DrydockInfo[],
): Record<string, Record<string, string>> {
  const out: Record<string, Record<string, string>> = {};
  for (const d of drydocks) {
    const schema = d.settingsSchema || [];
    const pluginVals = values[d.name] || {};
    for (const field of schema) {
      const raw = pluginVals[field.key];
      if (raw === undefined) continue;
      const type = String(field.type || "text").toLowerCase();
      if (type === "checkbox" || type === "bool" || type === "boolean") {
        out[d.name] = { ...(out[d.name] || {}), [field.key]: raw === "true" ? "true" : "false" };
      } else if (type !== "password" && String(raw).trim() === "") {
        continue;
      } else {
        out[d.name] = { ...(out[d.name] || {}), [field.key]: raw };
      }
    }
  }
  return out;
}
