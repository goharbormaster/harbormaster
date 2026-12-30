package k8s

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// gpuTelemetrySource is one known GPU metrics exporter: a pod label
// selector and the port serving Prometheus /metrics. Covers NVIDIA
// (DCGM exporter), AMD (device-metrics-exporter) and Intel (XPUM daemon);
// unknown exporters simply contribute no recognized metric names.
type gpuTelemetrySource struct {
	selector string
	port     int
}

var gpuTelemetrySources = []gpuTelemetrySource{
	// NVIDIA DCGM exporter (GPU operator and the standalone Helm chart).
	{"app.kubernetes.io/name=nvidia-dcgm-exporter", 9400},
	{"app=nvidia-dcgm-exporter", 9400},
	{"app.kubernetes.io/component=dcgm-exporter", 9400},
	// AMD device-metrics-exporter.
	{"app.kubernetes.io/name=device-metrics-exporter", 5000},
	{"app=device-metrics-exporter", 5000},
	{"app.kubernetes.io/name=amd-device-metrics-exporter", 5000},
	// Intel XPUM daemon (OTel collector with a Prometheus exporter).
	{"app.kubernetes.io/name=xpumd", 8080},
	{"app=xpumd", 8080},
	{"app.kubernetes.io/name=intel-gpu-exporter", 8080},
}

// collectGPUTelemetry scrapes every running GPU metrics exporter through the
// apiserver pod proxy and aggregates per-device telemetry. Returns nil when no
// exporter is installed (the usual case without a GPU operator).
func (c *Client) collectGPUTelemetry(ctx context.Context) *GPUDeviceMetrics {
	var acc gpuTelemetryAccumulator
	for _, target := range c.gpuTelemetryTargets(ctx) {
		raw, err := c.ClusterClient.CoreV1().RESTClient().
			Get().
			AbsPath(fmt.Sprintf(
				"/api/v1/namespaces/%s/pods/%s:%d/proxy/metrics",
				target.pod.Namespace, target.pod.Name, target.port,
			)).
			DoRaw(ctx)
		if err != nil {
			continue // best effort: one unreachable exporter does not hide the rest
		}
		acc.addText(target.pod.Namespace+"/"+target.pod.Name, string(raw))
	}
	return acc.result()
}

type gpuTelemetryTarget struct {
	pod  corev1.Pod
	port int
}

func (c *Client) gpuTelemetryTargets(ctx context.Context) []gpuTelemetryTarget {
	seen := map[string]bool{}
	var targets []gpuTelemetryTarget
	for _, source := range gpuTelemetrySources {
		list, err := c.ClusterClient.CoreV1().Pods("").List(ctx, metav1.ListOptions{LabelSelector: source.selector})
		if err != nil {
			continue
		}
		for _, pod := range list.Items {
			key := pod.Namespace + "/" + pod.Name
			if seen[key] || pod.Status.Phase != corev1.PodRunning || pod.Status.PodIP == "" {
				continue
			}
			seen[key] = true
			targets = append(targets, gpuTelemetryTarget{pod: pod, port: source.port})
		}
	}
	return targets
}

type gpuMetricKind int

const (
	gpuMetricUtil gpuMetricKind = iota
	gpuMetricMemUsed
	gpuMetricMemFree
	gpuMetricMemTotal
	gpuMetricTemp
	gpuMetricPower
	gpuMetricSM
	gpuMetricTensor
	gpuMetricXID
	gpuMetricHealth
)

type gpuMetricAlias struct {
	kind  gpuMetricKind
	scale float64 // exporter unit -> percent / MiB / W
}

