package provisioner

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"text/template"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
	"golang.org/x/sync/errgroup"
)

const (
	sshReadyTimeout  = 2 * time.Minute
	dockerCentOSRepo = "https://download.docker.com/linux/centos/docker-ce.repo"
	dockerFedoraRepo = "https://download.docker.com/linux/fedora/docker-ce.repo"
	hostsBlockStart  = "# harbormaster-nodes-start"
	hostsBlockEnd    = "# harbormaster-nodes-end"
)

var nodeInstallScriptTmpl = template.Must(template.New("node-install").Parse(`set -e

configure_containerd() {
	sudo mkdir -p /etc/containerd
	sudo containerd config default | sudo tee /etc/containerd/config.toml >/dev/null
	sudo sed -i 's/SystemdCgroup = false/SystemdCgroup = true/g' /etc/containerd/config.toml
	sudo systemctl daemon-reload
	sudo systemctl enable --now containerd
}

dpkg_lock_free() {
	if command -v fuser >/dev/null 2>&1; then
		if sudo fuser /var/lib/dpkg/lock-frontend >/dev/null 2>&1; then
			return 1
		fi
		return 0
	fi
	for pid in $(pgrep -f 'unattended-upgrad[e]' 2>/dev/null); do
		if [ "$pid" != "$$" ]; then
			return 1
		fi
	done
	return 0
}

wait_dpkg_lock() {
	# Fresh clones run unattended-upgrades on first boot, holding the
	# dpkg frontend lock for minutes; apt-get then aborts with exit
	# 100 ("Could not get lock ... held by process ... unattended-upgr").
	# The holder is a Python process, so name-only pgrep -x checks
	# miss it (comm reads "python3"): ask fuser who holds the lock
	# when available, else match the full command line (pgrep -f,
	# bracketed so we never match this script's own shell).
	for _ in $(seq 1 60); do
		if dpkg_lock_free; then
			return 0
		fi
		sleep 5
	done
	# Still locked after ~5 minutes: stop unattended-upgrades so its
	# apt child can finish and release the lock, then wait briefly.
	sudo systemctl stop unattended-upgrades >/dev/null 2>&1 || true
	for _ in $(seq 1 12); do
		if dpkg_lock_free; then
			return 0
		fi
		sleep 5
	done
}

apt_get() {
	wait_dpkg_lock
	sudo DEBIAN_FRONTEND=noninteractive LC_ALL=C apt-get "$@"
}

wait_pkg_lock() {
	# dnf waits on its own lock, but yum exits fast ("another copy of
	# yum is running") and zypper refuses to start under a held zypp
	# lock. Wait out a concurrent dnf/yum/zypper (dnf-automatic or a
	# PackageKit backend) before invoking ours.
	for _ in $(seq 1 24); do
		busy=""
		for proc in dnf dnf-automatic yum zypper; do
			if pgrep -x "$proc" >/dev/null 2>&1; then
				busy=1
			fi
		done
		if [ -z "$busy" ]; then
			return 0
		fi
		sleep 5
	done
}

pkg_install() {
	wait_pkg_lock
	sudo "$PKG_MGR" install -y "$@"
}

zypper_run() {
	wait_pkg_lock
	sudo zypper --non-interactive "$@"
}

if ! command -v kubeadm >/dev/null 2>&1 || ! command -v conntrack >/dev/null 2>&1 || ! command -v socat >/dev/null 2>&1 || ! systemctl list-unit-files | grep -q '{{.RuntimeService}}'; then
	sudo modprobe overlay || true
	sudo modprobe br_netfilter || true
	printf "overlay\nbr_netfilter\n" | sudo tee /etc/modules-load.d/k8s.conf >/dev/null
	printf "net.bridge.bridge-nf-call-iptables=1\nnet.bridge.bridge-nf-call-ip6tables=1\nnet.ipv4.ip_forward=1\n" | sudo tee /etc/sysctl.d/k8s.conf >/dev/null
	sudo sysctl --system >/dev/null 2>&1 || true

	. /etc/os-release
	OS_FAMILY="${ID_LIKE:-$ID}"

	case "${ID:-} ${OS_FAMILY:-}" in
		*debian*|*ubuntu*)
			sudo rm -f /etc/apt/sources.list.d/kubernetes.list
			apt_get update -y
			apt_get install -y conntrack socat iproute2 apt-transport-https ca-certificates curl gpg{{if not .CRIInstallScript}} containerd{{end}}
			{{if not .CRIInstallScript}}configure_containerd{{end}}

			sudo mkdir -p -m 755 /etc/apt/keyrings
			sudo rm -f /etc/apt/keyrings/kubernetes-apt-keyring.gpg
			curl -fsSL "{{.DebRepo}}Release.key" | sudo gpg --batch --yes --dearmor -o /etc/apt/keyrings/kubernetes-apt-keyring.gpg
			echo "deb [signed-by=/etc/apt/keyrings/kubernetes-apt-keyring.gpg] {{.DebRepo}} /" | sudo tee /etc/apt/sources.list.d/kubernetes.list >/dev/null
			apt_get update -y
			apt_get install -y kubelet kubeadm kubectl
			sudo apt-mark hold kubelet kubeadm kubectl
			;;

		*rhel*|*centos*|*fedora*|*rocky*|*almalinux*)
			PKG_MGR="dnf"
			command -v dnf >/dev/null 2>&1 || PKG_MGR="yum"
			sudo setenforce 0 2>/dev/null || true
			sudo sed -i 's/^SELINUX=enforcing$/SELINUX=permissive/' /etc/selinux/config 2>/dev/null || true
			pkg_install conntrack-tools socat iproute curl ca-certificates device-mapper-persistent-data lvm2

			DOCKER_REPO="{{.DockerCentOSRepo}}"
			if [ "${ID:-}" = "fedora" ]; then
				DOCKER_REPO="{{.DockerFedoraRepo}}"
			fi
			sudo curl -fsSL "$DOCKER_REPO" -o /etc/yum.repos.d/docker-ce.repo

			{{if not .CRIInstallScript}}pkg_install containerd.io || pkg_install containerd
			configure_containerd{{end}}

			cat <<EOF | sudo tee /etc/yum.repos.d/kubernetes.repo >/dev/null
[kubernetes]
name=Kubernetes
baseurl={{.RpmRepo}}
enabled=1
gpgcheck=1
gpgkey={{.RpmRepo}}repodata/repomd.xml.key
exclude=kubelet kubeadm kubectl cri-tools kubernetes-cni
EOF
			pkg_install kubelet kubeadm kubectl --disableexcludes=kubernetes
			sudo systemctl enable kubelet
			;;

		*suse*|*opensuse*|*sles*)
			zypper_run refresh
			zypper_run install -y {{if not .CRIInstallScript}}containerd {{end}}conntrack-tools socat iproute2 curl ca-certificates
			{{if not .CRIInstallScript}}configure_containerd{{end}}

			zypper_run addrepo -f "{{.RpmRepo}}" kubernetes || true
			zypper_run --gpg-auto-import-keys install -y kubelet kubeadm kubectl
			sudo systemctl enable kubelet
			;;

		*)
			echo "Unsupported Linux distribution: ID=${ID:-unknown} ID_LIKE=${ID_LIKE:-unknown}" >&2
			exit 1
			;;
	esac
fi
{{if .CRIInstallScript}}
# Catalog container runtime (non-default CRI): installed by its app
# installScript above the kubeadm/kubelet package steps. The script
# runs in this same shell, so apt_get/wait_dpkg_lock helpers apply.
{{.CRIInstallScript}}
{{end}}
{{if not .CRIInstallScript}}PAUSE_IMG=$(kubeadm config images list 2>/dev/null | grep pause | head -n1)
if [ -n "$PAUSE_IMG" ]; then
	sudo sed -i "s|sandbox_image = .*|sandbox_image = \"$PAUSE_IMG\"|g" /etc/containerd/config.toml
	sudo sed -i "s|sandbox = .*|sandbox = \"$PAUSE_IMG\"|g" /etc/containerd/config.toml
fi
{{end}}sudo systemctl restart '{{.RuntimeService}}'`))

