package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	"go.yaml.in/yaml/v2"
)

// BundlesDirName is the bundles tree inside the data directory.
const BundlesDirName = "bundles"

// bundlesReposDirName holds bundles synced from app repositories
// (one <repo-slug>.yaml per repository, rewritten on every sync).
const bundlesReposDirName = "repos"

// Bundle sources reported at load time.
const (
	BundleSourceBuiltin    = "builtin"
	BundleSourceUploaded   = "uploaded"
	BundleSourceRepository = "repository"
)

// bundlesFile is the YAML envelope of scripts/bundles/bundles.yaml.
type bundlesFile struct {
	Bundles []model.AppBundle `yaml:"bundles"`
}

// LoadBundles reads the bundle definitions under bundlesDir:
// builtin/<id>/bundle.yaml (generated from scripts/bundles/bundles.yaml),
// operator bundles as <id>/<id>.yaml, and repository bundles as
// repos/<slug>/<id>/<id>.yaml. A README.md may sit beside any bundle YAML.
// Flat <name>.yaml files from the older layout are still read. Missing
// directories are empty.
func LoadBundles(bundlesDir string) ([]model.AppBundle, error) {
	var out []model.AppBundle
	builtin := filepath.Join(bundlesDir, "builtin")
	entries, err := os.ReadDir(builtin)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read bundles: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		loaded, err := readBundleFile(filepath.Join(builtin, e.Name(), "bundle.yaml"))
		if err != nil {
			return nil, err
		}
		for i := range loaded {
			loaded[i].Source = BundleSourceBuiltin
		}
		out = append(out, loaded...)
	}
	if err := loadBundleTree(bundlesDir, BundleSourceUploaded, &out, "builtin", bundlesReposDirName); err != nil {
		return nil, err
	}
	repoRoot := filepath.Join(bundlesDir, bundlesReposDirName)
	repos, err := os.ReadDir(repoRoot)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read bundles: %w", err)
	}
	for _, e := range repos {
		if e.IsDir() {
			if err := loadBundleTree(filepath.Join(repoRoot, e.Name()), BundleSourceRepository, &out); err != nil {
				return nil, err
			}
			continue
		}
		if ext := strings.ToLower(filepath.Ext(e.Name())); ext != ".yaml" && ext != ".yml" {
			continue
		}
		loaded, err := readBundleFile(filepath.Join(repoRoot, e.Name()))
		if err != nil {
			return nil, err
		}
		for i := range loaded {
			loaded[i].Source = BundleSourceRepository
		}
		out = append(out, loaded...)
	}
	slices.SortStableFunc(out, func(a, b model.AppBundle) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// loadBundleTree reads the bundle directories (and legacy flat YAML
// files) directly under dir, skipping the named subdirectories.
func loadBundleTree(dir, source string, out *[]model.AppBundle, skip ...string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read bundles: %w", err)
	}
	skipped := make(map[string]bool, len(skip))
	for _, name := range skip {
		skipped[name] = true
	}
	for _, e := range entries {
		if skipped[e.Name()] {
			continue
		}
		var loaded []model.AppBundle
		if e.IsDir() {
			loaded, err = readBundleDir(filepath.Join(dir, e.Name()))
		} else {
			if ext := strings.ToLower(filepath.Ext(e.Name())); ext != ".yaml" && ext != ".yml" {
				continue
			}
			loaded, err = readBundleFile(filepath.Join(dir, e.Name()))
		}
		if err != nil {
			return err
		}
		for i := range loaded {
			loaded[i].Source = source
		}
		*out = append(*out, loaded...)
	}
	return nil
}

// readBundleDir reads one bundle directory (<dir>/<dir>.yaml or .yml).
// A directory without a bundle YAML is empty, not an error.
func readBundleDir(dir string) ([]model.AppBundle, error) {
	name := filepath.Base(dir)
	for _, ext := range []string{".yaml", ".yml"} {
		path := filepath.Join(dir, name+ext)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}
		return readBundleFile(path)
	}
	return nil, nil
}

