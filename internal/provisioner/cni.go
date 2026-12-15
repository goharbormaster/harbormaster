package provisioner

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/model"
)

const defaultAppsPath = "apps"

// newCatalogManager opens the app catalog rooted at appsDir (falling
// back to the CWD-relative default), shared by the CNI/CRI builders.
func newCatalogManager(appsDir string) *apps.Manager {
	if strings.TrimSpace(appsDir) == "" {
		appsDir = defaultAppsPath
	}
	return apps.NewManager(appsDir)
}

func installCNI(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig, appsDir string) error {
	cniType := strings.ToLower(strings.TrimSpace(cfg.CNI))
	if cniType == "" {
		cniType = model.DefaultCNI
	}

	slog.Info("installing CNI plugin", "cni", cniType, "podCIDR", cfg.PodCIDR)

	var (
		applyScript string
		err         error
	)

	if cniType == "custom" {
		applyScript, err = buildCustomCNIScript(cfg.CNIManifest)
	} else {
		applyScript, err = buildBuiltinCNIScript(cniType, cfg.PodCIDR, appsDir)
	}
	if err != nil {
		return err
	}

	if _, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), applyScript); err != nil {
		return fmt.Errorf("applying %s CNI: %w", cniType, err)
	}

	return nil
}

func buildCustomCNIScript(rawManifest string) (string, error) {
	raw := strings.TrimSpace(rawManifest)
	if raw == "" {
		return "", fmt.Errorf("custom CNI selected, but CNIManifest URL or YAML is empty")
	}

	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return retryKubectlApply(shellQuote(raw)), nil
	}

	encodedManifest := base64.StdEncoding.EncodeToString([]byte(raw))
	return fmt.Sprintf(`MANIFEST="$HOME/.kube-cni-custom.yaml"
trap 'rm -f "$MANIFEST"' EXIT

printf '%%s' %s | base64 -d > "$MANIFEST" || exit 1
%s`, shellQuote(encodedManifest), retryKubectlApply(`"$MANIFEST"`)), nil
}

func buildBuiltinCNIScript(cniType, rawPodCIDR string, appsDir string) (string, error) {
	podCIDR, err := normalizedPodCIDR(rawPodCIDR)
	if err != nil {
		return "", err
	}

	scriptTpl, err := newCatalogManager(appsDir).GetCNIInstallScript(cniType)
	if err != nil {
		return "", err
	}

	return strings.ReplaceAll(scriptTpl, "{{.PodCIDR}}", podCIDR), nil
}

func retryKubectlApply(manifest string) string {
	return fmt.Sprintf(`for i in $(seq 1 12); do
	sudo kubectl --kubeconfig=/etc/kubernetes/admin.conf apply -f %s && exit 0
	sleep 5
done
exit 1`, manifest)
}

func normalizedPodCIDR(cidr string) (string, error) {
	_, network, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return "", fmt.Errorf("invalid pod CIDR %q: %w", cidr, err)
	}
	return network.String(), nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