// prepareNodes prepares the given nodes; hostsBlock is built from
// hostsNodes (for a single new node joining an existing cluster this is
// the full cluster list, so /etc/hosts is complete). clusterCfg
// supplies per-role additional disks for guest-side preparation.
func prepareNodes(ctx context.Context, nodes []model.Node, hostsNodes []model.Node, cfg model.ClusterProvisionConfig, clusterCfg model.ClusterConfig, appsDir string) error {
	hostsBlock := buildHostsBlock(hostsNodes)
	criScript, runtimeService, err := resolveCRI(cfg, appsDir)
	if err != nil {
		return err
	}
	installCmd, err := buildOSAwareInstallScript(cfg.KubernetesVersion, criScript, runtimeService)
	if err != nil {
		return err
	}

	g, groupCtx := errgroup.WithContext(ctx)
	g.SetLimit(8)
	for _, n := range nodes {
		node := n
		disks := poolDisksForRole(clusterCfg, node.Role)
		g.Go(func() error {
			return prepareSingleNode(groupCtx, node, hostsBlock, installCmd, sshForNode(cfg, node), disks, cfg)
		})
	}

	return g.Wait()
}

func prepareSingleNode(ctx context.Context, node model.Node, hostsBlock, installCmd string, sshCfg ssh.SSHConfig, disks []model.Disk, cfg model.ClusterProvisionConfig) error {
	slog.Info("waiting for SSH and configuring hostname", "node", node.Name, "ip", node.IP)
	if err := execSSH.Wait(ctx, node.IP, sshReadyTimeout); err != nil {
		return fmt.Errorf("node %s (%s) unreachable via SSH: %w", node.Name, node.IP, err)
	}

	shortName, _, _ := strings.Cut(node.Name, ".")
	fullHostsContent := fmt.Sprintf("%s\n127.0.1.1 %s %s\n%s\n%s",
		hostsBlockStart,
		node.Name,
		shortName,
		hostsBlock,
		hostsBlockEnd,
	)

	hostCmd := fmt.Sprintf(
		"sudo hostnamectl set-hostname %s && "+
			"sudo sed -i '/%s/,/%s/d' /etc/hosts && "+
			"cat << 'EOF' | sudo tee -a /etc/hosts > /dev/null\n%s\nEOF\n"+
			"(sudo swapoff -a || true) && "+
			"sudo sed -i.bak '/^[^#].*\\bswap\\b/s/^/#/' /etc/fstab",
		shellQuote(node.Name),
		hostsBlockStart,
		hostsBlockEnd,
		fullHostsContent,
	)
	if _, err := execSSH.Run(ctx, node.IP, sshCfg, hostCmd); err != nil {
		return fmt.Errorf("configuring host %s: %w", node.Name, err)
	}

	slog.Info("verifying container runtime and Kubernetes binaries on node", "node", node.Name, "ip", node.IP)
	if _, err := execSSH.Run(ctx, node.IP, sshCfg, installCmd); err != nil {
		return fmt.Errorf("preparing container runtime/k8s on node %s: %w", node.Name, err)
	}

	if len(disks) > 0 {
		slog.Info("preparing additional disks on node", "node", node.Name, "disks", len(disks))
		if err := prepareDisksOnNode(ctx, node, disks, cfg); err != nil {
			return err
		}
	}

	return nil
}