// readBundleFile parses one bundle file: a single AppBundle or the
// `bundles:` envelope.
func readBundleFile(path string) ([]model.AppBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read bundle %s: %w", path, err)
	}
	loaded, err := ParseBundles(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return loaded, nil
}

// ResolveBundles expands every bundle's extends chain into the flat,
// ordered app list it installs. An extending bundle continues after the
// inherited apps: each extended bundle's apps keep their relative order
// offset by the running maximum, and the bundle's own apps follow with
// the same offset. Duplicate apps keep their first (earliest) position.
func ResolveBundles(bundles []model.AppBundle) ([]model.AppBundle, error) {
	byID := make(map[string]model.AppBundle, len(bundles))
	for _, b := range bundles {
		b.ID = strings.TrimSpace(b.ID)
		if b.ID == "" {
			continue
		}
		byID[b.ID] = b
	}
	cache := make(map[string]model.AppBundle, len(byID))
	visiting := make(map[string]bool)
	resolved := make([]model.AppBundle, 0, len(bundles))
	for _, b := range bundles {
		out, err := resolveBundle(strings.TrimSpace(b.ID), byID, cache, visiting)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, out)
	}
	return resolved, nil
}

func resolveBundle(
	id string,
	byID map[string]model.AppBundle,
	cache map[string]model.AppBundle,
	visiting map[string]bool,
) (model.AppBundle, error) {
	if cached, ok := cache[id]; ok {
		return cached, nil
	}
	b, ok := byID[id]
	if !ok {
		return model.AppBundle{}, fmt.Errorf("bundle %q not found", id)
	}
	if visiting[id] {
		return model.AppBundle{}, fmt.Errorf("bundle %q extends itself (cycle)", id)
	}
	visiting[id] = true
	defer delete(visiting, id)

	order := make([]string, 0, len(b.Apps))
	orders := make(map[string]int)
	offset := 0
	add := func(appID string, at int) {
		appID = strings.TrimSpace(appID)
		if appID == "" {
			return
		}
		if _, dup := orders[appID]; dup {
			return
		}
		orders[appID] = at
		order = append(order, appID)
	}
	for _, parentID := range b.Extends {
		parent, err := resolveBundle(strings.TrimSpace(parentID), byID, cache, visiting)
		if err != nil {
			return model.AppBundle{}, fmt.Errorf("bundle %q: %w", id, err)
		}
		for _, app := range parent.Apps {
			add(app.ID, app.Order+offset)
		}
		offset = maxOrder(orders)
	}
	for _, app := range b.Apps {
		add(app.ID, app.Order+offset)
	}

	out := b
	out.Extends = slices.Clone(b.Extends)
	out.Apps = make([]model.BundleApp, 0, len(order))
	for _, appID := range order {
		out.Apps = append(out.Apps, model.BundleApp{ID: appID, Order: orders[appID]})
	}
	slices.SortStableFunc(out.Apps, func(a, b model.BundleApp) int {
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		return strings.Compare(a.ID, b.ID)
	})
	cache[id] = out
	return out, nil
}

func maxOrder(orders map[string]int) int {
	best := 0
	for _, v := range orders {
		if v > best {
			best = v
		}
	}
	return best
}

