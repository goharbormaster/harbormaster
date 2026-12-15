package k8s

import (
	"bytes"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestIsInClusterPath(t *testing.T) {
	for _, p := range []string{"incluster", "incluster://", "  incluster  "} {
		if !IsInClusterPath(p) {
			t.Errorf("IsInClusterPath(%q) = false", p)
		}
	}
	for _, p := range []string{"", "/home/user/.kube/config", "incluster.yaml"} {
		if IsInClusterPath(p) {
			t.Errorf("IsInClusterPath(%q) = true, want false", p)
		}
	}
}

func TestConnectInClusterOutsidePodFailsCleanly(t *testing.T) {
	// Outside a pod there is no serviceaccount token / KUBERNETES_SERVICE_* env,
	// so this must error (not panic, not silently fall back to a file).
	_, err := ConnectFromKubeconfig(InClusterKubeconfigPath, model.ClusterRecord{}, 0)
	if err == nil {
		t.Fatal("incluster connect outside a pod should fail")
	}
	if !strings.Contains(err.Error(), "in-cluster") {
		t.Errorf("error should mention in-cluster: %v", err)
	}
}

func TestDeprecationWarningFilter(t *testing.T) {
	var buf bytes.Buffer
	f := deprecationWarningFilter{out: &buf}

	warning := []byte(`I1211 20:17:24.391256   29808 warnings.go:107] "Warning: v1 ComponentStatus is deprecated in v1.19+"` + "\n")
	if n, err := f.Write(warning); err != nil || n != len(warning) {
		t.Fatalf("Write(warning) = %d, %v; want %d, nil", n, err, len(warning))
	}
	if buf.Len() != 0 {
		t.Errorf("deprecation warning leaked through filter: %q", buf.String())
	}

	normal := []byte("I1211 20:17:24.391256   29808 something.go:1] some other client-go log line\n")
	if _, err := f.Write(normal); err != nil {
		t.Fatal(err)
	}
	if buf.String() != string(normal) {
		t.Errorf("normal line filtered out: %q", buf.String())
	}

	// A warnings.go line WITHOUT the deprecation phrasing passes.
	buf.Reset()
	other := []byte("I1211 20:17:24.391256   29808 warnings.go:99] some other warning\n")
	if _, err := f.Write(other); err != nil {
		t.Fatal(err)
	}
	if buf.String() != string(other) {
		t.Errorf("non-deprecation warnings.go line filtered out: %q", buf.String())
	}
}

func TestConnectMissingFileFails(t *testing.T) {
	_, err := ConnectFromKubeconfig("/nonexistent/kubeconfig", model.ClusterRecord{}, 0)
	if err == nil {
		t.Fatal("missing kubeconfig file should fail")
	}
}