// gpuMetricAliases maps vendor exporter metric names (lowercased) to the
// normalized fields. Ratios are scaled to percent, bytes to MiB, mW to W.
var gpuMetricAliases = map[string]gpuMetricAlias{
	// NVIDIA DCGM exporter.
	"dcgm_fi_dev_gpu_util":       {gpuMetricUtil, 1},
	"dcgm_fi_dev_fb_used":        {gpuMetricMemUsed, 1},
	"dcgm_fi_dev_fb_free":        {gpuMetricMemFree, 1},
	"dcgm_fi_dev_gpu_temp":       {gpuMetricTemp, 1},
	"dcgm_fi_dev_power_usage":    {gpuMetricPower, 1},
	"dcgm_fi_prof_sm_active":     {gpuMetricSM, 100},
	"dcgm_fi_prof_tensor_active": {gpuMetricTensor, 100},
	"dcgm_fi_dev_xid_errors":     {gpuMetricXID, 1},
	// NVIDIA DCGM exporter 4.x: OTel-style unit-suffixed names.
	"dcgm_fi_dev_gpu_util_ratio":       {gpuMetricUtil, 100},
	"dcgm_fi_dev_fb_used_bytes":        {gpuMetricMemUsed, 1.0 / (1024 * 1024)},
	"dcgm_fi_dev_fb_free_bytes":        {gpuMetricMemFree, 1.0 / (1024 * 1024)},
	"dcgm_fi_dev_fb_capacity_bytes":    {gpuMetricMemTotal, 1.0 / (1024 * 1024)},
	"dcgm_fi_dev_gpu_temp_celsius":     {gpuMetricTemp, 1},
	"dcgm_fi_dev_board_power_watts":    {gpuMetricPower, 1},
	"dcgm_fi_prof_sm_active_ratio":     {gpuMetricSM, 100},
	"dcgm_fi_prof_tensor_active_ratio": {gpuMetricTensor, 100},
	// NVIDIA nvidia-smi style exporters.
	"nvidia_gpu_utilization":            {gpuMetricUtil, 1},
	"nvidia_gpu_memory_used_bytes":      {gpuMetricMemUsed, 1.0 / (1024 * 1024)},
	"nvidia_gpu_memory_total_bytes":     {gpuMetricMemTotal, 1.0 / (1024 * 1024)},
	"nvidia_gpu_temperature_celsius":    {gpuMetricTemp, 1},
	"nvidia_gpu_power_usage_milliwatts": {gpuMetricPower, 0.001},
	// AMD device-metrics-exporter (percent, MB, W already).
	"gpu_gfx_activity":               {gpuMetricUtil, 1},
	"gpu_used_vram":                  {gpuMetricMemUsed, 1},
	"gpu_free_vram":                  {gpuMetricMemFree, 1},
	"gpu_total_vram":                 {gpuMetricMemTotal, 1},
	"gpu_edge_temperature":           {gpuMetricTemp, 1},
	"gpu_junction_temperature":       {gpuMetricTemp, 1},
	"gpu_package_power":              {gpuMetricPower, 1},
	"gpu_power_usage":                {gpuMetricPower, 1},
	"gpu_average_package_power":      {gpuMetricPower, 1},
	"gpu_prof_sm_active":             {gpuMetricSM, 1},
	"gpu_prof_tensor_active_percent": {gpuMetricTensor, 1},
	"gpu_health":                     {gpuMetricHealth, 1},
	// Intel XPUM daemon (OTel semantic names) and older xpu-smi exporters.
	"hw_gpu_utilization":              {gpuMetricUtil, 100},
	"hw_gpu_utilization_ratio":        {gpuMetricUtil, 100},
	"hw_memory_usage_bytes":           {gpuMetricMemUsed, 1.0 / (1024 * 1024)},
	"hw_memory_size_bytes":            {gpuMetricMemTotal, 1.0 / (1024 * 1024)},
	"hw_memory_free_bytes":            {gpuMetricMemFree, 1.0 / (1024 * 1024)},
	"hw_temperature_celsius":          {gpuMetricTemp, 1},
	"hw_power_watts":                  {gpuMetricPower, 1},
	"hw_status":                       {gpuMetricHealth, 1},
	"xpu_smi_gpu_utilization":         {gpuMetricUtil, 1},
	"xpu_smi_memory_used_bytes":       {gpuMetricMemUsed, 1.0 / (1024 * 1024)},
	"xpu_smi_memory_total_bytes":      {gpuMetricMemTotal, 1.0 / (1024 * 1024)},
	"xpu_smi_gpu_temperature_celsius": {gpuMetricTemp, 1},
	"xpu_smi_gpu_power_watts":         {gpuMetricPower, 1},
}

