package provisioner

import (
	"fmt"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// gpuJoinFlags renders the kubeadm join flags that label and taint a
// GPU worker at registration. Empty when the node has no GPU. The
// vendor device plugin (catalog operator) advertises the actual
// resource; these labels are the host's scheduling contract.
func gpuJoinFlags(g *model.GPUConfig) string {
	if g == nil || g.Count <= 0 {
		return ""
	}
	labels := []string{
		"harbormaster.io/gpu.present=true",
		"harbormaster.io/gpu.vendor=" + g.Vendor,
		fmt.Sprintf("harbormaster.io/gpu.count=%d", g.Count),
	}
	flags := " --node-labels " + strings.Join(labels, ",")
	if g.Tainted() {
		flags += " --register-with-taints harbormaster.io/gpu=true:NoSchedule"
	}
	return flags
}

// workerGPUJoinFlags is gpuJoinFlags for one node of a cluster: the
// worker pool's GPU config, and only for drydock-provisioned nodes -
// bare-metal hosts are labeled by the operator.
func workerGPUJoinFlags(node model.Node, clusterCfg model.ClusterConfig) string {
	if node.Role != model.NodeRoleWorker || node.Origin == model.NodeOriginBareMetal {
		return ""
	}
	return gpuJoinFlags(clusterCfg.Worker.VMConfig.GPU)
}
