package apps

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"text/template"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/proc"
	"go.yaml.in/yaml/v2"
	sigsyaml "sigs.k8s.io/yaml"
)

const (
	maxExtractFileSize  = 100 << 20   // 100 MB per file inside archive
	maxExtractTotalSize = 512 << 20   // 512 MB total extracted (decompression-bomb guard)
	maxExtractFiles     = 10000       // max files in one archive
	maxScannerLineSize  = 1024 * 1024 // 1 MB max log line from CLI tools
	maxParentDepth      = 4
	// maxCmdOutputBytes caps runCmd's retained combined output; only
	// the tail (last bytes) is kept so a chatty CLI tool cannot OOM us.
	maxCmdOutputBytes = 1 << 20 // 1 MiB
)

var cachedDefaultIconDataURL = sync.OnceValue(buildDefaultAppIconSVG)

type inspectState struct {
	fallbackID   string
	hasChart     bool
	hasKustomize bool
	explicitType bool
}

// --- Directory & Archive Scanning ---

func scanAppsDirectory(dir string, builtIn bool, skipNames map[string]bool) []AppPackage {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	pkgs := make([]AppPackage, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if skipNames[name] || strings.HasPrefix(name, ".") {
			continue
		}

		fullPath := filepath.Join(dir, name)
		var pkg AppPackage
		var parseErr error

		switch {
		case entry.IsDir():
			pkg, parseErr = inspectAppDir(fullPath, builtIn)
			if parseErr == nil && !builtIn {
				pkg.Category = "Custom App"
			}

		case isArchiveFilename(name):
			pkg, parseErr = inspectTgzPackage(fullPath)
			pkg.BuiltIn = builtIn

		default:
			continue
		}

		if parseErr == nil {
			pkgs = append(pkgs, pkg)
		}
	}

	return pkgs
}

func inspectAppDir(dirPath string, builtIn bool) (AppPackage, error) {
	id := filepath.Base(dirPath)
	pkg := newBaseAppPackage(id, "Built-in", builtIn, dirPath)

	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return pkg, err
	}

	state := &inspectState{fallbackID: id}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fullFile := filepath.Join(dirPath, entry.Name())
		if err := processAppFile(&pkg, state, entry.Name(), func() ([]byte, error) {
			return os.ReadFile(fullFile)
		}); err != nil {
			return pkg, fmt.Errorf("%s: %w", fullFile, err)
		}
	}

	finalizeAppPackage(&pkg, state)
	return pkg, nil
}

func inspectTgzPackage(archivePath string) (AppPackage, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return AppPackage{}, err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return AppPackage{}, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	baseName := trimArchiveExt(filepath.Base(archivePath))
	pkg := newBaseAppPackage(baseName, "Custom Package", false, archivePath)
	state := &inspectState{fallbackID: baseName}

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return AppPackage{}, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}

		clean := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		parts := strings.Split(clean, "/")
		// Only inspect files at archive root or inside top-level package folder (ignore subcharts)
		if len(parts) > 2 {
			continue
		}

		fileName := parts[len(parts)-1]
		if err := processAppFile(&pkg, state, fileName, func() ([]byte, error) {
			return io.ReadAll(io.LimitReader(tr, maxExtractFileSize))
		}); err != nil {
			return AppPackage{}, fmt.Errorf("%s in %s: %w", fileName, filepath.Base(archivePath), err)
		}
	}

	finalizeAppPackage(&pkg, state)
	if pkg.Description == "" {
		pkg.Description = fmt.Sprintf("Packaged %s bundle (%s)", strings.ToUpper(pkg.Type), filepath.Base(archivePath))
	}

	return pkg, nil
}

func extractTgz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	tr := tar.NewReader(gzr)

	var totalWritten int64
	fileCount := 0

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		target := filepath.Join(destDir, filepath.Clean("/"+hdr.Name))
		// Prevent Zip Slip path traversal outside destDir
		if !strings.HasPrefix(target+string(os.PathSeparator), cleanDest) && target != filepath.Clean(destDir) {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if isAppMetadataFilename(filepath.Base(target)) {
				continue
			}
			fileCount++
			if fileCount > maxExtractFiles {
				return fmt.Errorf("archive exceeds maximum file count (%d)", maxExtractFiles)
			}
			n, err := writeExtractedFile(target, tr)
			if err != nil {
				return err
			}
			totalWritten += n
			if totalWritten > maxExtractTotalSize {
				return fmt.Errorf("archive exceeds maximum total extracted size (%d bytes)", maxExtractTotalSize)
			}
		}
	}

	return nil
}

