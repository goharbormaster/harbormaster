package cmd

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	gopath "path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// RunDrydock dispatches `harbormaster drydock <list|info|install|delete>`.
// Install runs on the operator's machine (download a GitHub release asset
// with checksum verification, or clone + go-build from source) and uploads
// the resulting binary through the server's authenticated drydock API —
// the server itself never downloads or builds code.
func RunDrydock(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("missing drydock subcommand (expected: list, info, fields, install, delete)")
	}
	sub, subArgs := args[0], args[1:]
	switch sub {
	case "list":
		return runDrydockList(subArgs)
	case "info":
		return runDrydockInfo(subArgs)
	case "fields":
		return runDrydockFields(subArgs)
	case "install":
		return runDrydockInstall(subArgs)
	case "delete", "remove":
		return runDrydockDelete(subArgs)
	default:
		return fmt.Errorf("unknown drydock subcommand %q", sub)
	}
}

// parseInterspersed parses flags that may appear before or after
// positional arguments (the stdlib flag package stops at the first
// non-flag by default), returning the positional arguments in order.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		remaining := fs.Args()
		if len(remaining) == 0 {
			break
		}
		positional = append(positional, remaining[0])
		rest = remaining[1:]
	}
	return positional, nil
}

func runDrydockList(args []string) error {
	fs, serverURL, token := newAPIFlagSet("drydock list")
	if err := fs.Parse(args); err != nil {
		return err
	}
	drydocks, err := newAPIClient(*serverURL, *token).ListDrydocks()
	if err != nil {
		return err
	}
	if len(drydocks) == 0 {
		fmt.Println("No drydock plugins installed on the server.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NAME\tOS/ARCH\tSIZE\tPATH")
	for _, d := range drydocks {
		fmt.Fprintf(w, "%s\t%s/%s\t%d\t%s\n", d.Name, d.OS, d.Arch, d.SizeBytes, d.Path)
	}
	return w.Flush()
}

func runDrydockInfo(args []string) error {
	fs, serverURL, token := newAPIFlagSet("drydock info")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("drydock name is required: harbormaster drydock info <name>")
	}
	drydocks, err := newAPIClient(*serverURL, *token).ListDrydocks()
	if err != nil {
		return err
	}
	for _, d := range drydocks {
		if d.Name != name {
			continue
		}
		fmt.Printf("Name:        %s\n", d.Name)
		fmt.Printf("Platform:    %s/%s\n", d.OS, d.Arch)
		fmt.Printf("Path:        %s\n", d.Path)
		fmt.Printf("Size:        %d bytes\n", d.SizeBytes)
		if d.Description != "" {
			fmt.Printf("Description: %s\n", firstLine(d.Description))
		}
		printSchemaFields("Connection fields", d.ConnSchema)
		printAdditionalFields("Additional fields", d.AdditionalSchema)
		printAdditionalFields("Per-node fields", d.PerNodeSchema)
		printSettingsFields("Settings fields", d.SettingsSchema)
		return nil
	}
	return fmt.Errorf("drydock %q not found on server %s", name, *serverURL)
}

// runDrydockFields prints every declared schema field group for one
// plugin (connection, additional, per-node, settings) — the CLI
// counterpart of the Drydocks view fields modal.
func runDrydockFields(args []string) error {
	fs, serverURL, token := newAPIFlagSet("drydock fields")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("drydock name is required: harbormaster drydock fields <name>")
	}
	drydocks, err := newAPIClient(*serverURL, *token).ListDrydocks()
	if err != nil {
		return err
	}
	for _, d := range drydocks {
		if d.Name != name {
			continue
		}
		fmt.Printf("%s (%s/%s)\n", d.Name, d.OS, d.Arch)
		printSchemaFields("Connection fields", d.ConnSchema)
		printAdditionalFields("Additional fields", d.AdditionalSchema)
		printAdditionalFields("Per-node fields", d.PerNodeSchema)
		printSettingsFields("Settings fields", d.SettingsSchema)
		if len(d.ConnSchema)+len(d.AdditionalSchema)+len(d.PerNodeSchema)+len(d.SettingsSchema) == 0 {
			fmt.Println("\nNo fields declared.")
		}
		return nil
	}
	return fmt.Errorf("drydock %q not found on server %s", name, *serverURL)
}

