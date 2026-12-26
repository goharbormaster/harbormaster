// Command makebuiltinapps generates apps/builtin/** from scripts/apps/apps.yaml.
//
// This replaces the duplicated PowerShell/Bash wrappers, each of which
// embedded a copy of this generator as a here-doc/temp file. Output
// format is byte-compatible with the old generator:
//
//	go run ./cmd/tools/makebuiltinapps [-offline] [-check] [-apps id1,id2] [id1 ...]
//	scripts/make_builtin_apps.sh        (wrapper)
//	scripts/make_builtin_apps.ps1       (wrapper)
//
// -offline keeps existing icon.png files instead of downloading iconURLs
// (and falls back to generated icons for missing ones).
// -check compares generated text files with disk and exits non-zero on drift.
// -apps (repeatable and/or comma-separated) and positional app IDs build
// or check only the named apps; with no selection every app is built.
// -list prints the catalog app IDs and exits.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	// sigs.k8s.io/yaml (YAML->JSON) is used deliberately: it parses the
	// catalog's block scalars exactly as the previous generator did,
	// keeping generated output byte-identical.
	sigsyaml "sigs.k8s.io/yaml"
)

type fieldSpec struct {
	Key         string            `yaml:"key" json:"key"`
	Label       string            `yaml:"label" json:"label"`
	Labels      map[string]string `yaml:"labels" json:"labels,omitempty"`
	Type        string            `yaml:"type" json:"type"`
	Placeholder string            `yaml:"placeholder" json:"placeholder,omitempty"`
	Default     string            `yaml:"default" json:"default,omitempty"`
	Required    bool              `yaml:"required" json:"required,omitempty"`
	Options     []string          `yaml:"options" json:"options,omitempty"`
}

type appSpec struct {
	ID               string      `yaml:"id" json:"id"`
	Name             string      `yaml:"name" json:"name"`
	Version          string      `yaml:"version" json:"version"`
	Category         string      `yaml:"category" json:"category"`
	Type             string      `yaml:"type" json:"type"`
	Description      string      `yaml:"description" json:"description"`
	DefaultNamespace string      `yaml:"defaultNamespace" json:"defaultNamespace"`
	HelmRepoName     string      `yaml:"helmRepoName" json:"helmRepoName,omitempty"`
	HelmRepoURL      string      `yaml:"helmRepoURL" json:"helmRepoURL,omitempty"`
	HelmChart        string      `yaml:"helmChart" json:"helmChart,omitempty"`
	InstallScript    string      `yaml:"installScript" json:"installScript,omitempty"`
	Requires         []string    `yaml:"requires" json:"requires,omitempty"`
	Suggests         []string    `yaml:"suggests" json:"suggests,omitempty"`
	Fields           []fieldSpec `yaml:"fields" json:"fields,omitempty"`
	Values           string      `yaml:"values" json:"values,omitempty"`
	Readme           string      `yaml:"readme" json:"readme,omitempty"`
	IconURL          string      `yaml:"iconURL" json:"iconURL,omitempty"`
	IconFile         string      `yaml:"iconFile" json:"iconFile,omitempty"`
	IconColor        string      `yaml:"iconColor" json:"iconColor,omitempty"`
}

type manifestOut struct {
	Name             string
	Version          string
	Category         string
	Type             string
	Description      string
	DefaultNamespace string
	HelmRepoName     string
	HelmRepoURL      string
	HelmChart        string
	InstallScript    string
	Requires         []string
	Suggests         []string
	Fields           []fieldSpec
}

type catalogFile struct {
	Apps []appSpec `yaml:"apps" json:"apps"`
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }

func (s *stringListFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if id := strings.TrimSpace(part); id != "" {
			*s = append(*s, id)
		}
	}
	return nil
}