func writeExtractedFile(target string, r io.Reader) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return 0, err
	}
	outFile, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return 0, err
	}
	defer outFile.Close()

	// Read one byte past the per-file cap so oversized files error out
	// instead of being silently truncated.
	n, err := io.Copy(outFile, io.LimitReader(r, maxExtractFileSize+1))
	if err != nil {
		return n, err
	}
	if n > maxExtractFileSize {
		return n, fmt.Errorf("extracted file %q exceeds maximum size (%d bytes)", filepath.Base(target), maxExtractFileSize)
	}
	return n, nil
}

// --- Package Metadata & Template Helpers ---

func newBaseAppPackage(id, category string, builtIn bool, archivePath string) AppPackage {
	return AppPackage{
		ID:               id,
		Name:             id,
		Version:          "1.0.0",
		Category:         category,
		Type:             "manifest",
		BuiltIn:          builtIn,
		DefaultNamespace: "default",
		ArchivePath:      archivePath,
	}
}

func processAppFile(pkg *AppPackage, state *inspectState, fileName string, readBytes func() ([]byte, error)) error {
	lower := strings.ToLower(fileName)

	switch {
	case strings.HasPrefix(lower, "icon.") || strings.HasPrefix(lower, "logo."):
		if imgBytes, err := readBytes(); err == nil {
			pkg.IconDataURL = fmt.Sprintf("data:%s;base64,%s", detectIconMime(lower), base64.StdEncoding.EncodeToString(imgBytes))
		}

	case lower == "readme.md":
		if mdBytes, err := readBytes(); err == nil {
			pkg.Readme = string(mdBytes)
		}

	case lower == "app.yaml" || lower == "app.yml":
		metaBytes, err := readBytes()
		if err != nil {
			return fmt.Errorf("read metadata: %w", err)
		}
		if err := applyAppMeta(pkg, metaBytes, &state.explicitType); err != nil {
			return fmt.Errorf("parse metadata: %w", err)
		}

	case lower == "chart.yaml":
		state.hasChart = true
		if chartBytes, err := readBytes(); err == nil {
			applyChartMeta(pkg, chartBytes, state.fallbackID)
		}

	case lower == "values.yaml":
		if valBytes, err := readBytes(); err == nil {
			pkg.DefaultValues = string(valBytes)
		}

	case lower == "kustomization.yaml" || lower == "kustomization.yml":
		state.hasKustomize = true
	}

	return nil
}

func finalizeAppPackage(pkg *AppPackage, state *inspectState) {
	if !state.explicitType {
		if state.hasChart || pkg.HelmRepoURL != "" {
			pkg.Type = "helm"
		} else if state.hasKustomize {
			pkg.Type = "kustomize"
		}
	}

	if pkg.IconDataURL == "" {
		pkg.IconDataURL = cachedDefaultIconDataURL()
	}
}

func applyAppMeta(pkg *AppPackage, metaBytes []byte, explicitType *bool) error {
	sanitized := bytes.ReplaceAll(metaBytes, []byte("\t"), []byte("  "))

	var meta appManifestMeta
	if err := yaml.Unmarshal(sanitized, &meta); err != nil {
		return err
	}
	if meta.Name != "" {
		pkg.Name = meta.Name
	}
	if meta.Version != "" {
		pkg.Version = meta.Version
	}
	if meta.Category != "" {
		pkg.Category = meta.Category
	}
	if meta.Type != "" {
		pkg.Type = meta.Type
		*explicitType = true
	}
	if meta.Description != "" {
		pkg.Description = meta.Description
	}
	if meta.DefaultNamespace != "" {
		pkg.DefaultNamespace = meta.DefaultNamespace
	}
	if meta.HelmRepoName != "" {
		pkg.HelmRepoName = meta.HelmRepoName
	}
	if meta.HelmRepoURL != "" {
		pkg.HelmRepoURL = meta.HelmRepoURL
	}
	if meta.HelmChart != "" {
		pkg.HelmChart = meta.HelmChart
	}
	if meta.InstallScript != "" {
		pkg.InstallScript = meta.InstallScript
	}
	if len(meta.Requires) > 0 {
		pkg.Requires = append([]string(nil), meta.Requires...)
	}
	if len(meta.Suggests) > 0 {
		pkg.Suggests = append([]string(nil), meta.Suggests...)
	}
	if len(meta.Fields) > 0 {
		pkg.Fields = append([]AppFieldSchema(nil), meta.Fields...)
	}
	return nil
}

