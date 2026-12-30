package apps

import (
	"context"
	"fmt"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// BundleInstallStep is one app of a bundle install with the form the
// operator filled in the wizard.
type BundleInstallStep struct {
	AppID          string            `json:"appId"`
	Namespace      string            `json:"namespace,omitempty"`
	Release        string            `json:"release,omitempty"`
	Version        string            `json:"version,omitempty"`
	ValuesYAML     string            `json:"valuesYaml,omitempty"`
	Force          bool              `json:"force,omitempty"`
	Fields         map[string]string `json:"fields,omitempty"`
	RequiresChoice map[string]string `json:"requiresChoice,omitempty"`
}

// bundleReadyPoll is how often a freshly installed release's workloads are
// re-checked, and bundleReadyTimeout how long one may take.
const (
	bundleReadyPoll    = 5 * time.Second
	bundleReadyTimeout = 10 * time.Minute
)

// InstallBundleStream installs a bundle's apps in order, waiting for each
// release's workloads to become ready before the next app starts (an app
// that needs the ingress admission webhook must not run before it exists).
// Progress is reported per finished app.
func (m *Manager) InstallBundleStream(
	ctx context.Context,
	kubeconfigPath string,
	steps []BundleInstallStep,
	rec model.ClusterRecord,
	logFn func(string),
	progress func(done, total int),
) error {
	client, err := k8s.ConnectFromKubeconfig(kubeconfigPath, rec, helmInspectTimeout)
	if err != nil {
		return fmt.Errorf("connect to cluster: %w", err)
	}
	for i, step := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		appID := step.AppID
		logFn(fmt.Sprintf("Bundle step %d/%d: installing %s...", i+1, len(steps), appID))
		req := InstallRequest{
			AppID:          appID,
			Cluster:        rec.Name,
			Namespace:      step.Namespace,
			Release:        step.Release,
			ValuesYAML:     step.ValuesYAML,
			Version:        step.Version,
			Force:          step.Force,
			Fields:         step.Fields,
			RequiresChoice: step.RequiresChoice,
		}
		if err := m.InstallAppStream(ctx, kubeconfigPath, req, rec, logFn); err != nil {
			return fmt.Errorf("%s: %w", appID, err)
		}
		release := step.Release
		if release == "" {
			release = appID
		}
		ns := step.Namespace
		if ns == "" {
			ns = "default"
		}
		// Readiness is derived from a Helm release's workloads; manifest and
		// kustomize apps are applied directly (kubectl waits for the objects).
		if pkg, err := m.findAppByID(appID); err == nil && pkg.Type == "helm" {
			if err := m.waitReleaseReady(ctx, client, ns, release, logFn); err != nil {
				return fmt.Errorf("%s: %w", appID, err)
			}
		}
		if progress != nil {
			progress(i+1, len(steps))
		}
	}
	return nil
}

// waitReleaseReady polls a release's workloads until every controller has
// its desired replicas ready (releases without workloads count as ready).
func (m *Manager) waitReleaseReady(
	ctx context.Context,
	client *k8s.Client,
	namespace, release string,
	logFn func(string),
) error {
	deadline := time.Now().Add(bundleReadyTimeout)
	waiting := false
	for {
		acc := fetchNSAccess(ctx, client, namespace)
		if !workloadNotReady(acc.workloads, release) {
			if waiting {
				logFn(fmt.Sprintf("%s is ready.", release))
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("release %q did not become ready in time", release)
		}
		if !waiting {
			logFn(fmt.Sprintf("Waiting for %s workloads to become ready...", release))
			waiting = true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(bundleReadyPoll):
		}
	}
}
