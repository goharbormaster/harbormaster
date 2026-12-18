package apps

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestBuiltinCatalogValidity guards the shipped catalog (apps/builtin,
// generated from scripts/apps.yaml by cmd/tools/makebuiltinapps):
// every builtin must be installable-shaped for its declared type.
func TestBuiltinCatalogValidity(t *testing.T) {
	root := filepath.Join("..", "..", "apps")
	m := NewManager(root)
	all, err := m.ListApps()
	if err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	builtinCount := 0
	for _, app := range all {
		if !app.BuiltIn {
			continue
		}
		builtinCount++
		seen[app.ID] = true
		if strings.TrimSpace(app.Name) == "" {
			t.Errorf("%s: empty name", app.ID)
		}
		if app.ArchivePath == "" {
			t.Errorf("%s: empty archive path", app.ID)
		}
		switch app.Type {
		case "helm":
			if app.HelmRepoURL == "" || app.HelmChart == "" {
				t.Errorf("%s: helm app needs helmRepoURL and helmChart (got repo=%q chart=%q)", app.ID, app.HelmRepoURL, app.HelmChart)
			}
		case "cni":
			if strings.TrimSpace(app.InstallScript) == "" {
				t.Errorf("%s: cni app needs a non-empty installScript", app.ID)
			}
		case "cri":
			// containerd is installed by the provisioner's builtin
			// path; every other CRI app carries its own installScript.
			if app.ID != "containerd" && strings.TrimSpace(app.InstallScript) == "" {
				t.Errorf("%s: cri app needs a non-empty installScript", app.ID)
			}
		case "csi":
			// Storage drivers install through the app manager at
			// provisioning time: either a Helm chart or a builtin
			// installScript (run server-side with KUBECONFIG set).
			if app.HelmRepoURL == "" && strings.TrimSpace(app.InstallScript) == "" {
				t.Errorf("%s: csi app needs a Helm chart or an installScript", app.ID)
			}
			if (app.HelmRepoURL == "") != (app.HelmChart == "") {
				t.Errorf("%s: csi helm app needs both helmRepoURL and helmChart (got repo=%q chart=%q)", app.ID, app.HelmRepoURL, app.HelmChart)
			}
		case "oidc":
			if len(app.Fields) == 0 {
				t.Errorf("%s: oidc provider app needs a non-empty fields list", app.ID)
			}
			hasIssuer := false
			for _, f := range app.Fields {
				if strings.TrimSpace(f.Key) == "" {
					t.Errorf("%s: oidc field with empty key", app.ID)
				}
				if f.Key == "issuerUrl" {
					hasIssuer = true
				}
			}
			if !hasIssuer {
				t.Errorf("%s: oidc provider app needs an issuerUrl field", app.ID)
			}
		case "lb", "manifest", "kustomize":
			// Managed by provisioning / applied as manifests; no extra fields required.
		default:
			t.Errorf("%s: unknown type %q", app.ID, app.Type)
		}
		// Declared fields (any type): keys unique/non-empty, types
		// from the known set, select fields carry options.
		fieldKeys := map[string]bool{}
		for _, f := range app.Fields {
			if strings.TrimSpace(f.Key) == "" || fieldKeys[f.Key] {
				t.Errorf("%s: field with empty/duplicate key %q", app.ID, f.Key)
			}
			fieldKeys[f.Key] = true
			switch f.Type {
			case "", "text", "password", "number", "select":
			default:
				t.Errorf("%s: field %q unknown type %q", app.ID, f.Key, f.Type)
			}
			if f.Type == "select" && len(f.Options) == 0 {
				t.Errorf("%s: select field %q needs options", app.ID, f.Key)
			}
		}
	}
	if builtinCount < 20 {
		t.Fatalf("expected at least 20 builtin apps, got %d", builtinCount)
	}
	// Regression: loki was added to apps/builtin by hand without a catalog
	// entry in scripts/apps.yaml; the generator -check guards this now.
	if !seen["loki"] {
		t.Error("loki missing from builtin catalog")
	}

	// requires/suggests must reference real catalog apps.
	byID := map[string]AppPackage{}
	for _, app := range all {
		if app.BuiltIn {
			byID[app.ID] = app
		}
	}
	for _, app := range all {
		if !app.BuiltIn {
			continue
		}
		for _, entry := range app.Requires {
			for _, dep := range parseRequirementEntry(entry) {
				if !seen[dep] {
					t.Errorf("%s: requires unknown app %q (entry %q)", app.ID, dep, entry)
				}
			}
		}
		for _, dep := range app.Suggests {
			if !seen[dep] {
				t.Errorf("%s: suggests unknown app %q", app.ID, dep)
			}
		}
	}
	if got := byID["argocd"].Requires; len(got) != 1 || got[0] != "ingress-nginx|traefik" {
		t.Errorf("argocd requires = %v, want [ingress-nginx|traefik]", got)
	}
	if got := byID["kibana"].Requires; len(got) != 2 || got[0] != "elasticsearch" || got[1] != "ingress-nginx|traefik" {
		t.Errorf("kibana requires = %v, want elasticsearch + ingress-nginx|traefik", got)
	}
	for _, id := range []string{"metrics-server", "traefik", "sealed-secrets", "descheduler"} {
		if !seen[id] {
			t.Errorf("wave-1 app %q missing from catalog", id)
		}
	}
}
