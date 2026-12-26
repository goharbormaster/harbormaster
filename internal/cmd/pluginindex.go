package cmd

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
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
//
// The index is signed (Ed25519 over the raw plugins.json bytes) and
// the base64 signature is published next to it as plugins.json.sig
// by the plugin-index-sync workflow. The index is refused when the
// signature is missing or does not verify against the public key
// below, so a tampered index cannot redirect an install to another
// repository. Mirrors that re-sign the index set
// HARBORMASTER_PLUGIN_INDEX_PUBKEY (hex) to their own key; the same
// key is published as index/plugins.pub for reference only.

var defaultPluginIndexURL = "https://goharbormaster.github.io/index/plugins.json"

// defaultPluginIndexPublicKey is the hex-encoded Ed25519 public key of
// the HarborMaster plugin index signing key (cmd/tools/signpluginindex
// -genkey). Rotation: publish a new key here and re-sign the index.
const defaultPluginIndexPublicKey = "23beb6e93feb2be20affa031d420ea6558e87f4e284a8539656644e190d7dc88"

func pluginIndexPublicKey() (ed25519.PublicKey, error) {
	v := strings.TrimSpace(os.Getenv("HARBORMASTER_PLUGIN_INDEX_PUBKEY"))
	if v == "" {
		v = defaultPluginIndexPublicKey
	}
	key, err := hex.DecodeString(v)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("plugin index public key must be %d bytes of hex (HARBORMASTER_PLUGIN_INDEX_PUBKEY)", ed25519.PublicKeySize)
	}
	return key, nil
}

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
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	body, err := fetchIndexBytes(ctx, hc, endpoint)
	if err != nil {
		return nil, err
	}
	sig, err := fetchIndexBytes(ctx, hc, endpoint+".sig")
	if err != nil {
		return nil, fmt.Errorf("plugin index %s is not verifiable: %w", endpoint, err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil {
		return nil, fmt.Errorf("plugin index %s.sig is not base64: %w", endpoint, err)
	}
	pub, err := pluginIndexPublicKey()
	if err != nil {
		return nil, err
	}
	if !ed25519.Verify(pub, body, raw) {
		return nil, fmt.Errorf("plugin index signature verification failed for %s (refusing to use it; a mirror must re-sign the index and set HARBORMASTER_PLUGIN_INDEX_PUBKEY)", endpoint)
	}
	var idx pluginIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("decode plugin index: %w", err)
	}
	return &idx, nil
}

// fetchIndexBytes GETs a plugin index file (1 MiB cap).
func fetchIndexBytes(ctx context.Context, hc *http.Client, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "harbormaster-cli")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch plugin index %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch plugin index %s -> HTTP %d", endpoint, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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