func applyChartMeta(pkg *AppPackage, chartBytes []byte, fallbackID string) {
	var cm struct {
		Name        string `json:"name" yaml:"name"`
		Version     string `json:"version" yaml:"version"`
		Description string `json:"description" yaml:"description"`
	}
	if yaml.Unmarshal(chartBytes, &cm) != nil {
		return
	}
	if cm.Name != "" && pkg.Name == fallbackID {
		pkg.Name = cm.Name
	}
	if cm.Version != "" && pkg.Version == "1.0.0" {
		pkg.Version = cm.Version
	}
	if cm.Description != "" && pkg.Description == "" {
		pkg.Description = cm.Description
	}
}

func renderValuesFile(valuesYAML string, rec model.ClusterRecord, fields map[string]string) (string, error) {
	recFields := map[string]any{
		"Name":   rec.Name,
		"Domain": rec.Domain,
		"Nodes":  rec.Nodes,
		"Fields": fields,
	}

	// `quote` YAML-safely double-quotes a string value (Go-syntax
	// quoting is YAML-compatible) — required for secret-ish field
	// values that may contain quotes, colons or leading specials.
	tmpl, err := template.New("tmpl").Option("missingkey=error").
		Funcs(template.FuncMap{"quote": strconv.Quote}).
		Parse(valuesYAML)
	if err != nil {
		return "", fmt.Errorf("parse values template: %w", err)
	}

	var tmplExecuted strings.Builder
	if err := tmpl.Execute(&tmplExecuted, recFields); err != nil {
		return "", fmt.Errorf("execute values template: %w", err)
	}

	return writeTempValues(tmplExecuted.String())
}

func writeTempValues(valuesYAML string) (string, error) {
	tmpVal, err := os.CreateTemp("", "km-values-*.yaml")
	if err != nil {
		return "", err
	}
	if _, err := tmpVal.WriteString(valuesYAML); err != nil {
		_ = tmpVal.Close()
		_ = os.Remove(tmpVal.Name())
		return "", err
	}
	if err := tmpVal.Close(); err != nil {
		_ = os.Remove(tmpVal.Name())
		return "", err
	}
	return tmpVal.Name(), nil
}

func decodeHelmReleaseMetadata(encoded []byte) (chartFull, chartVersion, appVersion string) {
	if len(encoded) == 0 {
		return "", "", ""
	}
	raw := encoded
	if decoded, err := base64.StdEncoding.DecodeString(string(encoded)); err == nil {
		raw = decoded
	}

	gzr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", "", ""
	}
	defer gzr.Close()

	jsonBytes, err := io.ReadAll(gzr)
	if err != nil {
		return "", "", ""
	}

	var payload helmReleasePayload
	if err := json.Unmarshal(jsonBytes, &payload); err != nil {
		return "", "", ""
	}

	meta := payload.Chart.Metadata
	if meta.Name != "" && meta.Version != "" {
		chartFull = fmt.Sprintf("%s-%s", meta.Name, meta.Version)
	} else {
		chartFull = meta.Name
	}

	return chartFull, meta.Version, meta.AppVersion
}

// tailBuffer is a bounded io.Writer that retains only the most
// recent limit bytes, discarding older head bytes beyond the cap. It
// backs onto a ring buffer that grows (up to limit) only as needed.
// Safe for concurrent use: exec may copy stdout and stderr from
// separate goroutines when they are distinct writers.
type tailBuffer struct {
	mu     sync.Mutex
	buf    []byte // ring storage; len(buf) <= limit, grows on demand
	limit  int
	start  int // index of the oldest retained byte
	length int
}

func newTailBuffer(limit int) *tailBuffer {
	if limit < 0 {
		limit = 0
	}
	return &tailBuffer{limit: limit}
}

