package apps

import "testing"

func TestTailBuffer(t *testing.T) {
	tests := []struct {
		name   string
		limit  int
		writes []string
		want   string
	}{
		{"under limit", 16, []string{"hello", " ", "world"}, "hello world"},
		{"exact limit", 5, []string{"ab", "cde"}, "abcde"},
		{"overflow chunked", 8, []string{"abcd", "efgh", "ij"}, "cdefghij"},
		{"single write over limit", 5, []string{"abcdefgh"}, "defgh"},
		{"wrap repeatedly", 4, []string{"a", "b", "c", "d", "e", "f"}, "cdef"},
		{"zero limit discards", 0, []string{"abc"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTailBuffer(tt.limit)
			for _, w := range tt.writes {
				n, err := b.Write([]byte(w))
				if err != nil || n != len(w) {
					t.Fatalf("Write(%q) = (%d, %v), want (%d, nil)", w, n, err, len(w))
				}
			}
			if got := b.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

// Retained content must be exactly the last limit bytes of the stream
// for any chunking (exercises ring growth + wrap).
func TestTailBufferMatchesReferenceTail(t *testing.T) {
	const total = 20000
	stream := make([]byte, total)
	for i := range stream {
		stream[i] = byte((i * 31) % 256)
	}
	for _, limit := range []int{1, 7, 16, 100, 4096} {
		for _, chunk := range []int{1, 3, 64, 1000} {
			b := newTailBuffer(limit)
			for off := 0; off < total; off += chunk {
				end := min(total, off+chunk)
				if _, err := b.Write(stream[off:end]); err != nil {
					t.Fatal(err)
				}
			}
			if got, want := b.String(), string(stream[total-limit:]); got != want {
				t.Errorf("limit=%d chunk=%d: String() mismatch (len got %d want %d)", limit, chunk, len(got), len(want))
			}
		}
	}
}

func TestIsOCIChartRef(t *testing.T) {
	for ref, want := range map[string]bool{
		"oci://ghcr.io/kai-scheduler/kai-scheduler/kai-scheduler": true,
		"oci://registry.k8s.io/kueue/charts/kueue":                true,
		"  oci://example.com/chart  ":                             true,
		"nvidia-gpu/gpu-operator":                                 false,
		"https://helm.ngc.nvidia.com/nvidia":                      false,
		"":                                                        false,
	} {
		if got := isOCIChartRef(ref); got != want {
			t.Errorf("isOCIChartRef(%q) = %v, want %v", ref, got, want)
		}
	}
}
