package provisioner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

func TestDeployClusterCancelledContextFailsFast(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	nodes := []model.Node{{Name: "cp1", IP: "192.0.2.1", Role: model.NodeRoleControlPlane}}
	cfg := model.ClusterConfig{ClusterName: "demo"}
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}

	err := DeployCluster(ctx, nodes, cfg, "")
	if err == nil {
		t.Fatal("cancelled context must fail deployment")
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("want context-canceled error, got: %v", err)
	}
}

func TestDeployClusterRequiresControlPlane(t *testing.T) {
	nodes := []model.Node{{Name: "w1", IP: "192.0.2.2", Role: model.NodeRoleWorker}}
	cfg := model.ClusterConfig{ClusterName: "demo"}

	err := DeployCluster(context.Background(), nodes, cfg, "")
	if err == nil || !strings.Contains(err.Error(), "control plane") {
		t.Errorf("workers-only cluster must be rejected, got: %v", err)
	}
}

func TestNormalizeK8sMinor(t *testing.T) {
	tests := map[string]string{
		"":         defaultK8sVersion,
		"v1.35":    "v1.35",
		"1.35":     "v1.35",
		"v1.35.2":  "v1.35",
		"  v1.30 ": "v1.30",
	}
	for in, want := range tests {
		if got := normalizeK8sMinor(in); got != want {
			t.Errorf("normalizeK8sMinor(%q) = %q, want %q", in, got, want)
		}
	}
}

// The Debian install path must wait out the dpkg lock held by
// unattended-upgrades on freshly booted clones (apt-get otherwise
// aborts with exit 100 under set -e), and sysctl noise from the
// template's own sysctl.d files must not surface as a failure.
func TestInstallScriptWaitsForDpkgLock(t *testing.T) {
	script, err := buildOSAwareInstallScript("v1.35", "", "containerd.service")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"wait_dpkg_lock()",
		"dpkg_lock_free()",
		"/var/lib/dpkg/lock-frontend",
		"systemctl is-active --quiet unattended-upgrades",
		"systemctl stop unattended-upgrades",
		"wait_pkg_lock()",
		"pkg_install kubelet kubeadm kubectl",
		"zypper_run install -y",
		"apt_get update -y",
		"apt_get install -y conntrack socat iproute2 apt-transport-https ca-certificates curl gpg",
		"apt_get install -y kubelet kubeadm kubectl",
		"sysctl --system >/dev/null 2>&1 || true",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("install script missing %q", want)
		}
	}
	if strings.Contains(script, "DEBIAN_FRONTEND=noninteractive apt-get") {
		t.Error("direct apt-get calls bypass the dpkg-lock wait")
	}
}

// The selected CRI catalog script is embedded verbatim and the runtime
// systemd unit restarts at the end; the prepare script itself contains no
// container-runtime installation (containerd included - it is a catalog
// app now).
func TestInstallScriptCustomCRI(t *testing.T) {
	custom := "echo installing-crio-marker"
	script, err := buildOSAwareInstallScript("v1.35", custom, "crio.service")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"echo installing-crio-marker",
		"grep -q 'crio.service'",
		"systemctl restart 'crio.service'",
		"apt_get install -y conntrack socat iproute2 apt-transport-https ca-certificates curl gpg\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("custom CRI script missing %q", want)
		}
	}
	for _, notWant := range []string{
		"curl gpg containerd",
		"install -y containerd.io",
		"configure_containerd",
		"restart containerd",
	} {
		if strings.Contains(script, notWant) {
			t.Errorf("prepare script must not contain %q (runtime install belongs to the CRI app)", notWant)
		}
	}
}