func main() {
	input := flag.String("input", "scripts/apps/apps.yaml", "catalog definition file")
	outDir := flag.String("out", "apps/builtin", "output directory")
	scriptDir := flag.String("script-dir", "", "base dir for relative iconFile paths (default: input file's directory)")
	offline := flag.Bool("offline", false, "do not download icons; keep existing icon.png or generate fallback")
	check := flag.Bool("check", false, "compare generated files with disk; exit 1 on drift (writes nothing)")
	listFlag := flag.Bool("list", false, "list catalog app IDs and exit")
	var appsFlag stringListFlag
	flag.Var(&appsFlag, "apps", "app ID(s) to build/check (repeatable or comma-separated; also accepted as positional args; default: all apps)")
	flag.Parse()

	if *scriptDir == "" {
		abs, err := filepath.Abs(*input)
		if err != nil {
			fatal(err)
		}
		*scriptDir = filepath.Dir(abs)
	}

	raw, err := os.ReadFile(*input)
	if err != nil {
		fatal(fmt.Errorf("reading %s: %w", *input, err))
	}
	var catalog catalogFile
	if err := sigsyaml.Unmarshal(raw, &catalog); err != nil {
		fatal(fmt.Errorf("parsing YAML: %w", err))
	}

	if *listFlag {
		for _, app := range catalog.Apps {
			if id := strings.TrimSpace(app.ID); id != "" {
				fmt.Println(id)
			}
		}
		return
	}

	selectedApps, err := selectApps(catalog.Apps, appsFlag, flag.Args())
	if err != nil {
		fatal(err)
	}

	if *check {
		if err := checkCatalog(catalogFile{Apps: selectedApps}, *outDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("catalog in sync (%d apps)\n", len(selectedApps))
		return
	}

	for _, app := range selectedApps {
		if err := writeApp(app, *outDir, *scriptDir, *offline); err != nil {
			fatal(err)
		}
		fmt.Printf("Generated built-in app: %s -> %s\n", strings.TrimSpace(app.ID), filepath.Join(*outDir, strings.TrimSpace(app.ID)))
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// selectApps filters the catalog by app ID. Flag values (-apps, already
// split on commas by stringListFlag) and positional args (also split
// here, so `makebuiltinapps prometheus,grafana` works) are combined; an
// empty selection returns every app, preserving catalog order. Unknown
// IDs are an error so typos never silently build nothing.
func selectApps(apps []appSpec, flagged, positional []string) ([]appSpec, error) {
	wanted := make(map[string]bool)
	for _, raw := range append(append([]string{}, flagged...), positional...) {
		for _, part := range strings.Split(raw, ",") {
			if id := strings.TrimSpace(part); id != "" {
				wanted[id] = true
			}
		}
	}
	if len(wanted) == 0 {
		return apps, nil
	}
	known := make(map[string]bool, len(apps))
	for _, app := range apps {
		known[strings.TrimSpace(app.ID)] = true
	}
	var unknown []string
	for id := range wanted {
		if !known[id] {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("unknown app id(s): %s (run with -list to see available ids)", strings.Join(unknown, ", "))
	}
	selected := make([]appSpec, 0, len(wanted))
	for _, app := range apps {
		if wanted[strings.TrimSpace(app.ID)] {
			selected = append(selected, app)
		}
	}
	return selected, nil
}

func manifestFor(app appSpec) manifestOut {
	id := strings.TrimSpace(app.ID)
	return manifestOut{
		Name:             defaultStr(app.Name, id),
		Description:      app.Description,
		Category:         defaultStr(app.Category, "Built-in"),
		Type:             defaultStr(app.Type, "manifest"),
		Version:          defaultStr(app.Version, "1.0.0"),
		DefaultNamespace: defaultStr(app.DefaultNamespace, "default"),
		HelmRepoName:     app.HelmRepoName,
		HelmRepoURL:      app.HelmRepoURL,
		HelmChart:        app.HelmChart,
		InstallScript:    app.InstallScript,
		Requires:         app.Requires,
		Suggests:         app.Suggests,
		Fields:           app.Fields,
	}
}

// textFiles renders the deterministic text artifacts for one app.
func textFiles(app appSpec) map[string]string {
	manifest := manifestFor(app)
	files := map[string]string{
		"app.yaml": formatAppYAML(manifest),
	}
	if strings.TrimSpace(app.Values) != "" {
		files["values.yaml"] = strings.TrimSpace(app.Values) + "\n"
	}
	readme := strings.TrimSpace(app.Readme)
	if readme == "" {
		readme = buildDefaultReadme(manifest)
	}
	files["README.md"] = readme + "\n"
	return files
}

func checkCatalog(catalog catalogFile, outDir string) error {
	var mismatches []string
	for _, app := range catalog.Apps {
		id := strings.TrimSpace(app.ID)
		if id == "" {
			continue
		}
		appDir := filepath.Join(outDir, id)
		for name, want := range textFiles(app) {
			got, err := os.ReadFile(filepath.Join(appDir, name))
			if err != nil {
				mismatches = append(mismatches, fmt.Sprintf("%s/%s: %v", id, name, err))
				continue
			}
			if !bytes.Equal(got, []byte(want)) {
				mismatches = append(mismatches, fmt.Sprintf("%s/%s: content drift", id, name))
			}
		}
		// Stale values.yaml must not survive a catalog entry without values.
		if strings.TrimSpace(app.Values) == "" {
			if _, err := os.Stat(filepath.Join(appDir, "values.yaml")); err == nil {
				mismatches = append(mismatches, fmt.Sprintf("%s/values.yaml: stale file (catalog has no values)", id))
			}
		}
		if _, err := os.Stat(filepath.Join(appDir, "icon.png")); err != nil {
			mismatches = append(mismatches, fmt.Sprintf("%s/icon.png: missing", id))
		}
	}
	if len(mismatches) > 0 {
		return fmt.Errorf("catalog drift detected:\n  %s", strings.Join(mismatches, "\n  "))
	}
	return nil
}

func writeApp(app appSpec, outDir, scriptDir string, offline bool) error {
	id := strings.TrimSpace(app.ID)
	if id == "" {
		return nil
	}
	appDir := filepath.Join(outDir, id)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", appDir, err)
	}

	for name, content := range textFiles(app) {
		if err := os.WriteFile(filepath.Join(appDir, name), []byte(content), 0o644); err != nil {
			return fmt.Errorf("writing %s for %s: %w", name, id, err)
		}
	}
	if strings.TrimSpace(app.Values) == "" {
		// Remove stale values from a previous catalog state.
		_ = os.Remove(filepath.Join(appDir, "values.yaml"))
	}

	// Icon: URL download (unless offline) -> iconFile copy -> generated fallback.
	iconDst := filepath.Join(appDir, "icon.png")
	savedIcon := false
	if !offline && strings.TrimSpace(app.IconURL) != "" {
		if err := downloadFile(strings.TrimSpace(app.IconURL), iconDst); err == nil {
			savedIcon = true
		} else {
			fmt.Fprintf(os.Stderr, "warning: failed downloading iconURL for %s (%v), falling back\n", id, err)
		}
	}
	if !savedIcon && offline {
		if _, err := os.Stat(iconDst); err == nil {
			savedIcon = true // keep existing icon in offline mode
		}
	}
	if !savedIcon && strings.TrimSpace(app.IconFile) != "" {
		srcIcon := app.IconFile
		if !filepath.IsAbs(srcIcon) {
			srcIcon = filepath.Join(scriptDir, srcIcon)
		}
		if iconData, readErr := os.ReadFile(srcIcon); readErr == nil {
			if os.WriteFile(iconDst, iconData, 0o644) == nil {
				savedIcon = true
			}
		}
	}
	// No icon source in the catalog: keep an existing hand-maintained
	// icon.png instead of overwriting it with the generated fallback.
	if !savedIcon && strings.TrimSpace(app.IconURL) == "" && strings.TrimSpace(app.IconFile) == "" {
		if _, err := os.Stat(iconDst); err == nil {
			savedIcon = true
		}
	}
	if !savedIcon {
		if err := generateFallbackPNG(iconDst, defaultStr(app.IconColor, "#3b82f6")); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed generating fallback icon.png for %s: %v\n", id, err)
		}
	}
	return nil
}

func downloadFile(rawURL, dstPath string) error {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "HarborMaster-AppGenerator/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return fmt.Errorf("empty response body")
	}
	return os.WriteFile(dstPath, data, 0o644)
}

func generateFallbackPNG(dstPath, hexColor string) error {
	const size = 512
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	bg := color.RGBA{R: 30, G: 41, B: 59, A: 255}
	accent := parseHexColor(hexColor)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, bg)
		}
	}
	for y := 144; y < 368; y++ {
		for x := 144; x < 368; x++ {
			img.Set(x, y, accent)
		}
	}
	f, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func parseHexColor(hex string) color.RGBA {
	c := color.RGBA{R: 59, G: 130, B: 246, A: 255}
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return c
	}
	if r, err := strconv.ParseUint(hex[0:2], 16, 8); err == nil {
		c.R = uint8(r)
	}
	if g, err := strconv.ParseUint(hex[2:4], 16, 8); err == nil {
		c.G = uint8(g)
	}
	if b, err := strconv.ParseUint(hex[4:6], 16, 8); err == nil {
		c.B = uint8(b)
	}
	return c
}

