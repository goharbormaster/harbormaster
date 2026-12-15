package provisioner

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

func TestValidateK8sUpgradeTarget(t *testing.T) {
	ok := [][2]string{
		{"v1.35", "v1.36"},
		{"v1.35.2", "v1.36"},
		{"v1.35", "1.36"},
		{"v1.35", "v1.35"}, // same minor: latest patch refresh
	}
	for _, c := range ok {
		if err := ValidateK8sUpgradeTarget(c[0], c[1]); err != nil {
			t.Errorf("Validate(%q->%q) = %v, want nil", c[0], c[1], err)
		}
	}
	bad := [][2]string{
		{"v1.35", "v1.37"}, // skip a minor
		{"v1.35", "v1.34"}, // downgrade
		{"v1.35", "v2.35"}, // major change
		{"v1.35", "banana"},
		{"garbage", "v1.36"},
	}
	for _, c := range bad {
		if err := ValidateK8sUpgradeTarget(c[0], c[1]); err == nil {
			t.Errorf("Validate(%q->%q) = nil, want error", c[0], c[1])
		}
	}
}

func TestBuildK8sUpgradeScript(t *testing.T) {
	script, err := buildK8sUpgradeScript("v1.36", "kubeadm")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"core:/stable:/v1.36/deb/",
		"core:/stable:/v1.36/rpm/",
		"apt_get install -y kubeadm",
		"apt-mark unhold",
		"apt-mark hold kubelet kubeadm kubectl",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "apt_get install -y kubelet") {
		t.Error("kubeadm-only step must not install kubelet")
	}
}

type upgradeFakeExecutor struct {
	mu          sync.Mutex
	commands    []recordedCmd
	failContain string
	// kubeletVersion is what `kubelet --version` reports (default
	// matches the upgrade target in the sequence test).
	kubeletVersion string
}

type recordedCmd struct {
	ip, cmd string
}

func (f *upgradeFakeExecutor) Run(_ context.Context, ip string, _ ssh.SSHConfig, command string) (string, error) {
	f.mu.Lock()
	f.commands = append(f.commands, recordedCmd{ip, command})
	f.mu.Unlock()
	if f.failContain != "" && strings.Contains(command, f.failContain) {
		return "", errors.New("boom")
	}
	switch {
	case strings.Contains(command, "kubelet --version"):
		v := f.kubeletVersion
		if v == "" {
			v = "v1.36.4"
		}
		return "Kubernetes " + v + "\n", nil
	case strings.Contains(command, "kubeadm version -o short"):
		return "v1.36.3\n", nil
	case strings.Contains(command, "kubectl --kubeconfig") && strings.Contains(command, "version"):
		return "ok\n", nil
	default:
		return "", nil
	}
}

func (f *upgradeFakeExecutor) Wait(_ context.Context, _ string, _ time.Duration) error { return nil }

func (f *upgradeFakeExecutor) find(substr, ip string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.commands {
		if strings.Contains(c.cmd, substr) && (ip == "" || c.ip == ip) {
			return i
		}
	}
	return -1
}

func upgradeTestSetup(current string) ([]model.Node, model.ClusterProvisionConfig) {
	nodes := []model.Node{
		{Name: "demo-control-plane-01.k8s.local", IP: "192.0.2.1", Role: model.NodeRoleControlPlane},
		{Name: "demo-control-plane-02.k8s.local", IP: "192.0.2.2", Role: model.NodeRoleControlPlane},
		{Name: "demo-worker-01.k8s.local", IP: "192.0.2.3", Role: model.NodeRoleWorker},
	}
	cfg := model.ClusterProvisionConfig{KubernetesVersion: current}
	cfg.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}
	return nodes, cfg
}

