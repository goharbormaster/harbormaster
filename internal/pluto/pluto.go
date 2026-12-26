// Package pluto wraps the Fairwinds Pluto CLI, which finds Kubernetes
// resources using deprecated or removed apiVersions. The binary is
// resolved from (in order): an explicit path (Options.ExplicitPath —
// the Settings UI's Pluto tab, falling back to the
// HARBORMASTER_PLUTO_BIN environment variable), PATH, a previously
// downloaded copy in the cache directory, or — when
// Options.AllowDownload is set — a fresh download of the latest
// GitHub release (SHA-256 verified against the release's
// checksums.txt before use).
package pluto

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/goharbormaster/harbormaster/internal/proc"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// EnvBinVar explicitly points at a Pluto binary.
	EnvBinVar = "HARBORMASTER_PLUTO_BIN"
	// EnvNoDownloadVar (any value except ""/"0"/"false") disables the
	// automatic GitHub download.
	EnvNoDownloadVar = "HARBORMASTER_PLUTO_NO_DOWNLOAD"

	releaseRepo      = "https://api.github.com/repos/FairwindsOps/pluto/releases/latest"
	releaseUserAgent = "HarborMaster (+https://github.com/goharbormaster/harbormaster)"
	maxDownloadBytes = 128 << 20
	versionProbeTTL  = 10 * time.Second
	scanTimeout      = 2 * time.Minute
)

var resolveMu sync.Mutex

// Live state of a Pluto binary download, polled by the Settings UI
// so its download button can render real progress. Only one download
// runs at a time (the Settings button is disabled while it runs).
var (
	downloadActive     atomic.Bool
	downloadDownloaded atomic.Int64
	downloadTotal      atomic.Int64
)

// Progress is the live state of a Pluto binary download.
type Progress struct {
	Active     bool  `json:"active"`
	Downloaded int64 `json:"downloaded"`
	Total      int64 `json:"total"` // 0 when the server sends no Content-Length
}

// DownloadProgress reports the live progress of the current (or last)
// Pluto download. Total is 0 while the size is unknown.
func DownloadProgress() Progress {
	return Progress{
		Active:     downloadActive.Load(),
		Downloaded: downloadDownloaded.Load(),
		Total:      downloadTotal.Load(),
	}
}

func beginDownloadProgress() {
	downloadActive.Store(true)
	downloadDownloaded.Store(0)
	downloadTotal.Store(0)
}

func endDownloadProgress() {
	downloadActive.Store(false)
}

// progressWriter counts bytes written so the download loop can update
// the shared progress state.
type progressWriter struct {
	w io.Writer
}

func (p progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if n > 0 {
		downloadDownloaded.Add(int64(n))
	}
	return n, err
}

// ErrNotAvailable reports that no Pluto binary could be located or
// downloaded. The message is user-facing (install hints included).
var ErrNotAvailable = fmt.Errorf("pluto binary not available")

// Resolved describes where the Pluto binary came from.
type Resolved struct {
	Path    string
	Version string // best-effort `pluto version` first line / release tag
	Source  string // "env" | "path" | "cache" | "download"
}

// binaryName is the platform executable name.
func binaryName() string {
	if runtime.GOOS == "windows" {
		return "pluto.exe"
	}
	return "pluto"
}

// cachedBinaryPath is the download cache location for a binary.
func cachedBinaryPath(cacheDir string) string {
	return filepath.Join(cacheDir, binaryName())
}

// Options controls binary resolution. ExplicitPath is an explicit
// local binary (Settings UI Pluto tab, or HARBORMASTER_PLUTO_BIN).
type Options struct {
	CacheDir      string
	ExplicitPath  string
	AllowDownload bool
}

// EnvExplicitPath returns the trimmed HARBORMASTER_PLUTO_BIN value.
func EnvExplicitPath() string {
	return strings.TrimSpace(os.Getenv(EnvBinVar))
}

// EnvDownloadDisabled reports whether HARBORMASTER_PLUTO_NO_DOWNLOAD
// is set to a truthy value (a hard kill-switch for auto-download).
func EnvDownloadDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvNoDownloadVar))) {
	case "", "0", "false", "no":
		return false
	default:
		return true
	}
}

// Lookup finds a Pluto binary WITHOUT downloading: explicit path,
// PATH, then the download cache. Returns ok=false when none exists.
func Lookup(opts Options) (Resolved, bool) {
	if v := strings.TrimSpace(opts.ExplicitPath); v != "" {
		if _, err := os.Stat(v); err == nil {
			return Resolved{Path: v, Source: "explicit", Version: probeVersionCached(context.Background(), v)}, true
		}
		return Resolved{}, false
	}
	if p, err := exec.LookPath("pluto"); err == nil {
		return Resolved{Path: p, Source: "path", Version: probeVersionCached(context.Background(), p)}, true
	}
	if opts.CacheDir != "" {
		if p := cachedBinaryPath(opts.CacheDir); fileExecutable(p) {
			return Resolved{Path: p, Source: "cache", Version: cachedVersion(opts.CacheDir)}, true
		}
	}
	return Resolved{}, false
}

