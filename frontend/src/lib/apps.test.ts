import { describe, expect, it } from "vitest";
import { installedAppIdsByType, installedAppNamesByType, type CatalogApp } from "@/lib/apps";

const catalog: CatalogApp[] = [
  { id: "nvidia-gpu-operator", name: "NVIDIA GPU Operator", type: "gpu" },
  { id: "intel-xpumd", name: "Intel XPUM Daemon", type: "gpu" },
  { id: "longhorn", name: "Longhorn", type: "csi" },
  { id: "local-path-provisioner", name: "Local Path Provisioner", type: "csi" },
  { id: "prometheus", name: "Prometheus", type: "helm" },
];

describe("installedAppNamesByType", () => {
  it("matches Helm releases by release name and chart base name", () => {
    const releases = [
      { name: "nvidia-gpu-operator", chart: "gpu-operator-26.7.3" },
      { name: "my-storage", chart: "longhorn-1.6.0" },
      { name: "prometheus", chart: "prometheus-25.0.0" },
    ];
    expect(installedAppNamesByType(releases, [], catalog, "gpu")).toEqual(["NVIDIA GPU Operator"]);
    expect(installedAppNamesByType(releases, [], catalog, "csi")).toEqual(["Longhorn"]);
    // Ids back the runtime pickers; names back the header tiles.
    expect(installedAppIdsByType(releases, [], catalog, "gpu")).toEqual(["nvidia-gpu-operator"]);
    expect(installedAppIdsByType(releases, [], catalog, "csi")).toEqual(["longhorn"]);
  });

  it("matches manifest groups by appId and lists multiple CSI drivers", () => {
    const releases = [{ name: "nvidia-gpu-operator" }];
    const names = installedAppNamesByType(
      releases,
      ["local-path-provisioner", "longhorn"],
      catalog,
      "csi",
    );
    expect(names).toEqual(["Longhorn", "Local Path Provisioner"]);
  });

  it("returns nothing when no installed app matches the type", () => {
    expect(installedAppNamesByType([{ name: "prometheus" }], [], catalog, "gpu")).toEqual([]);
  });
});