func TestUpgradeClusterSequence(t *testing.T) {
	nodes, cfg := upgradeTestSetup("v1.35")
	fake := &upgradeFakeExecutor{}
	prev := execSSH
	execSSH = fake
	defer func() { execSSH = prev }()

	if err := UpgradeCluster(context.Background(), nodes, cfg, "v1.36", nil); err != nil {
		t.Fatal(err)
	}

	applyIdx := fake.find("kubeadm upgrade apply v1.36.3 --yes", "192.0.2.1")
	if applyIdx < 0 {
		t.Fatalf("no kubeadm upgrade apply on primary CP; commands: %+v", fake.commands)
	}
	// Secondary CP and worker use `kubeadm upgrade node`, never apply.
	for _, ip := range []string{"192.0.2.2", "192.0.2.3"} {
		if fake.find("kubeadm upgrade node", ip) < 0 {
			t.Errorf("no kubeadm upgrade node on %s", ip)
		}
		if fake.find("kubeadm upgrade apply", ip) >= 0 {
			t.Errorf("unexpected upgrade apply on %s", ip)
		}
	}
	// Worker drained from the primary CP before its own upgrade, and
	// uncordoned afterwards.
	drainIdx, nodeIdx, uncordonIdx := -1, -1, -1
	fake.mu.Lock()
	for i, c := range fake.commands {
		if strings.Contains(c.cmd, " drain ") && c.ip == "192.0.2.1" {
			drainIdx = i
		}
		if strings.Contains(c.cmd, "kubeadm upgrade node") && c.ip == "192.0.2.3" {
			nodeIdx = i
		}
		if strings.Contains(c.cmd, " uncordon ") && c.ip == "192.0.2.1" {
			uncordonIdx = i
		}
	}
	fake.mu.Unlock()
	if !(drainIdx >= 0 && drainIdx < nodeIdx && nodeIdx < uncordonIdx) {
		t.Errorf("worker drain/node/uncordon order = %d/%d/%d, want drain < node < uncordon", drainIdx, nodeIdx, uncordonIdx)
	}
	// Primary apply happens before secondary upgrades.
	if nIdx := fake.find("kubeadm upgrade node", "192.0.2.2"); nIdx >= 0 && nIdx < applyIdx {
		t.Errorf("secondary CP upgraded before primary apply (%d < %d)", nIdx, applyIdx)
	}
	// Every node gets the kubelet package install AND a version
	// verification (the upgrade must not report success with a
	// stale kubelet binary).
	for _, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
		if fake.find("apt_get install -y kubelet kubectl", ip) < 0 {
			t.Errorf("no kubelet package install on %s", ip)
		}
		if fake.find("kubelet --version", ip) < 0 {
			t.Errorf("no kubelet version verification on %s", ip)
		}
	}
}

func TestUpgradeClusterKubeletStuckFails(t *testing.T) {
	nodes, cfg := upgradeTestSetup("v1.35")
	fake := &upgradeFakeExecutor{kubeletVersion: "v1.35.12"}
	prev := execSSH
	execSSH = fake
	defer func() { execSSH = prev }()

	err := UpgradeCluster(context.Background(), nodes, cfg, "v1.36", nil)
	if err == nil || !strings.Contains(err.Error(), "kubelet on") || !strings.Contains(err.Error(), "want v1.36") {
		t.Fatalf("err = %v, want kubelet version mismatch error", err)
	}
	// The kubelet install is retried once before giving up.
	if got := 0; func() int {
		for _, c := range fake.commands {
			if strings.Contains(c.cmd, "apt_get install -y kubelet kubectl") {
				got++
			}
		}
		return got
	}() < 2 {
		t.Errorf("kubelet install attempts on primary CP < 2, commands: %+v", fake.commands)
	}
}

func TestUpgradeClusterFailurePropagates(t *testing.T) {
	nodes, cfg := upgradeTestSetup("v1.35")
	fake := &upgradeFakeExecutor{failContain: "kubeadm upgrade apply"}
	prev := execSSH
	execSSH = fake
	defer func() { execSSH = prev }()

	err := UpgradeCluster(context.Background(), nodes, cfg, "v1.36", nil)
	if err == nil || !strings.Contains(err.Error(), "kubeadm upgrade apply") {
		t.Fatalf("err = %v, want upgrade-apply failure", err)
	}
	// Nothing past the primary CP runs after its apply fails.
	if fake.find("kubeadm upgrade node", "") >= 0 {
		t.Error("secondary nodes upgraded despite primary failure")
	}
}
