package handlers

import (
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// builtinBlueprints are starter blueprints shipped with HarborMaster.
// They are read-only: instantiate or export them, or save a copy.
func builtinBlueprints() []model.ClusterBlueprint {
	stamp := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	base := func(id, name, description string) model.ClusterBlueprint {
		return model.ClusterBlueprint{
			ID:          id,
			Name:        name,
			Description: description,
			BuiltIn:     true,
			CreatedAt:   stamp,
			UpdatedAt:   stamp,
			Cluster: model.ClusterConfig{
				ClusterDomain: "k8s.local",
				Provision: model.ClusterProvisionConfig{
					KubernetesVersion: model.DefaultKubernetesVersion,
					PodCIDR:           model.DefaultPodCIDR,
					CNI:               model.DefaultCNI,
					CRI:               model.DefaultCRI,
				},
			},
		}
	}

	single := base("builtin-single-node", "Single-node starter",
		"One control plane that also runs workloads - the fastest way to a working cluster.")
	single.Cluster.ControlPlane = model.NodePoolConfig{Role: model.NodeRoleControlPlane, Count: 1, VMConfig: model.CreateVMArgs{CPU: 2, RAM: 4096}}
	single.Cluster.Worker = model.NodePoolConfig{Role: model.NodeRoleWorker, Count: 0}
	single.Cluster.LB = model.NodePoolConfig{Role: model.NodeRoleLB, Count: 0}
	single.Apps = []model.AppBlueprint{{AppID: "metrics-server"}}

	ha := base("builtin-ha-production", "HA production",
		"Three control planes behind a VIP, three workers and a load-balancer node, Cilium networking.")
	ha.Cluster.Provision.CNI = "cilium"
	ha.Cluster.ControlPlane = model.NodePoolConfig{Role: model.NodeRoleControlPlane, Count: 3, VMConfig: model.CreateVMArgs{CPU: 2, RAM: 4096}}
	ha.Cluster.Worker = model.NodePoolConfig{Role: model.NodeRoleWorker, Count: 3, VMConfig: model.CreateVMArgs{CPU: 4, RAM: 8192}}
	ha.Cluster.LB = model.NodePoolConfig{Role: model.NodeRoleLB, Count: 1, VMConfig: model.CreateVMArgs{CPU: 1, RAM: 1024}}
	ha.Apps = []model.AppBlueprint{
		{AppID: "metrics-server"},
		{AppID: "ingress-nginx"},
		{AppID: "cert-manager"},
	}

	edge := base("builtin-edge-light", "Edge / lightweight",
		"A single control plane plus one worker, Calico networking and CRI-O.")
	edge.Cluster.Provision.CNI = "calico"
	edge.Cluster.Provision.CRI = "crio"
	edge.Cluster.ControlPlane = model.NodePoolConfig{Role: model.NodeRoleControlPlane, Count: 1, VMConfig: model.CreateVMArgs{CPU: 2, RAM: 2048}}
	edge.Cluster.Worker = model.NodePoolConfig{Role: model.NodeRoleWorker, Count: 1, VMConfig: model.CreateVMArgs{CPU: 2, RAM: 2048}}
	edge.Cluster.LB = model.NodePoolConfig{Role: model.NodeRoleLB, Count: 0}
	edge.Apps = []model.AppBlueprint{{AppID: "metrics-server"}}

	return []model.ClusterBlueprint{single, ha, edge}
}

// builtinBlueprint finds one shipped starter blueprint by ID.
func builtinBlueprint(id string) (model.ClusterBlueprint, bool) {
	for _, bp := range builtinBlueprints() {
		if bp.ID == id {
			return bp, true
		}
	}
	return model.ClusterBlueprint{}, false
}
