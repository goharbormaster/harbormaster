package provisioner

import (
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestGPUJoinFlags(t *testing.T) {
	no := false
	cases := []struct {
		name string
		gpu  *model.GPUConfig
		want []string
		not  []string
	}{
		{name: "nil", gpu: nil, not: []string{"--node-labels", "--register-with-taints"}},
		{name: "zero count", gpu: &model.GPUConfig{Vendor: model.GPUVendorNvidia}, not: []string{"--node-labels"}},
		{
			name: "two gpus tainted by default",
			gpu:  &model.GPUConfig{Count: 2, Vendor: model.GPUVendorNvidia},
			want: []string{
				"--node-labels harbormaster.io/gpu.present=true,harbormaster.io/gpu.vendor=nvidia,harbormaster.io/gpu.count=2",
				"--register-with-taints harbormaster.io/gpu=true:NoSchedule",
			},
		},
		{
			name: "taint opted out",
			gpu:  &model.GPUConfig{Count: 1, Vendor: model.GPUVendorAMD, Taint: &no},
			want: []string{"harbormaster.io/gpu.vendor=amd"},
			not:  []string{"--register-with-taints"},
		},
	}
	for _, tc := range cases {
		got := gpuJoinFlags(tc.gpu)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing %q", tc.name, got, w)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(got, n) {
				t.Errorf("%s: %q must not contain %q", tc.name, got, n)
			}
		}
	}
}

func TestWorkerGPUJoinFlagsOnlyWorkerDrydockNodes(t *testing.T) {
	cfg := model.ClusterConfig{Worker: model.NodePoolConfig{
		Role:     model.NodeRoleWorker,
		VMConfig: model.CreateVMArgs{GPU: &model.GPUConfig{Count: 1, Vendor: model.GPUVendorIntel}},
	}}
	worker := model.Node{Name: "w1", Role: model.NodeRoleWorker}
	if got := workerGPUJoinFlags(worker, cfg); !strings.Contains(got, "gpu.vendor=intel") {
		t.Errorf("worker flags = %q, want the GPU labels", got)
	}
	bare := worker
	bare.Origin = model.NodeOriginBareMetal
	if got := workerGPUJoinFlags(bare, cfg); got != "" {
		t.Errorf("bare-metal flags = %q, want none", got)
	}
	cp := model.Node{Name: "cp", Role: model.NodeRoleControlPlane}
	if got := workerGPUJoinFlags(cp, cfg); got != "" {
		t.Errorf("control-plane flags = %q, want none", got)
	}
}
