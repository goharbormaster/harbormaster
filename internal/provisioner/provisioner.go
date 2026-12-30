package provisioner

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	"golang.org/x/sync/errgroup"
)

const (
	defaultPodCIDR      = model.DefaultPodCIDR
	defaultNetInterface = model.DefaultNetInterface
	defaultK8sVersion   = model.DefaultKubernetesVersion
	defaultCRI          = model.DefaultCRI
)

func DeployCluster(ctx context.Context, nodes []model.Node, clusterCfg model.ClusterConfig, appsDir string) error {
	cfg := applyProvisionDefaults(clusterCfg.Provision)
	slog.Info("starting Kubernetes cluster deployment", "cluster", clusterCfg.ClusterName, "k8s_version", cfg.KubernetesVersion, "podCIDR", cfg.PodCIDR, "cni", cfg.CNI, "cri", cfg.CRI, "csi", cfg.CSI, "ssh", cfg.SSHConfig)
	cps, workers := splitClusterNodesByRole(nodes)
	if len(cps) == 0 {
		return fmt.Errorf("at least one control plane node is required")
	}

	// 1. Clean any leftover Kubernetes state BEFORE installing packages and bootstrapping
	if err := ensureCleanNodes(ctx, nodes, cfg); err != nil {
		return err
	}

	// 2. Configure hostnames, /etc/hosts, container runtime (CRI) +
	// kubeadm/kubelet binaries, and additional disks (root-grow or
	// mounted layouts)
	if err := prepareNodes(ctx, nodes, nodes, cfg, clusterCfg, appsDir); err != nil {
		return err
	}

	// 3. Bootstrap primary control plane + kube-vip + CNI
	firstCP := cps[0]
	endpointIP := firstNonEmptyStr(cfg.ControlVIP, firstCP.IP)

	if err := bootstrapPrimaryControlPlane(ctx, firstCP, endpointIP, cfg, clusterCfg.OIDC, clusterCfg.WebhookAuth, appsDir); err != nil {
		return err
	}

	// A one-node cluster has no schedulable node besides the control
	// plane, but kubeadm taints it NoSchedule: every workload without a
	// control-plane toleration (NFD's GC pod, most app charts) stays
	// Pending. Drop the taint when the control plane is the only node.
	if len(nodes) == 1 {
		slog.Info("removing the control-plane NoSchedule taint (single-node cluster)", "node", firstCP.Name)
		if _, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, firstCP), "sudo kubectl --kubeconfig=/etc/kubernetes/admin.conf taint nodes --all node-role.kubernetes.io/control-plane- 2>/dev/null || true"); err != nil {
			return fmt.Errorf("removing the control-plane taint: %w", err)
		}
	}

	// 4. Join secondary control planes & worker nodes
	if len(cps) > 1 || len(workers) > 0 {
		if err := joinRemainingNodes(ctx, firstCP, cps[1:], workers, cfg, clusterCfg, appsDir); err != nil {
			return err
		}
	}

	// 5. Fetch admin.conf to local disk
	if cfg.KubeconfigOut != "" {
		if err := fetchAdminKubeconfig(ctx, firstCP, cfg); err != nil {
			return err
		}
	}

	slog.Info("Kubernetes cluster deployed successfully", "cluster", clusterCfg.ClusterName, "endpoint", endpointIP)
	return nil
}

// --- Workflow Steps ---

func splitClusterNodesByRole(nodes []model.Node) (cps, workers []model.Node) {
	for _, n := range nodes {
		switch n.Role {
		case model.NodeRoleControlPlane, "cp":
			cps = append(cps, n)
		case model.NodeRoleWorker:
			workers = append(workers, n)
		}
	}
	return cps, workers
}

func ensureCleanNodes(ctx context.Context, nodes []model.Node, cfg model.ClusterProvisionConfig) error {
	for _, n := range nodes {
		if err := ctx.Err(); err != nil {
			return err
		}
		checkOut, _ := execSSH.Run(ctx, n.IP, sshForNode(cfg, n), "test -f /etc/kubernetes/kubelet.conf -o -f /etc/kubernetes/manifests/kube-apiserver.yaml && echo dirty || echo clean")
		if strings.TrimSpace(checkOut) == "dirty" {
			slog.Warn("found leftover Kubernetes state on node, auto-cleaning before deploy", "node", n.Name, "ip", n.IP)
			if err := CleanKubernetesNode(ctx, n, cfg); err != nil {
				return fmt.Errorf("auto-cleaning stale state on %s: %w", n.Name, err)
			}
		}
	}
	return nil
}

const webhookKubeconfigPath = "/etc/kubernetes/webhook.kubeconfig"

