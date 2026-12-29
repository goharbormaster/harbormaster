package apps

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	"go.yaml.in/yaml/v2"
)

// PreviewObject is one resource an app would create.
type PreviewObject struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	// Owner references the first owner (kind/name) when the resource is
	// created by another one (Deployment -> ReplicaSet -> Pod), so the UI
	// can draw the same ownership graph as the Structure tab.
	OwnerKind string `json:"ownerKind,omitempty"`
	OwnerName string `json:"ownerName,omitempty"`
}

// PreviewApp renders an app's manifests with the given payload without
// installing anything - `helm template` for Helm apps, the same
// kustomize/manifest rendering the install uses otherwise - returning the
// resources it would create. Secret references and field values are
// resolved exactly like a real install, so the preview matches what would
// be applied.
func (m *Manager) PreviewApp(ctx context.Context, req InstallRequest, rec model.ClusterRecord) ([]PreviewObject, error) {
	target, ns, release, err := m.resolveInstallTarget(req)
	if err != nil {
		return nil, err
	}
	env := append(os.Environ(), "KUBECONFIG=")
	if target.Type != "helm" {
		return m.previewManifests(ctx, env, target, release, m.secretResolver)
	}

	fieldValues, err := resolveAppFieldValues(target, req.Fields)
	if err != nil {
		return nil, err
	}
	valuesYAML := req.ValuesYAML
	if strings.TrimSpace(valuesYAML) == "" {
		valuesYAML = target.DefaultValues
	}
	valuesYAML, err = renderSecretRefs(ctx, valuesYAML, m.secretResolver)
	if err != nil {
		return nil, fmt.Errorf("values: %w", err)
	}

	chartRef := target.ArchivePath
	repoURL := ""
	switch {
	case isOCIChartRef(target.HelmChart):
		// OCI charts are referenced in full; there is no --repo index.
		chartRef = target.HelmChart
	case target.HelmRepoURL != "":
		repoURL = m.resolvedHelmRepoURL(target)
		// With --repo, Helm wants the bare chart name (no repo/ prefix).
		chartRef = target.HelmChart
		if i := strings.LastIndex(chartRef, "/"); i >= 0 {
			chartRef = chartRef[i+1:]
		}
	}
	if chartRef == "" {
		return nil, fmt.Errorf("app %q has no installable chart", target.Name)
	}
	args := []string{"template", release, chartRef, "--namespace", ns}
	if repoURL != "" {
		args = append(args, "--repo", repoURL)
	}
	if (repoURL != "" || isOCIChartRef(chartRef)) && strings.TrimSpace(req.Version) != "" {
		args = append(args, "--version", req.Version)
	}
	valuesPath, err := renderValuesFile(valuesYAML, rec, fieldValues)
	if err != nil {
		return nil, err
	}
	defer os.Remove(valuesPath)
	args = append(args, "-f", valuesPath)

	out, err := runCmd(ctx, env, "helm", args...)
	if err != nil {
		return nil, fmt.Errorf("helm template: %w (%s)", err, strings.TrimSpace(out))
	}
	return parsePreviewObjects(out), nil
}

// previewManifests renders manifest/kustomize apps into a temp file (the
// same path the installer applies) and lists its resources.
func (m *Manager) previewManifests(ctx context.Context, env []string, target AppPackage, release string, resolve SecretResolver) ([]PreviewObject, error) {
	workDir := target.ArchivePath
	info, err := os.Stat(workDir)
	if err != nil {
		return nil, fmt.Errorf("app path %q not accessible: %w", workDir, err)
	}
	if !info.IsDir() {
		tmpDir, err := os.MkdirTemp("", "km-preview-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmpDir)
		if err := extractTgz(workDir, tmpDir); err != nil {
			return nil, err
		}
		workDir = tmpDir
	}
	renderedPath, cleanup, err := renderManifestsForApply(ctx, env, target, workDir, release, resolve)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	data, err := os.ReadFile(renderedPath)
	if err != nil {
		return nil, err
	}
	return parsePreviewObjects(string(data)), nil
}

// parsePreviewObjects extracts kind/name/namespace from a multi-document
// YAML stream (Helm templates may emit Notes or empty documents).
func parsePreviewObjects(manifests string) []PreviewObject {
	out := []PreviewObject{}
	for _, doc := range strings.Split(manifests, "\n---") {
		if strings.TrimSpace(doc) == "" {
			continue
		}
		var obj struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name            string `yaml:"name"`
				Namespace       string `yaml:"namespace"`
				OwnerReferences []struct {
					Kind string `yaml:"kind"`
					Name string `yaml:"name"`
				} `yaml:"ownerReferences"`
			} `yaml:"metadata"`
		}
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			continue
		}
		if obj.Kind == "" || obj.Metadata.Name == "" {
			continue
		}
		po := PreviewObject{Kind: obj.Kind, Name: obj.Metadata.Name, Namespace: obj.Metadata.Namespace}
		if len(obj.Metadata.OwnerReferences) > 0 {
			po.OwnerKind = obj.Metadata.OwnerReferences[0].Kind
			po.OwnerName = obj.Metadata.OwnerReferences[0].Name
		}
		out = append(out, po)
	}
	return out
}
