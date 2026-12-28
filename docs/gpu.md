# GPU node pools

GPU nodes are ordinary worker nodes with accelerators attached by the
drydock and a scheduling contract applied at join time. HarborMaster
never installs drivers or device plugins - the vendor operator (from the
app catalog) does.

## Pool configuration

The **GPU** section of the worker pool box in the create-cluster dialog
(and the blueprint editor) sets:

| Field | Meaning |
|---|---|
| count | GPUs **per node** - a node may carry several |
| vendor | `nvidia`, `amd`, `intel` or `other` (drives labels and the operator choice) |
| type | free-form model name for display (e.g. `A100`) |
| taint | taint the nodes so only GPU workloads schedule there (on by default) |
| per-node fields | the drydock's `Target "gpu"` schema fields (passthrough IDs, vGPU profile, ...) |

GPUs are only allowed on worker pools; control-plane and LB pools are
rejected. `count` is per node, so a pool of 3 nodes with `count: 2`
requests 6 GPUs from the drydock.

## Scheduling contract

On join, each GPU worker is registered with:

- labels `harbormaster.io/gpu.present=true`,
  `harbormaster.io/gpu.vendor=<vendor>`, `harbormaster.io/gpu.count=<n>`
- taint `harbormaster.io/gpu=true:NoSchedule` unless `taint` is off

Vendor-native labels (`nvidia.com/gpu.present`, ...) are left to the
device plugin / node feature discovery. Bare-metal hosts are labeled by
the operator, not by HarborMaster.

## Autoscaling

With the tainted default, a GPU worker pool scales up **only on GPU
demand** - Pending workload Pods rejected with `Insufficient
nvidia.com/gpu` (or another vendor resource containing `gpu`). CPU
pressure and sustained CPU/memory load do not add GPU nodes, because a
CPU workload cannot schedule on them anyway.

A pool without GPUs ignores GPU-only demand and logs a warning: adding a
node there would not help. GPU nodes are never scaled down while any GPU
is allocated, even if CPU looks idle.

## Visibility

The cluster **Nodes** tab shows `allocated / allocatable` GPUs per node
next to CPU/memory. Allocatable comes from the device plugin's node
status; allocated from running Pod requests.

## Drydock support

Drydocks that attach specific devices expose `Target "gpu"` fields:
vSphere (`pciDeviceIDs`, `vgpuProfile`), Proxmox (`hostpci`), libvirt
(`hostDev`), KubeVirt (`gpuResourceName`, `gpuCount`). Cloud drydocks
(EC2 `instanceType`, OpenStack `flavor`) get GPUs from the instance type
with no extra fields. Docker, VMware Workstation and Hetzner cannot
provide GPU nodes (containers, no passthrough, no GPU instance types).
