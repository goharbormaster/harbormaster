package model

import "time"

// MetricSample is one downsampled resource sample of a cluster - the
// server-side history behind the Monitoring charts. It survives page
// refreshes and is shared by every HA replica (stored in the entity
// store, one row per cluster and minute).
type MetricSample struct {
	ClusterID  string    `json:"clusterId"`
	Timestamp  time.Time `json:"timestamp"`
	CPUPercent float64   `json:"cpuPercent"`
	MemPercent float64   `json:"memPercent"`
	Pods       int       `json:"pods,omitempty"`
	// Capacity at sample time (summed node allocatable), for the
	// capacity trend of the whole/domain scopes.
	CPUTotalCores float64 `json:"cpuTotalCores,omitempty"`
	MemTotalBytes int64   `json:"memTotalBytes,omitempty"`
	// Accelerator count at sample time and how many running Pods had
	// requested them (0 on clusters without GPUs).
	GPUTotal int `json:"gpuTotal,omitempty"`
	GPUUsed  int `json:"gpuUsed,omitempty"`
	// Accelerator device telemetry at sample time, normalized by the
	// vendor-neutral exporter parser (0 when no GPU metrics exporter
	// runs). Persisted so the GPU graphs survive a page refresh like
	// CPU/memory do.
	GPUUtilPercent         float64 `json:"gpuUtilPercent,omitempty"`
	GPUMemUsedMB           float64 `json:"gpuMemUsedMB,omitempty"`
	GPUMemTotalMB          float64 `json:"gpuMemTotalMB,omitempty"`
	GPUTempC               float64 `json:"gpuTempC,omitempty"`
	GPUPowerW              float64 `json:"gpuPowerW,omitempty"`
	GPUSMActivePercent     float64 `json:"gpuSMActivePercent,omitempty"`
	GPUTensorActivePercent float64 `json:"gpuTensorActivePercent,omitempty"`
}
