import { describe, expect, it } from "vitest";
import {
  buildCreateClusterPayload,
  emptyForm,
  formFromDefaults,
  type DefaultsResponse,
} from "./deploy";

describe("GPU pool payload", () => {
  it("writes a worker GPU request into the pool VMConfig", () => {
    const form = emptyForm();
    form.worker = {
      ...form.worker,
      count: 1,
      gpu: { count: 2, vendor: "amd", type: "MI300", taint: false, params: { hostDev: "0000:3b:00.0" } },
    };
    const payload = buildCreateClusterPayload({} as DefaultsResponse, form);
    const worker = (payload.cluster as Record<string, Record<string, unknown>>).Worker;
    expect((worker.VMConfig as Record<string, unknown>).GPU).toEqual({
      Count: 2,
      Vendor: "amd",
      Type: "MI300",
      Taint: false,
      Device: { hostDev: "0000:3b:00.0" },
    });
  });

  it("omits GPU when the pool has none", () => {
    const form = emptyForm();
    form.worker = { ...form.worker, count: 1, gpu: undefined };
    const payload = buildCreateClusterPayload({} as DefaultsResponse, form);
    const worker = (payload.cluster as Record<string, Record<string, unknown>>).Worker;
    expect((worker.VMConfig as Record<string, unknown>).GPU).toBeUndefined();
  });

  it("reads GPU defaults back into the form (taint defaults on)", () => {
    const partial = formFromDefaults({
      cluster: {
        Worker: {
          count: 1,
          vmConfig: { gpu: { count: 1, vendor: "nvidia", device: { pciDeviceIDs: "a,b" } } },
        },
      },
    });
    expect(partial.worker?.gpu).toEqual({
      count: 1,
      vendor: "nvidia",
      type: "",
      taint: true,
      params: { pciDeviceIDs: "a,b" },
    });
  });
});
