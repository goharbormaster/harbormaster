package model

import "testing"

func clusterWithDisks(disks []Disk) ClusterConfig {
	c := DefaultClusterConfig()
	c.ClusterName = "test-cluster"
	c.ControlPlane.VMConfig.Disks = disks
	c.ApplyDefaults()
	return c
}

func TestValidateDiskLayouts(t *testing.T) {
	valid := [][]Disk{
		nil,
		{{SizeGB: 20}},
		{{SizeGB: 20, Layout: "default"}},
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{"/data"}}},
		{{SizeGB: 20, Layout: "custom", DiskManager: "lvm", MountPoints: []string{"/var/lib/data"}}},
		{{SizeGB: 20, Layout: "custom", DiskManager: "parted", MountPoints: []string{"/mnt/data"}}},
		{{SizeGB: 40, Layout: "custom", MountPoints: []string{"/data", "/var/data", "/srv/data"}}},
	}
	for _, disks := range valid {
		if err := clusterWithDisks(disks).Validate(); err != nil {
			t.Errorf("disks %+v must be valid: %v", disks, err)
		}
	}

	invalid := [][]Disk{
		{{SizeGB: 20, Layout: "bogus"}},
		{{SizeGB: 20, Layout: "custom"}},                                                                                                  // mount required
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{""}}},                                                                       // empty mount
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{"/"}}},                                                                      // root reserved for default
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{"relative/path"}}},                                                          // must be absolute
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{"/da,ta"}}},                                                                 // comma separator clash
		{{SizeGB: 20, Layout: "custom", DiskManager: "raid", MountPoints: []string{"/d"}}},                                                // unknown manager
		{{SizeGB: 20, MountPoints: []string{"/data"}}},                                                                                    // mounts with implicit default
		{{SizeGB: 20, Layout: "default", DiskManager: "lvm"}},                                                                             // manager with default
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{"/data", "/data"}}},                                                         // duplicate within disk
		{{SizeGB: 20, Layout: "custom", MountPoints: []string{"/data"}}, {SizeGB: 30, Layout: "custom", MountPoints: []string{"/data/"}}}, // duplicate (cleaned)
	}
	for _, disks := range invalid {
		if err := clusterWithDisks(disks).Validate(); err == nil {
			t.Errorf("disks %+v must be invalid", disks)
		}
	}
}
