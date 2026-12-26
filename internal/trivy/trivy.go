// Package trivy wraps the Aqua Security Trivy CLI, which scans
// container images for known vulnerabilities (CVEs in OS and
// language packages). The binary is resolved from (in order): an
// explicit path (Options.ExplicitPath — HARBORMASTER_TRIVY_BIN),
// PATH, a previously downloaded copy in the cache directory, or —
// when Options.AllowDownload is set — a fresh download of the
// latest GitHub release (SHA-256 verified against the release's
// checksums.txt before use).
package trivy

import (
	"archive/tar"
	"archive/zip"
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
	// EnvBinVar explicitly points at a Trivy binary.
	EnvBinVar = "HARBORMASTER_TRIVY_BIN"
	// EnvNoDownloadVar (any value except ""/"0"/"false") disables
	// the automatic GitHub download.
	EnvNoDownloadVar = "HARBORMASTER_TRIVY_NO_DOWNLOAD"

	releaseRepo      = "https://api.github.com/repos/aquasecurity/trivy/releases/latest"
	releaseUserAgent = "HarborMaster (+https://github.com/goharbormaster/harbormaster)"
	maxDownloadBytes = 256 << 20
	versionProbeTTL  = 10 * time.Second
	imageScanTimeout = 5 * time.Minute
)

var resolveMu sync.Mutex

// Live state of a Trivy binary download, polled by the Settings UI so
// its download button can render real progress. Only one download
// runs at a time (the Settings button is disabled while it runs).
var (
	downloadActive     atomic.Bool
	downloadDownloaded atomic.Int64
	downloadTotal      atomic.Int64
)

// Progress is the live state of a Trivy binary download.
type Progress struct {
	Active     bool  `json:"active"`
	Downloaded int64 `json:"downloaded"`
	Total      int64 `json:"total"` // 0 when the server sends no Content-Length
}

// DownloadProgress reports the live progress of the current (or last)
// Trivy download. Total is 0 while the size is unknown.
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

// ErrNotAvailable reports that no Trivy binary could be located or
// downloaded. The message is user-facing (install hints included).
var ErrNotAvailable = fmt.Errorf("trivy binary not available")

// Resolved describes where the Trivy binary came from.
type Resolved struct {
	Path    string
	Version string // best-effort `trivy version` output / release tag
	Source  string // "explicit" | "path" | "cache" | "download"
}

// Options controls binary resolution.
type Options struct {
	CacheDir      string
	ExplicitPath  string
	AllowDownload bool
}

// EnvExplicitPath returns the trimmed HARBORMASTER_TRIVY_BIN value.
func EnvExplicitPath() string {
	return strings.TrimSpace(os.Getenv(EnvBinVar))
}

// EnvDownloadDisabled reports whether HARBORMASTER_TRIVY_NO_DOWNLOAD
// is set to a truthy value (a hard kill-switch for auto-download).
func EnvDownloadDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvNoDownloadVar))) {
	case "", "0", "false", "no":
		return false
	default:
		return true
	}
}

func binaryName() string {
	if runtime.GOOS == "windows" {
		return "trivy.exe"
	}
	return "trivy"
}

func cachedBinaryPath(cacheDir string) string {
	return filepath.Join(cacheDir, binaryName())
}

// Lookup finds a Trivy binary WITHOUT downloading: explicit path,
// PATH, then the download cache. Returns ok=false when none exists.
func Lookup(opts Options) (Resolved, bool) {
	if v := strings.TrimSpace(opts.ExplicitPath); v != "" {
		if _, err := os.Stat(v); err == nil {
			return Resolved{Path: v, Source: "explicit", Version: probeVersionCached(context.Background(), v)}, true
		}
		return Resolved{}, false
	}
	if p, err := exec.LookPath("trivy"); err == nil {
		return Resolved{Path: p, Source: "path", Version: probeVersionCached(context.Background(), p)}, true
	}
	if opts.CacheDir != "" {
		if p := cachedBinaryPath(opts.CacheDir); fileExists(p) {
			return Resolved{Path: p, Source: "cache", Version: cachedVersion(opts.CacheDir)}, true
		}
	}
	return Resolved{}, false
}

