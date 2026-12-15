package drydocks

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/ssh"
	"golang.org/x/sync/errgroup"
)

const (
	// MaxConcurrentVMOperationsKey is the additional-config key
	// (Settings/create form) carrying this drydock's VM-operation
	// concurrency limit. Drydocks declare it in their additional
	// schema with their own safe default; missing/invalid values
	// default to 1 and values are clamped to [1, 32].
	MaxConcurrentVMOperationsKey = "maxConcurrentVMOperations"
	maxVMOperationsUpperBound    = 32

	dhcpRenewTimeout = 45 * time.Second
	dhcpPollInterval = 3 * time.Second
)

// resolveMaxConcurrentVMOperations reads the per-drydock concurrency
// limit from additional config (default 1, clamped to [1, 32]).
func resolveMaxConcurrentVMOperations(config model.PluginConfig) int {
	raw := strings.TrimSpace(config.Additional[MaxConcurrentVMOperationsKey])
	if raw == "" {
		return 1
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	if n > maxVMOperationsUpperBound {
		return maxVMOperationsUpperBound
	}
	return n
}

// maxConcurrentVMOperations resolves this drydock instance's limit
// from its Init-time additional config.
func (d *Drydock) maxConcurrentVMOperations() int {
	return resolveMaxConcurrentVMOperations(d.config)
}

// Init and Config Schema

func (d *Drydock) GetConnectionSchema() ([]model.ConnFieldSchema, error) {
	return d.Provider.GetConnectionSchema()
}

func (d *Drydock) GetAdditionalSchema() ([]model.AdditionalFieldSchema, error) {
	return d.Provider.GetAdditionalSchema()
}

func (d *Drydock) GetSettingsSchema() ([]model.SettingsFieldSchema, error) {
	return d.Provider.GetSettingsSchema()
}

func (d *Drydock) GetPerNodeSchema() ([]model.PerNodeFieldSchema, error) {
	return d.Provider.GetPerNodeSchema()
}

func (d *Drydock) Init(config model.PluginConfig) error {
	return d.Provider.Init(config)
}

// --- Single VM Operations ---

func (d *Drydock) CreateVM(cfg model.CreateVMArgs) error {
	return d.Provider.CreateVM(cfg)
}

func (d *Drydock) DeleteVM(cfg model.DeleteVMArgs) error {
	return d.Provider.DeleteVM(cfg)
}

func (d *Drydock) GetVMIP(args model.VMArgs) (string, error) {
	return d.Provider.GetVMIP(args)
}

func (d *Drydock) StartVM(args model.VMArgs) error {
	return d.Provider.StartVM(args)
}

func (d *Drydock) StopVM(args model.VMArgs) error {
	return d.Provider.StopVM(args)
}

func (d *Drydock) GetVMPowerState(args model.VMArgs) (model.PowerState, error) {
	return d.Provider.GetVMPowerState(args)
}

// --- Cluster VM Lifecycle ---

func (d *Drydock) CreateCluster(ctx context.Context, clusterConfig model.ClusterConfig, force bool) error {
	nodes := buildClusterNodes(clusterConfig, force)
	clusterName := clusterConfig.ClusterName

	slog.Info("nodes for cluster based on cluster config",
		"cluster", clusterName,
		"count", len(nodes),
		"nodes", nodes,
	)

	err := d.forEachNode(ctx, nodes, func(nodeCfg model.CreateVMArgs) error {
		slog.Info("creating VM...", "cluster", clusterName, "name", nodeCfg.Name, "force", nodeCfg.Force)
		if err := d.CreateVM(nodeCfg); err != nil {
			return fmt.Errorf("failed to create VM %q in cluster %q: %w", nodeCfg.Name, clusterName, err)
		}
		slog.Info("VM created successfully", "cluster", clusterName, "name", nodeCfg.Name)
		return nil
	})
	if err != nil {
		return err
	}

	slog.Info("VMs for cluster created successfully", "cluster", clusterName, "count", len(nodes))
	return nil
}

func (d *Drydock) DeleteCluster(ctx context.Context, clusterConfig model.ClusterConfig) error {
	nodes := buildClusterNodes(clusterConfig, false)
	clusterName := clusterConfig.ClusterName

	err := d.forEachNode(ctx, nodes, func(nodeCfg model.CreateVMArgs) error {
		slog.Info("deleting VM...", "cluster", clusterName, "name", nodeCfg.Name)
		if err := d.DeleteVM(model.DeleteVMArgs{VMArgs: nodeCfg.VMArgs}); err != nil {
			return fmt.Errorf("failed to delete VM %q in cluster %q: %w", nodeCfg.Name, clusterName, err)
		}
		slog.Info("VM deleted successfully", "cluster", clusterName, "name", nodeCfg.Name)
		return nil
	})
	if err != nil {
		return err
	}

	slog.Info("all VMs for cluster deleted", "cluster", clusterName)
	return nil
}

func (d *Drydock) forEachNode(ctx context.Context, nodes []model.CreateVMArgs, fn func(model.CreateVMArgs) error) error {
	g, groupCtx := errgroup.WithContext(ctx)
	g.SetLimit(d.maxConcurrentVMOperations())

	for _, nodeCfg := range nodes {
		g.Go(func() error {
			if err := groupCtx.Err(); err != nil {
				return err
			}
			return fn(nodeCfg)
		})
	}

	return g.Wait()
}

// --- DHCP & IP Deduplication ---

// EnsureUniqueNodeIPs is the HOST-side owner of guest identity conflicts:
// cloned VMs can share a machine-id and DHCP lease, so the host resets
// machine-id and renews the lease over SSH when two nodes report the same
// IP. (The VMware plugin separately avoids returning a conflicting IP at
// allocation time in getVMIP; this pass is the safety net that also fixes
// identity, which only the host can do via SSH.)
func (d *Drydock) EnsureUniqueNodeIPs(ctx context.Context, clusterName string, nodes []model.Node, provCfg model.ClusterProvisionConfig) ([]model.Node, error) {
	seen := make(map[string]string, len(nodes)) // IP -> NodeName
	iface := strings.TrimSpace(provCfg.NetInterface)
	if iface == "" {
		iface = "ens33"
	}
	renewCmd := buildMachineIDAndDHCPRenewCmd(iface)

	for i := range nodes {
		ip := strings.TrimSpace(nodes[i].IP)
		if ip == "" {
			return nil, fmt.Errorf("node %s has empty IP address", nodes[i].Name)
		}

		owner, isDuplicate := seen[ip]
		if !isDuplicate {
			seen[ip] = nodes[i].Name
			continue
		}

		slog.Warn("duplicate IP detected, renewing DHCP lease",
			"node", nodes[i].Name,
			"conflictsWith", owner,
			"ip", ip,
			"iface", iface,
		)

		if err := ssh.WaitForSSH(ctx, ip, dhcpRenewTimeout); err != nil {
			return nil, fmt.Errorf("waiting for SSH on %s (%s) to renew IP: %w", nodes[i].Name, ip, err)
		}
		_, _ = ssh.RunSSHContext(ctx, ip, provCfg.SSHConfig, renewCmd)

		if err := d.waitAndResolveIPConflict(ctx, clusterName, nodes, i, ip, owner, seen); err != nil {
			return nil, err
		}
	}

	return nodes, nil
}

func (d *Drydock) waitAndResolveIPConflict(
	ctx context.Context,
	clusterName string,
	nodes []model.Node,
	currentIdx int,
	sharedIP, ownerName string,
	seen map[string]string,
) error {
	pollCtx, cancel := context.WithTimeout(ctx, dhcpRenewTimeout)
	defer cancel()

	ticker := time.NewTicker(dhcpPollInterval)
	defer ticker.Stop()

	currentNode := &nodes[currentIdx]

	for {
		select {
		case <-pollCtx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("node %s still holds duplicate IP %s after DHCP renewal", currentNode.Name, sharedIP)
		case <-ticker.C:
		}

		// Case 1: Current node acquired a new unique IP
		if freshIP := d.fetchTrimmedVMIP(clusterName, currentNode.Name); freshIP != "" {
			if _, exists := seen[freshIP]; !exists {
				currentNode.IP = freshIP
				seen[freshIP] = currentNode.Name
				slog.Info("resolved unique IP after DHCP renewal", "node", currentNode.Name, "newIP", freshIP)
				return nil
			}
		}

		// Case 2: Previous owner renewed its lease and moved to a new IP, freeing sharedIP for currentNode
		if ownerFreshIP := d.fetchTrimmedVMIP(clusterName, ownerName); ownerFreshIP != "" && ownerFreshIP != sharedIP {
			if _, exists := seen[ownerFreshIP]; !exists {
				for j := 0; j < currentIdx; j++ {
					if nodes[j].Name == ownerName {
						nodes[j].IP = ownerFreshIP
						break
					}
				}
				delete(seen, sharedIP)
				seen[ownerFreshIP] = ownerName
				seen[sharedIP] = currentNode.Name
				slog.Info("previous owner moved to new IP; kept freed IP for node",
					"movedNode", ownerName, "newIP", ownerFreshIP,
					"currentNode", currentNode.Name, "keptIP", sharedIP,
				)
				return nil
			}
		}
	}
}

func (d *Drydock) fetchTrimmedVMIP(clusterName, nodeName string) string {
	ip, err := d.GetVMIP(model.VMArgs{ClusterName: clusterName, Name: nodeName})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(ip)
}

// buildMachineIDAndDHCPRenewCmd resets guest identity and forces a
// fresh DHCP lease. Cloned guests inherit the template's persisted
// DHCP lease state (dhclient leases AND systemd-networkd's
// /var/lib/systemd/network/lease-*), so every clone re-requests the
// same address; clearing only runtime state (/run/...) lets
// networkd re-request the remembered IP after restart. Both the
// persistent and runtime lease files are removed before the
// network restart/renew.
//
// Best-effort across mainstream systemd distros (Debian/Ubuntu
// networkd+netplan, RHEL/CentOS/Fedora/Rocky NetworkManager, SUSE
// wicked, Arch either): every step is individually guarded
// (`|| true`, command -v probes, rm -f on globs) so a missing tool
// or service degrades that step instead of aborting the chain, and
// re-running the whole command is safe (it simply renews again and
// regenerates machine-id again). Non-systemd guests (Alpine/OpenRC,
// sysvinit) get the dhclient/link-flap steps only — machine-id
// reset is skipped via the `|| true` guards rather than failing
// the chain.
func buildMachineIDAndDHCPRenewCmd(iface string) string {
	renewNetScript := fmt.Sprintf(`sudo nohup sh -c '
		IFACE=%q
		if ! ip link show "$IFACE" >/dev/null 2>&1; then
			IFACE=$(ip -o -4 route show default | grep -oE "dev [^ ]+" | head -n1 | cut -d" " -f2)
		fi
		[ -z "$IFACE" ] && IFACE="ens33"

		if command -v dhclient >/dev/null 2>&1; then
			for lf in /var/lib/dhcp/dhclient*.leases /var/lib/dhclient/dhclient*.leases; do
				[ -f "$lf" ] && dhclient -r -lf "$lf" "$IFACE" 2>/dev/null || true
			done
			dhclient -r "$IFACE" 2>/dev/null || true
		fi

		rm -f /var/lib/dhcp/* /var/lib/dhclient/* /var/lib/NetworkManager/*.lease /run/systemd/netif/leases/* /var/lib/systemd/network/lease-*
		ip addr flush dev "$IFACE"
		ip link set "$IFACE" down
		sleep 2
		ip link set "$IFACE" up

		if systemctl is-active --quiet systemd-networkd; then
			systemctl restart systemd-networkd
		elif systemctl is-active --quiet NetworkManager; then
			systemctl restart NetworkManager
		elif systemctl is-active --quiet networking; then
			systemctl restart networking
		elif systemctl is-active --quiet wicked; then
			systemctl restart wicked
		elif command -v dhclient >/dev/null 2>&1; then
			dhclient -1 "$IFACE"
		fi
	' >/dev/null 2>&1 &`, iface)

	return strings.Join([]string{
		"sudo rm -f /etc/machine-id /var/lib/dbus/machine-id || true",
		"sudo systemd-machine-id-setup || true",
		"sudo ln -sf /etc/machine-id /var/lib/dbus/machine-id || true",
		renewNetScript,
	}, " && ")
}

// --- Node Pool Builder ---

func buildClusterNodes(clusterConfig model.ClusterConfig, force bool) []model.CreateVMArgs {
	// Node/VM names derive from the plain cluster name
	// ("<cluster>-<role>-NN.<domain>") — cluster IDs are deliberately
	// NOT embedded in node names.
	clusterName := clusterConfig.ClusterName
	domain := clusterConfig.ClusterDomain

	buildPool := func(pool model.NodePoolConfig, defaultRole model.NodeRole) []model.CreateVMArgs {
		if pool.Count <= 0 {
			return nil
		}

		role := pool.Role
		if role == "" {
			role = defaultRole
		}

		names := k8s.GenerateNodeNames(clusterName, string(role), domain, pool.Count)
		result := make([]model.CreateVMArgs, len(names))

		for i, name := range names {
			vmCfg := pool.VMConfig
			vmCfg.ClusterName = clusterName
			vmCfg.Name = name
			vmCfg.Force = force || pool.VMConfig.Force

			result[i] = vmCfg
		}
		return result
	}

	return slices.Concat(
		buildPool(clusterConfig.ControlPlane, model.NodeRoleControlPlane),
		buildPool(clusterConfig.Worker, model.NodeRoleWorker),
		buildPool(clusterConfig.LB, model.NodeRoleLB),
	)
}
