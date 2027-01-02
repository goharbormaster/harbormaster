package apps

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func writeTestApp(t *testing.T, root, dir, yaml string) {
	t.Helper()
	appDir := filepath.Join(root, dir)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "app.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "README.md"), []byte("# readme"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appIDs(apps []AppPackage) []string {
	ids := make([]string, len(apps))
	for i, a := range apps {
		ids[i] = a.ID
	}
	return ids
}

func TestListAppsCacheAndInvalidation(t *testing.T) {
	root := t.TempDir()
	writeTestApp(t, filepath.Join(root, "builtin"), "app1", "name: App One\ntype: manifest\ndefaultNamespace: default-ns\n")

	m := NewManager(root)
	apps, err := m.ListApps()
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0].ID != "app1" {
		t.Fatalf("initial catalog = %v", appIDs(apps))
	}

	// A manually-added app is hidden by the fresh cache (TTL 5s).
	writeTestApp(t, root, "app2", "name: App Two\ntype: manifest\n")
	apps, _ = m.ListApps()
	if len(apps) != 1 {
		t.Fatalf("cached catalog should still have 1 app, got %v", appIDs(apps))
	}

	// Uploads invalidate immediately.
	if _, err := m.SaveUploadedYamlApp("app3", []byte("name: App Three\ntype: manifest\n"), nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	apps, _ = m.ListApps()
	ids := appIDs(apps)
	if !strings.Contains(strings.Join(ids, ","), "app3") {
		t.Errorf("app3 missing after upload invalidation: %v", ids)
	}
}

func TestResolveInstallTargetValidation(t *testing.T) {
	root := t.TempDir()
	writeTestApp(t, filepath.Join(root, "builtin"), "app1", "name: App One\ntype: manifest\ndefaultNamespace: default-ns\n")
	writeTestApp(t, filepath.Join(root, "builtin"), "flannel", "name: Flannel\ntype: cni\ninstallScript: echo hi\n")
	writeTestApp(t, filepath.Join(root, "builtin"), "kube-vip", "name: Kube VIP\ntype: lb\n")
	writeTestApp(t, filepath.Join(root, "builtin"), "dex", "name: Dex\ntype: oidc\nfields:\n  - key: issuerUrl\n    label: Issuer URL\n    type: text\n")
	m := NewManager(root)

	// Defaults from the app manifest are used and valid.
	_, ns, release, err := m.resolveInstallTarget(InstallRequest{AppID: "app1"})
	if err != nil {
		t.Fatal(err)
	}
	if ns != "default-ns" || release != "app1" {
		t.Errorf("resolved ns/release = %q/%q", ns, release)
	}

	for _, req := range []InstallRequest{
		{AppID: "app1", Namespace: "Bad_NS"},
		{AppID: "app1", Namespace: "-bad"},
		{AppID: "app1", Release: "Bad_Release"},
		{AppID: "app1", Release: strings.Repeat("a", 54)},
		{AppID: "flannel"},  // cni blocked on the shared path
		{AppID: "kube-vip"}, // lb blocked on the shared path
		{AppID: "dex"},      // oidc provider definitions are never installed
	} {
		if _, _, _, err := m.resolveInstallTarget(req); err == nil {
			t.Errorf("req %+v should be rejected", req)
		}
	}
}

func TestExtractTgzZipSlipAndContents(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "pkg.tgz")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	files := map[string]string{
		"pkg/file.txt":      "hello",
		"../evil.txt":       "evil",
		"pkg/sub/inner.txt": "inner",
		"pkg/Chart.yaml":    "name: x\n",
	}
	// Deterministic-enough order not required; write all entries.
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	dest := filepath.Join(t.TempDir(), "out")
	if err := extractTgz(archivePath, dest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "pkg", "file.txt"))
	if err != nil || string(data) != "hello" {
		t.Errorf("extracted file.txt = %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); !os.IsNotExist(err) {
		t.Error("zip-slip file escaped the destination directory")
	}
	// Metadata files (Chart.yaml is kept; app.yaml/README/icon are skipped
	// by design at install-extraction time) — inner nested file present.
	if _, err := os.Stat(filepath.Join(dest, "pkg", "sub", "inner.txt")); err != nil {
		t.Errorf("nested file missing: %v", err)
	}
}

func TestHelmIsolatedEnv(t *testing.T) {
	env := []string{"PATH=/bin", "HELM_CONFIG_HOME=/old/config", "HELM_CACHE_HOME=/old/cache", "KUBECONFIG=/kc"}
	iso, cleanup, err := helmIsolatedEnv(env)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	joined := strings.Join(iso, "\n")
	if strings.Contains(joined, "/old/config") || strings.Contains(joined, "/old/cache") {
		t.Errorf("old helm homes leaked: %v", iso)
	}
	if !strings.Contains(joined, "HELM_CONFIG_HOME=") || !strings.Contains(joined, "KUBECONFIG=/kc") || !strings.Contains(joined, "PATH=/bin") {
		t.Errorf("isolated env incomplete: %v", iso)
	}
	for _, kv := range iso {
		if strings.HasPrefix(kv, "HELM_CONFIG_HOME=") {
			dir := strings.TrimPrefix(kv, "HELM_CONFIG_HOME=")
			if _, err := os.Stat(filepath.Dir(dir)); err != nil {
				t.Errorf("helm config parent should exist before cleanup: %v", err)
			}
			cleanup()
			if _, err := os.Stat(filepath.Dir(dir)); !os.IsNotExist(err) {
				t.Error("cleanup should remove temp helm home")
			}
			return
		}
	}
	t.Fatal("HELM_CONFIG_HOME not set")
}

