package k8s

import "testing"

func TestExtractObjectStatus(t *testing.T) {
	cases := []struct {
		name string
		raw  map[string]any
		want string
	}{
		{
			name: "pod phase",
			raw:  map[string]any{"status": map[string]any{"phase": "Running"}},
			want: "Running",
		},
		{
			name: "deployment readiness",
			raw: map[string]any{"status": map[string]any{
				"replicas": 3, "readyReplicas": 2,
			}},
			want: "Ready: 2/3",
		},
		{
			name: "replicaset without readyReplicas",
			raw: map[string]any{"status": map[string]any{
				"replicas": 1, "fullyLabeledReplicas": 1, "observedGeneration": 1,
			}},
			want: "Ready: 0/1",
		},
		{
			name: "daemonset",
			raw: map[string]any{"status": map[string]any{
				"desiredNumberScheduled": 3, "numberReady": 3,
			}},
			want: "Ready: 3/3",
		},
		{
			name: "last condition",
			raw: map[string]any{"status": map[string]any{"conditions": []any{
				map[string]any{"type": "NamesAccepted", "status": "True"},
				map[string]any{"type": "Established", "status": "True"},
			}}},
			want: "Established=True",
		},
		{
			name: "load balancer pending",
			raw: map[string]any{
				"spec":   map[string]any{"type": "LoadBalancer"},
				"status": map[string]any{"loadBalancer": map[string]any{}},
			},
			want: "LB: pending",
		},
		{
			name: "cluster ip service has no badge",
			raw: map[string]any{
				"spec":   map[string]any{"type": "ClusterIP"},
				"status": map[string]any{"loadBalancer": map[string]any{}},
			},
			want: "",
		},
		{
			name: "job succeeded",
			raw:  map[string]any{"status": map[string]any{"succeeded": 1}},
			want: "Succeeded: 1",
		},
		{
			name: "unreadable status is dropped, not dumped",
			raw:  map[string]any{"status": map[string]any{"observedGeneration": 1}},
			want: "",
		},
		{
			name: "no status",
			raw:  map[string]any{},
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := extractObjectStatus(c.raw); got != c.want {
				t.Errorf("extractObjectStatus() = %q, want %q", got, c.want)
			}
		})
	}
}
