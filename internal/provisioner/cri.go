package provisioner

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// criSocketFor returns the kubeadm --cri-socket endpoint for a CRI app
// id, or "" for the built-in containerd path (kubeadm auto-detects
// the default containerd socket).
func criSocketFor(criID string) string {
	switch strings.ToLower(strings.TrimSpace(criID)) {
	case "crio":
		return "unix:///var/run/crio/crio.sock"
	case "cri-dockerd":
		return "unix:///var/run/cri-dockerd.sock"
	default:
		return ""
	}
}

// criSocketFlag renders the kubeadm --cri-socket flag for non-default
// runtimes (empty for the built-in containerd path).
func criSocketFlag(cfg model.ClusterProvisionConfig) string {
	if sock := criSocketFor(cfg.CRI); sock != "" {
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

// resolveCRI resolves the selected CRI catalog app to the install
// script to run on every node during preparation plus the runtime
// systemd unit name guarding the install block. The built-in
// containerd path returns an empty script (the provisioner's own
// installer runs) and containerd.service.
func resolveCRI(cfg model.ClusterProvisionConfig, appsDir string) (script, runtimeService string, err error) {
	id := strings.ToLower(strings.TrimSpace(cfg.CRI))
	if id == "" {
		id = model.DefaultCRI
	}
	if id == model.DefaultCRI {
		return "", "containerd.service", nil
	}
	app, script, err := newCatalogManager(appsDir).GetCRIApp(id)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(script) == "" {
		return "", "", fmt.Errorf("CRI %q at %q has empty installScript (only %s uses the builtin installer)", app.ID, app.ArchivePath, model.DefaultCRI)
	}
	script = renderAppFields(script, app.Fields, cfg.CRIFields)
	service := id + ".service"
	slog.Info("using catalog container runtime", "cri", id, "app", app.ID, "service", service)
	return script, service, nil
}