func printSchemaFields(title string, fields []model.ConnFieldSchema) {
	if len(fields) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for _, f := range fields {
		req := ""
		if f.Required {
			req = " (required)"
		}
		def := ""
		if f.Default != "" {
			def = fmt.Sprintf(" default=%q", f.Default)
		}
		ph := ""
		if f.Placeholder != "" {
			ph = fmt.Sprintf(" placeholder=%q", f.Placeholder)
		}
		fmt.Printf("  - %s [%s]%s %q%s%s\n", f.Key, f.Type, req, f.Label, def, ph)
	}
}

func printAdditionalFields(title string, fields []model.AdditionalFieldSchema) {
	if len(fields) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for _, f := range fields {
		req := ""
		if f.Required {
			req = " (required)"
		}
		def := ""
		if f.Default != "" {
			def = fmt.Sprintf(" default=%q", f.Default)
		}
		ph := ""
		if f.Placeholder != "" {
			ph = fmt.Sprintf(" placeholder=%q", f.Placeholder)
		}
		opts := ""
		if len(f.Options) > 0 {
			opts = fmt.Sprintf(" options=[%s]", strings.Join(f.Options, ", "))
		}
		tgt := ""
		if f.Target != "" {
			tgt = fmt.Sprintf(" target=%s", f.Target)
		}
		fmt.Printf("  - %s [%s]%s %q%s%s%s%s\n", f.Key, f.Type, req, f.Label, def, ph, opts, tgt)
	}
}

func printSettingsFields(title string, fields []model.SettingsFieldSchema) {
	if len(fields) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for _, f := range fields {
		req := ""
		if f.Required {
			req = " (required)"
		}
		def := ""
		if f.Default != "" {
			def = fmt.Sprintf(" default=%q", f.Default)
		}
		ph := ""
		if f.Placeholder != "" {
			ph = fmt.Sprintf(" placeholder=%q", f.Placeholder)
		}
		opts := ""
		if len(f.Options) > 0 {
			opts = fmt.Sprintf(" options=[%s]", strings.Join(f.Options, ", "))
		}
		fmt.Printf("  - %s [%s]%s %q%s%s%s\n", f.Key, f.Type, req, f.Label, def, ph, opts)
		if f.Description != "" {
			fmt.Printf("    %s\n", f.Description)
		}
	}
}

func firstLine(s string) string {
	if idx := strings.Index(s, "\n"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return strings.TrimSpace(s)
}

func runDrydockDelete(args []string) error {
	fs, serverURL, token := newAPIFlagSet("drydock delete")
	yes := fs.Bool("yes", false, "Skip confirmation prompt")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("drydock name is required: harbormaster drydock delete <name>")
	}
	if !*yes {
		fmt.Printf("Delete drydock %q from server %s? [y/N] ", name, *serverURL)
		reader := bufio.NewReader(os.Stdin)
		answer, err := reader.ReadString('\n')
		if err != nil && answer == "" {
			return err
		}
		if ans := strings.ToLower(strings.TrimSpace(answer)); ans != "y" && ans != "yes" {
			fmt.Println("Aborted.")
			return nil
		}
	}
	if err := newAPIClient(*serverURL, *token).DeleteDrydock(name); err != nil {
		return err
	}
	fmt.Printf("Deleted drydock %q.\n", name)
	return nil
}

// --- install ---

var githubAPIBaseURL = "https://api.github.com"

var drydockDownloadTimeout = 5 * time.Minute

