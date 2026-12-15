package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/drydocks"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
	"k8s.io/client-go/tools/clientcmd"
)

const defaultConnectTimeout = 30 * time.Second

func (s *Server) HandleKubeconfigByName(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}

	data, err := os.ReadFile(rec.Kubeconfig)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to read kubeconfig file: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", rec.Name+"-kubeconfig.yaml"))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// ConnectCluster connects to the cluster identified by ref (ID, or a
// unique name — see resolveCluster).
func (s *Server) ConnectCluster(ctx context.Context, clusterName string) (*k8s.Client, error) {
	rec, err := s.resolveCluster(ctx, clusterName)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, fmt.Errorf("cluster %q not found", clusterName)
	}
	if err != nil {
		return nil, fmt.Errorf("load cluster %q: %w", clusterName, err)
	}
	if rec.Kubeconfig == "" {
		return nil, fmt.Errorf("kubeconfig is not available yet for cluster %q", clusterName)
	}
	return k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
}

func CollectNodes(ctx context.Context, d *drydocks.Drydock, cfg model.ClusterConfig) ([]model.Node, error) {
	segment := cfg.ClusterName
	pools := []model.NodePoolConfig{cfg.ControlPlane, cfg.Worker, cfg.LB}
	var nodes []model.Node

	for _, pool := range pools {
		if pool.Count <= 0 {
			continue
		}
		names := k8s.GenerateNodeNames(segment, string(pool.Role), cfg.ClusterDomain, pool.Count)
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			ip, err := d.GetVMIP(model.VMArgs{ClusterName: segment, Name: name})
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, model.Node{Name: name, IP: ip, Role: pool.Role})
		}
	}

	return d.EnsureUniqueNodeIPs(ctx, segment, nodes, cfg.Provision)
}

func ParseAndExtractEndpointHost(kubeconfigBytes []byte) (string, error) {
	cfg, err := clientcmd.Load(kubeconfigBytes)
	if err != nil {
		return "", err
	}

	ctxName := cfg.CurrentContext
	if ctxName == "" {
		for k := range cfg.Contexts {
			ctxName = k
			break
		}
	}

	ctxObj, ok := cfg.Contexts[ctxName]
	if !ok || ctxObj == nil {
		return "", errors.New("no valid context found in kubeconfig")
	}

	clusterObj, ok := cfg.Clusters[ctxObj.Cluster]
	if !ok || clusterObj == nil || clusterObj.Server == "" {
		return "", errors.New("no cluster server endpoint found in kubeconfig")
	}

	parsed, err := url.Parse(clusterObj.Server)
	if err != nil {
		return strings.TrimPrefix(strings.TrimPrefix(clusterObj.Server, "https://"), "http://"), nil
	}

	return parsed.Hostname(), nil
}

func ExtractEndpointHostFromKubeconfig(kubeconfigBytes []byte) string {
	host, _ := ParseAndExtractEndpointHost(kubeconfigBytes)
	return host
}

// validateImportRequest checks the import payload shape. Duplicate
// cluster names are allowed (IDs distinguish the records), so there
// is deliberately no existence check here.
func (s *Server) validateImportRequest(ctx context.Context, name string, kubeconfig []byte) error {
	if name == "" {
		return errors.New("cluster name is required")
	}
	if err := model.ValidateClusterName(name); err != nil {
		return err
	}
	if len(kubeconfig) == 0 {
		return errors.New("kubeconfig content is required")
	}
	// Exec credential plugins in an imported kubeconfig would run
	// arbitrary binaries as the HarborMaster user on the immediate
	// inspect (and every later use). Only allowlist known
	// credential helpers (and our own broker helper).
	cfg, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return fmt.Errorf("invalid kubeconfig: %w", err)
	}
	for userName, authInfo := range cfg.AuthInfos {
		if authInfo == nil || authInfo.Exec == nil {
			continue
		}
		if !kubeconfigExecAllowed(authInfo.Exec.Command, authInfo.Exec.Args) {
			return fmt.Errorf("kubeconfig user %q uses an exec credential plugin (%q) that is not allowlisted", userName, authInfo.Exec.Command)
		}
	}
	return nil
}

// kubeconfigExecAllowed reports whether an exec credential command
// is a known credential helper rather than an arbitrary binary.
func kubeconfigExecAllowed(command string, args []string) bool {
	base := filepath.Base(command)
	// HarborMaster's own brokered-credential helper: this binary
	// (any path/name it runs under) or an installed harbormaster/h10r,
	// always with the `credential get-token` subcommand.
	if exe, err := os.Executable(); err == nil {
		if abs, aerr := filepath.Abs(command); aerr == nil && abs == exe {
			return execArgsAreCredentialHelper(args)
		}
	}
	switch base {
	case "harbormaster", "harbormaster.exe", "h10r", "h10r.exe", "harbormaster-dev.exe":
		return execArgsAreCredentialHelper(args)
	case "kubelogin", "kubelogin.exe",
		"aws-iam-authenticator", "aws-iam-authenticator.exe",
		"gke-gcloud-auth-plugin", "gke-gcloud-auth-plugin.exe":
		return true
	}
	return false
}

func execArgsAreCredentialHelper(args []string) bool {
	return len(args) >= 2 && args[0] == "credential" && args[1] == "get-token"
}

// saveKubeconfigFile writes data to kubeconfigs/<base>.yaml. Callers
// pass a per-cluster unique base (name + short ID) so same-name
// clusters never overwrite each other's kubeconfig.
func (s *Server) saveKubeconfigFile(base string, data []byte) (string, error) {
	dir := s.cfg.KubeconfigsDir
	if dir == "" {
		dir = "kubeconfigs"
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("failed to create kubeconfigs directory: %w", err)
	}
	path := filepath.Join(dir, base+".yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", fmt.Errorf("failed to write kubeconfig: %w", err)
	}
	return path, nil
}

func mapOverviewNodes(rawNodes []k8s.NodeDetail) []model.Node {
	nodes := make([]model.Node, 0, len(rawNodes))
	for _, n := range rawNodes {
		rolesLower := strings.ToLower(n.Roles)
		role := model.NodeRoleWorker
		if strings.Contains(rolesLower, "control-plane") || strings.Contains(rolesLower, "master") {
			role = model.NodeRoleControlPlane
		}
		nodes = append(nodes, model.Node{
			Name: n.Name,
			Role: role,
			IP:   n.InternalIP,
		})
	}
	return nodes
}