// growRing resizes the ring to newCap (<= limit), linearizing the
// retained bytes to the front. Caller holds mu and ensures
// newCap >= needed.
func (b *tailBuffer) growRing(newCap int) {
	if newCap <= len(b.buf) {
		return
	}
	nb := make([]byte, newCap)
	if b.length > 0 {
		first := min(b.length, len(b.buf)-b.start)
		copy(nb, b.buf[b.start:b.start+first])
		if first < b.length {
			copy(nb[first:], b.buf[:b.length-first])
		}
	}
	b.buf = nb
	b.start = 0
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 || b.limit == 0 {
		return n, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if n >= b.limit {
		if len(b.buf) < b.limit {
			b.buf = make([]byte, b.limit)
		}
		copy(b.buf, p[n-b.limit:])
		b.start = 0
		b.length = b.limit
		return n, nil
	}

	needed := b.length + n
	if needed > b.limit {
		needed = b.limit
	}
	if needed > len(b.buf) {
		newCap := max(needed, 2*len(b.buf))
		if len(b.buf) == 0 {
			newCap = max(needed, min(b.limit, 8192))
		}
		if newCap > b.limit {
			newCap = b.limit
		}
		b.growRing(newCap)
	}

	capLen := len(b.buf)
	pos := (b.start + b.length) % capLen
	first := min(n, capLen-pos)
	copy(b.buf[pos:pos+first], p[:first])
	if first < n {
		copy(b.buf[:n-first], p[first:])
	}
	if b.length+n > b.limit {
		b.start = (b.start + b.length + n - b.limit) % capLen
		b.length = b.limit
	} else {
		b.length += n
	}
	return n, nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.length == 0 {
		return ""
	}
	if b.start+b.length <= len(b.buf) {
		return string(b.buf[b.start : b.start+b.length])
	}
	var sb strings.Builder
	sb.Grow(b.length)
	sb.Write(b.buf[b.start:])
	sb.Write(b.buf[:b.length-(len(b.buf)-b.start)])
	return sb.String()
}

func runCmd(ctx context.Context, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	proc.Hide(cmd)
	cmd.Env = env
	// CombinedOutput equivalent with a tail-capped buffer: stdout and
	// stderr both go to the same capped writer, preserving the
	// interleaved output and error text that callers surface.
	out := newTailBuffer(maxCmdOutputBytes)
	cmd.Stdout = out
	cmd.Stderr = out
	err := cmd.Run()
	return out.String(), err
}

func runCmdStream(ctx context.Context, env []string, logFn func(string), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	proc.Hide(cmd)
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		return err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), maxScannerLineSize)
	for scanner.Scan() {
		if logFn != nil {
			logFn(scanner.Text())
		}
	}

	waitErr := cmd.Wait()
	if err := scanner.Err(); err != nil && waitErr == nil {
		return err
	}
	return waitErr
}

func isArchiveFilename(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar.gz")
}

func trimArchiveExt(filename string) string {
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"):
		return filename[:len(filename)-len(".tar.gz")]
	case strings.HasSuffix(lower, ".tgz"):
		return filename[:len(filename)-len(".tgz")]
	default:
		return filename
	}
}

func isAppMetadataFilename(filename string) bool {
	lower := strings.ToLower(filename)
	return lower == "readme.md" ||
		lower == "app.yaml" ||
		lower == "app.yml" ||
		strings.HasPrefix(lower, "icon.") ||
		strings.HasPrefix(lower, "logo.")
}