func runDrydockInstall(args []string) error {
	fs, serverURL, token := newAPIFlagSet("drydock install")
	version := fs.String("version", "", "Release tag to install (default: latest or HEAD for --from-source)")
	fromSource := fs.Bool("from-source", false, "Clone the repository and build from source with the local Go toolchain")
	allowUnverified := fs.Bool("allow-unverified", false, "Allow release installs without a checksums.txt asset")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	spec := ""
	if len(positional) > 0 {
		spec = strings.TrimSpace(positional[0])
	}
	if spec == "" {
		return fmt.Errorf("drydock spec is required: harbormaster drydock install <name>|<author>/<repo>[@version] (or a GitHub URL)")
	}

	ctx := context.Background()
	hc := &http.Client{Timeout: drydockDownloadTimeout}

	// Bare names resolve through the static plugin index.
	resolved, _, err := resolvePluginSpec(ctx, hc, spec, "drydock")
	if err != nil {
		return err
	}
	spec = resolved

	author, repo, err := parseDrydockSpec(spec)
	if err != nil {
		return err
	}
	if v := specVersion(spec); v != "" && *version == "" {
		*version = v
	}

	var binary, readme []byte
	var desc string
	if *fromSource {
		binary, readme, desc, err = buildDrydockFromSource(ctx, author, repo, *version)
	} else {
		binary, readme, desc, err = downloadDrydockRelease(ctx, hc, author, repo, *version, *allowUnverified)
	}
	if err != nil {
		return err
	}

	fmt.Printf("Installing drydock %q (%s) to %s...\n", repo, desc, *serverURL)
	if err := newAPIClient(*serverURL, *token).UploadDrydockContext(ctx, repo, binary, readme); err != nil {
		return fmt.Errorf("upload drydock: %w", err)
	}
	fmt.Printf("Installed drydock %q.\n", repo)
	return nil
}

// specVersion extracts @version from a shorthand spec (a@b/c is not valid;
// the version separator is the last '@' after the repo segment).
func specVersion(spec string) string {
	if idx := strings.LastIndex(spec, "@"); idx > 0 && !strings.Contains(spec[:idx], "://") {
		// Avoid treating user@host style strings; only author/repo@ver form.
		head := spec[:idx]
		if strings.Count(head, "/") >= 1 && !strings.Contains(head, " ") {
			return strings.TrimSpace(spec[idx+1:])
		}
	}
	return ""
}

// parseDrydockSpec parses "<author>/<repo>[@version]" or a GitHub URL
// into its author and repository names.
func parseDrydockSpec(spec string) (author, repo string, err error) {
	s := strings.TrimSpace(spec)
	// Strip @version suffix for shorthand form.
	if v := specVersion(s); v != "" {
		s = strings.TrimSpace(s[:strings.LastIndex(s, "@")])
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		u, parseErr := url.Parse(s)
		if parseErr != nil {
			return "", "", fmt.Errorf("invalid drydock URL %q: %w", spec, parseErr)
		}
		parts := nonEmptySegments(u.Path)
		if len(parts) < 2 {
			return "", "", fmt.Errorf("invalid drydock URL %q: expected https://github.com/<author>/<repo>", spec)
		}
		if strings.EqualFold(u.Host, "github.com") {
			// Repo URLs may carry extra path (e.g. /tree/<branch>/...).
			author = parts[0]
			repo = strings.TrimSuffix(parts[1], ".git")
		} else {
			author = parts[len(parts)-2]
			repo = strings.TrimSuffix(parts[len(parts)-1], ".git")
		}
	} else {
		parts := strings.Split(s, "/")
		if len(parts) != 2 {
			return "", "", fmt.Errorf("invalid drydock spec %q: expected <author>/<repo> or a GitHub URL", spec)
		}
		author = strings.TrimSpace(parts[0])
		repo = strings.TrimSuffix(strings.TrimSpace(parts[1]), ".git")
	}
	if !validGitHubName(author) || !validGitHubName(repo) {
		return "", "", fmt.Errorf("invalid drydock spec %q: author and repo may contain letters, digits, '.', '_' and '-'", spec)
	}
	return author, repo, nil
}

