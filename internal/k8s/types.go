package k8s

import (
	"context"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type Client struct {
	ClusterClient *kubernetes.Clientset
	DynamicClient dynamic.Interface
	// RestConfig is the underlying API-server config (used for
	// subresource operations such as port-forward).
	RestConfig    *rest.Config
	ClusterRecord model.ClusterRecord
	Context       context.Context
}

type APIResourceInfo struct {
	Group      string `json:"group"`
	Version    string `json:"version"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Namespaced bool   `json:"namespaced"`
	IsCustom   bool   `json:"isCustom"`
}

type NodeDetail struct {
	Name             string `json:"name"`
	Status           string `json:"status"`
	Roles            string `json:"roles"`
	InternalIP       string `json:"internalIP"`
	Unschedulable    bool   `json:"unschedulable"`
	KubeletVersion   string `json:"kubeletVersion"`
	OSImage          string `json:"osImage"`
	ContainerRuntime string `json:"containerRuntime"`
	CPUCapacity      string `json:"cpuCapacity"`
	MemoryCapacity   string `json:"memoryCapacity"`
	// GPUAllocatable/GPUAllocated count accelerator units (any vendor
	// resource name containing "gpu") available to and requested from
	// this node. Zero on nodes without GPUs.
	GPUAllocatable int64  `json:"gpuAllocatable"`
	GPUAllocated   int64  `json:"gpuAllocated"`
	Age            string `json:"age"`
}

type ClusterOverview struct {
	ServerVersion      string            `json:"serverVersion"`
	Platform           string            `json:"platform"`
	APIServer          string            `json:"apiServer"`
	APIServerEndpoints []string          `json:"apiServerEndpoints"`
	ReadyzStatus       string            `json:"readyzStatus"`
	Healthy            bool              `json:"healthy"`
	Nodes              []NodeDetail      `json:"nodes"`
	Namespaces         []string          `json:"namespaces"`
	Resources          []APIResourceInfo `json:"resources"`
	FetchedAt          time.Time         `json:"fetchedAt"`
	Metrics            ClusterMetrics    `json:"metrics"`
}

type ObjectItem struct {
	Name      string         `json:"name"`
	Namespace string         `json:"namespace,omitempty"`
	Kind      string         `json:"kind"`
	Group     string         `json:"group,omitempty"`
	Version   string         `json:"version,omitempty"`
	Resource  string         `json:"resource,omitempty"`
	Age       string         `json:"age"`
	Status    string         `json:"status,omitempty"`
	Raw       map[string]any `json:"raw"`
}

type WorkloadLogsResult struct {
	Pods       []string `json:"pods"`
	Selected   string   `json:"selectedPod"`
	Containers []string `json:"containers"`
	Logs       string   `json:"logs"`
}

type ClusterMetrics struct {
	Source        string  `json:"source"`
	CPUUsedCores  float64 `json:"cpuUsedCores"`
	CPUTotalCores float64 `json:"cpuTotalCores"`
	CPUPercent    float64 `json:"cpuPercent"`
	MemUsedBytes  int64   `json:"memUsedBytes"`
	MemTotalBytes int64   `json:"memTotalBytes"`
	MemPercent    float64 `json:"memPercent"`
	RunningPods   int     `json:"runningPods"`
	TotalPods     int     `json:"totalPods"`
	// PodCapacity is the summed kubelet maxPods of every node (the
	// schedulable pod capacity).
	PodCapacity int `json:"podCapacity"`
	// GPUTotal is the summed accelerator count advertised by the nodes
	// (device-plugin resources such as nvidia.com/gpu); GPUUsed is what
	// running Pods requested. Both are 0 on clusters without GPUs.
	GPUTotal   int     `json:"gpuTotal"`
	GPUUsed    int     `json:"gpuUsed"`
	GPUPercent float64 `json:"gpuPercent"`
	// GPUDevice carries per-device telemetry aggregated across vendors
	// (NVIDIA DCGM, AMD device-metrics-exporter, Intel XPUM) when a GPU
	// metrics exporter is running in the cluster (nil otherwise).
	GPUDevice *GPUDeviceMetrics `json:"gpuDevice,omitempty"`
}

// GPUDeviceMetrics is one cluster-wide accelerator snapshot: averaged
// utilization and SM/Tensor activity, summed framebuffer and power, peak
// temperature. Fields an exporter does not report stay 0.
type GPUDeviceMetrics struct {
	Devices             int     `json:"devices"`
	UtilPercent         float64 `json:"utilPercent"`
	MemUsedMB           float64 `json:"memUsedMB"`
	MemTotalMB          float64 `json:"memTotalMB"`
	TempC               float64 `json:"tempC"`
	PowerW              float64 `json:"powerW"`
	SMActivePercent     float64 `json:"smActivePercent"`
	TensorActivePercent float64 `json:"tensorActivePercent"`
	// XIDErrorCode is the highest NVIDIA XID error code reported by the
	// exporter (0 = healthy).
	XIDErrorCode int `json:"xidErrorCode"`
	// HealthIssue is a short description of an active non-NVIDIA health
	// problem (AMD gpu_health flag, Intel hw_status state), empty when
	// healthy or when the vendor exposes no health signal.
	HealthIssue string `json:"healthIssue,omitempty"`
}

type kubeletNodeStats struct {
	Node struct {
		CPU struct {
			UsageNanoCores uint64 `json:"usageNanoCores"`
		} `json:"cpu"`
		Memory struct {
			WorkingSetBytes uint64 `json:"workingSetBytes"`
		} `json:"memory"`
	} `json:"node"`
}
