package provisioner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

type fakeExecutor struct {
	mu             sync.Mutex
	commands       []string
	ips            []string
	waits          int
	failContaining string
}

func (f *fakeExecutor) Run(_ context.Context, ip string, _ ssh.SSHConfig, command string) (string, error) {
	f.mu.Lock()
	f.commands = append(f.commands, command)
	f.ips = append(f.ips, ip)
	fail := f.failContaining
	f.mu.Unlock()

	if fail != "" && strings.Contains(command, fail) {
		return "", errors.New("boom")
	}
	switch {
	case strings.Contains(command, "echo dirty"):
		return "clean\n", nil
	case strings.Contains(command, "token create"):
		return "kubeadm join 10.0.0.1:6443 --token abc --discovery-token-ca-cert-hash sha256:x\n", nil
	case strings.Contains(command, "upload-certs"):
		return "deadbeefcafe\n", nil
	case strings.Contains(command, "cat /etc/kubernetes/admin.conf"):
		return "apiVersion: v1\nkind: Config\n", nil
	default:
		return "", nil
	}
}

func (f *fakeExecutor) Wait(ctx context.Context, _ string, _ time.Duration) error {
	f.mu.Lock()
	f.waits++
	f.mu.Unlock()
	return ctx.Err()
}

func (f *fakeExecutor) saw(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.commands {
		if strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

func setupFakeAppsDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cniDir := filepath.Join(dir, "builtin", "flannel")
	if err := os.MkdirAll(cniDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "name: flannel\ntype: cni\ninstallScript: |\n  echo install-cni {{.PodCIDR}}\n"
	if err := os.WriteFile(filepath.Join(cniDir, "app.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// containerd is the default CRI catalog app; the prepare path resolves it.
	criDir := filepath.Join(dir, "builtin", "containerd")
	if err := os.MkdirAll(criDir, 0o755); err != nil {
		t.Fatal(err)
	}
	criContent := "name: containerd\ntype: cri\ninstallScript: |\n  echo install-cri\nfields:\n  - key: socketPath\n    label: Socket\n    type: text\n    default: \"unix:///run/containerd/containerd.sock\"\n"
	if err := os.WriteFile(filepath.Join(criDir, "app.yaml"), []byte(criContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func swapExecutor(t *testing.T, fake *fakeExecutor) {
	t.Helper()
	prev := execSSH
	execSSH = fake
	t.Cleanup(func() { execSSH = prev })
}

func testNodes() []model.Node {
	return []model.Node{
		{Name: "demo-cp-01", IP: "10.0.0.1", Role: model.NodeRoleControlPlane},
		{Name: "demo-cp-02", IP: "10.0.0.2", Role: model.NodeRoleControlPlane},
		{Name: "demo-worker-01", IP: "10.0.0.3", Role: model.NodeRoleWorker},
	}
}

func TestDeployClusterWithFakeExecutor(t *testing.T) {
	fake := &fakeExecutor{}
	swapExecutor(t, fake)

	kubeconfigOut := filepath.Join(t.TempDir(), "kubeconfig")
	cfg := model.ClusterConfig{ClusterName: "demo"}
	cfg.Provision.KubeconfigOut = kubeconfigOut
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}

	if err := DeployCluster(context.Background(), testNodes(), cfg, setupFakeAppsDir(t)); err != nil {
		t.Fatalf("DeployCluster: %v", err)
	}

	for _, want := range []string{
		"kubeadm init --kubernetes-version",
		"echo install-cni 10.244.0.0/16",
		"token create --print-join-command",
		"upload-certs",
		"--control-plane --certificate-key deadbeefcafe",
		"sudo kubeadm join",
		"cat /etc/kubernetes/admin.conf",
	} {
		if !fake.saw(want) {
			t.Errorf("command sequence missing %q", want)
		}
	}
	if fake.waits < 3 {
		t.Errorf("Wait called %d times, want >=3 (one per node)", fake.waits)
	}
	data, err := os.ReadFile(kubeconfigOut)
	if err != nil || !strings.Contains(string(data), "kind: Config") {
		t.Errorf("kubeconfig not fetched/written: %v %q", err, data)
	}
}

func TestDeployClusterInitFailurePropagates(t *testing.T) {
	fake := &fakeExecutor{failContaining: "kubeadm init --kubernetes-version"}
	swapExecutor(t, fake)

	cfg := model.ClusterConfig{ClusterName: "demo"}
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}
	err := DeployCluster(context.Background(), testNodes(), cfg, setupFakeAppsDir(t))
	if err == nil || !strings.Contains(err.Error(), "kubeadm init failed") {
		t.Fatalf("want init failure, got: %v", err)
	}
	if fake.saw("token create") {
		t.Error("join must not be attempted after init failure")
	}
}

func (f *fakeExecutor) sawOn(ip, substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.commands {
		if f.ips[i] == ip && strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

func TestJoinNodeToClusterWorker(t *testing.T) {
	fake := &fakeExecutor{}
	swapExecutor(t, fake)

	existing := []model.Node{{Name: "demo-control-plane-01", IP: "10.0.0.1", Role: model.NodeRoleControlPlane}}
	newNode := model.Node{Name: "demo-worker-02", IP: "10.0.0.9", Role: model.NodeRoleWorker}
	cfg := model.ClusterConfig{ClusterName: "demo"}
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}
	cfg.Provision.ControlVIP = "192.168.1.250"

	if err := JoinNodeToCluster(context.Background(), existing, newNode, cfg, setupFakeAppsDir(t)); err != nil {
		t.Fatalf("JoinNodeToCluster(worker): %v", err)
	}
	if !fake.sawOn("10.0.0.9", "sudo kubeadm join") {
		t.Error("worker join command not run on the new node")
	}
	if fake.saw("kube-vip.yaml") {
		t.Error("workers must not get kube-vip static pods")
	}
	if fake.saw("--control-plane") {
		t.Error("worker join must not use --control-plane")
	}
}

func TestJoinNodeToClusterControlPlane(t *testing.T) {
	fake := &fakeExecutor{}
	swapExecutor(t, fake)

	existing := []model.Node{{Name: "demo-control-plane-01", IP: "10.0.0.1", Role: model.NodeRoleControlPlane}}
	newNode := model.Node{Name: "demo-control-plane-02", IP: "10.0.0.2", Role: model.NodeRoleControlPlane}
	cfg := model.ClusterConfig{ClusterName: "demo"}
	cfg.Provision.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}
	cfg.Provision.ControlVIP = "192.168.1.250"

	if err := JoinNodeToCluster(context.Background(), existing, newNode, cfg, setupFakeAppsDir(t)); err != nil {
		t.Fatalf("JoinNodeToCluster(cp): %v", err)
	}
	if !fake.sawOn("10.0.0.2", "kube-vip.yaml") {
		t.Error("new control plane should get kube-vip static pod")
	}
	if !fake.sawOn("10.0.0.2", "--control-plane --certificate-key deadbeefcafe") {
		t.Error("cp join should include --control-plane and the uploaded cert key")
	}
	if !fake.sawOn("10.0.0.2", "--apiserver-advertise-address=10.0.0.2") {
		t.Error("cp join should advertise the new node IP")
	}
}

func TestJoinNodeToClusterNoControlPlane(t *testing.T) {
	fake := &fakeExecutor{}
	swapExecutor(t, fake)

	cfg := model.ClusterConfig{ClusterName: "demo"}
	err := JoinNodeToCluster(context.Background(), nil, model.Node{Name: "w1", IP: "10.0.0.9", Role: model.NodeRoleWorker}, cfg, setupFakeAppsDir(t))
	if err == nil || !strings.Contains(err.Error(), "no existing control plane") {
		t.Errorf("want no-control-plane error, got: %v", err)
	}
}
