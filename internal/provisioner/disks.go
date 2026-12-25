package provisioner

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// poolDisksForRole returns the configured additional disks for a
// node pool role (empty for unknown/LB-less configurations).
func poolDisksForRole(cfg model.ClusterConfig, role model.NodeRole) []model.Disk {
	switch role {
	case model.NodeRoleControlPlane, "cp":
		return cfg.ControlPlane.VMConfig.Disks
	case model.NodeRoleWorker:
		return cfg.Worker.VMConfig.Disks
	case model.NodeRoleLB:
		return cfg.LB.VMConfig.Disks
	}
	return nil
}

// buildDiskPrepScript renders the guest-side additional-disk script:
// tools are installed per distro family, disks are matched to
// unused block devices by size (order fallback), then laid out per
// spec: default = grow the root filesystem (LVM), custom+lvm =
// dedicated LVs mounted at the mount points, custom+parted = GPT
// partitions formatted and mounted directly. The script is POSIX
// sh (SSH may use dash, not bash) and idempotent: a re-run (deploy
// retry after a later step failed) reclaims disks an earlier run
// already prepared — PV membership for LVM layouts, mounted
// partitions for parted — and verifies them instead of demanding
// another unused disk or repartitioning a prepared one.
func buildDiskPrepScript(disks []model.Disk) (string, error) {
	if len(disks) == 0 {
		return "", nil
	}
	var specs strings.Builder
	for _, d := range disks {
		fmt.Fprintf(&specs, "%d|%s|%s|%s\n", d.SizeGB, d.EffectiveLayout(), d.EffectiveManager(), strings.Join(d.EffectiveMounts(), ","))
	}
	script := strings.Replace(diskPrepScriptTmpl, "__HM_DISK_SPECS__", strings.TrimRight(specs.String(), "\n"), 1)
	return script, nil
}

// prepareDisksOnNode runs the additional-disk preparation script on
// one node (no-op when the pool configures no additional disks).
// The guest script's output is surfaced: on failure it rides along
// in the returned error (which lands in the job log via Fail), on
// success it goes to the server log — the script's [disks] notes
// are the only diagnostics for attach/match problems.
func prepareDisksOnNode(ctx context.Context, node model.Node, disks []model.Disk, cfg model.ClusterProvisionConfig) error {
	if len(disks) == 0 {
		return nil
	}
	script, err := buildDiskPrepScript(disks)
	if err != nil {
		return err
	}
	out, err := execSSH.Run(ctx, node.IP, sshForNode(cfg, node), script)
	if err != nil {
		return fmt.Errorf("preparing additional disks on %s: %w\n--- guest disk-prep output ---\n%s", node.Name, err, tailLines(out, 30))
	}
	if strings.TrimSpace(out) != "" {
		slog.Info("disk prep output", "node", node.Name, "output", tailLines(out, 30))
	}
	return nil
}

