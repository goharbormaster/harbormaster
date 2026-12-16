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
	"golang.org/x/sync/errgroup"
)

// ValidateK8sUpgradeTarget checks that target is a legal in-place
// upgrade from current: same major version, and either the same
// minor (patch refresh to the latest patch in that minor's package
// repository) or exactly the next minor. Kubernetes only supports
// one-minor-at-a-time upgrades via kubeadm.
func ValidateK8sUpgradeTarget(current, target string) error {
	cMaj, cMin, _, cOk := model.ParseKubernetesVersion(current)
	tMaj, tMin, _, tOk := model.ParseKubernetesVersion(target)
	if !tOk {
		return fmt.Errorf("invalid target Kubernetes version %q: expected e.g. \"v1.36\"", target)
	}
	if !cOk {
		return fmt.Errorf("cannot determine the cluster's current Kubernetes version %q", current)
	}
	if tMaj != cMaj {
		return fmt.Errorf("major Kubernetes version changes (v%d -> v%d) are not supported; upgrade minor versions one at a time", cMaj, tMaj)
	}
	diff := tMin - cMin
	switch {
	case diff < 0:
		return fmt.Errorf("target Kubernetes v%d.%d is older than the current v%d.%d (downgrades are not supported)", tMaj, tMin, cMaj, cMin)
	case diff > 1:
		return fmt.Errorf("Kubernetes upgrades must go one minor version at a time: upgrade to v%d.%d first, then continue", cMaj, cMin+1)
	}
	return nil
}

// nodeK8sUpgradeScriptTmpl switches the node's Kubernetes package
// repository to the target minor and installs the requested packages
// (latest patch available in that repository). It mirrors the OS
// handling of the fresh-install script in prepare.go.
var nodeK8sUpgradeScriptTmpl = template.Must(template.New("node-k8s-upgrade").Parse(`set -e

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
	# The lock holder (unattended-upgrades on first boot) is a Python
	# process, so name-only pgrep -x checks miss it (comm reads
	# "python3"): use fuser when available, else match the full
	# command line (pgrep -f, bracketed against self-matching).
	for _ in $(seq 1 60); do
		if dpkg_lock_free; then
			return 0
		fi
		sleep 5
	done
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

. /etc/os-release
OS_FAMILY="${ID_LIKE:-$ID}"

case "${ID:-} ${OS_FAMILY:-}" in
	*debian*|*ubuntu*)
		sudo apt-mark unhold kubelet kubeadm kubectl >/dev/null 2>&1 || true
		sudo rm -f /etc/apt/sources.list.d/kubernetes.list
		sudo mkdir -p -m 755 /etc/apt/keyrings
		sudo rm -f /etc/apt/keyrings/kubernetes-apt-keyring.gpg
		curl -fsSL "{{.DebRepo}}Release.key" | sudo gpg --batch --yes --dearmor -o /etc/apt/keyrings/kubernetes-apt-keyring.gpg
		echo "deb [signed-by=/etc/apt/keyrings/kubernetes-apt-keyring.gpg] {{.DebRepo}} /" | sudo tee /etc/apt/sources.list.d/kubernetes.list >/dev/null
		apt_get update -y
		apt_get install -y {{.Packages}}
		sudo apt-mark hold kubelet kubeadm kubectl >/dev/null 2>&1 || true
		;;

	*rhel*|*centos*|*fedora*|*rocky*|*almalinux*)
		PKG_MGR="dnf"
		command -v dnf >/dev/null 2>&1 || PKG_MGR="yum"
		cat <<EOF | sudo tee /etc/yum.repos.d/kubernetes.repo >/dev/null
[kubernetes]
name=Kubernetes
baseurl={{.RpmRepo}}
enabled=1
gpgcheck=1
gpgkey={{.RpmRepo}}repodata/repomd.xml.key
exclude=kubelet kubeadm kubectl cri-tools kubernetes-cni
EOF
		pkg_install {{.Packages}} --disableexcludes=kubernetes
		;;

	*suse*|*opensuse*|*sles*)
		zypper_run remrepo kubernetes >/dev/null 2>&1 || true
		zypper_run addrepo -f "{{.RpmRepo}}" kubernetes
		zypper_run --gpg-auto-import-keys install -y {{.Packages}}
		;;

	*)
		echo "Unsupported Linux distribution: ID=${ID:-unknown} ID_LIKE=${ID_LIKE:-unknown}" >&2
		exit 1
		;;
esac`))