// gpuDeviceSample is one accelerator's normalized telemetry.
type gpuDeviceSample struct {
	util, memUsed, memFree, memTotal, temp, power, sm, tensor, xid float64
	hasUtil, hasMemUsed, hasMemFree, hasMemTotal                   bool
	hasTemp, hasPower, hasSM, hasTensor, hasXID                    bool
	// health collects vendor health problems (empty = healthy).
	health map[string]bool
}

func (d *gpuDeviceSample) addHealth(issue string) {
	if d.health == nil {
		d.health = map[string]bool{}
	}
	d.health[issue] = true
}

// noteHealth records a vendor health metric. AMD's gpu_health is a flag
// (1 healthy, 0 unhealthy, driven by ECC thresholds); Intel XPUM's
// hw_status carries the problem state in hw_state (ok/warning/critical,
// wedged, ...) with hw_type naming the component.
func (d *gpuDeviceSample) noteHealth(name string, labels map[string]string, v float64) {
	switch name {
	case "gpu_health":
		if v == 0 {
			d.addHealth("amd:ecc")
		}
	case "hw_status":
		state := strings.ToLower(labels["hw_state"])
		if state == "" || state == "ok" {
			return
		}
		kind := strings.ToLower(labels["hw_type"])
		if kind == "" {
			kind = "gpu"
		}
		d.addHealth("intel:" + kind + "=" + state)
	}
}

// gpuTelemetryAccumulator folds any number of vendor scrapes into one
// cluster snapshot, keyed by exporter pod + device label so GPUs on
// different nodes never merge.
type gpuTelemetryAccumulator struct {
	devices map[string]*gpuDeviceSample
}

// addText parses Prometheus text-format lines from one exporter pod.
// Unknown metric names and NaN/Inf samples are ignored.
func (a *gpuTelemetryAccumulator) addText(source, text string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		open := strings.IndexByte(line, '{')
		close := strings.LastIndexByte(line, '}')
		var name, labelText, valueText string
		if open >= 0 && close > open {
			name, labelText = line[:open], line[open+1:close]
			valueText = line[close+1:]
		} else {
			space := strings.LastIndexByte(line, ' ')
			if space < 0 {
				continue
			}
			name, valueText = line[:space], line[space+1:]
		}
		lname := strings.ToLower(name)
		alias, ok := gpuMetricAliases[lname]
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(valueText), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		v *= alias.scale
		labels := parseLabels(labelText)
		key := source + "/" + deviceKey(labels)
		if a.devices == nil {
			a.devices = map[string]*gpuDeviceSample{}
		}
		d := a.devices[key]
		if d == nil {
			d = &gpuDeviceSample{}
			a.devices[key] = d
		}
		switch alias.kind {
		case gpuMetricUtil:
			d.util, d.hasUtil = v, true
		case gpuMetricMemUsed:
			d.memUsed, d.hasMemUsed = v, true
		case gpuMetricMemFree:
			d.memFree, d.hasMemFree = v, true
		case gpuMetricMemTotal:
			d.memTotal, d.hasMemTotal = v, true
		case gpuMetricTemp:
			if !d.hasTemp || v > d.temp {
				d.temp, d.hasTemp = v, true
			}
		case gpuMetricPower:
			d.power, d.hasPower = v, true
		case gpuMetricSM:
			d.sm, d.hasSM = v, true
		case gpuMetricTensor:
			d.tensor, d.hasTensor = v, true
		case gpuMetricXID:
			if !d.hasXID || v > d.xid {
				d.xid, d.hasXID = v, true
			}
		case gpuMetricHealth:
			d.noteHealth(lname, labels, v)
		}
	}
}

