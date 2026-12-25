package provisioner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

type diskPrepFakeExecutor struct {
	output string
	err    error
}

func (f diskPrepFakeExecutor) Run(_ context.Context, _ string, _ ssh.SSHConfig, _ string) (string, error) {
	return f.output, f.err
}

func (f diskPrepFakeExecutor) Wait(_ context.Context, _ string, _ time.Duration) error {
	return nil
}

func TestBuildDiskPrepScript(t *testing.T) {
	script, err := buildDiskPrepScript([]model.Disk{
		{SizeGB: 50},
		{SizeGB: 100, Layout: "custom", MountPoints: []string{"/data", "/var/data"}},
		{SizeGB: 200, Layout: "custom", DiskManager: "parted", MountPoints: []string{"/mnt/scratch"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// specs embedded (defaults normalized: layout default, manager lvm)
		"50|default|lvm|",
		"100|custom|lvm|/data,/var/data",
		"200|custom|parted|/mnt/scratch",
		// POSIX sh only (SSH may run dash): no bash arrays/inisms
		"HM_SPECS_EOF",
		// lsblk sizes must be raw bytes (--bytes), not human-readable (20G)
		"lsblk -dno NAME,SIZE -b",
		// system disk must never be picked: PVs mapped to parent
		// disks + mounted-partition guard in pick_device
		"PKNAME",
		"MOUNTPOINTS",
		// tool installation per distro
		"apt_get install -y",
		"wait_pkg_lock()",
		"pkg_install $need",
		"zypper_run install -y $need",
		// LVM paths
		"pvcreate",
		"vgextend",
		"lvextend -l +100%FREE",
		"lvcreate",
		"vgcreate",
		// parted path
		"mklabel gpt",
		"mkpart primary",
		// formatting/mount/fstab + root grow
		"mkfs.xfs",
		"mkfs.ext4",
		"/etc/fstab",
		"xfs_growfs",
		"resize2fs",
		// idempotent re-runs: reclaim already-prepared disks and
		// guard the one-shot LVM steps (no second unused disk, no
		// repartitioning a prepared parted disk)
		"pick_prepared_lvm",
		"pick_prepared_parted",
		"already prepared by an earlier run",
		"already prepared by an earlier run (mounts verified)",
		"already in volume group",
		"refusing to repartition a prepared disk",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
	if strings.Contains(script, "__HM_DISK_SPECS__") {
		t.Error("specs placeholder not substituted")
	}
	for _, bashism := range []string{"declare -a", "<<<", "readarray", "${!", " -ra ", "[[", "read -a"} {
		if strings.Contains(script, bashism) {
			t.Errorf("script contains bashism %q (must be POSIX sh: SSH may use dash)", bashism)
		}
	}
}

func TestBuildDiskPrepScriptEmpty(t *testing.T) {
	script, err := buildDiskPrepScript(nil)
	if err != nil || script != "" {
		t.Errorf("empty disks = %q, %v; want empty script", script, err)
	}
}

func TestPrepareDisksOnNodeRunsScript(t *testing.T) {
	nodes, _ := upgradeTestSetup("v1.35")
	_ = nodes
	fake := &upgradeFakeExecutor{}
	prev := execSSH
	execSSH = fake
	defer func() { execSSH = prev }()

	node := model.Node{Name: "cp1", IP: "192.0.2.1", Role: model.NodeRoleControlPlane}
	cfg := model.ClusterProvisionConfig{}
	cfg.SSHConfig = ssh.SSHConfig{SSHUser: "root", SSHPassword: "pw"}

	if err := prepareDisksOnNode(context.Background(), node, nil, cfg); err != nil {
		t.Fatal(err)
	}
	if fake.find("pvcreate", "") >= 0 {
		t.Fatal("no disks must not run the prep script")
	}

	disks := []model.Disk{{SizeGB: 100, Layout: "custom", MountPoints: []string{"/data"}}}
	if err := prepareDisksOnNode(context.Background(), node, disks, cfg); err != nil {
		t.Fatal(err)
	}
	if fake.find("pvcreate", "192.0.2.1") < 0 {
		t.Error("disk prep script was not executed on the node")
	}
	if fake.find("/data", "192.0.2.1") < 0 {
		t.Error("mount point missing from executed script")
	}
}

func TestPrepareDisksOnNodeErrorIncludesGuestOutput(t *testing.T) {
	prev := execSSH
	execSSH = diskPrepFakeExecutor{
		output: "[disks] root: src=/dev/mapper/ubuntu--vg-ubuntu--lv fstype=ext4 vg=ubuntu-vg rootdisk=\n" +
			"[disks] candidates: sda 21474836480; used: sda\n" +
			"[disks] ERROR: no unused disk device matching 20GiB (layout=default mounts=)\n",
		err: errors.New("ssh command failed: Process exited with status 1"),
	}
	defer func() { execSSH = prev }()

	node := model.Node{Name: "w1", IP: "192.0.2.9", Role: model.NodeRoleWorker}
	err := prepareDisksOnNode(context.Background(), node, []model.Disk{{SizeGB: 20}}, model.ClusterProvisionConfig{})
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{
		"preparing additional disks on w1",
		"guest disk-prep output",
		"[disks] candidates: sda 21474836480; used: sda",
		"no unused disk device matching 20GiB",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q:\n%s", want, err.Error())
		}
	}
}

func TestBuildKubeadmInitCmdOIDCFlags(t *testing.T) {
	node := model.Node{Name: "cp1", IP: "192.0.2.1", Role: model.NodeRoleControlPlane}
	cfg := model.ClusterProvisionConfig{PodCIDR: "10.244.0.0/16"}

	plain := buildKubeadmInitCmd(node, "192.0.2.100", cfg, model.ClusterOIDCConfig{}, "")
	if strings.Contains(plain, "--oidc-") {
		t.Errorf("OIDC flags must be absent when disabled:\n%s", plain)
	}

	withOIDC := buildKubeadmInitCmd(node, "192.0.2.100", cfg, model.ClusterOIDCConfig{
		Enabled: true, IssuerURL: "https://idp.example.com", ClientID: "harbormaster",
		// Claims left empty: builder defaults must kick in.
	}, "")
	for _, want := range []string{
		"--oidc-issuer-url='https://idp.example.com'",
		"--oidc-client-id='harbormaster'",
		"--oidc-username-claim='preferred_username'",
		"--oidc-groups-claim='groups'",
	} {
		if !strings.Contains(withOIDC, want) {
			t.Errorf("init cmd missing %q:\n%s", want, withOIDC)
		}
	}
}

func TestPoolDisksForRole(t *testing.T) {
	cfg := model.DefaultClusterConfig()
	cfg.Worker.VMConfig.Disks = []model.Disk{{SizeGB: 42}}
	if got := poolDisksForRole(cfg, model.NodeRoleWorker); len(got) != 1 || got[0].SizeGB != 42 {
		t.Errorf("worker disks = %+v, want one 42GB disk", got)
	}
	if got := poolDisksForRole(cfg, model.NodeRoleControlPlane); len(got) != 0 {
		t.Errorf("cp disks = %+v, want none", got)
	}
}