// Ensure returns a usable Pluto binary, downloading the latest
// release into the cache directory when necessary and downloads are
// allowed. An explicit-but-missing path is an error (never silently
// ignored).
func Ensure(ctx context.Context, opts Options) (Resolved, error) {
	resolveMu.Lock()
	defer resolveMu.Unlock()

	if v := strings.TrimSpace(opts.ExplicitPath); v != "" {
		if _, err := os.Stat(v); err != nil {
			return Resolved{}, fmt.Errorf("%w: configured Pluto binary path %q does not exist", ErrNotAvailable, v)
		}
		return Resolved{Path: v, Source: "explicit", Version: probeVersionCached(ctx, v)}, nil
	}
	if r, ok := Lookup(opts); ok {
		return r, nil
	}
	if !opts.AllowDownload {
		return Resolved{}, fmt.Errorf("%w: install Pluto (https://pluto.docs.fairwinds.com/installation/), set its path in Settings → Pluto, or enable auto-download", ErrNotAvailable)
	}
	if opts.CacheDir == "" {
		return Resolved{}, fmt.Errorf("%w: no download cache directory configured; set the Pluto binary path in Settings → Pluto", ErrNotAvailable)
	}
	return downloadLatest(ctx, opts.CacheDir)
}

// DownloadLatest force-downloads the newest Pluto release into the
// cache directory (replacing any cached copy), regardless of PATH
// hits. It is the backing operation for the Settings → Pluto
// "Download latest" button; callers enforce their own policy (e.g.
// the env kill-switch) before invoking it.
func DownloadLatest(ctx context.Context, cacheDir string) (Resolved, error) {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	if strings.TrimSpace(cacheDir) == "" {
		return Resolved{}, fmt.Errorf("%w: no download cache directory configured", ErrNotAvailable)
	}
	return downloadLatest(ctx, cacheDir)
}