func detectIconMime(lowerName string) string {
	switch {
	case strings.HasSuffix(lowerName, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(lowerName, ".jpg"), strings.HasSuffix(lowerName, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lowerName, ".webp"):
		return "image/webp"
	default:
		return "image/png"
	}
}

func buildDefaultAppIconSVG() string {
	svg := `<svg xmlns="` + "http://w3.org" + `" width="64" height="64" viewBox="0 0 24 24" fill="none"><rect width="24" height="24" rx="5" fill="#1e293b"/><path d="M12 3.5L19.36 7.75V16.25L12 20.5L4.64 16.25V7.75L12 3.5Z" stroke="#60a5fa" stroke-width="1.6" stroke-linejoin="round"/><path d="M12 20.5V12M12 12L19.36 7.75M12 12L4.64 7.75" stroke="#60a5fa" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/><circle cx="12" cy="12" r="2" fill="#93c5fd"/></svg>`
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
}

func resolveAppsDirectory(appsDir string) string {
	if _, err := os.Stat(appsDir); !os.IsNotExist(err) {
		return appsDir
	}

	dir, err := os.Getwd()
	if err != nil {
		return appsDir
	}

	for range maxParentDepth {
		candidate := filepath.Join(dir, appsDir)
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return appsDir
}

func isValidCustomAppName(name string) bool {
	return name != "" &&
		name != "." &&
		name != ".." &&
		name != builtinDirName &&
		!strings.HasPrefix(name, ".")
}

func sanitizeIconExt(rawExt string) string {
	ext := strings.ToLower(strings.TrimSpace(rawExt))
	switch ext {
	case ".png", ".svg", ".jpg", ".jpeg", ".webp":
		return ext
	default:
		return ".png"
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func emitLog(logFn func(string), msg string) {
	if logFn != nil {
		logFn(msg)
	}
}

// helmIsolatedEnv gives one install its own HELM_CONFIG_HOME/CACHE_HOME
// so concurrent installs on different clusters do not race on the shared
// `helm repo add/update` state in the operator's home directory.
func helmIsolatedEnv(env []string) ([]string, func(), error) {
	dir, err := os.MkdirTemp("", "km-helm-*")
	if err != nil {
		return nil, nil, err
	}
	filtered := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if strings.HasPrefix(kv, "HELM_CONFIG_HOME=") || strings.HasPrefix(kv, "HELM_CACHE_HOME=") {
			continue
		}
		filtered = append(filtered, kv)
	}
	filtered = append(filtered,
		"HELM_CONFIG_HOME="+filepath.Join(dir, "config"),
		"HELM_CACHE_HOME="+filepath.Join(dir, "cache"),
	)
	return filtered, func() { _ = os.RemoveAll(dir) }, nil
}

// isOCIChartRef reports whether a Helm chart or repository reference points
// at an OCI registry (oci://...). OCI charts are pulled directly by Helm and
// have no repository index to add or update.
func isOCIChartRef(ref string) bool {
	return strings.HasPrefix(strings.TrimSpace(ref), "oci://")
}

func installRemoteHelmChartStream(ctx context.Context, env []string, target AppPackage, repoURL, imageMirror, release, ns, valuesYAML, version string, rec model.ClusterRecord, logFn func(string), fields map[string]string) error {
	isoEnv, cleanup, err := helmIsolatedEnv(env)
	if err != nil {
		return err
	}
	defer cleanup()
	env = isoEnv

	repoName := firstNonEmpty(target.HelmRepoName, target.ID)
	if strings.TrimSpace(repoURL) == "" {
		repoURL = target.HelmRepoURL
	}

	// OCI registries are not Helm chart repositories: there is no index to
	// add or update, and Helm pulls the oci:// chart reference directly.
	if !isOCIChartRef(target.HelmChart) && !isOCIChartRef(repoURL) {
		emitLog(logFn, fmt.Sprintf("$ helm repo add %s %s --force-update", repoName, repoURL))
		if err := runCmdStream(ctx, env, logFn, "helm", "repo", "add", repoName, repoURL, "--force-update"); err != nil {
			return fmt.Errorf("helm repo add failed: %w", err)
		}

		emitLog(logFn, fmt.Sprintf("$ helm repo update %s", repoName))
		if err := runCmdStream(ctx, env, logFn, "helm", "repo", "update", repoName); err != nil {
			return fmt.Errorf("helm repo update failed: %w", err)
		}
	}

	args, cleanupArgs, err := buildHelmUpgradeArgs(release, target.HelmChart, ns, valuesYAML, version, rec, imageMirror, fields)
	if err != nil {
		return err
	}
	defer cleanupArgs()

	emitLog(logFn, fmt.Sprintf("$ helm %s", strings.Join(args, " ")))
	return runCmdStream(ctx, env, logFn, "helm", args...)
}

// installLocalPackageStream installs a local package streaming output to
// logFn (the single implementation behind both sync and async installs).
func installLocalPackageStream(ctx context.Context, env []string, target AppPackage, release, ns, valuesYAML string, rec model.ClusterRecord, imageMirror string, logFn func(string), fields map[string]string, resolve SecretResolver) error {
	_, err := installLocalPackageInternal(ctx, env, target, release, ns, valuesYAML, rec, imageMirror, logFn, fields, resolve)
	return err
}

func installLocalPackageInternal(ctx context.Context, env []string, target AppPackage, release, ns, valuesYAML string, rec model.ClusterRecord, imageMirror string, logFn func(string), fields map[string]string, resolve SecretResolver) (string, error) {
	info, err := os.Stat(target.ArchivePath)
	if err != nil {
		return "", fmt.Errorf("app path %q not accessible: %w", target.ArchivePath, err)
	}

	if target.Type == "helm" {
		if logFn != nil {
			args, cleanup, err := buildHelmUpgradeArgs(release, target.ArchivePath, ns, valuesYAML, "", rec, imageMirror, fields)
			if err != nil {
				return "", err
			}
			defer cleanup()
			emitLog(logFn, fmt.Sprintf("$ helm %s", strings.Join(args, " ")))
			return "", runCmdStream(ctx, env, logFn, "helm", args...)
		}
		return runHelmUpgradeInstall(ctx, env, release, target.ArchivePath, ns, valuesYAML, rec, imageMirror, fields)
	}

	workDir := target.ArchivePath
	if !info.IsDir() {
		tmpDir, err := os.MkdirTemp("", "km-pkg-*")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmpDir)

		if err := extractTgz(target.ArchivePath, tmpDir); err != nil {
			return "", err
		}
		workDir = tmpDir
	}

	// Render + label-inject manifests so the install can be inventoried
	// and deleted by selector later (see UninstallManifestApp).
	renderedPath, cleanupRendered, err := renderManifestsForApply(ctx, env, target, workDir, release, resolve)
	if err != nil {
		return "", err
	}
	defer cleanupRendered()

	if logFn != nil {
		_ = runCmdStream(ctx, env, logFn, "kubectl", "create", "namespace", ns)
		emitLog(logFn, fmt.Sprintf("$ kubectl apply -n %s -f %s", ns, renderedPath))
		return "", runCmdStream(ctx, env, logFn, "kubectl", "apply", "-n", ns, "-f", renderedPath)
	}

	_, _ = runCmd(ctx, env, "kubectl", "create", "namespace", ns)
	return runCmd(ctx, env, "kubectl", "apply", "-n", ns, "-f", renderedPath)
}

// managedLabels returns the tracking labels stamped on every manifest /
// kustomize resource installed by HarborMaster. The app version (the
// target's catalog Version when present) tags the instance so the
// Update tab can tell which catalog version is currently applied.
func managedLabels(target AppPackage, release string) map[string]string {
	labels := map[string]string{
		LabelManagedBy: ManagedByValue,
		LabelApp:       target.ID,
		LabelRelease:   release,
	}
	if v := strings.TrimSpace(target.Version); v != "" {
		labels[LabelAppVersion] = v
	}
	return labels
}

// renderManifestsForApply renders the app's manifests (kubectl kustomize
// for kustomize apps, raw YAML files for manifest apps), injects the
// tracking labels into every document, and writes a temp file to apply.
func renderManifestsForApply(ctx context.Context, env []string, target AppPackage, workDir, release string, resolve SecretResolver) (string, func(), error) {
	var docs string
	if target.Type == "kustomize" {
		out, err := runCmd(ctx, env, "kubectl", "kustomize", workDir)
		if err != nil {
			return "", nil, fmt.Errorf("render kustomize %s: %w (output: %s)", workDir, err, strings.TrimSpace(out))
		}
		docs = out
	} else {
		var files []string
		info, err := os.Stat(workDir)
		if err != nil {
			return "", nil, err
		}
		if !info.IsDir() {
			files = []string{workDir}
		} else {
			err = filepath.Walk(workDir, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				if info.IsDir() {
					return nil
				}
				lower := strings.ToLower(info.Name())
				if lower != "kustomization.yaml" && lower != "kustomization.yml" && lower != "kustomization" &&
					(strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml")) {
					files = append(files, path)
				}
				return nil
			})
			if err != nil {
				return "", nil, err
			}
		}
		var sb strings.Builder
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				return "", nil, err
			}
			sb.Write(data)
			sb.WriteString("\n---\n")
		}
		docs = sb.String()
	}

	// Quartermaster templates in rendered manifests ({{ Quartermaster.x }} /
	// {{ qm:<id> }}), resolved server-side like Helm values.
	docs, err := renderSecretRefs(ctx, docs, resolve)
	if err != nil {
		return "", nil, fmt.Errorf("manifests for %s: %w", target.ID, err)
	}
	labeled, err := injectManifestLabels(docs, managedLabels(target, release))
	if err != nil {
		return "", nil, fmt.Errorf("label manifests for %s: %w", target.ID, err)
	}
	if strings.TrimSpace(labeled) == "" {
		return "", nil, fmt.Errorf("app %q produced no manifests", target.ID)
	}

	tmpFile, err := os.CreateTemp("", "km-manifest-*.yaml")
	if err != nil {
		return "", nil, err
	}
	if _, err := tmpFile.WriteString(labeled); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpFile.Name())
		return "", nil, err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpFile.Name())
		return "", nil, err
	}
	return tmpFile.Name(), func() { _ = os.Remove(tmpFile.Name()) }, nil
}

