package k8s

import "testing"

const dcgmSample = `# HELP DCGM_FI_DEV_GPU_UTIL GPU utilization (in %).
# TYPE DCGM_FI_DEV_GPU_UTIL gauge
DCGM_FI_DEV_GPU_UTIL{gpu="0",UUID="GPU-a",device="nvidia0",modelName="NVIDIA GeForce RTX 4070 Ti SUPER",Hostname="gpu-1"} 40
DCGM_FI_DEV_GPU_UTIL{gpu="1",UUID="GPU-b",device="nvidia1",Hostname="gpu-1"} 60
DCGM_FI_DEV_FB_USED{gpu="0",UUID="GPU-a"} 2048
DCGM_FI_DEV_FB_USED{gpu="1",UUID="GPU-b"} 1024
DCGM_FI_DEV_FB_FREE{gpu="0",UUID="GPU-a"} 14000
DCGM_FI_DEV_FB_FREE{gpu="1",UUID="GPU-b"} 15000
DCGM_FI_DEV_GPU_TEMP{gpu="0",UUID="GPU-a"} 55
DCGM_FI_DEV_GPU_TEMP{gpu="1",UUID="GPU-b"} 61
DCGM_FI_DEV_POWER_USAGE{gpu="0",UUID="GPU-a"} 120.5
DCGM_FI_DEV_POWER_USAGE{gpu="1",UUID="GPU-b"} 99.5
DCGM_FI_PROF_SM_ACTIVE{gpu="0",UUID="GPU-a"} 0.25
DCGM_FI_PROF_SM_ACTIVE{gpu="1",UUID="GPU-b"} 0.75
DCGM_FI_PROF_TENSOR_ACTIVE{gpu="0",UUID="GPU-a"} 0.1
DCGM_FI_PROF_TENSOR_ACTIVE{gpu="1",UUID="GPU-b"} NaN
DCGM_FI_DEV_XID_ERRORS{gpu="0",UUID="GPU-a"} 0
DCGM_FI_DEV_XID_ERRORS{gpu="1",UUID="GPU-b"} 79
`

const amdSample = `# HELP gpu_gfx_activity Graphics engine usage percentage.
gpu_gfx_activity{gpu_id="0",hostname="amd-1",card_model="MI300X"} 30
gpu_used_vram{gpu_id="0",hostname="amd-1"} 1000
gpu_total_vram{gpu_id="0",hostname="amd-1"} 8000
gpu_edge_temperature{gpu_id="0",hostname="amd-1"} 45
gpu_package_power{gpu_id="0",hostname="amd-1"} 90.5
`

const intelSample = `# HELP hw_gpu_utilization_ratio GPU engine utilization ratio.
hw_gpu_utilization_ratio{hw_id="gpu0",pci_bdf="0000:03:00.0"} 0.2
hw_memory_usage_bytes{hw_id="gpu0",pci_bdf="0000:03:00.0"} 1073741824
hw_memory_size_bytes{hw_id="gpu0",pci_bdf="0000:03:00.0"} 2147483648
hw_temperature_celsius{hw_id="gpu0",pci_bdf="0000:03:00.0"} 50
hw_power_watts{hw_id="gpu0",pci_bdf="0000:03:00.0"} 75
`

const dcgm4Sample = `# TYPE DCGM_FI_DEV_GPU_UTIL_RATIO gauge
DCGM_FI_DEV_GPU_UTIL_RATIO{gpu="0",UUID="GPU-a",device="nvidia0"} 0.4
DCGM_FI_DEV_FB_USED_BYTES{gpu="0",UUID="GPU-a"} 2684354560
DCGM_FI_DEV_FB_FREE_BYTES{gpu="0",UUID="GPU-a"} 15032385536
DCGM_FI_DEV_FB_CAPACITY_BYTES{gpu="0",UUID="GPU-a"} 17716740096
DCGM_FI_DEV_GPU_TEMP_CELSIUS{gpu="0",UUID="GPU-a"} 49
DCGM_FI_DEV_BOARD_POWER_WATTS{gpu="0",UUID="GPU-a"} 22.5
`