func tailLines(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return "(no output)"
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

const diskPrepScriptTmpl = `set -u
FAIL=0
note() { echo "[disks] $*"; }
err() { echo "[disks] ERROR: $*" >&2; FAIL=1; }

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

install_tools() {
	need=""
	command -v pvcreate >/dev/null 2>&1 || need="$need lvm2"
	command -v parted >/dev/null 2>&1 || need="$need parted"
	command -v mkfs.xfs >/dev/null 2>&1 || need="$need xfsprogs"
	[ -z "$need" ] && return 0
	note "installing disk tools:$need"
	. /etc/os-release
	case "${ID:-} ${ID_LIKE:-}" in
		*debian*|*ubuntu*)
			apt_get update -y >/dev/null
			apt_get install -y $need
			;;
		*rhel*|*centos*|*fedora*|*rocky*|*almalinux*)
			PKG_MGR="dnf"; command -v dnf >/dev/null 2>&1 || PKG_MGR="yum"
			pkg_install $need
			;;
		*suse*|*opensuse*|*sles*)
			zypper_run install -y $need
			;;
		*)
			err "unsupported distribution for disk preparation: ID=${ID:-unknown}"
			return 1
			;;
	esac
}

install_tools || exit 1

ROOT_SRC=$(findmnt -no SOURCE / 2>/dev/null || echo "")
ROOT_FSTYPE=$(findmnt -no FSTYPE / 2>/dev/null || echo "")
ROOT_LV=""; ROOT_VG=""; ROOT_DISK_NAME=""
case "$ROOT_SRC" in
	/dev/mapper/*)
		ROOT_LV="$ROOT_SRC"
		ROOT_VG=$(lvs --noheadings -o vg_name "$ROOT_SRC" 2>/dev/null | tr -d ' ')
		;;
	/dev/*)
		ROOT_DISK_NAME=$(lsblk -no PKNAME "$(basename "$ROOT_SRC")" 2>/dev/null | head -n1 | tr -d ' ')
		;;
esac
note "root: src=$ROOT_SRC fstype=$ROOT_FSTYPE vg=$ROOT_VG rootdisk=$ROOT_DISK_NAME"

# Candidate whole disks ("name bytes" lines), excluding the root
# disk and PVs already belonging to the root VG.
CANDS=$(lsblk -dno NAME,SIZE -b | awk '$1 ~ /^(sd[a-z]+|vd[a-z]+|xvd[a-z]+|hd[a-z]+|nvme[0-9]+n[0-9]+)$/ {print $1, $2}')
USED=""
CONSUMED=""
[ -n "$ROOT_DISK_NAME" ] && USED="$ROOT_DISK_NAME"
if [ -n "$ROOT_VG" ]; then
	for pv in $(pvs --noheadings -o pv_name --select "vgname=$ROOT_VG" 2>/dev/null); do
		# PVs are partitions (/dev/sda3); candidates are whole
		# disks (sda) — map each PV to its parent disk.
		pvbase=$(basename "$pv")
		pvdisk=$(lsblk -no PKNAME "/dev/$pvbase" 2>/dev/null | head -n1 | tr -d ' ')
		[ -z "$pvdisk" ] && pvdisk=$(echo "$pvbase" | sed 's/p[0-9]*$//; s/[0-9]*$//')
		[ -n "$pvdisk" ] && USED="$USED $pvdisk"
	done
fi

note "candidates: $(echo $CANDS | tr '\n' ';') used:$USED"

# pick_device <sizeGiB>: sets PICKED to the chosen device name
# (size match within tolerance, else closest unused), marks it used.
pick_device() {
	_pk_want=$(( $1 * 1024 * 1024 * 1024 ))
	_pk_tol=$(( _pk_want / 20 + 268435456 ))
	_pk_best=""; _pk_bestdiff=-1
	while read -r _n _s; do
		[ -n "$_n" ] || continue
		case " $USED $CONSUMED " in *" $_n "*) continue ;; esac
		# Never touch a disk with mounted partitions (system disk).
		if [ -n "$(lsblk -no MOUNTPOINTS "/dev/$_n" 2>/dev/null | tr -d ' \t')" ]; then continue; fi
		if [ "$_s" -ge "$_pk_want" ]; then _pk_diff=$(( _s - _pk_want )); else _pk_diff=$(( _pk_want - _s )); fi
		if [ "$_pk_diff" -le "$_pk_tol" ]; then
			PICKED="$_n"; CONSUMED="$CONSUMED $_n"; return 0
		fi
		if [ -z "$_pk_best" ] || [ "$_pk_diff" -lt "$_pk_bestdiff" ]; then
			_pk_best="$_n"; _pk_bestdiff=$_pk_diff
		fi
	done <<HM_CAND_EOF
$CANDS
HM_CAND_EOF
	if [ -n "$_pk_best" ]; then
		PICKED="$_pk_best"; CONSUMED="$CONSUMED $_pk_best"; return 0
	fi
	PICKED=""
	return 1
}

# pv_vg <dev>: name of the VG the device is a PV of (empty if none).
pv_vg() {
	pvs --noheadings -o vg_name "$1" 2>/dev/null | tr -d ' '
}

# pick_prepared_lvm <sizeGiB> <vg>: sets PICKED to a candidate disk
# that is already a PV of <vg> (an earlier run prepared it) and
# marks it consumed. Re-running disk prep after a later deploy
# step failed must not demand a second unused disk: the disk from
# the first run is already in the VG, so reclaim it and let the
# (idempotent) downstream steps verify/complete the layout.
pick_prepared_lvm() {
	[ -n "${2:-}" ] || { PICKED=""; return 1; }
	_pk_want=$(( $1 * 1024 * 1024 * 1024 ))
	_pk_tol=$(( _pk_want / 20 + 268435456 ))
	_pk_best=""; _pk_bestdiff=-1
	while read -r _n _s; do
		[ -n "$_n" ] || continue
		case " $CONSUMED " in *" $_n "*) continue ;; esac
		[ "$(pv_vg "/dev/$_n")" = "$2" ] || continue
		if [ "$_s" -ge "$_pk_want" ]; then _pk_diff=$(( _s - _pk_want )); else _pk_diff=$(( _pk_want - _s )); fi
		if [ "$_pk_diff" -le "$_pk_tol" ]; then
			PICKED="$_n"; CONSUMED="$CONSUMED $_n"; return 0
		fi
		if [ -z "$_pk_best" ] || [ "$_pk_diff" -lt "$_pk_bestdiff" ]; then
			_pk_best="$_n"; _pk_bestdiff=$_pk_diff
		fi
	done <<HM_CAND_EOF
$CANDS
HM_CAND_EOF
	if [ -n "$_pk_best" ]; then
		PICKED="$_pk_best"; CONSUMED="$CONSUMED $_pk_best"; return 0
	fi
	PICKED=""
	return 1
}

# pick_prepared_parted <mounts_csv>: sets PICKED to a candidate
# disk whose partitions already serve every mount in the spec
# (an earlier parted run prepared and mounted it).
pick_prepared_parted() {
	while read -r _n _s; do
		[ -n "$_n" ] || continue
		case " $CONSUMED $USED " in *" $_n "*) continue ;; esac
		_pp_ok=1; _pp_seen=0
		for _m in $(printf '%s' "$1" | tr ',' '\n'); do
			[ -n "$_m" ] || continue
			_pp_seen=1
			mountpoint -q "$_m" || { _pp_ok=0; break; }
			_pp_src=$(findmnt -no SOURCE "$_m" 2>/dev/null | head -n1)
			_pp_parent=$(lsblk -no PKNAME "$(basename "$_pp_src")" 2>/dev/null | head -n1 | tr -d ' ')
			[ "$_pp_parent" = "$_n" ] || { _pp_ok=0; break; }
		done
		if [ "$_pp_ok" = 1 ] && [ "$_pp_seen" = 1 ]; then
			PICKED="$_n"; CONSUMED="$CONSUMED $_n"; return 0
		fi
	done <<HM_CAND_EOF
$CANDS
HM_CAND_EOF
	PICKED=""
	return 1
}

fmt_dev() {
	_fd_t=$(blkid -o value -s TYPE "$1" 2>/dev/null || true)
	[ -n "$_fd_t" ] && return 0
	if [ "$ROOT_FSTYPE" = "xfs" ] && command -v mkfs.xfs >/dev/null 2>&1; then
		mkfs.xfs -f "$1" >/dev/null
	else
		mkfs.ext4 -q -F "$1"
	fi
}

mount_at() {
	_ma_dev=$1; _ma_mount=$2
	blkid "$_ma_dev" >/dev/null 2>&1 || return 1
	_ma_uuid=$(blkid -o value -s UUID "$_ma_dev"); _ma_fst=$(blkid -o value -s TYPE "$_ma_dev")
	mkdir -p "$_ma_mount"
	grep -qs " $_ma_mount " /etc/fstab || echo "UUID=$_ma_uuid $_ma_mount $_ma_fst defaults 0 2" >> /etc/fstab
	mountpoint -q "$_ma_mount" || mount "$_ma_mount"
}

grow_rootfs() {
	case "$ROOT_FSTYPE" in
		xfs) xfs_growfs "$1" >/dev/null ;;
		btrfs) btrfs filesystem resize max "$1" >/dev/null ;;
		*) resize2fs "$1" >/dev/null ;;
	esac
}

ensure_pv() {
	pvs "$1" >/dev/null 2>&1 && return 0
	pvcreate -ff -y "$1" >/dev/null
}

while IFS= read -r spec; do
	[ -n "$spec" ] || continue
	sizegb=${spec%%|*}; _rest=${spec#*|}
	layout=${_rest%%|*}; _rest=${_rest#*|}
	manager=${_rest%%|*}; mounts_csv=${_rest#*|}
	# Idempotency: a disk prepared by an earlier run (deploy retry
	# after a later step failed, re-deploy, ...) is reclaimed
	# instead of demanding another unused disk; downstream steps
	# below are guarded to be no-ops when already applied.
	dev=""; reclaimed=0
	if [ "$layout" = "default" ] && [ -n "$ROOT_VG" ]; then
		pick_prepared_lvm "$sizegb" "$ROOT_VG" && { dev=/dev/$PICKED; reclaimed=1; }
	elif [ "$layout" = "custom" ] && [ "$manager" = "lvm" ]; then
		_vgt="$ROOT_VG"; [ -z "$_vgt" ] && _vgt="datavg"
		pick_prepared_lvm "$sizegb" "$_vgt" && { dev=/dev/$PICKED; reclaimed=1; }
	elif [ "$layout" = "custom" ]; then
		pick_prepared_parted "$mounts_csv" && { dev=/dev/$PICKED; reclaimed=1; }
	fi
	if [ -z "$dev" ]; then
		if ! pick_device "$sizegb"; then
			err "no unused disk device matching ${sizegb}GiB (layout=$layout mounts=$mounts_csv); candidates: $(echo $CANDS | tr '\n' ';') used:$USED consumed:$CONSUMED — is the additional disk attached to this VM, or was it already prepared by an earlier run?"
			continue
		fi
		dev=/dev/$PICKED
	fi
	note "disk $dev (${sizegb}GiB) layout=$layout manager=$manager mounts=$mounts_csv"
	[ "$reclaimed" = 1 ] && note "disk $dev already prepared by an earlier run — verifying instead of re-creating"

	if [ "$layout" = "default" ]; then
		if [ -z "$ROOT_VG" ] || [ -z "$ROOT_LV" ]; then
			err "$dev: default layout grows the root filesystem via LVM, but root ($ROOT_SRC) is not on LVM; reconfigure with a custom layout/mount point"
			continue
		fi
		ensure_pv "$dev" || { err "$dev: pvcreate failed"; continue; }
		if [ "$(pv_vg "$dev")" = "$ROOT_VG" ]; then
			note "disk $dev already in volume group $ROOT_VG"
		else
			vgextend "$ROOT_VG" "$dev" >/dev/null 2>&1 || { err "$dev: vgextend $ROOT_VG failed"; continue; }
		fi
		_freeb=$(vgs --noheadings --nosuffix --units b -o vg_free "$ROOT_VG" 2>/dev/null | tr -d ' ')
		case "$_freeb" in ''|*[!0-9]*) _freeb=0 ;; esac
		if [ "$_freeb" -gt 1048576 ]; then
			lvextend -l +100%FREE "$ROOT_LV" >/dev/null 2>&1 || { err "$dev: lvextend $ROOT_LV failed"; continue; }
		else
			note "volume group $ROOT_VG has no free space — root LV already extended"
		fi
		grow_rootfs "$ROOT_SRC" || { err "$dev: growing root filesystem failed"; continue; }
		note "disk $dev added to root filesystem via $ROOT_VG/$ROOT_LV"
	elif [ "$layout" = "custom" ] && [ "$manager" = "lvm" ]; then
		ensure_pv "$dev" || { err "$dev: pvcreate failed"; continue; }
		vg="$ROOT_VG"
		if [ -z "$vg" ]; then
			vg="datavg"
			vgs "$vg" >/dev/null 2>&1 || vgcreate "$vg" "$dev" >/dev/null || { err "$dev: vgcreate $vg failed"; continue; }
		fi
		vgextend "$vg" "$dev" >/dev/null 2>&1 || true
		# One LV per mount point; the disk space is split evenly
		# (the last mount takes the remainder).
		mcount=$(printf '%s' "$mounts_csv" | tr ',' '\n' | grep -c .)
		share=$(( sizegb / mcount )); [ "$share" -lt 1 ] && share=1
		mi=0
		while IFS= read -r mount; do
			[ -n "$mount" ] || continue
			lvsize=$share
			if [ "$mi" -eq $(( mcount - 1 )) ]; then
				lvsize=$(( sizegb - share * (mcount - 1) )); [ "$lvsize" -lt 1 ] && lvsize=1
			fi
			lvname="data-$(echo "$mount" | sed 's|^/||; s|/|-|g; s|[^A-Za-z0-9._-]|-|g')"
			[ -z "$lvname" ] || [ "$lvname" = "data-" ] && lvname="data-$mi"
			lvs "$vg/$lvname" >/dev/null 2>&1 || lvcreate -L "${lvsize}G" -n "$lvname" "$vg" >/dev/null || { err "$dev: lvcreate $vg/$lvname failed"; mi=$((mi+1)); continue; }
			fmt_dev "/dev/$vg/$lvname" || { err "$dev: formatting /dev/$vg/$lvname failed"; mi=$((mi+1)); continue; }
			mount_at "/dev/$vg/$lvname" "$mount" || { err "$dev: mounting $mount failed"; mi=$((mi+1)); continue; }
			note "disk $dev -> LV /dev/$vg/$lvname (${lvsize}G) mounted at $mount"
			mi=$((mi+1))
		done <<HM_MOUNTS_EOF
$(printf '%s' "$mounts_csv" | tr ',' '\n')
HM_MOUNTS_EOF
	else
		# A reclaimed disk was already partitioned and mounted by an
		# earlier run (pick_prepared_parted verified every mount), so
		# there is nothing left to do: the filesystem guard below would
		# otherwise refuse it and fail the whole (already prepared)
		# deploy on a retry.
		if [ "$reclaimed" = 1 ]; then
			note "disk $dev already prepared by an earlier run (mounts verified)"
			continue
		fi
		# Never repartition a disk that already carries filesystems:
		# an earlier run prepared it (reclaimed above when its
		# mounts are in place) or it holds foreign data — mklabel
		# would destroy it.
		_hasfs=""
		for _child in $(lsblk -lno NAME "/dev/$PICKED" 2>/dev/null | tail -n +2); do
			_ct=$(blkid -o value -s TYPE "/dev/$_child" 2>/dev/null || true)
			[ -n "$_ct" ] && _hasfs="$_hasfs $_child:$_ct"
		done
		if [ -n "$_hasfs" ]; then
			err "$dev: partitions already carry filesystems ($_hasfs ) — refusing to repartition a prepared disk"
			continue
		fi
		parted -s "$dev" mklabel gpt || { err "$dev: parted mklabel failed"; continue; }
		# One partition per mount point, equal percentage slices.
		mcount=$(printf '%s' "$mounts_csv" | tr ',' '\n' | grep -c .)
		mi=0
		while IFS= read -r mount; do
			[ -n "$mount" ] || continue
			start=$(( mi * 100 / mcount )); end=$(( (mi + 1) * 100 / mcount ))
			[ "$mi" -eq $(( mcount - 1 )) ] && end=100
			parted -s "$dev" mkpart primary "${start}%" "${end}%" || { err "$dev: parted mkpart failed"; mi=$((mi+1)); continue; }
			mi=$((mi+1))
		done <<HM_PARTS_EOF
$(printf '%s' "$mounts_csv" | tr ',' '\n')
HM_PARTS_EOF
		partprobe "$dev" >/dev/null 2>&1 || true
		mi=0
		while IFS= read -r mount; do
			[ -n "$mount" ] || continue
			partdev="${dev}p$(( mi + 1 ))"; [ -b "$partdev" ] || partdev="${dev}$(( mi + 1 ))"
			fmt_dev "$partdev" || { err "$dev: formatting $partdev failed"; mi=$((mi+1)); continue; }
			mount_at "$partdev" "$mount" || { err "$dev: mounting $mount failed"; mi=$((mi+1)); continue; }
			note "disk $dev -> partition $partdev mounted at $mount"
			mi=$((mi+1))
		done <<HM_MOUNTS_EOF
$(printf '%s' "$mounts_csv" | tr ',' '\n')
HM_MOUNTS_EOF
	fi
done <<'HM_SPECS_EOF'
__HM_DISK_SPECS__
HM_SPECS_EOF

[ "$FAIL" = "0" ] || exit 1
note "additional disks prepared"
`
