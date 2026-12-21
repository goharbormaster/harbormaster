// Command buildplugins builds every drydock plugin under src/plugins
// for the requested GOOS/GOARCH targets into plugins/<category>/<os>/<arch>/,
// replacing the duplicated build_plugins.sh / build_plugins.ps1 scripts.
//
//	go run ./cmd/tools/buildplugins [-platforms linux/amd64,windows/amd64]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"golang.org/x/sync/errgroup"
)

func main() {
	srcDir := flag.String("src", "src/plugins", "plugins source root (contains category dirs)")
	outDir := flag.String("out", "plugins", "output root")
	platformsFlag := flag.String("platforms", "linux/amd64,linux/arm64,windows/amd64,windows/arm64,darwin/amd64,darwin/arm64", "comma-separated GOOS/GOARCH targets")
	flag.Parse()

	platforms := splitList(*platformsFlag)
	if len(platforms) == 0 {
		fatal(fmt.Errorf("no platforms given"))
	}
	// Always create the output root, even when skipping below: the
	// Docker runtime stage COPYs it unconditionally.
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatal(err)
	}

	// Plugin sources live in their own repositories (gitignored local
	// checkouts), so a fresh CI/Docker build context may not have the
	// source root at all. Skip gracefully instead of failing the build;
	// published images simply ship without bundled plugin binaries.
	if _, err := os.Stat(*srcDir); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "warning: plugin source directory %s not found — skipping plugin build (binaries ship from the plugin repos' own releases)\n", *srcDir)
		fmt.Println("No plugin sources to build; skipping.")
		return
	}

	categories, err := readDirs(*srcDir)
	if err != nil {
		fatal(err)
	}
	if len(categories) == 0 {
		fmt.Fprintf(os.Stderr, "warning: no plugin categories found under %s — skipping plugin build\n", *srcDir)
		fmt.Println("No plugin sources to build; skipping.")
		return
	}
	for _, category := range categories {
		if err := buildCategory(*srcDir, *outDir, category, platforms); err != nil {
			fatal(err)
		}
	}
	fmt.Println("All plugins built successfully.")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func readDirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func buildCategory(srcDir, outDir, category string, platforms []string) error {
	categoryOut := filepath.Join(outDir, category)
	categorySrc := filepath.Join(srcDir, category)

	// Clean previous outputs (except a category-level README.md).
	if err := cleanCategoryOut(categoryOut); err != nil {
		return err
	}

	pluginDirs, err := readDirs(categorySrc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: source directory not found: %s\n", categorySrc)
		return nil
	}

	fmt.Printf("Building %s plugins...\n", category)
	// Builds are independent go invocations: run them in parallel, capped
	// at the CPU count (each go build is itself parallel).
	g, _ := errgroup.WithContext(context.Background())
	g.SetLimit(runtime.GOMAXPROCS(0))
	for _, pluginName := range pluginDirs {
		pluginPath := filepath.Join(categorySrc, pluginName)
		for _, platform := range platforms {
			parts := strings.SplitN(platform, "/", 2)
			if len(parts) != 2 {
				return fmt.Errorf("invalid platform %q (expected GOOS/GOARCH)", platform)
			}
			goos, goarch := parts[0], parts[1]
			targetDir := filepath.Join(categoryOut, goos, goarch)
			if err := os.MkdirAll(targetDir, 0o755); err != nil {
				return err
			}
			ext := ".hdp"
			if category == "barrelmen" {
				ext = ".hbp"
			}
			outBinary := filepath.Join(targetDir, pluginName+ext)
			name, src, out := pluginName, pluginPath, outBinary
			g.Go(func() error {
				fmt.Printf(" -> Building %s for %s/%s\n", name, goos, goarch)
				if err := goBuild(src, out, goos, goarch); err != nil {
					return fmt.Errorf("go build failed for %s (%s/%s): %w", name, goos, goarch, err)
				}
				readmeSrc := filepath.Join(src, "README.md")
				if data, err := os.ReadFile(readmeSrc); err == nil {
					if err := os.WriteFile(filepath.Join(targetDir, name+".md"), data, 0o644); err != nil {
						return err
					}
				}
				return nil
			})
		}
	}
	return g.Wait()
}

func cleanCategoryOut(categoryOut string) error {
	entries, err := os.ReadDir(categoryOut)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.Name() == "README.md" && !e.IsDir() {
			continue
		}
		if err := os.RemoveAll(filepath.Join(categoryOut, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func goBuild(srcDir, outBinary, goos, goarch string) error {
	// Build from inside the plugin directory: plugins may be
	// separate Go modules (git submodules with their own go.mod),
	// which the parent module's ./... patterns cannot build.
	absOut, err := filepath.Abs(outBinary)
	if err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", absOut, ".")
	cmd.Dir = srcDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	env := filteredEnv(map[string]string{
		"CGO_ENABLED": "0",
		"GOOS":        goos,
		"GOARCH":      goarch,
	})
	cmd.Env = env
	return cmd.Run()
}

func filteredEnv(overrides map[string]string) []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+len(overrides))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if _, overridden := overrides[key]; overridden {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}
