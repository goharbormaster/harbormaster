package model

import "testing"

func testPool() NetworkPool {
	return NetworkPool{
		ID: "p1", Name: "prod", CIDR: "10.0.0.0/29", Gateway: "10.0.0.1",
		Excluded: []string{"10.0.0.6"},
	}
}

func TestPoolCapacity(t *testing.T) {
	// /29 has 8 addresses: network + broadcast skipped, gateway and the
	// excluded address are not allocatable -> 4.
	got, err := PoolCapacity(testPool())
	if err != nil {
		t.Fatal(err)
	}
	if got != 4 {
		t.Errorf("capacity = %d, want 4", got)
	}
	v6 := NetworkPool{CIDR: "fd00::/64"}
	if got, err := PoolCapacity(v6); err != nil || got != -1 {
		t.Errorf("ipv6 capacity = %d, %v; want -1", got, err)
	}
	if _, err := PoolCapacity(NetworkPool{CIDR: "nope"}); err == nil {
		t.Error("invalid CIDR must fail")
	}
}

func TestUsedPoolAddresses(t *testing.T) {
	clusters := []ClusterRecord{
		{ID: "c1", Name: "prod-1", Config: ClusterConfig{Provision: ClusterProvisionConfig{ControlVIP: "10.0.0.2"}},
			Nodes: []Node{{Name: "prod-1-cp-01", IP: "10.0.0.3"}, {Name: "prod-1-w-01", IP: "192.168.1.5"}}},
		{ID: "c2", Name: "prod-2", Config: ClusterConfig{Provision: ClusterProvisionConfig{ControlVIP: "10.0.0.2"}}},
	}
	used := UsedPoolAddresses(testPool(), clusters)
	// Three entries (addresses attributed per cluster, c2 claims the same
	// VIP as c1), but the out-of-pool node is filtered.
	if len(used) != 3 {
		t.Fatalf("used = %d (%+v), want 3", len(used), used)
	}
	for _, u := range used {
		if u.Address == "192.168.1.5" {
			t.Error("out-of-pool address leaked into usage")
		}
	}
	if used[0].Address != "10.0.0.2" || used[0].Purpose != "control-vip" || used[0].Cluster != "prod-1" {
		t.Errorf("first use = %+v", used[0])
	}
}

func TestComputePoolUsage(t *testing.T) {
	clusters := []ClusterRecord{
		{ID: "c1", Name: "prod-1", Config: ClusterConfig{Provision: ClusterProvisionConfig{ControlVIP: "10.0.0.2"}}},
	}
	usage, err := ComputePoolUsage(testPool(), clusters)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Capacity != 4 || usage.Used != 1 || usage.Free != 3 {
		t.Fatalf("usage = %+v", usage)
	}
	// First free address skips the network, gateway and used VIP: 10.0.0.3.
	if usage.Next != "10.0.0.3" {
		t.Errorf("next = %q, want 10.0.0.3", usage.Next)
	}
}

func TestPoolsOverlap(t *testing.T) {
	a := NetworkPool{CIDR: "10.0.0.0/24"}
	if !PoolsOverlap(a, NetworkPool{CIDR: "10.0.0.128/25"}) {
		t.Error("nested pools must overlap")
	}
	if PoolsOverlap(a, NetworkPool{CIDR: "10.0.1.0/24"}) {
		t.Error("disjoint pools must not overlap")
	}
	if PoolsOverlap(a, NetworkPool{CIDR: "invalid"}) {
		t.Error("invalid CIDR must not panic or overlap")
	}
}

func TestValidateNetworkPool(t *testing.T) {
	good := testPool()
	if err := ValidateNetworkPool(good); err != nil {
		t.Errorf("valid pool rejected: %v", err)
	}
	cases := map[string]NetworkPool{
		"missing name":     {CIDR: "10.0.0.0/24"},
		"bad cidr":         {Name: "x", CIDR: "10.0.0.0/33"},
		"gateway outside":  {Name: "x", CIDR: "10.0.0.0/24", Gateway: "10.9.9.9"},
		"excluded outside": {Name: "x", CIDR: "10.0.0.0/24", Excluded: []string{"10.9.9.9"}},
		"bad vlan":         {Name: "x", CIDR: "10.0.0.0/24", VLAN: 5000},
		"bad dns":          {Name: "x", CIDR: "10.0.0.0/24", DNS: []string{"not-an-ip"}},
	}
	for name, pool := range cases {
		if err := ValidateNetworkPool(pool); err == nil {
			t.Errorf("%s: invalid pool accepted", name)
		}
	}
}
