package model

import "testing"

func TestParseKubernetesVersion(t *testing.T) {
	cases := []struct {
		in            string
		maj, min, pat int
		ok            bool
	}{
		{"v1.35", 1, 35, 0, true},
		{"1.35.2", 1, 35, 2, true},
		{"v1.36.0", 1, 36, 0, true},
		{"v2.0", 2, 0, 0, true},
		{"banana", 0, 0, 0, false},
		{"", 0, 0, 0, false},
		{"v1.x.2", 0, 0, 0, false},
		{"1", 0, 0, 0, false},
	}
	for _, c := range cases {
		maj, min, pat, ok := ParseKubernetesVersion(c.in)
		if maj != c.maj || min != c.min || pat != c.pat || ok != c.ok {
			t.Errorf("ParseKubernetesVersion(%q) = (%d,%d,%d,%v), want (%d,%d,%d,%v)",
				c.in, maj, min, pat, ok, c.maj, c.min, c.pat, c.ok)
		}
	}
}

func TestCompareKubernetesVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.35.2", "v1.35", 1},
		{"v1.35", "v1.35.0", 0},
		{"v1.36", "v1.35.9", 1},
		{"v1.35.1", "v1.35.2", -1},
		{"1.9.0", "1.10.0", -1},
	}
	for _, c := range cases {
		if got := CompareKubernetesVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareKubernetesVersions(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
