package model

import "testing"

func TestValidatePoolGPU(t *testing.T) {
	cases := []struct {
		name    string
		role    NodeRole
		gpu     *GPUConfig
		wantErr bool
	}{
		{name: "nil", role: NodeRoleWorker},
		{name: "zero count is no gpu", role: NodeRoleWorker, gpu: &GPUConfig{Vendor: GPUVendorNvidia}},
		{name: "worker", role: NodeRoleWorker, gpu: &GPUConfig{Count: 2, Vendor: GPUVendorAMD}},
		{name: "control plane rejected", role: NodeRoleControlPlane, gpu: &GPUConfig{Count: 1, Vendor: GPUVendorNvidia}, wantErr: true},
		{name: "lb rejected", role: NodeRoleLB, gpu: &GPUConfig{Count: 1, Vendor: GPUVendorNvidia}, wantErr: true},
		{name: "unknown vendor", role: NodeRoleWorker, gpu: &GPUConfig{Count: 1, Vendor: "quantum"}, wantErr: true},
		{name: "empty vendor", role: NodeRoleWorker, gpu: &GPUConfig{Count: 1}, wantErr: true},
	}
	for _, tc := range cases {
		err := ValidatePoolGPU("worker", tc.role, tc.gpu)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestGPUConfigTainted(t *testing.T) {
	no := false
	if (&GPUConfig{}).Tainted() != true {
		t.Error("unset taint must default to tainted")
	}
	if (&GPUConfig{Taint: &no}).Tainted() {
		t.Error("taint=false must opt out")
	}
}