// ImportRepoBundles reads a repository's bundle definitions
// (bundles.yaml/.yml at its root and bundles/*.yaml|yml) and stores them as
// <bundlesDir>/repos/<slug>/<id>/<id>.yaml (README.md beside it), loaded
// back with source "repository". It returns the imported bundle count; a
// repository that ships none has its stored tree removed.
func ImportRepoBundles(bundlesDir, slug, root string) (int, error) {
	var all []model.AppBundle
	seen := map[string]bool{}
	for _, path := range repoBundleFiles(root) {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("read bundle %s: %w", path, err)
		}
		list, err := ParseBundles(data)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", path, err)
		}
		for _, b := range list {
			if !seen[b.ID] {
				seen[b.ID] = true
				all = append(all, b)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b model.AppBundle) int { return strings.Compare(a.ID, b.ID) })
	reposDir := filepath.Join(bundlesDir, bundlesReposDirName)
	repoDir := filepath.Join(reposDir, slug)
	// Replace the previous sync output wholesale (including the old flat
	// <slug>.yaml layout).
	if err := os.Remove(filepath.Join(reposDir, slug+".yaml")); err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("remove bundle file: %w", err)
	}
	if err := os.RemoveAll(repoDir); err != nil {
		return 0, fmt.Errorf("remove bundle dir: %w", err)
	}
	for _, b := range all {
		if err := SaveBundleDir(filepath.Join(repoDir, b.ID), b); err != nil {
			return 0, err
		}
	}
	return len(all), nil
}

// SaveBundleDir writes one bundle to <dir>/<id>.yaml, plus README.md when
// the bundle carries a readme.
func SaveBundleDir(dir string, b model.AppBundle) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create bundle dir: %w", err)
	}
	data, err := yaml.Marshal(b)
	if err != nil {
		return fmt.Errorf("encode bundle %s: %w", b.ID, err)
	}
	if err := os.WriteFile(filepath.Join(dir, b.ID+".yaml"), data, 0o644); err != nil {
		return fmt.Errorf("write bundle %s: %w", b.ID, err)
	}
	if readme := strings.TrimSpace(b.Readme); readme != "" {
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(readme+"\n"), 0o644); err != nil {
			return fmt.Errorf("write bundle readme %s: %w", b.ID, err)
		}
	}
	return nil
}

// repoBundleFiles lists the bundle definition files a repository root
// ships: bundles.yaml/yml plus the YAML files directly under bundles/.
func repoBundleFiles(root string) []string {
	var out []string
	for _, name := range []string{"bundles.yaml", "bundles.yml"} {
		p := filepath.Join(root, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			out = append(out, p)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "bundles"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if ext := strings.ToLower(filepath.Ext(e.Name())); ext != ".yaml" && ext != ".yml" {
			continue
		}
		out = append(out, filepath.Join(root, "bundles", e.Name()))
	}
	return out
}

// FirstAlternative returns the first app id of an alternative group
// ("gitlab|gitea" -> "gitlab") that is in the catalog, or the first one.
func FirstAlternative(id string, inCatalog func(string) bool) string {
	parts := strings.Split(id, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	for _, p := range parts {
		if p != "" && inCatalog(p) {
			return p
		}
	}
	for _, p := range parts {
		if p != "" {
			return p
		}
	}
	return ""
}

// ParseBundles parses uploaded bundle YAML: the `bundles:` envelope or a
// single bundle object. Every bundle must carry an id.
func ParseBundles(data []byte) ([]model.AppBundle, error) {
	var file bundlesFile
	if err := yaml.Unmarshal(data, &file); err == nil && len(file.Bundles) > 0 {
		return validateBundles(file.Bundles)
	}
	var b model.AppBundle
	if err := yaml.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse bundles: %w", err)
	}
	return validateBundles([]model.AppBundle{b})
}

func validateBundles(list []model.AppBundle) ([]model.AppBundle, error) {
	for i := range list {
		list[i].ID = strings.TrimSpace(list[i].ID)
		if list[i].ID == "" {
			return nil, fmt.Errorf("bundle id is required")
		}
		if !ValidBundleID(list[i].ID) {
			return nil, fmt.Errorf("invalid bundle id %q: use letters, digits, '.', '_' or '-' only", list[i].ID)
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("no bundles found")
	}
	return list, nil
}

// ValidBundleID reports whether id is a safe bundle identifier (and directory
// name): letters, digits, '.', '_' and '-' only, no path separators and no
// '..' sequence.
func ValidBundleID(id string) bool {
	if id == "" || len(id) > 128 || id == "." || id == ".." || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}
