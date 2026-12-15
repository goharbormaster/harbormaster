package apps

import "testing"

func TestBuildAppLinks(t *testing.T) {
	catalog := []AppPackage{
		{ID: "argocd", Name: "Argo CD", IconDataURL: "data:image/png;base64,AAA"},
		{ID: "webui", Name: "Web UI"},
	}
	releases := []InstalledHelmRelease{
		{Name: "argocd", Namespace: "argocd", Chart: "argo-cd-7.0.0", URL: "http://argocd.k8s.local"},
		{Name: "no-url", Namespace: "default", Chart: "redis-1.0.0"},
		{Name: "custom", Namespace: "apps", Chart: "custom-2.0.0", URL: "http://custom.k8s.local"},
	}
	objects := []InstalledManifestObject{
		{AppID: "webui", Release: "webui", Namespace: "web", Kind: "Deployment", Name: "web", URL: "http://web.k8s.local"},
		{AppID: "webui", Release: "webui", Namespace: "web", Kind: "Service", Name: "web"},
		{AppID: "hidden", Release: "hidden", Namespace: "x", Kind: "Service", Name: "h"},
	}

	links := buildAppLinks(releases, objects, catalog)
	if len(links) != 3 {
		t.Fatalf("links = %d, want 3 (argocd, custom, webui): %+v", len(links), links)
	}
	// Sorted by app name: Argo CD, Web UI, custom (release-name fallback last? "custom" < "Web"? Go string compare: uppercase < lowercase).
	byName := map[string]AppLink{}
	for _, l := range links {
		byName[l.AppName] = l
	}
	argo := byName["Argo CD"]
	if argo.AppID != "argocd" || argo.IconDataURL == "" || argo.URL != "http://argocd.k8s.local" || argo.Kind != "helm" {
		t.Errorf("argo link = %+v", argo)
	}
	custom := byName["custom"]
	if custom.AppID != "" || custom.Release != "custom" || custom.Kind != "helm" {
		t.Errorf("custom link = %+v, want unmatched helm fallback", custom)
	}
	web := byName["Web UI"]
	if web.AppID != "webui" || web.URL != "http://web.k8s.local" || web.Namespace != "web" {
		t.Errorf("web link = %+v", web)
	}
}

func TestBuildAppLinksEmpty(t *testing.T) {
	if links := buildAppLinks(nil, nil, nil); len(links) != 0 {
		t.Errorf("empty = %+v, want none", links)
	}
}
