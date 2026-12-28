package k8s

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestPodSchedulingInsufficientGPU(t *testing.T) {
	pod := func(msg string) *corev1.Pod {
		return &corev1.Pod{Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{
			Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable", Message: msg,
		}}}}
	}
	if !podSchedulingInsufficientGPU(pod("0/3 nodes are available: 3 Insufficient nvidia.com/gpu.")) {
		t.Error("nvidia.com/gpu rejection must count as GPU demand")
	}
	if !podSchedulingInsufficientGPU(pod("0/2 nodes are available: 2 Insufficient gpu.intel.com/i915.")) {
		t.Error("i915 rejection must count as GPU demand")
	}
	if podSchedulingInsufficientGPU(pod("0/3 nodes are available: 3 Insufficient cpu.")) {
		t.Error("cpu rejection must not count as GPU demand")
	}
	if podSchedulingInsufficientGPU(&corev1.Pod{}) {
		t.Error("unscheduled pod without conditions must not count")
	}
}

func TestPodGPURequests(t *testing.T) {
	gpu := corev1.ResourceName("nvidia.com/gpu")
	onlyLimit := corev1.ResourceList{gpu: resource.MustParse("2")}
	request := corev1.ResourceList{
		gpu:                resource.MustParse("1"),
		corev1.ResourceCPU: resource.MustParse("500m"),
	}
	pod := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{
		{Resources: corev1.ResourceRequirements{Requests: request, Limits: onlyLimit}},
		{Resources: corev1.ResourceRequirements{Limits: onlyLimit}},
	}}}
	// Container 1 requests 1 (its limit is not double counted);
	// container 2 has a limit-only request of 2.
	if got := podGPURequests(pod); got != 3 {
		t.Errorf("podGPURequests = %d, want 3", got)
	}
	if got := podGPURequests(&corev1.Pod{}); got != 0 {
		t.Errorf("empty pod = %d, want 0", got)
	}
}