// Ensure returns a usable Trivy binary, downloading the latest
// release into the cache directory when necessary and downloads are
// allowed. An explicit-but-missing path is an error (never silently
// ignored).
func Ensure(ctx context.Context, opts Options) (Resolved, error) {
	resolveMu.Lock()
	defer resolveMu.Unlock()

	if v := strings.TrimSpace(opts.ExplicitPath); v != "" {
		if _, err := os.Stat(v); err != nil {
			return Resolved{}, fmt.Errorf("%w: configured Trivy binary path %q does not exist", ErrNotAvailable, v)
		}
		return Resolved{Path: v, Source: "explicit", Version: probeVersionCached(ctx, v)}, nil
	}
	if r, ok := Lookup(opts); ok {
		return r, nil
	}
	if !opts.AllowDownload {
		return Resolved{}, fmt.Errorf("%w: install Trivy (https://github.com/aquasecurity/trivy/releases) or set %s", ErrNotAvailable, EnvBinVar)
	}
	if opts.CacheDir == "" {
		return Resolved{}, fmt.Errorf("%w: no download cache directory configured; set %s", ErrNotAvailable, EnvBinVar)
	}
	return downloadLatest(ctx, opts.CacheDir)
}

// DownloadLatest force-downloads the newest Trivy release into the
// cache directory (replacing any cached copy).
func DownloadLatest(ctx context.Context, cacheDir string) (Resolved, error) {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	if strings.TrimSpace(cacheDir) == "" {
		return Resolved{}, fmt.Errorf("%w: no download cache directory configured", ErrNotAvailable)
	}
	return downloadLatest(ctx, cacheDir)
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func cachedVersion(cacheDir string) string {
	data, err := os.ReadFile(filepath.Join(cacheDir, "trivy.version"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// probeCache caches version probes per binary path+size+mtime (TTL):
// Lookup runs on settings/status hot paths and must not exec per call.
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
// output (Trivy prints multi-line version info; the "Version:" line
// is extracted when present).
func probeVersion(ctx context.Context, bin string) string {
	ctx, cancel := context.WithTimeout(ctx, versionProbeTTL)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	proc.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Version:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Version:"))
		}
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

// assetName returns Trivy's release asset file name for a platform.
// Windows ships a .zip; everything else a .tar.gz. Examples:
// "trivy_0.77.0_Linux-64bit.tar.gz", "trivy_0.77.0_windows-64bit.zip".
func assetName(version, goos, goarch string) (string, error) {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	switch goos {
	case "windows":
		if goarch != "amd64" {
			return "", fmt.Errorf("unsupported architecture %q for Trivy download on windows (only amd64 is published)", goarch)
		}
		return fmt.Sprintf("trivy_%s_windows-64bit.zip", v), nil
	case "linux":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("trivy_%s_Linux-64bit.tar.gz", v), nil
		case "arm64":
			return fmt.Sprintf("trivy_%s_Linux-ARM64.tar.gz", v), nil
		case "arm":
			return fmt.Sprintf("trivy_%s_Linux-ARM.tar.gz", v), nil
		default:
			return "", fmt.Errorf("unsupported architecture %q for Trivy download", goarch)
		}
	case "darwin":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("trivy_%s_macOS-64bit.tar.gz", v), nil
		case "arm64":
			return fmt.Sprintf("trivy_%s_macOS-ARM64.tar.gz", v), nil
		default:
			return "", fmt.Errorf("unsupported architecture %q for Trivy download", goarch)
		}
	default:
		return "", fmt.Errorf("unsupported operating system %q for Trivy download", goos)
	}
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
		return Resolved{}, fmt.Errorf("%w: fetching latest Trivy release: %v", ErrNotAvailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Resolved{}, fmt.Errorf("%w: fetching latest Trivy release: HTTP %d", ErrNotAvailable, resp.StatusCode)
	}
	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return Resolved{}, fmt.Errorf("%w: parsing Trivy release feed: %v", ErrNotAvailable, err)
	}
	assetFile, err := assetName(rel.TagName, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Resolved{}, fmt.Errorf("%w: %v", ErrNotAvailable, err)
	}
	version := strings.TrimSpace(strings.TrimPrefix(rel.TagName, "v"))
	var assetURL, checksumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case assetFile:
			assetURL = a.BrowserDownloadURL
		case fmt.Sprintf("trivy_%s_checksums.txt", version):
			checksumsURL = a.BrowserDownloadURL
		}
	}
	if assetURL == "" {
		return Resolved{}, fmt.Errorf("%w: no %s asset in Trivy release %s", ErrNotAvailable, assetFile, rel.TagName)
	}
	if checksumsURL == "" {
		return Resolved{}, fmt.Errorf("%w: Trivy release %s publishes no checksums.txt; refusing unverified download", ErrNotAvailable, rel.TagName)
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
		return Resolved{}, fmt.Errorf("creating Trivy cache directory: %w", err)
	}
	ext := filepath.Ext(assetFile)
	tmpFile, err := os.CreateTemp(cacheDir, ".trivy-download-*"+ext)
	if err != nil {
		return Resolved{}, fmt.Errorf("creating Trivy download temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	gotSum, err := downloadToFile(ctx, client, assetURL, tmpFile)
	_ = tmpFile.Close()
	if err != nil {
		return Resolved{}, err
	}
	if !strings.EqualFold(gotSum, wantSum) {
		return Resolved{}, fmt.Errorf("%w: Trivy download checksum mismatch (got %s, want %s); refusing to use it", ErrNotAvailable, gotSum, wantSum)
	}

	binPath := cachedBinaryPath(cacheDir)
	if err := extractTrivyBinary(tmpPath, assetFile, binPath); err != nil {
		return Resolved{}, err
	}
	_ = os.WriteFile(filepath.Join(cacheDir, "trivy.version"), []byte(strings.TrimSpace(rel.TagName)), 0o644)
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
		return nil, fmt.Errorf("%w: downloading Trivy checksums: %v", ErrNotAvailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: downloading Trivy checksums: HTTP %d", ErrNotAvailable, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: reading Trivy checksums: %v", ErrNotAvailable, err)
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
		return "", fmt.Errorf("%w: downloading Trivy: %v", ErrNotAvailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: downloading Trivy: HTTP %d", ErrNotAvailable, resp.StatusCode)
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
		return "", fmt.Errorf("%w: downloading Trivy: %v", ErrNotAvailable, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractTrivyBinary pulls the `trivy` executable out of a release
// archive (.tar.gz on Linux/macOS, .zip on Windows) and atomically
// installs it at dst.
func extractTrivyBinary(archivePath, assetFile, dst string) error {
	if strings.HasSuffix(strings.ToLower(assetFile), ".zip") {
		return extractFromZip(archivePath, dst)
	}
	return extractFromTarGz(archivePath, dst)
}

func installExtracted(data []byte, dst string) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".trivy-extract-*")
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
		return fmt.Errorf("installing Trivy binary: %w", err)
	}
	return nil
}

func extractFromTarGz(archivePath, dst string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("opening Trivy archive: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading Trivy archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if base := filepath.Base(hdr.Name); base != "trivy" && base != "trivy.exe" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxDownloadBytes))
		if err != nil {
			return fmt.Errorf("extracting Trivy binary: %w", err)
		}
		return installExtracted(data, dst)
	}
	return fmt.Errorf("%w: no trivy executable found in downloaded archive", ErrNotAvailable)
}

func extractFromZip(archivePath, dst string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("opening Trivy archive: %w", err)
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if base := filepath.Base(f.Name); base != "trivy" && base != "trivy.exe" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("extracting Trivy binary: %w", err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxDownloadBytes))
		_ = rc.Close()
		if err != nil {
			return fmt.Errorf("extracting Trivy binary: %w", err)
		}
		return installExtracted(data, dst)
	}
	return fmt.Errorf("%w: no trivy executable found in downloaded archive", ErrNotAvailable)
}