func writeCRIApp(t *testing.T, appsDir, id, content string) {
	t.Helper()
	appDir := filepath.Join(appsDir, "builtin", id)
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "app.yaml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveCRIAndSocketFlag(t *testing.T) {
	appsDir := t.TempDir()
	writeCRIApp(t, appsDir, "containerd", "id: containerd\nname: Containerd\ntype: cri\ninstallScript: |\n  echo containerd-marker\nfields:\n  - key: socketPath\n    label: Socket\n    type: text\n    default: \"unix:///run/containerd/containerd.sock\"\n")
	writeCRIApp(t, appsDir, "crio", "id: crio\nname: CRI-O\ntype: cri\ninstallScript: |\n  echo driver={{.Fields.cgroupDriver}}\nfields:\n  - key: cgroupDriver\n    label: Cgroup Driver\n    type: select\n    default: systemd\n    options: [systemd, cgroupfs]\n  - key: socketPath\n    label: Socket\n    type: text\n    default: \"unix:///var/run/crio/crio.sock\"\n")

	// The default runtime (containerd) is a catalog app too.
	script, svc, err := resolveCRI(model.ClusterProvisionConfig{CRI: "containerd"}, appsDir)
	if err != nil || !strings.Contains(script, "containerd-marker") || svc != "containerd.service" {
		t.Fatalf("containerd resolve = (%q,%q,%v)", script, svc, err)
	}
	if flag := criSocketFlag(model.ClusterProvisionConfig{CRI: "containerd"}, appsDir); !strings.Contains(flag, "--cri-socket='unix:///run/containerd/containerd.sock'") {
		t.Errorf("containerd socket flag = %q", flag)
	}
	// Empty selection defaults to containerd.
	if _, svc, err := resolveCRI(model.ClusterProvisionConfig{}, appsDir); err != nil || svc != "containerd.service" {
		t.Fatalf("empty CRI resolve svc=%q err=%v", svc, err)
	}

	// CRI-O: declared field defaults are rendered, and a configured
	// socketPath overrides the declared default.
	cfg := model.ClusterProvisionConfig{CRI: "crio", CRIFields: map[string]string{"cgroupDriver": "cgroupfs", "bogus": "x"}}
	script, svc, err = resolveCRI(cfg, appsDir)
	if err != nil {
		t.Fatal(err)
	}
	if svc != "crio.service" || !strings.Contains(script, "driver=cgroupfs") || strings.Contains(script, "{{.Fields") {
		t.Fatalf("crio resolve svc=%q script=%q", svc, script)
	}
	if flag := criSocketFlag(cfg, appsDir); !strings.Contains(flag, "--cri-socket='unix:///var/run/crio/crio.sock'") {
		t.Errorf("crio default socket flag = %q", flag)
	}
	cfg.CRIFields["socketPath"] = "unix:///custom/crio.sock"
	if flag := criSocketFlag(cfg, appsDir); !strings.Contains(flag, "--cri-socket='unix:///custom/crio.sock'") {
		t.Errorf("crio override socket flag = %q", flag)
	}

	// Missing catalog app fails loudly.
	if _, _, err := resolveCRI(model.ClusterProvisionConfig{CRI: "nope"}, appsDir); err == nil {
		t.Error("unknown CRI must fail")
	}
}

func TestBuildHostsBlock(t *testing.T) {
	nodes := []model.Node{
		{Name: "demo-cp-01.k8s.local", IP: "192.168.1.10"},
		{Name: "plainhost", IP: "192.168.1.11"},
	}
	got := buildHostsBlock(nodes)
	want := "192.168.1.10 demo-cp-01.k8s.local demo-cp-01\n192.168.1.11 plainhost"
	if got != want {
		t.Errorf("buildHostsBlock = %q, want %q", got, want)
	}
}

func TestRenderKubeVIPManifestModes(t *testing.T) {
	cfg := model.ClusterProvisionConfig{ControlVIP: "192.168.1.250", KubeVIPImage: "ghcr.io/kube-vip/kube-vip:v0.8.7"}

	bootstrap, err := renderKubeVIPManifest(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bootstrap, `value: "false"`) || !strings.Contains(bootstrap, "super-admin.conf") {
		t.Error("bootstrap mode must disable svc/leader-election and use super-admin.conf")
	}

	ha, err := renderKubeVIPManifest(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ha, `value: "true"`) || !strings.Contains(ha, "/etc/kubernetes/admin.conf") {
		t.Error("HA mode must enable svc/leader-election and use admin.conf")
	}

	if _, err := renderKubeVIPManifest(model.ClusterProvisionConfig{}, false); err == nil {
		t.Error("empty ControlVIP must fail manifest rendering")
	}
}