func TestResolvedHelmRepoURLAndMirror(t *testing.T) {
	m := NewManager(t.TempDir())
	target := AppPackage{ID: "argocd", HelmRepoName: "argo", HelmRepoURL: "https://argoproj.github.io/argo-helm"}
	if got := m.resolvedHelmRepoURL(target); got != target.HelmRepoURL {
		t.Fatalf("no override: got %q", got)
	}
	m.SetRepositories(map[string]string{"argo": "https://harbor.local/argo-helm"}, "harbor.local/proxy")
	if got := m.resolvedHelmRepoURL(target); got != "https://harbor.local/argo-helm" {
		t.Errorf("override not applied: %q", got)
	}
	other := AppPackage{ID: "grafana", HelmRepoName: "grafana", HelmRepoURL: "https://grafana.github.io/helm-charts"}
	if got := m.resolvedHelmRepoURL(other); got != other.HelmRepoURL {
		t.Errorf("non-overridden repo changed: %q", got)
	}
	if _, mirror := m.repositorySettings(); mirror != "harbor.local/proxy" {
		t.Errorf("mirror = %q", mirror)
	}
	// Mirror is injected as a --set global.imageRegistry arg.
	args, cleanup, err := buildHelmUpgradeArgs("rel", "argo/argo-cd", "argocd", "", "", model.ClusterRecord{}, "harbor.local/proxy", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	found := false
	for i, a := range args {
		if a == "--set" && i+1 < len(args) && args[i+1] == "global.imageRegistry=harbor.local/proxy" {
			found = true
		}
	}
	if !found {
		t.Errorf("mirror --set arg missing from %v", args)
	}
	// A pinned chart version is passed through; "" (latest) is omitted.
	if args, cleanup, err := buildHelmUpgradeArgs("rel", "argo/argo-cd", "argocd", "", "7.10.0", model.ClusterRecord{}, "", nil); err != nil {
		t.Fatal(err)
	} else {
		cleanup()
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--version 7.10.0") {
			t.Errorf("pinned version missing from %v", args)
		}
	}
	if args, cleanup, err := buildHelmUpgradeArgs("rel", "argo/argo-cd", "argocd", "", "", model.ClusterRecord{}, "", nil); err != nil {
		t.Fatal(err)
	} else {
		cleanup()
		if strings.Contains(strings.Join(args, " "), "--version") {
			t.Errorf("empty version must not add --version: %v", args)
		}
	}
}