func buildHostsBlock(nodes []model.Node) string {
	entries := make([]string, 0, len(nodes))
	for _, node := range nodes {
		shortName, _, hasDomain := strings.Cut(node.Name, ".")
		if hasDomain {
			entries = append(entries, fmt.Sprintf("%s %s %s", node.IP, node.Name, shortName))
		} else {
			entries = append(entries, fmt.Sprintf("%s %s", node.IP, node.Name))
		}
	}
	return strings.Join(entries, "\n")
}

func buildOSAwareInstallScript(k8sVersion, criScript, runtimeService string) (string, error) {
	minor := normalizeK8sMinor(k8sVersion)
	if strings.TrimSpace(runtimeService) == "" {
		runtimeService = "containerd.service"
	}
	data := struct {
		DebRepo          string
		RpmRepo          string
		DockerCentOSRepo string
		DockerFedoraRepo string
		CRIInstallScript string
		RuntimeService   string
	}{
		DebRepo:          "https://pkgs.k8s.io/core:/stable:/" + minor + "/deb/",
		RpmRepo:          "https://pkgs.k8s.io/core:/stable:/" + minor + "/rpm/",
		DockerCentOSRepo: dockerCentOSRepo,
		DockerFedoraRepo: dockerFedoraRepo,
		CRIInstallScript: criScript,
		RuntimeService:   runtimeService,
	}

	var buf bytes.Buffer
	if err := nodeInstallScriptTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render node install script: %w", err)
	}
	return buf.String(), nil
}