// buildK8sUpgradeScript renders the per-node package upgrade script
// for the target minor installing exactly the given packages
// (e.g. "kubeadm", or "kubelet kubectl").
func buildK8sUpgradeScript(targetVersion, packages string) (string, error) {
	minor := normalizeK8sMinor(targetVersion)
	data := struct {
		DebRepo  string
		RpmRepo  string
		Packages string
	}{
		DebRepo:  "https://pkgs.k8s.io/core:/stable:/" + minor + "/deb/",
		RpmRepo:  "https://pkgs.k8s.io/core:/stable:/" + minor + "/rpm/",
		Packages: packages,
	}
	var buf bytes.Buffer
	if err := nodeK8sUpgradeScriptTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render kubeadm upgrade script: %w", err)
	}
	return buf.String(), nil
}

// UpgradeCluster performs an in-place kubeadm upgrade of an existing
// cluster to targetVersion (same minor patch refresh, or the next
// minor — see ValidateK8sUpgradeTarget). Order follows the official
// kubeadm upgrade flow: first control plane (kubeadm upgrade apply),
// secondary control planes and workers (kubeadm upgrade node), with
// best-effort worker draining via the first control plane's
// kubeconfig. logFn (may be nil) receives progress lines for the
// caller's job log; everything is also slogged.
func UpgradeCluster(ctx context.Context, nodes []model.Node, cfg model.ClusterProvisionConfig, targetVersion string, logFn func(string)) error {
	cfg = applyProvisionDefaults(cfg)
	if err := ValidateK8sUpgradeTarget(cfg.KubernetesVersion, targetVersion); err != nil {
		return err
	}
	cps, workers := splitClusterNodesByRole(nodes)
	if len(cps) == 0 {
		return fmt.Errorf("at least one control plane node is required")
	}
	targetMinor := normalizeK8sMinor(targetVersion)

	log := func(msg string) {
		slog.Info(msg)
		if logFn != nil {
			logFn(msg)
		}
	}

	log(fmt.Sprintf("Upgrading Kubernetes from %s to %s on %d node(s)...", cfg.KubernetesVersion, targetMinor, len(nodes)))
	firstCP := cps[0]
	if err := upgradePrimaryControlPlane(ctx, firstCP, cfg, targetMinor, log); err != nil {
		return err
	}
	for _, cp := range cps[1:] {
		if err := upgradeSecondaryControlPlane(ctx, cp, cfg, targetMinor, log); err != nil {
			return err
		}
	}
	if len(workers) > 0 {
		g, groupCtx := errgroup.WithContext(ctx)
		g.SetLimit(8)
		for _, wk := range workers {
			worker := wk
			g.Go(func() error {
				return upgradeWorkerNode(groupCtx, firstCP, worker, cfg, targetMinor, log)
			})
		}
		if err := g.Wait(); err != nil {
			return err
		}
	}

	log(fmt.Sprintf("Kubernetes upgraded to %s successfully.", targetMinor))
	return nil
}

func upgradePackages(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig, targetMinor, packages string) error {
	script, err := buildK8sUpgradeScript(targetMinor, packages)
	if err != nil {
		return err
	}
	if _, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), script); err != nil {
		return fmt.Errorf("upgrading packages (%s) on %s: %w", packages, node.Name, err)
	}
	return nil
}

func restartKubelet(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig) error {
	if _, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), "sudo systemctl restart kubelet"); err != nil {
		return fmt.Errorf("restarting kubelet on %s: %w", node.Name, err)
	}
	return nil
}

// verifyKubeletVersion checks the installed kubelet binary reports
// the target minor ("Kubernetes v1.36.4"). A package install can
// silently keep the old binary (stale apt cache, held package), so
// the upgrade must not trust apt's exit code alone.
func verifyKubeletVersion(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig, targetMinor string) error {
	out, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), "kubelet --version")
	if err != nil {
		return fmt.Errorf("reading kubelet version on %s: %w", node.Name, err)
	}
	fields := strings.Fields(strings.TrimSpace(out))
	version := ""
	if len(fields) > 0 {
		version = fields[len(fields)-1]
	}
	if normalizeK8sMinor(version) != targetMinor {
		return fmt.Errorf("kubelet on %s is %q, want %s (package upgrade did not take effect)", node.Name, strings.TrimSpace(out), targetMinor)
	}
	return nil
}

