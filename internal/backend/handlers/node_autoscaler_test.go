package handlers

import (
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestDecideNodeScale(t *testing.T) {
	now := time.Now()
	base := model.NodeAutoscalerConfig{Enabled: true, MinWorkers: 1, MaxWorkers: 5}

	cases := []struct {
		name   string
		mutate func(in *scaleInputs)
		action string
		reason string
	}{
		{
			name:   "disabled does nothing",
			mutate: func(in *scaleInputs) { in.cfg.Enabled = false; in.workers = 0 },
			action: "", reason: "disabled",
		},
		{
			name: "below floor scales up even without demand",
			mutate: func(in *scaleInputs) {
				in.cfg.MinWorkers = 3
				in.workers = 1
			},
			action: "up", reason: "below-min-workers",
		},
		{
			name: "cooldown blocks floor scale-up",
			mutate: func(in *scaleInputs) {
				in.cfg.MinWorkers = 3
				in.workers = 1
				in.lastAction = now.Add(-time.Minute) // default cooldown 5m
			},
			action: "", reason: "cooldown",
		},
		{
			name:   "unschedulable pods scale up",
			mutate: func(in *scaleInputs) { in.sig.PendingDemand = 2 },
			action: "up", reason: "unschedulable-pods",
		},
		{
			name:   "node pressure scales up",
			mutate: func(in *scaleInputs) { in.sig.PressureNodes = 1 },
			action: "up", reason: "node-pressure",
		},
		{
			name: "sustained high CPU scales up without pending pods",
			mutate: func(in *scaleInputs) {
				in.avgCPU, in.avgMem, in.utilSamples = 92, 40, 5
			},
			action: "up", reason: "sustained-utilization",
		},
		{
			name: "sustained high memory scales up",
			mutate: func(in *scaleInputs) {
				in.avgCPU, in.avgMem, in.utilSamples = 40, 95, 4
			},
			action: "up", reason: "sustained-utilization",
		},
		{
			name: "one spike does not scale up",
			mutate: func(in *scaleInputs) {
				in.avgCPU, in.avgMem, in.utilSamples = 99, 99, 2
			},
			action: "", reason: "no-demand",
		},
		{
			name:   "pod capacity fill scales up",
			mutate: func(in *scaleInputs) { in.sig.PodCapacityPercent = 88 },
			action: "up", reason: "pod-capacity",
		},
		{
			name: "at max workers pending pods do not scale up",
			mutate: func(in *scaleInputs) {
				in.workers = 5
				in.sig.PendingDemand = 3
			},
			action: "", reason: "no-demand",
		},
		{
			name: "idle cluster scales down above the floor",
			mutate: func(in *scaleInputs) {
				in.cfg.ScaleDownEnabled = true
				in.workers = 3
				in.avgCPU, in.avgMem, in.utilSamples = 10, 15, 6
				in.sig.PodCapacityPercent = 12
			},
			action: "down", reason: "idle",
		},
		{
			name: "scale-down blocked at the floor",
			mutate: func(in *scaleInputs) {
				in.cfg.ScaleDownEnabled = true
				in.workers = 1 // == MinWorkers
				in.avgCPU, in.avgMem, in.utilSamples = 5, 5, 6
			},
			action: "", reason: "no-demand",
		},
		{
			name: "scale-down blocked by high utilization",
			mutate: func(in *scaleInputs) {
				in.cfg.ScaleDownEnabled = true
				in.workers = 3
				in.avgCPU, in.avgMem, in.utilSamples = 55, 10, 6
			},
			action: "", reason: "no-demand",
		},
		{
			name: "scale-down disabled by default",
			mutate: func(in *scaleInputs) {
				in.workers = 3
				in.avgCPU, in.avgMem, in.utilSamples = 5, 5, 6
			},
			action: "", reason: "no-demand",
		},
		{
			name: "custom scale-up threshold is honored",
			mutate: func(in *scaleInputs) {
				in.cfg.ScaleUpUtilizationPercent = 60
				in.avgCPU, in.avgMem, in.utilSamples = 70, 10, 3
			},
			action: "up", reason: "sustained-utilization",
		},
	}

	for _, tc := range cases {
		in := scaleInputs{
			cfg:     base,
			workers: 2,
			sig:     k8s.ScaleSignals{},
			now:     now,
		}
		tc.mutate(&in)
		got := decideNodeScale(in)
		if got.action != tc.action || got.reason != tc.reason {
			t.Errorf("%s: decideNodeScale = {%q %q}, want {%q %q}", tc.name, got.action, got.reason, tc.action, tc.reason)
		}
	}
}

func TestCountVMWorkersExcludesBareMetal(t *testing.T) {
	rec := model.ClusterRecord{Nodes: []model.Node{
		{Name: "cp", Role: model.NodeRoleControlPlane},
		{Name: "vm-1", Role: model.NodeRoleWorker},
		{Name: "vm-2", Role: model.NodeRoleWorker, Origin: model.NodeOriginVM},
		{Name: "bm-1", Role: model.NodeRoleWorker, Origin: model.NodeOriginBareMetal, HostID: "h1"},
		{Name: "lb", Role: model.NodeRoleLB},
	}}
	if got := countVMWorkers(rec); got != 2 {
		t.Errorf("countVMWorkers = %d, want 2 (bare-metal workers are not scalable)", got)
	}
	// Sanity: total worker count still sees all workers.
	if got := countRole(rec, model.NodeRoleWorker); got != 3 {
		t.Errorf("countRole(worker) = %d, want 3", got)
	}
}

func TestRecordUtilSampleWindow(t *testing.T) {
	s := &Server{
		scaleLastAt:  make(map[string]time.Time),
		scaleSamples: make(map[string][]scaleSample),
	}
	now := time.Now()
	// Old sample outside the window is pruned.
	s.scaleSamples["c1"] = []scaleSample{{at: now.Add(-time.Hour), cpu: 99, mem: 99}}
	avgCPU, avgMem, n := s.recordUtilSample("c1", 30, 60, now)
	if n != 1 || avgCPU != 30 || avgMem != 60 {
		t.Errorf("recordUtilSample = avg(%v,%v) n=%d, want avg(30,60) n=1", avgCPU, avgMem, n)
	}
	avgCPU, _, n = s.recordUtilSample("c1", 90, 60, now.Add(time.Minute))
	if n != 2 || avgCPU != 60 {
		t.Errorf("second sample: avgCPU=%v n=%d, want 60/2", avgCPU, n)
	}
}
