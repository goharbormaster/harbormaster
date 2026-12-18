package handlers

import (
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestCSIInstallTarget(t *testing.T) {
	// No CSI selected: nothing to install.
	if _, _, ok := csiInstallTarget(model.ClusterRecord{}); ok {
		t.Fatal("empty CSI must not produce an install target")
	}

	rec := model.ClusterRecord{
		Name:       "prod",
		Kubeconfig: "prod.yaml",
		Config: model.ClusterConfig{Provision: model.ClusterProvisionConfig{
			CSI:       "longhorn",
			CSIFields: map[string]string{"replicaCount": "2"},
			CSIValues: "persistence:\n  defaultClass: true\n",
		}},
	}
	kubeconfig, req, ok := csiInstallTarget(rec)
	if !ok || kubeconfig != "prod.yaml" || req.AppID != "longhorn" || req.Cluster != "prod" {
		t.Fatalf("target = %q %+v %v", kubeconfig, req, ok)
	}
	if req.Fields["replicaCount"] != "2" || req.ValuesYAML == "" {
		t.Fatalf("fields/values not carried: %+v", req)
	}

	// Falls back to the provision config's kubeconfig path.
	rec.Kubeconfig = ""
	rec.Config.Provision.KubeconfigOut = "written.yaml"
	if kubeconfig, _, _ := csiInstallTarget(rec); kubeconfig != "written.yaml" {
		t.Fatalf("kubeconfig = %q, want written.yaml", kubeconfig)
	}
}