// upgradeKubelet installs the target-minor kubelet+kubectl packages,
// restarts kubelet, and verifies the binary version — retrying the
// install once when verification fails.
func upgradeKubelet(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig, targetMinor string) error {
	var verifyErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := upgradePackages(ctx, node, cfg, targetMinor, "kubelet kubectl"); err != nil {
			return err
		}
		if err := restartKubelet(ctx, node, cfg); err != nil {
			return err
		}
		if verifyErr = verifyKubeletVersion(ctx, node, cfg, targetMinor); verifyErr == nil {
			return nil
		}
	}
	return verifyErr
}

const kubectlAdmin = "sudo kubectl --kubeconfig /etc/kubernetes/admin.conf"

func upgradePrimaryControlPlane(ctx context.Context, cp model.Node, cfg model.ClusterProvisionConfig, targetMinor string, log func(string)) error {
	log(fmt.Sprintf("Upgrading primary control plane %s...", cp.Name))
	if err := upgradePackages(ctx, cp, cfg, targetMinor, "kubeadm"); err != nil {
		return err
	}
	verOut, err := execSSH.Run(ctx, cp.IP, sshForNode(cfg, cp), "kubeadm version -o short")
	if err != nil {
		return fmt.Errorf("reading kubeadm version on %s: %w", cp.Name, err)
	}
	version := strings.TrimSpace(verOut)
	if version == "" {
		return fmt.Errorf("reading kubeadm version on %s: empty output", cp.Name)
	}
	if normalizeK8sMinor(version) != targetMinor {
		return fmt.Errorf("kubeadm on %s is %s, want %s (package upgrade did not take effect)", cp.Name, version, targetMinor)
	}
	log(fmt.Sprintf("Applying Kubernetes %s on %s (kubeadm upgrade apply)...", version, cp.Name))
	if _, err := execSSH.Run(ctx, cp.IP, sshForNode(cfg, cp), fmt.Sprintf("sudo timeout 900 kubeadm upgrade apply %s --yes", version)); err != nil {
		return fmt.Errorf("kubeadm upgrade apply on %s: %w", cp.Name, err)
	}
	if err := waitForAPIServer(ctx, cp, cfg); err != nil {
		return err
	}
	return upgradeKubelet(ctx, cp, cfg, targetMinor)
}

func upgradeSecondaryControlPlane(ctx context.Context, cp model.Node, cfg model.ClusterProvisionConfig, targetMinor string, log func(string)) error {
	log(fmt.Sprintf("Upgrading control plane node %s...", cp.Name))
	if err := upgradePackages(ctx, cp, cfg, targetMinor, "kubeadm"); err != nil {
		return err
	}
	if _, err := execSSH.Run(ctx, cp.IP, sshForNode(cfg, cp), "sudo timeout 600 kubeadm upgrade node"); err != nil {
		return fmt.Errorf("kubeadm upgrade node on %s: %w", cp.Name, err)
	}
	return upgradeKubelet(ctx, cp, cfg, targetMinor)
}

func upgradeWorkerNode(ctx context.Context, firstCP, worker model.Node, cfg model.ClusterProvisionConfig, targetMinor string, log func(string)) error {
	// Best-effort drain/uncordon via the first control plane so
	// workloads move off the worker during its kubelet restart.
	drain := func(verb string) {
		_, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, firstCP),
			fmt.Sprintf("%s %s %s --ignore-daemonsets --delete-emptydir-data --force --grace-period=60 --timeout=180s", kubectlAdmin, verb, shellQuote(worker.Name)))
		if err != nil {
			log(fmt.Sprintf("Warning: %s of worker %s failed (continuing): %v", verb, worker.Name, err))
		}
	}
	drain("drain")

	log(fmt.Sprintf("Upgrading worker node %s...", worker.Name))
	if err := upgradePackages(ctx, worker, cfg, targetMinor, "kubeadm"); err != nil {
		return err
	}
	if _, err := execSSH.Run(ctx, worker.IP, sshForNode(cfg, worker), "sudo timeout 600 kubeadm upgrade node"); err != nil {
		return fmt.Errorf("kubeadm upgrade node on %s: %w", worker.Name, err)
	}
	if err := upgradeKubelet(ctx, worker, cfg, targetMinor); err != nil {
		return err
	}
	drain("uncordon")
	return nil
}

func waitForAPIServer(ctx context.Context, cp model.Node, cfg model.ClusterProvisionConfig) error {
	for i := 0; i < 60; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		out, err := execSSH.Run(ctx, cp.IP, sshForNode(cfg, cp), kubectlAdmin+" version --request-timeout=5s >/dev/null 2>&1 && echo ok || echo pending")
		if err == nil && strings.TrimSpace(out) == "ok" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return fmt.Errorf("apiserver on %s did not come back after kubeadm upgrade apply", cp.Name)
}