func validGitHubName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

func nonEmptySegments(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

func fetchGitHubRelease(ctx context.Context, hc *http.Client, author, repo, version string) (githubRelease, error) {
	var endpoint string
	if version != "" {
		endpoint = fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", githubAPIBaseURL, url.PathEscape(author), url.PathEscape(repo), url.PathEscape(version))
	} else {
		endpoint = fmt.Sprintf("%s/repos/%s/%s/releases/latest", githubAPIBaseURL, url.PathEscape(author), url.PathEscape(repo))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "harbormaster-cli")

	resp, err := hc.Do(req)
	if err != nil {
		return githubRelease{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return githubRelease{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return githubRelease{}, fmt.Errorf("GitHub API %s -> HTTP %d: %s", endpoint, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return githubRelease{}, fmt.Errorf("decode GitHub release: %w", err)
	}
	return rel, nil
}

// selectReleaseAsset picks the platform binary asset from a release.
// Naming convention: <prefix>-<goos>-<goarch>[.hdp|.hbp|.exe|.tar.gz].
// The prefix is the repository name or the plugin's release name:
// drydock repositories publish harbormaster-<short> and barrelman
// repositories barrelman-<short> (the GitHub repo may be named
// barrelmen-<short>), so every variant is tried.
func selectReleaseAsset(assets []githubAsset, repo, goos, goarch string) (githubAsset, bool) {
	platform := goos + "-" + goarch
	bases := []string{fmt.Sprintf("%s-%s", repo, platform)}
	for _, short := range pluginShortNames(repo) {
		bases = append(bases,
			fmt.Sprintf("harbormaster-%s-%s", short, platform),
			fmt.Sprintf("barrelman-%s-%s", short, platform),
			fmt.Sprintf("barrelmen-%s-%s", short, platform),
		)
	}
	exts := []string{"", ".hdp", ".hbp", ".exe", ".tar.gz", ".tgz"}
	seen := map[string]bool{}
	for _, base := range bases {
		if seen[base] {
			continue
		}
		seen[base] = true
		for _, ext := range exts {
			for _, a := range assets {
				if a.Name == base+ext {
					return a, true
				}
			}
		}
	}
	// Last resort: a repo-named tarball (any platform inside).
	for _, want := range []string{repo + ".tar.gz", repo + ".tgz"} {
		for _, a := range assets {
			if a.Name == want {
				return a, true
			}
		}
	}
	return githubAsset{}, false
}

// pluginShortNames returns the plugin short name when repo carries a
// known plugin prefix (drydock-ec2 -> ec2, barrelman-webhook -> webhook).
func pluginShortNames(repo string) []string {
	for _, prefix := range []string{"drydock-", "barrelmen-", "barrelman-"} {
		if short, ok := strings.CutPrefix(repo, prefix); ok && short != "" {
			return []string{short}
		}
	}
	return nil
}

func downloadBytes(ctx context.Context, hc *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "harbormaster-cli")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download %s -> HTTP %d", rawURL, resp.StatusCode)
	}
	return body, nil
}

// parseChecksums parses sha256sum-format lines: "<hex>  <filename>".
func parseChecksums(data []byte) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		if len(sum) == 64 {
			out[name] = sum
		}
	}
	return out
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// extractDrydockTarGZ extracts the plugin binary (and README if present)
// from a release tarball. Binary entry preference: exact repo/.hdp/.exe
// base name, else the first executable regular file.
func extractDrydockTarGZ(data []byte, repo string) (binary []byte, readme []byte, err error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("open tar.gz: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	wantNames := map[string]bool{repo: true, repo + ".hdp": true, repo + ".hbp": true, repo + ".exe": true}
	var fallback []byte
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read tarball: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := gopath.Base(hdr.Name)
		content, err := io.ReadAll(tr)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case wantNames[base]:
			binary = content
		case strings.EqualFold(base, "README.md"):
			readme = content
		case fallback == nil && (hdr.Mode&0o100 != 0 || strings.HasSuffix(base, ".hdp") || strings.HasSuffix(base, ".hbp") || strings.HasSuffix(base, ".exe")):
			fallback = content
		}
	}
	if binary == nil {
		binary = fallback
	}
	if binary == nil {
		return nil, nil, fmt.Errorf("no drydock binary found in tarball (expected an entry named %q, %q, or an executable file)", repo, repo+".hdp")
	}
	return binary, readme, nil
}

