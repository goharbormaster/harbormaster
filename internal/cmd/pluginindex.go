package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Static plugin index (P0): a JSON catalog published at
// goharbormaster.github.io/index/plugins.json mapping bare plugin
// names to their source repositories, so `drydock install <name>` /
// `barrelman install <name>` work without the author/repo slug.
// Override with HARBORMASTER_PLUGIN_INDEX_URL (e.g. a local mirror
// or a test server).

var defaultPluginIndexURL = "https://goharbormaster.github.io/index/plugins.json"

func pluginIndexURL() string {
	if v := strings.TrimSpace(os.Getenv("HARBORMASTER_PLUGIN_INDEX_URL")); v != "" {
		return v
	}
	return defaultPluginIndexURL
}

type pluginIndexEntry struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // drydock | barrelman
	Repo   string `json:"repo"` // author/repo
	Latest string `json:"latest,omitempty"`
}

type pluginIndex struct {
	Version int                `json:"version"`
	Plugins []pluginIndexEntry `json:"plugins"`
}

func fetchPluginIndex(ctx context.Context, hc *http.Client) (*pluginIndex, error) {
	endpoint := pluginIndexURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "harbormaster-cli")
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch plugin index %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch plugin index %s -> HTTP %d", endpoint, resp.StatusCode)
	}
	var idx pluginIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("decode plugin index: %w", err)
	}
	return &idx, nil
}

// resolvePluginSpec maps a bare plugin name ("telegram",
// "vmware-workstation@v1.2.0") to an author/repo[@version] spec via
// the static index. Specs already containing '/' or '://' pass
// through unchanged (entryName ""). The returned entryName is the
// index/plugin name (used as the barrelman upload name).
func resolvePluginSpec(ctx context.Context, hc *http.Client, spec, kind string) (resolved string, entryName string, err error) {
	s := strings.TrimSpace(spec)
	if strings.Contains(s, "/") || strings.Contains(s, "://") {
		return s, "", nil
	}
	name, version := s, ""
	if idx := strings.LastIndex(s, "@"); idx > 0 {
		name, version = strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+1:])
	}
	if name == "" {
		return "", "", fmt.Errorf("invalid plugin spec %q", spec)
	}
	index, err := fetchPluginIndex(ctx, hc)
	if err != nil {
		return "", "", err
	}
	var available []string
	for _, e := range index.Plugins {
		if !strings.EqualFold(e.Kind, kind) {
			continue
		}
		available = append(available, e.Name)
		if strings.EqualFold(e.Name, name) {
			resolved = e.Repo
			if version == "" {
				version = e.Latest
			}
			if version != "" {
				resolved += "@" + version
			}
			return resolved, e.Name, nil
		}
	}
	return "", "", fmt.Errorf("unknown %s plugin %q in index %s (available: %s; or use the author/repo form)", kind, name, pluginIndexURL(), strings.Join(available, ", "))
}
