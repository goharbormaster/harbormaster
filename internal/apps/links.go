package apps

import (
	"context"
	"slices"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// AppLink is one installed app that exposes a web URL (Ingress /
// LoadBalancer / NodePort), joined with its catalog identity for
// icon/name display. Used by the cluster-list domain modal.
type AppLink struct {
	AppID       string `json:"appId"`
	AppName     string `json:"appName"`
	Release     string `json:"release"`
	Namespace   string `json:"namespace"`
	Kind        string `json:"kind"` // helm | manifest | kustomize
	URL         string `json:"url"`
	IconDataURL string `json:"iconDataURL,omitempty"`
}

// ListAppLinks inventories the cluster's URL-exposing installed
// apps (Helm releases and manifest/kustomize instances) with
// catalog icons where the app is in the catalog.
func (m *Manager) ListAppLinks(ctx context.Context, rec model.ClusterRecord, kubeconfigPath string) ([]AppLink, error) {
	catalog, err := m.ListApps()
	if err != nil {
		return nil, err
	}
	releases, err := m.ListInstalledHelmReleases(ctx, rec, kubeconfigPath)
	if err != nil {
		return nil, err
	}
	objects, err := m.ListInstalledManifestApps(ctx, rec, kubeconfigPath)
	if err != nil {
		return nil, err
	}
	return buildAppLinks(releases, objects, catalog), nil
}

// buildAppLinks joins installed releases/instances with catalog
// entries and keeps only URL-bearing apps, sorted by name.
func buildAppLinks(releases []InstalledHelmRelease, objects []InstalledManifestObject, catalog []AppPackage) []AppLink {
	byID := make(map[string]*AppPackage, len(catalog))
	for i := range catalog {
		byID[catalog[i].ID] = &catalog[i]
	}

	var out []AppLink
	for _, rel := range releases {
		urls := rel.URLs
		if len(urls) == 0 && strings.TrimSpace(rel.URL) != "" {
			urls = []string{rel.URL}
		}
		for _, u := range urls {
			link := AppLink{
				Release:   rel.Name,
				Namespace: rel.Namespace,
				Kind:      AppTypeHelm,
				URL:       u,
				AppName:   rel.Name,
			}
			if target := matchCatalogAppForRelease(rel, catalog); target != nil {
				link.AppID = target.ID
				link.AppName = target.Name
				link.IconDataURL = target.IconDataURL
			}
			out = append(out, link)
		}
	}

	// Manifest/kustomize groups: URL comes from any object in the
	// group (the backend resolves one URL per instance).
	groupURL := make(map[string]string)
	for _, o := range objects {
		if o.URL != "" {
			key := o.AppID + "|" + o.Release + "|" + o.Namespace
			if groupURL[key] == "" {
				groupURL[key] = o.URL
			}
		}
	}
	for _, inst := range groupManifestInstances(objects) {
		url := groupURL[inst.AppID+"|"+inst.Release+"|"+inst.Namespace]
		if url == "" {
			continue
		}
		link := AppLink{
			AppID:     inst.AppID,
			Release:   inst.Release,
			Namespace: inst.Namespace,
			Kind:      AppTypeManifest,
			URL:       url,
			AppName:   inst.AppID,
		}
		if target, ok := byID[inst.AppID]; ok {
			link.AppName = target.Name
			link.Kind = target.Type
			link.IconDataURL = target.IconDataURL
		}
		out = append(out, link)
	}

	slices.SortFunc(out, func(a, b AppLink) int {
		if c := strings.Compare(a.AppName, b.AppName); c != 0 {
			return c
		}
		return strings.Compare(a.URL, b.URL)
	})
	if out == nil {
		out = []AppLink{}
	}
	return out
}
