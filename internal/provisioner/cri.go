package provisioner

import (
	"fmt"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// criSocketPath resolves the kubeadm --cri-socket endpoint from the
// selected CRI app's declared socketPath field (the configured value
// wins over the declared default). Empty means kubeadm auto-detects.
func criSocketPath(cfg model.ClusterProvisionConfig, appsDir string) string {
	id := strings.ToLower(strings.TrimSpace(cfg.CRI))
	if id == "" {
		id = model.DefaultCRI
	}
	app, _, err := newCatalogManager(appsDir).GetCRIApp(id)
	if err != nil {
		return ""
	}
	for _, f := range app.Fields {
		if f.Key != "socketPath" {
			continue
		}
		if v := strings.TrimSpace(cfg.CRIFields["socketPath"]); v != "" {
			return v
		}
		return strings.TrimSpace(f.Default)
	}
	return ""
}

// criSocketFlag renders the kubeadm --cri-socket flag for the selected
// runtime (empty when the app declares no socketPath).
func criSocketFlag(cfg model.ClusterProvisionConfig, appsDir string) string {
	if sock := criSocketPath(cfg, appsDir); sock != "" {
		return " --cri-socket=" + shellQuote(sock)
	}
	return ""
}

// renderAppFields substitutes {{.Fields.<key>}} placeholders with
// the declared field defaults overlaid by the configured values
// (empty configured values keep the default).
func renderAppFields(script string, fields []apps.AppFieldSchema, configured map[string]string) string {
	values := make(map[string]string, len(fields))
	for _, f := range fields {
		values[f.Key] = f.Default
	}
	for k, v := range configured {
		if _, declared := values[k]; declared && strings.TrimSpace(v) != "" {
			values[k] = v
		}
	}
	for k, v := range values {
		script = strings.ReplaceAll(script, "{{.Fields."+k+"}}", v)
	}
	return script
}

// resolveCRI resolves the selected CRI catalog app (containerd is the
// default entry) to the install script to run on every node during
// preparation plus its systemd unit name.
func resolveCRI(cfg model.ClusterProvisionConfig, appsDir string) (script, runtimeService string, err error) {
	id := strings.ToLower(strings.TrimSpace(cfg.CRI))
	if id == "" {
		id = model.DefaultCRI
	}
	app, script, err := newCatalogManager(appsDir).GetCRIApp(id)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(script) == "" {
		return "", "", fmt.Errorf("CRI %q at %q has empty installScript", app.ID, app.ArchivePath)
	}
	script = renderAppFields(script, app.Fields, cfg.CRIFields)
	return script, id + ".service", nil
}