// injectManifestLabels stamps labels on every YAML document (expanding
// List items) so labeled objects can be listed/deleted later.
func injectManifestLabels(docsYAML string, labels map[string]string) (string, error) {
	normalized := strings.ReplaceAll(docsYAML, "\r\n", "\n")
	var out []string
	var current []string
	flush := func() error {
		doc := strings.TrimSpace(strings.Join(current, "\n"))
		current = nil
		if doc == "" {
			return nil
		}
		var obj map[string]any
		if err := sigsyaml.Unmarshal([]byte(doc), &obj); err != nil {
			return fmt.Errorf("parse manifest document: %w", err)
		}
		if obj == nil {
			return nil
		}
		if kind, _ := obj["kind"].(string); kind == "List" {
			if items, ok := obj["items"].([]any); ok {
				for _, item := range items {
					if itemMap, ok := item.(map[string]any); ok {
						injectLabelsInto(itemMap, labels)
					}
				}
			}
		} else {
			injectLabelsInto(obj, labels)
		}
		encoded, err := sigsyaml.Marshal(obj)
		if err != nil {
			return fmt.Errorf("marshal labeled manifest: %w", err)
		}
		out = append(out, strings.TrimSpace(string(encoded)))
		return nil
	}
	for _, line := range strings.Split(normalized, "\n") {
		if strings.TrimSpace(line) == "---" {
			if err := flush(); err != nil {
				return "", err
			}
			continue
		}
		current = append(current, line)
	}
	if err := flush(); err != nil {
		return "", err
	}
	return strings.Join(out, "\n---\n") + "\n", nil
}