// buildKubeadmInitCmd renders the kubeadm init command for the
// primary control plane, including apiserver OIDC flags when the
// cluster config enables them (claims default like ApplyDefaults).
func buildKubeadmInitCmd(firstCP model.Node, endpointIP string, cfg model.ClusterProvisionConfig, oidc model.ClusterOIDCConfig, appsDir string) string {
	// shellQuote (single quotes), not %q: Go double-quoting still lets
	// $(...) and backticks expand in POSIX sh.
	cmd := fmt.Sprintf(
		"sudo kubeadm init --kubernetes-version=$(kubeadm version -o short) --control-plane-endpoint=%s --upload-certs --pod-network-cidr=%s --apiserver-advertise-address=%s",
		shellQuote(endpointIP+":6443"),
		shellQuote(cfg.PodCIDR),
		shellQuote(firstCP.IP),
	)
	cmd += criSocketFlag(cfg, appsDir)
	if oidc.Enabled {
		usernameClaim := oidc.UsernameClaim
		if usernameClaim == "" {
			usernameClaim = model.DefaultOIDCUsernameClaim
		}
		groupsClaim := oidc.GroupsClaim
		if groupsClaim == "" {
			groupsClaim = model.DefaultOIDCGroupsClaim
		}
		cmd += fmt.Sprintf(
			" --oidc-issuer-url=%s --oidc-client-id=%s --oidc-username-claim=%s --oidc-groups-claim=%s",
			shellQuote(oidc.IssuerURL), shellQuote(oidc.ClientID), shellQuote(usernameClaim), shellQuote(groupsClaim),
		)
	}
	return cmd
}

