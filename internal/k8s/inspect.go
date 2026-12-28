package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/discovery"
)

const nodeRoleLabelPrefix = "node-role.kubernetes.io/"

var builtinAPIGroups = map[string]bool{
	"apps":                      true,
	"autoscaling":               true,
	"batch":                     true,
	"policy":                    true,
	"rbac.authorization.k8s.io": true,
	"storage.k8s.io":            true,
	"networking.k8s.io":         true,
}

// Info preserves backward compatibility by mapping ClusterOverview into the legacy map[string]any format.
func (c *Client) Info() (map[string]any, error) {
	overview, err := c.Inspect(c.Context, c.ClusterRecord)
	if err != nil {
		return nil, err
	}

	nodeList := make([]map[string]any, 0, len(overview.Nodes))
	for _, node := range overview.Nodes {
		nodeList = append(nodeList, map[string]any{
			"name":           node.Name,
			"osImage":        node.OSImage,
			"kubeletVersion": node.KubeletVersion,
			"cpuCapacity":    node.CPUCapacity,
			"memoryCapacity": node.MemoryCapacity,
		})
	}

	return map[string]any{
		"apiServer":          overview.APIServer,
		"apiServerEndpoints": overview.APIServerEndpoints,
		"k8sVersion":         overview.ServerVersion,
		"platform":           overview.Platform,
		"nodeCount":          len(nodeList),
		"nodes":              nodeList,
		"namespaceCount":     len(overview.Namespaces),
		"namespaces":         overview.Namespaces,
	}, nil
}

// Inspect collects cluster health, API server endpoints, nodes, namespaces, and all built-in + CRD resource kinds.
func (c *Client) Inspect(ctx context.Context, rec model.ClusterRecord) (*ClusterOverview, error) {
	ctx = c.resolveContext(ctx)

	if !model.IsInspectable(rec.Status) {
		return nil, fmt.Errorf("cluster %q cannot be inspected in status %q", rec.Name, rec.Status)
	}

	disc := c.ClusterClient.Discovery()
	version, err := c.serverVersion(ctx)
	if err != nil {
		return nil, fmt.Errorf("get server version: %w", err)
	}

	readyzStr, healthy := c.checkReadyz(ctx)
	apiServerSvc, apiServerEndpoints := c.discoverAPIServerEndpoints(ctx)

	rawNodes, nodes, err := c.collectNodeDetails(ctx)
	if err != nil {
		return nil, err
	}

	namespaces, err := c.collectNamespaces(ctx)
	if err != nil {
		return nil, err
	}

	resources, _ := discoverListableResources(disc)

	return &ClusterOverview{
		ServerVersion:      version.GitVersion,
		Platform:           version.Platform,
		APIServer:          apiServerSvc,
		APIServerEndpoints: apiServerEndpoints,
		ReadyzStatus:       readyzStr,
		Healthy:            healthy,
		Nodes:              nodes,
		Namespaces:         namespaces,
		Resources:          resources,
		Metrics:            c.collectClusterMetrics(ctx, rawNodes),
		FetchedAt:          time.Now(),
	}, nil
}

// serverVersion fetches /version honoring ctx (the discovery
// client's ServerVersion() has no context variant and can block on
// its transport timeout against a slow/blackholed apiserver).
func (c *Client) serverVersion(ctx context.Context) (*version.Info, error) {
	raw, err := c.ClusterClient.RESTClient().Get().AbsPath("/version").DoRaw(ctx)
	if err != nil {
		return nil, err
	}
	var ver version.Info
	if err := json.Unmarshal(raw, &ver); err != nil {
		return nil, fmt.Errorf("decode server version: %w", err)
	}
	return &ver, nil
}

// InspectLight is the registration-time inspection: server version +
// node list only (no discovery sweep, no pod list, no kubelet stats).
// Import/connect paths need exactly ServerVersion + Nodes, and doing
// the full Inspect there made "register cluster" block for seconds
// (or the full timeout) on every sequential API call.
func (c *Client) InspectLight(ctx context.Context, rec model.ClusterRecord) (*ClusterOverview, error) {
	ctx = c.resolveContext(ctx)
	ver, err := c.serverVersion(ctx)
	if err != nil {
		return nil, fmt.Errorf("get server version: %w", err)
	}
	_, nodes, err := c.collectNodeDetails(ctx)
	if err != nil {
		return nil, err
	}
	return &ClusterOverview{
		ServerVersion: ver.GitVersion,
		Platform:      ver.Platform,
		Nodes:         nodes,
		FetchedAt:     time.Now(),
	}, nil
}

// --- Private Inspection Helpers ---

func (c *Client) checkReadyz(ctx context.Context) (string, bool) {
	raw, err := c.ClusterClient.RESTClient().Get().AbsPath("/readyz").DoRaw(ctx)
	if err != nil {
		return err.Error(), false
	}
	status := strings.TrimSpace(string(raw))
	return status, status == "ok"
}

