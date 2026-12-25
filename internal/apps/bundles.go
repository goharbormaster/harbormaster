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

// Bundle sources reported at load time.
const (
	BundleSourceBuiltin  = "builtin"
	BundleSourceUploaded = "uploaded"
)

// bundlesFile is the YAML envelope of scripts/bundles.yaml.
type bundlesFile struct {
	Bundles []model.AppBundle `yaml:"bundles"`
}

// LoadBundles reads the bundle definitions under bundlesDir:
// builtin/<id>/bundle.yaml (generated from scripts/bundles.yaml) plus
// operator-provided <name>.yaml files with the `bundles:` envelope
// (a single bundle object is accepted too). Missing directories are empty.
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
		loaded, err := readBundleFile(filepath.Join(builtin, e.Name(), "bundle.yaml"), false)
		if err != nil {
			return nil, err
		}
		for i := range loaded {
			loaded[i].Source = BundleSourceBuiltin
		}
		out = append(out, loaded...)
	}
	files, err := os.ReadDir(bundlesDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read bundles: %w", err)
	}
	for _, e := range files {
		if e.IsDir() {
			continue
		}
		if ext := strings.ToLower(filepath.Ext(e.Name())); ext != ".yaml" && ext != ".yml" {
			continue
		}
		loaded, err := readBundleFile(filepath.Join(bundlesDir, e.Name()), true)
		if err != nil {
			return nil, err
		}
		for i := range loaded {
			loaded[i].Source = BundleSourceUploaded
		}
		out = append(out, loaded...)
	}
	slices.SortStableFunc(out, func(a, b model.AppBundle) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// readBundleFile parses one bundle file: a single AppBundle or, when
// enveloped, the `bundles:` list format.
func readBundleFile(path string, enveloped bool) ([]model.AppBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read bundle %s: %w", path, err)
	}
	if enveloped {
		var file bundlesFile
		if err := yaml.Unmarshal(data, &file); err != nil {
			return nil, fmt.Errorf("parse bundle %s: %w", path, err)
		}
		return file.Bundles, nil
	}
	var b model.AppBundle
	if err := yaml.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse bundle %s: %w", path, err)
	}
	return []model.AppBundle{b}, nil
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