func defaultStr(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func buildDefaultReadme(m manifestOut) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n\n## Package Details\n\n", m.Name, m.Description)
	fmt.Fprintf(&b, "* **Category:** `%s`\n", m.Category)
	fmt.Fprintf(&b, "* **Type:** `%s`\n", m.Type)
	fmt.Fprintf(&b, "* **Version:** `%s`\n", m.Version)
	fmt.Fprintf(&b, "* **Default Namespace:** `%s`\n", m.DefaultNamespace)
	if m.HelmRepoURL != "" {
		fmt.Fprintf(&b, "* **Helm Repository:** `%s`\n", m.HelmRepoURL)
		fmt.Fprintf(&b, "* **Helm Chart:** `%s`\n", m.HelmChart)
	}
	return b.String()
}

func formatAppYAML(m manifestOut) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\n", yamlQuoteScalar(m.Name))
	if strings.TrimSpace(m.Description) != "" {
		fmt.Fprintf(&b, "description: %s\n", yamlQuoteScalar(m.Description))
	}
	fmt.Fprintf(&b, "category: %s\n", yamlQuoteScalar(m.Category))
	fmt.Fprintf(&b, "type: %s\n", yamlQuoteScalar(m.Type))
	fmt.Fprintf(&b, "version: %s\n", yamlQuoteScalar(m.Version))
	fmt.Fprintf(&b, "defaultNamespace: %s\n", yamlQuoteScalar(m.DefaultNamespace))

	if len(m.Requires) > 0 {
		b.WriteString("requires:\n")
		for _, r := range m.Requires {
			fmt.Fprintf(&b, "  - %s\n", yamlQuoteScalar(r))
		}
	}
	if len(m.Suggests) > 0 {
		b.WriteString("suggests:\n")
		for _, s := range m.Suggests {
			fmt.Fprintf(&b, "  - %s\n", yamlQuoteScalar(s))
		}
	}
	if len(m.Fields) > 0 {
		b.WriteString("fields:\n")
		for _, f := range m.Fields {
			fmt.Fprintf(&b, "  - key: %s\n", yamlQuoteScalar(f.Key))
			fmt.Fprintf(&b, "    label: %s\n", yamlQuoteScalar(f.Label))
			if len(f.Labels) > 0 {
				b.WriteString("    labels:\n")
				keys := make([]string, 0, len(f.Labels))
				for k := range f.Labels {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					fmt.Fprintf(&b, "      %s: %s\n", yamlQuoteScalar(k), yamlQuoteScalar(f.Labels[k]))
				}
			}
			if f.Type != "" {
				fmt.Fprintf(&b, "    type: %s\n", yamlQuoteScalar(f.Type))
			}
			if strings.TrimSpace(f.Placeholder) != "" {
				fmt.Fprintf(&b, "    placeholder: %s\n", yamlQuoteScalar(f.Placeholder))
			}
			if strings.TrimSpace(f.Default) != "" {
				fmt.Fprintf(&b, "    default: %s\n", yamlQuoteScalar(f.Default))
			}
			if f.Required {
				b.WriteString("    required: true\n")
			}
			if len(f.Options) > 0 {
				b.WriteString("    options:\n")
				for _, o := range f.Options {
					fmt.Fprintf(&b, "      - %s\n", yamlQuoteScalar(o))
				}
			}
		}
	}

	if strings.TrimSpace(m.HelmRepoName) != "" {
		fmt.Fprintf(&b, "helmRepoName: %s\n", yamlQuoteScalar(m.HelmRepoName))
	}
	if strings.TrimSpace(m.HelmRepoURL) != "" {
		fmt.Fprintf(&b, "helmRepoURL: %s\n", yamlQuoteScalar(m.HelmRepoURL))
	}
	if strings.TrimSpace(m.HelmChart) != "" {
		fmt.Fprintf(&b, "helmChart: %s\n", yamlQuoteScalar(m.HelmChart))
	}

	if strings.TrimSpace(m.InstallScript) != "" {
		b.WriteString("\ninstallScript: |\n")
		script := strings.ReplaceAll(strings.TrimRight(m.InstallScript, "\r\n"), "\r\n", "\n")
		for _, line := range strings.Split(script, "\n") {
			if strings.TrimSpace(line) == "" {
				b.WriteString("\n")
			} else {
				fmt.Fprintf(&b, "  %s\n", line)
			}
		}
	}
	return b.String()
}

func yamlQuoteScalar(val string) string {
	v := strings.TrimSpace(val)
	if v == "" {
		return `""`
	}
	if strings.ContainsAny(v, ":#{}[]&*!|>'\"%@`") || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "?") {
		escaped := strings.ReplaceAll(v, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return v
}
