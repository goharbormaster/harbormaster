package handlers

import (
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestGPUInstallTarget(t *testing.T) {
	// No GPU plugin selected: nothing to install.
	if _, _, ok := gpuInstallTarget(model.ClusterRecord{}); ok {
		t.Fatal("empty GPU must not produce an install target")
	}

	rec := model.ClusterRecord{
		Name:       "prod",
		Kubeconfig: "prod.yaml",
		Config: model.ClusterConfig{Provision: model.ClusterProvisionConfig{
			GPU:       "nvidia-gpu-operator",
			GPUFields: map[string]string{"driver.enabled": "false"},
			GPUValues: "dcgmExporter:\n  enabled: true\n",
		}},
	}
	kubeconfig, req, ok := gpuInstallTarget(rec)
	if !ok || kubeconfig != "prod.yaml" || req.AppID != "nvidia-gpu-operator" || req.Cluster != "prod" {
		t.Fatalf("target = %q %+v %v", kubeconfig, req, ok)
	}
	if req.Fields["driver.enabled"] != "false" || req.ValuesYAML == "" {
		t.Fatalf("fields/values not carried: %+v", req)
	}
}