// result averages utilization/SM/Tensor activity, sums memory and power and
// keeps the hottest temperature across every discovered device.
func (a *gpuTelemetryAccumulator) result() *GPUDeviceMetrics {
	if len(a.devices) == 0 {
		return nil
	}
	m := &GPUDeviceMetrics{Devices: len(a.devices)}
	var utilSum, smSum, tensorSum float64
	var utilN, smN, tensorN int
	for _, d := range a.devices {
		if d.hasUtil {
			utilSum += d.util
			utilN++
		}
		if d.hasSM {
			smSum += d.sm
			smN++
		}
		if d.hasTensor {
			tensorSum += d.tensor
			tensorN++
		}
		m.MemUsedMB += d.memUsed
		switch {
		case d.hasMemTotal:
			m.MemTotalMB += d.memTotal
		case d.hasMemUsed || d.hasMemFree:
			m.MemTotalMB += d.memUsed + d.memFree
		}
		if d.hasTemp && d.temp > m.TempC {
			m.TempC = d.temp
		}
		if d.hasXID && int(d.xid) > m.XIDErrorCode {
			m.XIDErrorCode = int(d.xid)
		}
		m.PowerW += d.power
	}
	if utilN > 0 {
		m.UtilPercent = round1(utilSum / float64(utilN))
	}
	if smN > 0 {
		m.SMActivePercent = round1(smSum / float64(smN))
	}
	if tensorN > 0 {
		m.TensorActivePercent = round1(tensorSum / float64(tensorN))
	}
	m.MemUsedMB = round1(m.MemUsedMB)
	m.MemTotalMB = round1(m.MemTotalMB)
	m.TempC = round1(m.TempC)
	m.PowerW = round1(m.PowerW)
	m.HealthIssue = healthIssueSummary(a.devices)
	return m
}

// healthIssueSummary merges active health problems across devices into one
// short, deterministic string (empty when every device is healthy).
func healthIssueSummary(devices map[string]*gpuDeviceSample) string {
	unique := map[string]bool{}
	for _, d := range devices {
		for issue := range d.health {
			issue = sanitizeHealthIssue(issue)
			if len(issue) > 48 {
				issue = issue[:48]
			}
			unique[issue] = true
		}
	}
	if len(unique) == 0 {
		return ""
	}
	issues := make([]string, 0, len(unique))
	for issue := range unique {
		issues = append(issues, issue)
	}
	sort.Strings(issues)
	out := strings.Join(issues, "; ")
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// sanitizeHealthIssue keeps exporter-supplied state labels safe for event
// labels: lowercase, short alphabet only.
func sanitizeHealthIssue(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9',
			r == ':', r == '=', r == '_', r == '-', r == '.':
			return r
		default:
			return '_'
		}
	}, strings.ToLower(s))
}

// parseLabels parses `a="b",c="d"` into a map, honoring quoted commas.
func parseLabels(s string) map[string]string {
	labels := map[string]string{}
	for len(s) > 0 {
		eq := strings.IndexByte(s, '=')
		if eq < 0 {
			break
		}
		key := strings.TrimSpace(strings.Trim(s[:eq], ","))
		s = s[eq+1:]
		if !strings.HasPrefix(s, "\"") {
			break
		}
		var val strings.Builder
		i := 1
		for ; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				val.WriteByte(s[i])
				continue
			}
			if s[i] == '"' {
				break
			}
			val.WriteByte(s[i])
		}
		labels[key] = val.String()
		if i+1 >= len(s) {
			break
		}
		s = s[i+1:]
	}
	return labels
}

// deviceKey picks the most specific device label a vendor exporter emits.
func deviceKey(labels map[string]string) string {
	for _, k := range []string{"gpu", "gpu_id", "hw_id", "hw.id", "pci_bdf", "pci.bdf", "device", "UUID"} {
		if v := labels[k]; v != "" {
			return v
		}
	}
	return "0"
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
