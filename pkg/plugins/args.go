package plugins

import "strings"

// --- RPC Argument Payloads ---

type InitArgs struct {
	Config PluginConfig
}

type VMArgs struct {
	ClusterName string `json:"clusterName,omitempty" yaml:"clusterName,omitempty"`
	Name        string `json:"name,omitempty" yaml:"name,omitempty"`
}

type CreateVMArgs struct {
	VMArgs   `yaml:",inline"`
	CPU      int       `json:"cpu" yaml:"cpu"`
	RAM      int       `json:"ram" yaml:"ram"`
	Disks    []Disk    `json:"disks" yaml:"disks"`
	Networks []Network `json:"networks" yaml:"networks"`
	Template string    `json:"template" yaml:"template"`
	Force    bool      `json:"force" yaml:"force"`
}

// Disk layout modes for additional disks (guest-side handling by
// the provisioner; drydock plugins only create/attach the disk).
const (
	// DiskLayoutDefault grows the root filesystem (/): the disk
	// joins the root storage (LVM PV into the root VG).
	DiskLayoutDefault = "default"
	// DiskLayoutCustom dedicates the disk to MountPoint via the
	// chosen DiskManager.
	DiskLayoutCustom = "custom"

	// DiskManagerLVM manages the disk as an LVM physical volume.
	DiskManagerLVM = "lvm"
	// DiskManagerParted manages the disk with a GPT partition
	// table (parted), formatted and mounted directly.
	DiskManagerParted = "parted"
)

type Disk struct {
	SizeGB     int               `json:"sizeGB" yaml:"sizeGB"`
	DiskConfig map[string]string `json:"diskConfig" yaml:"diskConfig"`

	// Layout selects guest-side handling: ""/"default" grows the
	// root filesystem; "custom" dedicates the disk to MountPoint.
	Layout string `json:"layout,omitempty" yaml:"layout,omitempty"`
	// DiskManager selects the partitioning tool for custom layout:
	// "lvm" (default) or "parted".
	DiskManager string `json:"diskManager,omitempty" yaml:"diskManager,omitempty"`
	// MountPoints are where a custom-layout disk's volumes are
	// mounted (absolute paths other than "/"); the disk's space is
	// split evenly between them (one LV/partition per mount point).
	MountPoints []string `json:"mountPoints,omitempty" yaml:"mountPoints,omitempty"`
}

// EffectiveMounts returns the normalized mount point list
// (trimmed, non-empty entries only).
func (d Disk) EffectiveMounts() []string {
	out := make([]string, 0, len(d.MountPoints))
	for _, m := range d.MountPoints {
		if t := strings.TrimSpace(m); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// EffectiveLayout normalizes the layout field ("" means default).
func (d Disk) EffectiveLayout() string {
	if d.Layout == DiskLayoutCustom {
		return DiskLayoutCustom
	}
	return DiskLayoutDefault
}

// EffectiveManager normalizes the disk manager ("" means LVM).
func (d Disk) EffectiveManager() string {
	if d.DiskManager == DiskManagerParted {
		return DiskManagerParted
	}
	return DiskManagerLVM
}

// Network is one network interface of a node: a desired IP plus
// free-form per-interface parameters classified by the drydock's
// per-node schema (Target "network"), delivered in NetworkConfig
// by key — the network analogue of Disk{SizeGB, DiskConfig}.
type Network struct {
	IP            string            `json:"ip,omitempty" yaml:"ip,omitempty"`
	NetworkConfig map[string]string `json:"networkConfig" yaml:"networkConfig"`
}

type DeleteVMArgs struct {
	VMArgs `yaml:",inline"`
}
