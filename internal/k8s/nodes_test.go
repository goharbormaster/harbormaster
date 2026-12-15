package k8s

import "testing"

func TestGenerateNodeNames(t *testing.T) {
	tests := []struct {
		name   string
		count  int
		domain string
		want   []string
	}{
		{"with domain", 2, "k8s.local", []string{"demo-worker-01.k8s.local", "demo-worker-02.k8s.local"}},
		{"empty domain", 1, "", []string{"demo-worker-01"}},
		{"blank domain", 1, "  ", []string{"demo-worker-01"}},
		{"trailing dot domain", 1, "k8s.local.", []string{"demo-worker-01.k8s.local"}},
		{"zero count", 0, "k8s.local", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GenerateNodeNames("demo", "worker", tt.domain, tt.count)
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("got[%d]=%q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}
