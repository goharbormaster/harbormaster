package provisioner

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// JoinNodeToCluster prepares one freshly-created VM (already reachable
// via SSH at newNode.IP) and joins it to the existing cluster: clean
// rôle-specific kubeadm join (control-plane joins also upload certs,
// install kube-vip, and pass a certificate key). existing is the cluster's
// current node list (used for /etc/hosts and locating a control plane to
// mint the join command from). LB-role nodes are not Kubernetes members
// and must not be passed here.
func JoinNodeToCluster(ctx context.Context, existing []model.Node, newNode model.Node, clusterCfg model.ClusterConfig, appsDir string) error {
	cfg := applyProvisionDefaults(clusterCfg.Provision)

	var firstCP *model.Node
	for i := range existing {
		if existing[i].Role == model.NodeRoleControlPlane {
			cp := existing[i]
			firstCP = &cp
			break
		}
	}
	if firstCP == nil {
		return fmt.Errorf("no existing control plane node to join from")
	}
	isControlPlane := newNode.Role == model.NodeRoleControlPlane

	if err := ensureCleanNodes(ctx, []model.Node{newNode}, cfg); err != nil {
		return err
	}

	allNodes := append(append([]model.Node(nil), existing...), newNode)
	if err := prepareNodes(ctx, []model.Node{newNode}, allNodes, cfg, clusterCfg, appsDir); err != nil {
		return err
	}

	baseJoinOut, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, *firstCP), "sudo kubeadm token create --print-join-command")
	if err != nil {
		return fmt.Errorf("getting join command: %w", err)
	}
	baseJoinCmd := strings.TrimSpace(baseJoinOut)

	joinCmd := "sudo " + baseJoinCmd + criSocketFlag(cfg, appsDir)
	if !isControlPlane {
		joinCmd = "sudo " + baseJoinCmd + workerGPUJoinFlags(newNode, clusterCfg) + criSocketFlag(cfg, appsDir)
	}
	if isControlPlane {
		certKeyOut, err := execSSH.Run(ctx, firstCP.IP, sshForNode(cfg, *firstCP), "sudo kubeadm init phase upload-certs --upload-certs | tail -n 1")
		if err != nil {
			return fmt.Errorf("uploading certs: %w", err)
		}
		certKey := strings.TrimSpace(certKeyOut)
		if cfg.ControlVIP != "" {
			if err := setupKubeVIP(ctx, newNode, cfg, false); err != nil {
				return fmt.Errorf("setting up kube-vip on %s: %w", newNode.Name, err)
			}
		}
		joinCmd = fmt.Sprintf("sudo %s --control-plane --certificate-key %s --apiserver-advertise-address=%s", baseJoinCmd, certKey, newNode.IP) + criSocketFlag(cfg, appsDir)
	}

	slog.Info("joining new node to cluster", "node", newNode.Name, "ip", newNode.IP, "controlPlane", isControlPlane)
	if _, err := execSSH.Run(ctx, newNode.IP, sshForNode(cfg, newNode), joinCmd); err != nil {
		return fmt.Errorf("joining node %s: %w", newNode.Name, err)
	}
	return nil
}
