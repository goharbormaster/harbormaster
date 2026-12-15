package provisioner

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"text/template"

	"github.com/goharbormaster/harbormaster/internal/model"
)

const (
	defaultKubeVIPImage    = "ghcr.io/kube-vip/kube-vip:v0.8.7"
	kubeVIPStaticPodPath   = "/etc/kubernetes/manifests/kube-vip.yaml"
	kubeVIPInterfaceMarker = "__VIP_IFACE__"
)

var kubeVIPManifestTmpl = template.Must(template.New("kube-vip").Parse(`apiVersion: v1
kind: Pod
metadata:
  name: kube-vip
  namespace: kube-system
spec:
  containers:
  - args:
    - manager
    env:
    - name: vip_arp
      value: "true"
    - name: port
      value: "6443"
    - name: vip_interface
      value: "__VIP_IFACE__"
    - name: vip_cidr
      value: "32"
    - name: cp_enable
      value: "true"
    - name: cp_namespace
      value: "kube-system"
    - name: vip_ddns
      value: "false"
    - name: svc_enable
      value: "{{.SvcEnable}}"
    - name: vip_leaderelection
      value: "{{.LeaderElection}}"
    - name: vip_leasename
      value: "plndr-cp-lock"
    - name: vip_leaseduration
      value: "5"
    - name: vip_renewdeadline
      value: "3"
    - name: vip_retryperiod
      value: "1"
    - name: address
      value: "{{.ControlVIP}}"
    image: {{.Image}}
    imagePullPolicy: IfNotPresent
    name: kube-vip
    securityContext:
      capabilities:
        add:
        - NET_ADMIN
        - NET_RAW
    volumeMounts:
    - mountPath: /etc/kubernetes/admin.conf
      name: kubeconfig
  hostAliases:
  - hostnames:
    - kubernetes
    ip: 127.0.0.1
  hostNetwork: true
  volumes:
  - hostPath:
      path: {{.KubeconfigHostPath}}
    name: kubeconfig
`))

type kubeVIPTemplateData struct {
	SvcEnable          string
	LeaderElection     string
	ControlVIP         string
	Image              string
	KubeconfigHostPath string
}

func setupKubeVIP(ctx context.Context, node model.Node, cfg model.ClusterProvisionConfig, bootstrapMode bool) error {
	manifest, err := renderKubeVIPManifest(cfg, bootstrapMode)
	if err != nil {
		return err
	}

	cmd := fmt.Sprintf(`IFACE=%s
if [ -z "$IFACE" ] || ! ip link show "$IFACE" >/dev/null 2>&1; then
	IFACE=$(ip -o -4 route show to default | awk '{print $5}' | head -n1)
fi
if [ -z "$IFACE" ]; then
	echo "failed to detect active network interface for kube-vip" >&2
	exit 1
fi
sudo mkdir -p /etc/kubernetes/manifests
cat << 'EOF' | sed "s/%s/$IFACE/g" | sudo tee %s > /dev/null
%sEOF`, shellQuote(strings.TrimSpace(cfg.NetInterface)), kubeVIPInterfaceMarker, kubeVIPStaticPodPath, manifest)

	if _, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), cmd); err != nil {
		return fmt.Errorf("setup kube-vip on %s: %w", node.IP, err)
	}
	return nil
}

func renderKubeVIPManifest(cfg model.ClusterProvisionConfig, bootstrapMode bool) (string, error) {
	vip := strings.TrimSpace(cfg.ControlVIP)
	if vip == "" {
		return "", fmt.Errorf("controlVIP is required for kube-vip")
	}

	image := strings.TrimSpace(cfg.KubeVIPImage)
	if image == "" {
		image = defaultKubeVIPImage
	}

	data := kubeVIPTemplateData{
		SvcEnable:          "true",
		LeaderElection:     "true",
		ControlVIP:         vip,
		Image:              image,
		KubeconfigHostPath: "/etc/kubernetes/admin.conf",
	}

	if bootstrapMode {
		// In Kubernetes 1.29+, super-admin.conf has system:masters privileges before RBAC bootstrap finishes
		data.SvcEnable = "false"
		data.LeaderElection = "false"
		data.KubeconfigHostPath = "/etc/kubernetes/super-admin.conf"
	}

	var buf bytes.Buffer
	if err := kubeVIPManifestTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render kube-vip manifest: %w", err)
	}
	return buf.String(), nil
}