func TestParseGPUTelemetryDCGM4(t *testing.T) {
	var acc gpuTelemetryAccumulator
	acc.addText("ns/dcgm", dcgm4Sample)
	m := acc.result()
	if m == nil {
		t.Fatal("expected metrics")
	}
	if m.Devices != 1 {
		t.Errorf("devices = %d, want 1", m.Devices)
	}
	if m.UtilPercent != 40 {
		t.Errorf("util = %v, want 40", m.UtilPercent)
	}
	if m.MemUsedMB != 2560 || m.MemTotalMB != 16896 {
		t.Errorf("mem used/total = %v/%v, want 2560/16896", m.MemUsedMB, m.MemTotalMB)
	}
	if m.TempC != 49 || m.PowerW != 22.5 {
		t.Errorf("temp/power = %v/%v, want 49/22.5", m.TempC, m.PowerW)
	}
}

func TestParseGPUTelemetryAllVendors(t *testing.T) {
	var acc gpuTelemetryAccumulator
	acc.addText("ns/dcgm", dcgmSample)
	acc.addText("ns/amd", amdSample)
	acc.addText("ns/intel", intelSample)
	m := acc.result()
	if m == nil {
		t.Fatal("expected metrics")
	}
	if m.Devices != 4 {
		t.Errorf("devices = %d, want 4 (2 NVIDIA + 1 AMD + 1 Intel)", m.Devices)
	}
	if m.UtilPercent != 37.5 { // (40+60+30+20)/4
		t.Errorf("util = %v, want 37.5", m.UtilPercent)
	}
	if m.MemUsedMB != 5096 { // 3072 + 1000 + 1024
		t.Errorf("mem used = %v, want 5096", m.MemUsedMB)
	}
	if m.MemTotalMB != 42120 { // 32072 + 8000 + 2048
		t.Errorf("mem total = %v, want 42120", m.MemTotalMB)
	}
	if m.TempC != 61 {
		t.Errorf("temp = %v, want 61 (max)", m.TempC)
	}
	if m.PowerW != 385.5 { // 220 + 90.5 + 75
		t.Errorf("power = %v, want 385.5", m.PowerW)
	}
	if m.SMActivePercent != 50 { // DCGM ratios normalized
		t.Errorf("sm active = %v, want 50", m.SMActivePercent)
	}
	if m.TensorActivePercent != 10 { // NaN sample ignored
		t.Errorf("tensor active = %v, want 10", m.TensorActivePercent)
	}
	if m.XIDErrorCode != 79 { // highest code across devices
		t.Errorf("xid error code = %v, want 79", m.XIDErrorCode)
	}
}

func TestParseGPUTelemetryHealth(t *testing.T) {
	var acc gpuTelemetryAccumulator
	acc.addText("ns/amd", `gpu_health{gpu_id="0",hostname="amd-1"} 0
`)
	acc.addText("ns/intel", `hw_status{hw_id="gpu0",hw_type="memory",hw_state="critical"} 1
hw_status{hw_id="gpu0",hw_type="gpu",hw_state="ok"} 1
`)
	m := acc.result()
	if m == nil {
		t.Fatal("expected metrics")
	}
	if want := "amd:ecc; intel:memory=critical"; m.HealthIssue != want {
		t.Fatalf("health issue = %q, want %q", m.HealthIssue, want)
	}
	// A healthy AMD flag clears the issue.
	var ok gpuTelemetryAccumulator
	ok.addText("ns/amd", `gpu_health{gpu_id="0"} 1`)
	if m := ok.result(); m == nil || m.HealthIssue != "" {
		t.Fatalf("healthy flag = %+v, want no health issue", m)
	}
}

func TestParseGPUTelemetryEmpty(t *testing.T) {
	var acc gpuTelemetryAccumulator
	acc.addText("ns/other", "# no GPU samples\nsome_metric{gpu=\"0\"} 42\n")
	if m := acc.result(); m != nil {
		t.Fatalf("expected nil without recognized samples, got %+v", m)
	}
}

func TestParseLabels(t *testing.T) {
	got := parseLabels(`gpu="0",modelName="A, B",hostname="node-1"`)
	if got["gpu"] != "0" || got["modelName"] != "A, B" || got["hostname"] != "node-1" {
		t.Fatalf("labels = %#v", got)
	}
}
