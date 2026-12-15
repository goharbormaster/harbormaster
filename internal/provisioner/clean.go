package provisioner

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

const nodeCleanupScript = `set -u
sudo kubeadm reset -f || true
sudo systemctl stop kubelet || true
sudo systemctl disable kubelet || true

. /etc/os-release 2>/dev/null || true
OS_FAMILY="${ID_LIKE:-$ID}"

case "${ID:-} ${OS_FAMILY:-}" in
	*debian*|*ubuntu*)
		sudo apt-mark unhold kubelet kubeadm kubectl 2>/dev/null || true
		sudo DEBIAN_FRONTEND=noninteractive apt-get purge -y kubelet kubeadm kubectl kubernetes-cni cri-tools 2>/dev/null || true
		sudo DEBIAN_FRONTEND=noninteractive apt-get autoremove -y 2>/dev/null || true
		sudo rm -f /etc/apt/sources.list.d/kubernetes.list /etc/apt/keyrings/kubernetes-apt-keyring.gpg
		;;

	*rhel*|*centos*|*fedora*|*rocky*|*almalinux*)
		PKG_MGR="dnf"
		command -v dnf >/dev/null 2>&1 || PKG_MGR="yum"
		sudo "$PKG_MGR" remove -y kubelet kubeadm kubectl kubernetes-cni cri-tools 2>/dev/null || true
		sudo rm -f /etc/yum.repos.d/kubernetes.repo
		;;

	*suse*|*opensuse*|*sles*)
		sudo zypper --non-interactive remove -y kubelet kubeadm kubectl kubernetes-cni cri-tools 2>/dev/null || true
		sudo zypper --non-interactive removerepo kubernetes 2>/dev/null || true
		;;
esac

sudo rm -rf /etc/kubernetes /var/lib/etcd /var/lib/kubelet /etc/cni/net.d /var/lib/cni /usr/local/bin/cilium /root/.kube "$HOME/.kube"
sudo iptables -F && sudo iptables -t nat -F && sudo iptables -t mangle -F && sudo iptables -X || true
command -v nft >/dev/null 2>&1 && sudo nft flush ruleset 2>/dev/null || true
sudo ipvsadm --clear 2>/dev/null || true

for iface in cni0 flannel.1 cilium_host cilium_net cilium_vxlan vxlan.calico kube-ipvs0; do
	sudo ip link delete "$iface" 2>/dev/null || true
done

sudo systemctl daemon-reload || true
sudo systemctl restart containerd || true`

func CleanKubernetesNode(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("clean node %s canceled: %w", node.IP, err)
	}

	targetHost := strings.TrimSpace(node.IP)
	if targetHost == "" {
		return fmt.Errorf("clean node: empty host address")
	}

	slog.Info("cleaning Kubernetes state and packages from node", "host", targetHost)

	if _, err := execSSH.Run(ctx, targetHost, sshForNode(cfg, node), nodeCleanupScript); err != nil {
		return fmt.Errorf("clean node %s: %w", targetHost, err)
	}

	slog.Info("node cleaned and Kubernetes packages removed successfully", "host", targetHost)
	return nil
}