func downloadDrydockRelease(ctx context.Context, hc *http.Client, author, repo, version string, allowUnverified bool) (binary, readme []byte, desc string, err error) {
	rel, err := fetchGitHubRelease(ctx, hc, author, repo, version)
	if err != nil {
		return nil, nil, "", err
	}
	asset, ok := selectReleaseAsset(rel.Assets, repo, runtime.GOOS, runtime.GOARCH)
	if !ok {
		names := make([]string, 0, len(rel.Assets))
		for _, a := range rel.Assets {
			names = append(names, a.Name)
		}
		return nil, nil, "", fmt.Errorf("release %s has no asset for %s/%s (expected %q, %q, %q, or a .tar.gz); assets: %s",
			rel.TagName, runtime.GOOS, runtime.GOARCH,
			repo+"-"+runtime.GOOS+"-"+runtime.GOARCH, repo+"-"+runtime.GOOS+"-"+runtime.GOARCH+".hdp", repo+"-"+runtime.GOOS+"-"+runtime.GOARCH+".hbp",
			strings.Join(names, ", "))
	}

	data, err := downloadBytes(ctx, hc, asset.BrowserDownloadURL)
	if err != nil {
		return nil, nil, "", err
	}

	// Checksum verification (required unless explicitly waived).
	verified := false
	var checksumAsset *githubAsset
	for i := range rel.Assets {
		lower := strings.ToLower(rel.Assets[i].Name)
		if lower == "checksums.txt" || lower == "sha256sums.txt" {
			checksumAsset = &rel.Assets[i]
			break
		}
	}
	if checksumAsset != nil {
		csData, err := downloadBytes(ctx, hc, checksumAsset.BrowserDownloadURL)
		if err != nil {
			return nil, nil, "", fmt.Errorf("download checksums: %w", err)
		}
		want, ok := parseChecksums(csData)[asset.Name]
		if !ok {
			return nil, nil, "", fmt.Errorf("checksums.txt has no entry for %q", asset.Name)
		}
		if got := sha256Hex(data); !strings.EqualFold(got, want) {
			return nil, nil, "", fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset.Name, got, want)
		}
		verified = true
	} else if !allowUnverified {
		return nil, nil, "", fmt.Errorf("release %s has no checksums.txt asset; refusing unverified install (pass --allow-unverified to override)", rel.TagName)
	}

	lowerName := strings.ToLower(asset.Name)
	if strings.HasSuffix(lowerName, ".tar.gz") || strings.HasSuffix(lowerName, ".tgz") {
		binary, readme, err = extractDrydockTarGZ(data, repo)
		if err != nil {
			return nil, nil, "", err
		}
	} else {
		binary = data
		// Best-effort README asset from the same release.
		for _, a := range rel.Assets {
			if strings.EqualFold(a.Name, "README.md") {
				if rd, err := downloadBytes(ctx, hc, a.BrowserDownloadURL); err == nil {
					readme = rd
				}
				break
			}
		}
	}

	desc = fmt.Sprintf("release %s asset %s", rel.TagName, asset.Name)
	if verified {
		desc += " (sha256 verified)"
	}
	return binary, readme, desc, nil
}