func (c *Client) discoverAPIServerEndpoints(ctx context.Context) (string, []string) {
	var apiServerSvc string
	if svc, err := c.ClusterClient.CoreV1().Services("default").Get(ctx, "kubernetes", metav1.GetOptions{}); err == nil && len(svc.Spec.Ports) > 0 {
		apiServerSvc = fmt.Sprintf("https://%s:%d", svc.Spec.ClusterIP, svc.Spec.Ports[0].Port)
	}

	endpoints := make([]string, 0)
	sliceList, err := c.ClusterClient.DiscoveryV1().EndpointSlices("default").List(ctx, metav1.ListOptions{
		LabelSelector: "kubernetes.io/service-name=kubernetes",
	})
	if err != nil {
		return apiServerSvc, endpoints
	}

	seen := make(map[string]struct{})
	for _, slice := range sliceList.Items {
		var port int32 = 6443
		for _, p := range slice.Ports {
			if p.Port != nil {
				port = *p.Port
				break
			}
		}

		for _, ep := range slice.Endpoints {
			if ep.Conditions.Ready != nil && !*ep.Conditions.Ready {
				continue
			}
			for _, addr := range ep.Addresses {
				target := fmt.Sprintf("https://%s:%d", addr, port)
				if _, exists := seen[target]; !exists {
					seen[target] = struct{}{}
					endpoints = append(endpoints, target)
				}
			}
		}
	}

	return apiServerSvc, endpoints
}

func (c *Client) collectNodeDetails(ctx context.Context) ([]corev1.Node, []NodeDetail, error) {
	nodeList, err := c.ClusterClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list nodes: %w", err)
	}

	// GPU allocation per node from one pod list (best effort: a pod list
	// failure must not break the whole inspect).
	gpuAllocated := map[string]int64{}
	if pods, err := c.ClusterClient.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{}); err == nil {
		for i := range pods.Items {
			p := &pods.Items[i]
			if p.Spec.NodeName == "" || p.Status.Phase == corev1.PodFailed || p.Status.Phase == corev1.PodSucceeded {
				continue
			}
			gpuAllocated[p.Spec.NodeName] += podGPURequests(p)
		}
	}

	details := make([]NodeDetail, 0, len(nodeList.Items))
	for _, n := range nodeList.Items {
		details = append(details, mapNodeDetail(&n, gpuAllocated[n.Name]))
	}
	return nodeList.Items, details, nil
}

func mapNodeDetail(n *corev1.Node, gpuAllocated int64) NodeDetail {
	status := "NotReady"
	for _, cond := range n.Status.Conditions {
		if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
			status = "Ready"
			break
		}
	}
	if n.Spec.Unschedulable {
		status += ",SchedulingDisabled"
	}

	var roles []string
	for k := range n.Labels {
		if role, ok := strings.CutPrefix(k, nodeRoleLabelPrefix); ok && role != "" {
			roles = append(roles, role)
		}
	}
	if len(roles) == 0 {
		roles = append(roles, string(model.NodeRoleWorker))
	}
	sort.Strings(roles)

	var internalIP string
	for _, addr := range n.Status.Addresses {
		if addr.Type == corev1.NodeInternalIP {
			internalIP = addr.Address
			break
		}
	}

	return NodeDetail{
		Name:             n.Name,
		Status:           status,
		Roles:            strings.Join(roles, ","),
		InternalIP:       internalIP,
		Unschedulable:    n.Spec.Unschedulable,
		KubeletVersion:   n.Status.NodeInfo.KubeletVersion,
		OSImage:          n.Status.NodeInfo.OSImage,
		ContainerRuntime: n.Status.NodeInfo.ContainerRuntimeVersion,
		CPUCapacity:      n.Status.Capacity.Cpu().String(),
		MemoryCapacity:   n.Status.Capacity.Memory().String(),
		GPUAllocatable:   nodeGPUAllocatable(n),
		GPUAllocated:     gpuAllocated,
		Age:              formatAge(n.CreationTimestamp.Time),
	}
}

// nodeGPUAllocatable sums a node's allocatable accelerator units (any
// vendor resource name containing "gpu"; advertised by device plugins).
func nodeGPUAllocatable(n *corev1.Node) int64 {
	var total int64
	for name, qty := range n.Status.Allocatable {
		if isGPUResourceName(string(name)) {
			total += qty.Value()
		}
	}
	return total
}

func (c *Client) collectNamespaces(ctx context.Context) ([]string, error) {
	nsList, err := c.ClusterClient.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %w", err)
	}

	namespaces := make([]string, 0, len(nsList.Items))
	for _, ns := range nsList.Items {
		namespaces = append(namespaces, ns.Name)
	}
	sort.Strings(namespaces)
	return namespaces, nil
}

func discoverListableResources(disc discovery.DiscoveryInterface) ([]APIResourceInfo, error) {
	apiLists, err := disc.ServerPreferredResources()
	var resources []APIResourceInfo

	for _, apiList := range apiLists {
		gv, parseErr := schema.ParseGroupVersion(apiList.GroupVersion)
		if parseErr != nil {
			continue
		}
		for _, res := range apiList.APIResources {
			if strings.Contains(res.Name, "/") || !slices.Contains(res.Verbs, "list") {
				continue
			}

			resources = append(resources, APIResourceInfo{
				Group:      gv.Group,
				Version:    gv.Version,
				Kind:       res.Kind,
				Name:       res.Name,
				Namespaced: res.Namespaced,
				IsCustom:   isCustomResourceGroup(gv.Group),
			})
		}
	}

	slices.SortFunc(resources, func(a, b APIResourceInfo) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(a.Group, b.Group)
	})

	return resources, err
}

func isCustomResourceGroup(group string) bool {
	if group == "" {
		return false
	}
	return !builtinAPIGroups[group] && !strings.HasSuffix(group, ".k8s.io")
}