func fileExecutable(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func cachedVersion(cacheDir string) string {
	data, err := os.ReadFile(filepath.Join(cacheDir, "pluto.version"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// probeCache caches `<bin> version` results per binary path+size+mtime
// for a few minutes: Lookup is called from settings/status hot paths
// and must not exec a subprocess on every request.
var (
	probeCacheMu sync.Mutex
	probeCache   = map[string]probeCacheEntry{}
)

type probeCacheEntry struct {
	version string
	modTime time.Time
	size    int64
	at      time.Time
}

const probeCacheTTL = 5 * time.Minute

func probeVersionCached(ctx context.Context, bin string) string {
	info, err := os.Stat(bin)
	if err == nil {
		probeCacheMu.Lock()
		if e, ok := probeCache[bin]; ok && e.modTime.Equal(info.ModTime()) && e.size == info.Size() && time.Since(e.at) < probeCacheTTL {
			probeCacheMu.Unlock()
			return e.version
		}
		probeCacheMu.Unlock()
	}
	v := probeVersion(ctx, bin)
	if err == nil {
		probeCacheMu.Lock()
		probeCache[bin] = probeCacheEntry{version: v, modTime: info.ModTime(), size: info.Size(), at: time.Now()}
		probeCacheMu.Unlock()
	}
	return v
}

// probeVersion runs `<bin> version` briefly and returns the trimmed
// first line (Pluto prints e.g. "v5.24.7" style output; the exact
// shape varies by release, so this stays best-effort).
func probeVersion(ctx context.Context, bin string) string {
	ctx, cancel := context.WithTimeout(ctx, versionProbeTTL)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	proc.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(out))
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if len(line) > 160 {
		line = line[:160]
	}
	return line
}

// --- GitHub release download ---

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// assetName returns Pluto's release asset file name for a platform,
// e.g. "pluto_5.24.7_linux_amd64.tar.gz".
func assetName(version, goos, goarch string) (string, error) {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	switch goos {
	case "windows", "linux", "darwin":
	default:
		return "", fmt.Errorf("unsupported operating system %q for Pluto download", goos)
	}
	switch goarch {
	case "amd64", "arm64":
	case "arm":
		goarch = "armv7"
	default:
		return "", fmt.Errorf("unsupported architecture %q for Pluto download", goarch)
	}
	return fmt.Sprintf("pluto_%s_%s_%s.tar.gz", v, goos, goarch), nil
}

func downloadLatest(ctx context.Context, cacheDir string) (Resolved, error) {
	beginDownloadProgress()
	defer endDownloadProgress()
	client := &http.Client{}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseRepo, nil)
	if err != nil {
		return Resolved{}, err
	}
	req.Header.Set("User-Agent", releaseUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return Resolved{}, fmt.Errorf("%w: fetching latest Pluto release: %v", ErrNotAvailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Resolved{}, fmt.Errorf("%w: fetching latest Pluto release: HTTP %d", ErrNotAvailable, resp.StatusCode)
	}
	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return Resolved{}, fmt.Errorf("%w: parsing Pluto release feed: %v", ErrNotAvailable, err)
	}
	assetFile, err := assetName(rel.TagName, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Resolved{}, fmt.Errorf("%w: %v", ErrNotAvailable, err)
	}
	var assetURL, checksumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case assetFile:
			assetURL = a.BrowserDownloadURL
		case "checksums.txt":
			checksumsURL = a.BrowserDownloadURL
		}
	}
	if assetURL == "" {
		return Resolved{}, fmt.Errorf("%w: no %s asset in Pluto release %s", ErrNotAvailable, assetFile, rel.TagName)
	}
	if checksumsURL == "" {
		return Resolved{}, fmt.Errorf("%w: Pluto release %s publishes no checksums.txt; refusing unverified download", ErrNotAvailable, rel.TagName)
	}

	checksums, err := fetchChecksums(ctx, client, checksumsURL)
	if err != nil {
		return Resolved{}, err
	}
	wantSum, ok := checksums[assetFile]
	if !ok || wantSum == "" {
		return Resolved{}, fmt.Errorf("%w: checksums.txt has no entry for %s; refusing unverified download", ErrNotAvailable, assetFile)
	}

	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return Resolved{}, fmt.Errorf("creating Pluto cache directory: %w", err)
	}
	tmpFile, err := os.CreateTemp(cacheDir, ".pluto-download-*.tar.gz")
	if err != nil {
		return Resolved{}, fmt.Errorf("creating Pluto download temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	gotSum, err := downloadToFile(ctx, client, assetURL, tmpFile)
	_ = tmpFile.Close()
	if err != nil {
		return Resolved{}, err
	}
	if !strings.EqualFold(gotSum, wantSum) {
		return Resolved{}, fmt.Errorf("%w: Pluto download checksum mismatch (got %s, want %s); refusing to use it", ErrNotAvailable, gotSum, wantSum)
	}

	binPath := cachedBinaryPath(cacheDir)
	if err := extractPlutoBinary(tmpPath, binPath); err != nil {
		return Resolved{}, err
	}
	_ = os.WriteFile(filepath.Join(cacheDir, "pluto.version"), []byte(strings.TrimSpace(rel.TagName)), 0o644)
	return Resolved{Path: binPath, Source: "download", Version: strings.TrimSpace(rel.TagName)}, nil
}

func fetchChecksums(ctx context.Context, client *http.Client, url string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", releaseUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: downloading Pluto checksums: %v", ErrNotAvailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: downloading Pluto checksums: HTTP %d", ErrNotAvailable, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: reading Pluto checksums: %v", ErrNotAvailable, err)
	}
	out := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			out[filepath.Base(fields[len(fields)-1])] = strings.ToLower(fields[0])
		}
	}
	return out, nil
}

func downloadToFile(ctx context.Context, client *http.Client, url string, dst io.Writer) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", releaseUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: downloading Pluto: %v", ErrNotAvailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: downloading Pluto: HTTP %d", ErrNotAvailable, resp.StatusCode)
	}
	if resp.ContentLength > 0 {
		total := resp.ContentLength
		if total > maxDownloadBytes {
			total = maxDownloadBytes
		}
		downloadTotal.Store(total)
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(progressWriter{dst}, h), io.LimitReader(resp.Body, maxDownloadBytes)); err != nil {
		return "", fmt.Errorf("%w: downloading Pluto: %v", ErrNotAvailable, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractPlutoBinary pulls the `pluto` executable out of a release
// .tar.gz and atomically installs it at dst.
func extractPlutoBinary(tarGzPath, dst string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("opening Pluto archive: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading Pluto archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if base != "pluto" && base != "pluto.exe" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxDownloadBytes))
		if err != nil {
			return fmt.Errorf("extracting Pluto binary: %w", err)
		}
		tmp, err := os.CreateTemp(filepath.Dir(dst), ".pluto-extract-*")
		if err != nil {
			return err
		}
		tmpPath := tmp.Name()
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return err
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		_ = os.Chmod(tmpPath, 0o755)
		if err := os.Rename(tmpPath, dst); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("installing Pluto binary: %w", err)
		}
		return nil
	}
	return fmt.Errorf("%w: no pluto executable found in downloaded archive", ErrNotAvailable)
}