// cappedWriter retains only the last limit bytes written.
type cappedWriter struct {
	buf   []byte
	limit int
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	orig := len(p)
	if len(p) > w.limit {
		p = p[len(p)-w.limit:]
		w.buf = append(w.buf[:0], p...)
		return orig, nil
	}
	w.buf = append(w.buf, p...)
	if excess := len(w.buf) - w.limit; excess > 0 {
		w.buf = append(w.buf[:0], w.buf[excess:]...)
	}
	return orig, nil
}

func (w *cappedWriter) String() string { return string(w.buf) }

func buildDrydockFromSource(ctx context.Context, author, repo, version string) (binary, readme []byte, desc string, err error) {
	tmpDir, err := os.MkdirTemp("", "km-drydock-*")
	if err != nil {
		return nil, nil, "", err
	}
	defer os.RemoveAll(tmpDir)

	repoURL := fmt.Sprintf("https://github.com/%s/%s.git", author, repo)
	cloneArgs := []string{"clone", "--depth", "1"}
	if version != "" {
		cloneArgs = append(cloneArgs, "--branch", version)
	}
	cloneArgs = append(cloneArgs, repoURL, filepath.Join(tmpDir, "repo"))
	cloneCmd := exec.CommandContext(ctx, "git", cloneArgs...)
	// Cap captured clone output (tail only) so a chatty clone
	// cannot grow memory without bound.
	cloneOut := &cappedWriter{limit: 256 << 10}
	cloneCmd.Stdout = cloneOut
	cloneCmd.Stderr = cloneOut
	if err := cloneCmd.Run(); err != nil {
		return nil, nil, "", fmt.Errorf("git clone %s: %w\n%s", repoURL, err, strings.TrimSpace(cloneOut.String()))
	}

	repoDir := filepath.Join(tmpDir, "repo")
	modDir, err := findPluginMainDir(repoDir, repo)
	if err != nil {
		return nil, nil, "", err
	}
	relDir, err := filepath.Rel(repoDir, modDir)
	if err != nil {
		return nil, nil, "", err
	}
	pkgPath := "./" + filepath.ToSlash(relDir)
	if relDir == "." {
		pkgPath = "."
	}

	outBin := filepath.Join(tmpDir, "drydock-bin")
	buildCmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", outBin, pkgPath)
	buildCmd.Dir = repoDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		return nil, nil, "", fmt.Errorf("go build %s: %w", pkgPath, err)
	}

	binary, err = os.ReadFile(outBin)
	if err != nil {
		return nil, nil, "", err
	}
	for _, candidate := range []string{filepath.Join(modDir, "README.md"), filepath.Join(repoDir, "README.md")} {
		if data, err := os.ReadFile(candidate); err == nil {
			readme = data
			break
		}
	}
	ref := version
	if ref == "" {
		ref = "HEAD"
	}
	desc = fmt.Sprintf("built from source github.com/%s/%s@%s (%s)", author, repo, ref, pkgPath)
	return binary, readme, desc, nil
}

// findPluginMainDir locates the Go module directory containing a
// package-main drydock entrypoint (root preferred, then shallowest).
func findPluginMainDir(root, repo string) (string, error) {
	type candidate struct {
		dir   string
		depth int
		score int
	}
	var candidates []candidate
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		depth := strings.Count(rel, string(os.PathSeparator))
		if rel == "." {
			depth = 0
		}
		if depth > 3 {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(path, "go.mod")); err != nil {
			return nil
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil
		}
		hasMain := false
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(path, e.Name()))
			if err == nil && strings.Contains(string(data), "package main") {
				hasMain = true
				break
			}
		}
		if !hasMain {
			return nil
		}
		score := depth * 10
		if filepath.Base(path) == repo {
			score -= 5
		}
		candidates = append(candidates, candidate{dir: path, depth: depth, score: score})
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("scan cloned repo: %w", err)
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("no Go module with a package main entrypoint found in cloned repo (looked at root and up to 3 levels deep)")
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].score < candidates[j].score })
	return candidates[0].dir, nil
}