func TestResolveAppFieldValues(t *testing.T) {
	app := AppPackage{
		ID: "demo",
		appManifestMeta: appManifestMeta{Fields: []AppFieldSchema{
			{Key: "password", Label: "Password", Type: "password", Default: "admin"},
			{Key: "replicas", Label: "Replicas", Type: "number", Default: "2", Required: true},
			{Key: "mode", Label: "Mode", Type: "select", Options: []string{"a", "b"}},
		}},
	}

	// Defaults apply; provided values override (even empty).
	got, err := resolveAppFieldValues(app, map[string]string{"password": "s3cret", "mode": "b", "ignored": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got["password"] != "s3cret" || got["replicas"] != "2" || got["mode"] != "b" {
		t.Errorf("merged = %v", got)
	}
	if _, ok := got["ignored"]; ok {
		t.Errorf("undeclared key leaked into merged values: %v", got)
	}

	// Required cleared explicitly -> error.
	if _, err := resolveAppFieldValues(app, map[string]string{"replicas": ""}); err == nil {
		t.Error("cleared required field must fail")
	}
	// Select outside options -> error.
	if _, err := resolveAppFieldValues(app, map[string]string{"mode": "zzz"}); err == nil {
		t.Error("out-of-options select value must fail")
	}
	// Non-numeric number field -> error.
	if _, err := resolveAppFieldValues(app, map[string]string{"replicas": "many"}); err == nil {
		t.Error("non-numeric number field must fail")
	}
}

func TestRenderValuesFileFieldsAndQuote(t *testing.T) {
	rec := model.ClusterRecord{Name: "demo", Domain: "k8s.local"}
	values := "host: app.{{ .Domain }}\npassword: {{ .Fields.password | quote }}\nreplicas: {{ .Fields.replicas }}\n"
	path, err := renderValuesFile(values, rec, map[string]string{
		"password": `p"a:ss#word`,
		"replicas": "3",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "host: app.k8s.local\npassword: \"p\\\"a:ss#word\"\nreplicas: 3\n"
	if string(data) != want {
		t.Errorf("rendered = %q, want %q", string(data), want)
	}

	// Missing declared key is a loud template error (missingkey=error).
	if _, err := renderValuesFile("x: {{ .Fields.nope }}\n", rec, map[string]string{}); err == nil {
		t.Error("missing field key must fail rendering")
	}
}

func TestParseRequirementEntryAlternatives(t *testing.T) {
	tests := map[string][]string{
		"ingress-nginx":           {"ingress-nginx"},
		"ingress-nginx|traefik":   {"ingress-nginx", "traefik"},
		"ingress-nginx | traefik": {"ingress-nginx", "traefik"},
		"":                        {},
		"|":                       {},
	}
	for in, want := range tests {
		got := parseRequirementEntry(in)
		if len(got) != len(want) {
			t.Fatalf("parseRequirementEntry(%q) = %v, want %v", in, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("parseRequirementEntry(%q)[%d] = %q, want %q", in, i, got[i], want[i])
			}
		}
	}
}

func TestAlternativeIndex(t *testing.T) {
	alts := []string{"longhorn", "openebs", "local-path-provisioner"}
	if got := alternativeIndex(alts, "openebs"); got != 1 {
		t.Errorf("alternativeIndex(openebs) = %d, want 1", got)
	}
	if got := alternativeIndex(alts, ""); got != 0 {
		t.Errorf("empty choice = %d, want first alternative 0", got)
	}
	if got := alternativeIndex(alts, "not-in-catalog"); got != 0 {
		t.Errorf("unknown choice = %d, want fallback 0", got)
	}
}

func TestRequirementSatisfiedByAlternatives(t *testing.T) {
	ingress := AppPackage{ID: "ingress-nginx", HelmChart: "ingress-nginx/ingress-nginx"}
	traefik := AppPackage{ID: "traefik", HelmChart: "traefik/traefik"}
	alts := []AppPackage{ingress, traefik}

	// Either alternative satisfies (chart prefix match).
	if !requirementSatisfiedBy([]InstalledHelmRelease{{Name: "traefik", Chart: "traefik-27.0.0"}}, alts) {
		t.Error("traefik release should satisfy ingress-nginx|traefik")
	}
	if !requirementSatisfiedBy([]InstalledHelmRelease{{Name: "ingress-nginx", Chart: "ingress-nginx-4.10.0"}}, alts) {
		t.Error("ingress-nginx release should satisfy")
	}
	// Release name match with unrelated chart label.
	if !requirementSatisfiedBy([]InstalledHelmRelease{{Name: "ingress-nginx", Chart: "custom-1.0"}}, alts) {
		t.Error("release-name match should satisfy")
	}
	// Unrelated release does not satisfy; empty list does not satisfy.
	if requirementSatisfiedBy([]InstalledHelmRelease{{Name: "grafana", Chart: "grafana-7.0.0"}}, alts) {
		t.Error("grafana must not satisfy an ingress requirement")
	}
	if requirementSatisfiedBy(nil, alts) {
		t.Error("no releases cannot satisfy")
	}
	// Prefix trap: chart "traefik" must not match release chart "traefik2-1.0"
	// via HasPrefix(name+"-") guard (traefik2- starts with "traefik-" no—
	// name is traefik2, chart string "traefik2-1.0" has prefix "traefik-"? No:
	// "traefik2-..."[0:8] is "traefik2", not "traefik-", so correctly false.)
	if requirementSatisfiedBy([]InstalledHelmRelease{{Name: "other", Chart: "traefik2-1.0"}}, alts) {
		t.Error("traefik2 chart must not satisfy traefik requirement")
	}
}

func TestInjectManifestLabels(t *testing.T) {
	docs := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  labels:
    keep: me
spec:
  replicas: 1
---
apiVersion: v1
kind: List
items:
  - apiVersion: v1
    kind: Service
    metadata:
      name: web
    spec:
      type: ClusterIP
`
	target := AppPackage{ID: "myapp"}
	target.Version = "1.2.3"
	out, err := injectManifestLabels(docs, managedLabels(target, "myapp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"harbormaster.io/app: myapp",
		"harbormaster.io/release: myapp",
		"harbormaster.io/app-version: 1.2.3",
		"app.kubernetes.io/managed-by: harbormaster",
		"keep: me",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// Both documents present (Deployment + List with labeled item).
	if strings.Count(out, "harbormaster.io/app: myapp") != 2 {
		t.Errorf("expected labels on both docs (incl. List item):\n%s", out)
	}
}

func TestCatalogCacheExpiryField(t *testing.T) {
	// Sanity: TTL constant is short enough that manual catalog edits in
	// the data dir show up promptly without a restart.
	if catalogCacheTTL > 30*time.Second {
		t.Errorf("catalogCacheTTL too long: %v", catalogCacheTTL)
	}
}