// buildWebhookKubeconfig renders the apiserver webhook properties
// file (server URL + shared-secret bearer token for the TokenReview
// endpoint) written to control-plane nodes before init/join.
func buildWebhookKubeconfig(wh model.ClusterWebhookConfig) string {
	clusterExtra := ""
	if strings.TrimSpace(wh.CACertData) != "" {
		clusterExtra = fmt.Sprintf("\n      certificate-authority-data: %s", base64.StdEncoding.EncodeToString([]byte(wh.CACertData)))
	} else if wh.InsecureSkipTLSVerify {
		clusterExtra = "\n      insecure-skip-tls-verify: true"
	}
	return fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- cluster:
    server: %s%s
  name: harbormaster-webhook
contexts:
- context:
    cluster: harbormaster-webhook
    user: harbormaster-webhook
  name: harbormaster-webhook
current-context: harbormaster-webhook
users:
- name: harbormaster-webhook
  user:
    token: %s
`, strconv.Quote(wh.URL), clusterExtra, strconv.Quote(wh.Secret))
}

// writeWebhookKubeconfig installs the webhook properties file on a
// control-plane node (no-op when webhook auth is disabled).
func writeWebhookKubeconfig(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig, wh model.ClusterWebhookConfig) error {
	if !wh.Enabled {
		return nil
	}
	content := buildWebhookKubeconfig(wh)
	cmd := fmt.Sprintf("sudo install -d -m 700 /etc/kubernetes && sudo tee %s >/dev/null <<'EOF'\n%sEOF\nsudo chmod 600 %s",
		webhookKubeconfigPath, content, webhookKubeconfigPath)
	if _, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), cmd); err != nil {
		return fmt.Errorf("writing webhook kubeconfig on %s: %w", node.Name, err)
	}
	return nil
}

// webhookInitFlags returns the kubeadm init flags for webhook
// token authentication (empty when disabled). The apiserver flags
// go through --apiserver-extra-args (kubeadm has no dedicated
// webhook flag); kubeadm persists them in the cluster
// configuration, so joining control planes inherit them — only
// the webhook kubeconfig file itself must pre-exist per node
// (see writeWebhookKubeconfig).
func webhookInitFlags(wh model.ClusterWebhookConfig) string {
	if !wh.Enabled {
		return ""
	}
	return fmt.Sprintf(" --apiserver-extra-args=authentication-token-webhook=%s,authentication-token-webhook-cache-ttl=30s", webhookKubeconfigPath)
}

func bootstrapPrimaryControlPlane(ctx context.Context, firstCP model.Node, endpointIP string, cfg model.ClusterProvisionConfig, oidc model.ClusterOIDCConfig, webhook model.ClusterWebhookConfig, appsDir string) error {
	if cfg.ControlVIP != "" {
		slog.Info("deploying kube-vip static pod on primary control plane", "node", firstCP.Name, "vip", cfg.ControlVIP)
		if err := setupKubeVIP(ctx, firstCP, cfg, true); err != nil {
			return fmt.Errorf("setting up kube-vip on %s: %w", firstCP.Name, err)
		}
	}

	if err := writeWebhookKubeconfig(ctx, firstCP, cfg, webhook); err != nil {
		return err
	}

	slog.Info("initializing primary control plane", "node", firstCP.Name, "endpoint", endpointIP)
	initCmd := buildKubeadmInitCmd(firstCP, endpointIP, cfg, oidc, appsDir) + webhookInitFlags(webhook)
	if _, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, firstCP), initCmd); err != nil {
		diag, _ := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, firstCP), "sudo crictl ps -a 2>/dev/null || true; VIP_CID=$(sudo crictl ps -a --name kube-vip -q | head -n1); [ -n \"$VIP_CID\" ] && sudo crictl logs \"$VIP_CID\" 2>&1 | tail -n 25 || true")
		return fmt.Errorf("kubeadm init failed on %s: %w\nDiagnostics:\n%s", firstCP.Name, err, diag)
	}

	if cfg.ControlVIP != "" {
		if err := setupKubeVIP(ctx, firstCP, cfg, false); err != nil {
			return fmt.Errorf("switching kube-vip to HA mode on %s: %w", firstCP.Name, err)
		}
	}

	if err := installCNI(ctx, firstCP, cfg, appsDir); err != nil {
		return fmt.Errorf("installing CNI failed: %w", err)
	}

	return nil
}

func joinRemainingNodes(ctx context.Context, firstCP model.Node, secondaryCPs, workers []model.Node, cfg model.ClusterProvisionConfig, clusterCfg model.ClusterConfig, appsDir string) error {
	webhook := clusterCfg.WebhookAuth
	baseJoinOut, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, firstCP), "sudo kubeadm token create --print-join-command")
	if err != nil {
		return fmt.Errorf("getting join command: %w", err)
	}
	baseJoinCmd := strings.TrimSpace(baseJoinOut)

	if len(secondaryCPs) > 0 {
		certKeyOut, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, firstCP), "sudo kubeadm init phase upload-certs --upload-certs | tail -n 1")
		if err != nil {
			return fmt.Errorf("uploading certs: %w", err)
		}
		certKey := strings.TrimSpace(certKeyOut)

		for _, cp := range secondaryCPs {
			if err := ctx.Err(); err != nil {
				return err
			}
			if cfg.ControlVIP != "" {
				if err := setupKubeVIP(ctx, cp, cfg, false); err != nil {
					return fmt.Errorf("setting up kube-vip on %s: %w", cp.Name, err)
				}
			}

			if err := writeWebhookKubeconfig(ctx, cp, cfg, webhook); err != nil {
				return err
			}

			slog.Info("joining secondary control plane", "node", cp.Name, "ip", cp.IP)
			cpJoinCmd := fmt.Sprintf("sudo %s --control-plane --certificate-key %s --apiserver-advertise-address=%s", baseJoinCmd, certKey, cp.IP) + criSocketFlag(cfg, appsDir)
			if _, err := execSSH.Run(ctx, cp.IP, sshForNode(cfg, cp), cpJoinCmd); err != nil {
				return fmt.Errorf("joining control plane %s: %w", cp.Name, err)
			}
		}
	}

	if len(workers) > 0 {
		g, groupCtx := errgroup.WithContext(ctx)
		g.SetLimit(8)
		for _, wk := range workers {
			worker := wk
			g.Go(func() error {
				if err := groupCtx.Err(); err != nil {
					return err
				}
				slog.Info("joining worker node", "node", worker.Name, "ip", worker.IP)
				if _, err := execSSH.Run(ctx, worker.IP, sshForNode(cfg, worker), "sudo "+baseJoinCmd+workerGPUJoinFlags(worker, clusterCfg)+criSocketFlag(cfg, appsDir)); err != nil {
					return fmt.Errorf("joining worker %s: %w", worker.Name, err)
				}
				return nil
			})
		}
		if err := g.Wait(); err != nil {
			return err
		}
	}

	return nil
}

func fetchAdminKubeconfig(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig) error {
	slog.Info("fetching admin kubeconfig", "output", cfg.KubeconfigOut)
	kubeconfig, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), "sudo cat /etc/kubernetes/admin.conf")
	if err != nil {
		return fmt.Errorf("reading admin.conf: %w", err)
	}
	if dir := filepath.Dir(cfg.KubeconfigOut); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("creating kubeconfig directory: %w", err)
		}
	}
	if err := os.WriteFile(cfg.KubeconfigOut, []byte(kubeconfig), 0600); err != nil {
		return fmt.Errorf("writing kubeconfig file: %w", err)
	}
	return nil
}

// --- Configuration Helpers ---

func applyProvisionDefaults(cfg model.ClusterProvisionConfig) model.ClusterProvisionConfig {
	cfg.PodCIDR = firstNonEmptyStr(strings.TrimSpace(cfg.PodCIDR), defaultPodCIDR)
	cfg.KubernetesVersion = firstNonEmptyStr(strings.TrimSpace(cfg.KubernetesVersion), defaultK8sVersion)
	cfg.KubeVIPImage = firstNonEmptyStr(strings.TrimSpace(cfg.KubeVIPImage), defaultKubeVIPImage)
	cfg.CRI = firstNonEmptyStr(strings.TrimSpace(cfg.CRI), defaultCRI)
	cfg.NetInterface = firstNonEmptyStr(strings.TrimSpace(cfg.NetInterface), defaultNetInterface)
	return cfg
}

func normalizeK8sMinor(ver string) string {
	v := strings.TrimSpace(ver)
	if v == "" {
		return defaultK8sVersion
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	parts := strings.Split(v, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return v
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