func injectLabelsInto(obj map[string]any, labels map[string]string) {
	meta, ok := obj["metadata"].(map[string]any)
	if !ok {
		meta = map[string]any{}
		obj["metadata"] = meta
	}
	lbls, ok := meta["labels"].(map[string]any)
	if !ok {
		lbls = map[string]any{}
		meta["labels"] = lbls
	}
	for k, v := range labels {
		lbls[k] = v
	}
}

func runHelmUpgradeInstall(ctx context.Context, env []string, release, chartRef, ns, valuesYAML string, rec model.ClusterRecord, imageMirror string, fields map[string]string) (string, error) {
	args, cleanup, err := buildHelmUpgradeArgs(release, chartRef, ns, valuesYAML, "", rec, imageMirror, fields)
	if err != nil {
		return "", err
	}
	defer cleanup()

	return runCmd(ctx, env, "helm", args...)
}

func buildHelmUpgradeArgs(release, chartRef, ns, valuesYAML, version string, rec model.ClusterRecord, imageMirror string, fields map[string]string) ([]string, func(), error) {
	args := []string{
		"upgrade", "--install", release, chartRef,
		"--namespace", ns, "--create-namespace",
	}

	// Chart version pin (remote repository charts only; "" = latest).
	if v := strings.TrimSpace(version); v != "" {
		args = append(args, "--version", v)
	}

	// Repository-settings image mirror: conventional global.imageRegistry
	// knob honoured by most charts (harmless where unsupported).
	if strings.TrimSpace(imageMirror) != "" {
		args = append(args, "--set", "global.imageRegistry="+strings.TrimSpace(imageMirror))
	}

	if strings.TrimSpace(valuesYAML) == "" {
		return args, func() {}, nil
	}

	tmpVal, err := renderValuesFile(valuesYAML, rec, fields)
	if err != nil {
		return nil, nil, err
	}

	args = append(args, "-f", tmpVal)
	return args, func() { _ = os.Remove(tmpVal) }, nil
}
