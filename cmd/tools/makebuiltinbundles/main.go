// Command makebuiltinbundles generates bundles/builtin/** from
// scripts/bundles/bundles.yaml.
//
//	go run ./cmd/tools/makebuiltinbundles [-check] [-input scripts/bundles/bundles.yaml] [-out bundles/builtin]
//	scripts/make_builtin_bundles.sh       (wrapper)
//	scripts/make_builtin_bundles.ps1      (wrapper)
//
// Each bundle becomes bundles/builtin/<id>/bundle.yaml (plus README.md when
// the definition carries a readme). -check compares generated files with
// disk and exits non-zero on drift, including stale bundle directories.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v2"
)

// bundleSpec mirrors the bundle definition (scripts/bundles/bundles.yaml).
type bundleSpec struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Version     string   `yaml:"version,omitempty"`
	Description string   `yaml:"description,omitempty"`
	Icon        string   `yaml:"icon,omitempty"`
	Extends     []string `yaml:"extends,omitempty"`
	Apps        []struct {
		ID    string `yaml:"id"`
		Order int    `yaml:"order"`
	} `yaml:"apps"`
	Readme string `yaml:"readme,omitempty"`
}

type bundlesFile struct {
	Bundles []bundleSpec `yaml:"bundles"`
}

func main() {
	input := flag.String("input", "scripts/bundles/bundles.yaml", "bundle definition file")
	outDir := flag.String("out", "bundles/builtin", "output directory")
	check := flag.Bool("check", false, "compare generated files with disk; exit 1 on drift (writes nothing)")
	flag.Parse()

	def, err := loadBundles(*input)
	if err != nil {
		fatal(err)
	}

	if *check {
		if err := checkBundles(def, *outDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("bundles in sync (%d bundles)\n", len(def.Bundles))
		return
	}
	for _, b := range def.Bundles {
		if err := writeBundle(b, *outDir); err != nil {
			fatal(err)
		}
		fmt.Printf("Generated built-in bundle: %s -> %s\n", strings.TrimSpace(b.ID), filepath.Join(*outDir, strings.TrimSpace(b.ID)))
	}
}

func loadBundles(input string) (bundlesFile, error) {
	raw, err := os.ReadFile(input)
	if err != nil {
		return bundlesFile{}, err
	}
	var def bundlesFile
	if err := yaml.Unmarshal(raw, &def); err != nil {
		return bundlesFile{}, fmt.Errorf("parse %s: %w", input, err)
	}
	return def, nil
}

// bundleFiles renders one bundle's output files (bundle.yaml plus its
// README when the definition carries one).
func bundleFiles(b bundleSpec) (map[string][]byte, error) {
	data, err := yaml.Marshal(b)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"bundle.yaml": data}
	if strings.TrimSpace(b.Readme) != "" {
		files["README.md"] = []byte(strings.TrimSpace(b.Readme) + "\n")
	}
	return files, nil
}

func writeBundle(b bundleSpec, outDir string) error {
	id := strings.TrimSpace(b.ID)
	if id == "" {
		return nil
	}
	files, err := bundleFiles(b)
	if err != nil {
		return err
	}
	dir := filepath.Join(outDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// checkBundles verifies the generated tree matches the source (content and
// no stale bundle directories).
func checkBundles(def bundlesFile, outDir string) error {
	expected := map[string]bool{}
	for _, b := range def.Bundles {
		id := strings.TrimSpace(b.ID)
		if id == "" {
			continue
		}
		files, err := bundleFiles(b)
		if err != nil {
			return err
		}
		for name, data := range files {
			rel := filepath.Join(id, name)
			expected[rel] = true
			existing, err := os.ReadFile(filepath.Join(outDir, rel))
			if err != nil || !bytes.Equal(existing, data) {
				return fmt.Errorf("bundle drift detected:\n  %s: content drift", filepath.Join("bundles/builtin", rel))
			}
		}
	}
	entries, err := os.ReadDir(outDir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range entries {
		if !expected[filepath.Join(e.Name(), "bundle.yaml")] {
			return fmt.Errorf("bundle drift detected:\n  bundles/builtin/%s: stale bundle directory", e.Name())
		}
	}
	return nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
