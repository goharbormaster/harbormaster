package k8s

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"
)

func init() {
	// client-go's discovery client logs a deprecation warning for
	// every deprecated kind still listed in the apiserver's
	// discovery document (ComponentStatus, v1 Endpoints, ...) on
	// every ServerResources fetch — i.e. on every cluster
	// inspection poll — whether or not we call those APIs. Drop
	// just those lines from klog output; everything else passes.
	// LogToStderr(false) is required: with klog's default
	// logtostderr=true, records bypass the SetOutput writers and
	// go straight to os.Stderr, so the filter would never see them.
	klog.LogToStderr(false)
	klog.SetOutput(deprecationWarningFilter{out: os.Stderr})
}

// deprecationWarningFilter drops client-go discovery deprecation
// warning records (warnings.go: "... is deprecated in v1...").
type deprecationWarningFilter struct {
	out io.Writer
}

func (f deprecationWarningFilter) Write(p []byte) (int, error) {
	s := string(p)
	if strings.Contains(s, "warnings.go") && strings.Contains(s, "is deprecated in v1") {
		return len(p), nil
	}
	return f.out.Write(p)
}

const (
	defaultClientQPS   = 50
	defaultClientBurst = 100
)

// Connect initializes a k8s.Client from a rest.Config with both typed and dynamic clients.
func Connect(config *rest.Config, rec model.ClusterRecord) (*Client, error) {
	if config == nil {
		return nil, fmt.Errorf("rest.Config must not be nil")
	}

	if config.QPS == 0 {
		config.QPS = defaultClientQPS
	}
	if config.Burst == 0 {
		config.Burst = defaultClientBurst
	}

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("create kubernetes clientset: %w", err)
	}

	dynClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("create dynamic client: %w", err)
	}

	return &Client{
		ClusterClient: clientset,
		DynamicClient: dynClient,
		RestConfig:    config,
		ClusterRecord: rec,
		Context:       context.Background(),
	}, nil
}

// InClusterKubeconfigPath is the special kubeconfig value that selects
// in-cluster configuration (ServiceAccount token + API server from the
// environment) instead of a file. Used when HarborMaster itself runs as a
// pod managing the cluster it lives in (see deploy/helm).
const InClusterKubeconfigPath = "incluster"

// IsInClusterPath reports whether path selects in-cluster config.
func IsInClusterPath(path string) bool {
	p := strings.TrimSpace(path)
	return p == InClusterKubeconfigPath || p == InClusterKubeconfigPath+"://"
}

// ConnectFromKubeconfig loads a kubeconfig file and returns a configured k8s.Client.
func ConnectFromKubeconfig(kubeconfigPath string, rec model.ClusterRecord, timeout time.Duration) (*Client, error) {
	path := strings.TrimSpace(kubeconfigPath)
	if path == "" {
		return nil, fmt.Errorf("kubeconfig path is required")
	}

	var (
		restCfg *rest.Config
		err     error
	)
	if IsInClusterPath(path) {
		restCfg, err = rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("in-cluster config (is HarborMaster running inside a pod?): %w", err)
		}
	} else {
		restCfg, err = clientcmd.BuildConfigFromFlags("", path)
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig %q: %w", path, err)
		}
	}
	if timeout > 0 {
		restCfg.Timeout = timeout
	}
	return Connect(restCfg, rec)
}

// ConnectFromBytes builds a k8s.Client directly from raw kubeconfig YAML bytes.
func ConnectFromBytes(kubeconfigBytes []byte, rec model.ClusterRecord, timeout time.Duration) (*Client, error) {
	restCfg, err := clientcmd.RESTConfigFromKubeConfig(kubeconfigBytes)
	if err != nil {
		return nil, fmt.Errorf("parse kubeconfig bytes: %w", err)
	}
	if timeout > 0 {
		restCfg.Timeout = timeout
	}
	return Connect(restCfg, rec)
}
