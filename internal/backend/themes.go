package backend

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	frontendreact "github.com/goharbormaster/harbormaster/frontend-react"
)

// Pluggable frontend themes.
//
// A theme *family* provides CSS variables for one or both modes under
// :root[data-theme="<family>-dark"] / [data-theme="<family>-light"] (or
// a bare :root block, which counts as the dark variant). Built-in
// families ship with the React frontend: their palettes live in
// frontend-react/src/index.css and their metadata in
// frontend-react/themes/<family>/theme.json. Operators can add
// or override families at runtime — no rebuild — by dropping a folder
// <dataDir>/themes/<family>/ containing theme.css and an optional
// theme.json {"label": "...", "icon": "🎨"}; it appears in the
// user-settings theme combobox via GET /api/themes and its stylesheet
// is served from GET /themes/<family>/theme.css.

type themeFamily struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Icon        string   `json:"icon"`
	Author      string   `json:"author,omitempty"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	CSSURL      string   `json:"cssUrl"`
	Embedded    bool     `json:"embedded"`
	Modes       []string `json:"modes"`
}

// themeMetaFile is the optional theme.json metadata in a theme folder
// (built-in frontend-react/themes/<family>/theme.json or runtime
// <dataDir>/themes/<family>/).
type themeMetaFile struct {
	Label       string   `json:"label"`
	Icon        string   `json:"icon"`
	Author      string   `json:"author"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Modes       []string `json:"modes,omitempty"`
}

var themeSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

var builtinThemeMeta = map[string][2]string{
	"default":    {"Default", "🌙"},
	"phosphor":   {"Phosphor", "🖥️"},
	"neongrid":   {"Neon Grid", "⚡"},
	"neonsunset": {"Neon Sunset", "🌅"},
}

var builtinThemeOrder = map[string]int{"default": 0, "phosphor": 1, "neongrid": 2, "neonsunset": 3}

func themeModesInCSS(css, family string) []string {
	var modes []string
	if strings.Contains(css, fmt.Sprintf(`data-theme="%s-dark"`, family)) || strings.Contains(css, ":root {") {
		modes = append(modes, "dark")
	}
	if strings.Contains(css, fmt.Sprintf(`data-theme="%s-light"`, family)) {
		modes = append(modes, "light")
	}
	return modes
}

func themeTitle(id string) string {
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' })
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func themeLabelIcon(id string) (label, icon string) {
	if meta, ok := builtinThemeMeta[id]; ok {
		return meta[0], meta[1]
	}
	return themeTitle(id), "🎨"
}

// discoverThemes lists built-in (embedded) theme families plus any
// runtime folders under <dataDir>/themes/<family>/. Runtime folders
// with the same id as a built-in family override it.
func (s *Server) discoverThemes() []themeFamily {
	byID := make(map[string]themeFamily)

	// Built-in families ship with the React frontend: palettes live
	// in its bundled CSS (data-theme selectors), metadata in
	// frontend-react/themes/<family>/theme.json.
	for id := range builtinThemeMeta {
		label, icon := themeLabelIcon(id)
		family := themeFamily{
			ID: id, Label: label, Icon: icon,
			Embedded: true, Modes: []string{"dark", "light"},
		}
		if raw, err := fs.ReadFile(frontendreact.FS, "themes/"+id+"/theme.json"); err == nil {
			var meta themeMetaFile
			if json.Unmarshal(raw, &meta) == nil {
				if meta.Label != "" {
					family.Label = meta.Label
				}
				if meta.Icon != "" {
					family.Icon = meta.Icon
				}
				family.Author = meta.Author
				family.Version = meta.Version
				family.Description = meta.Description
				if len(meta.Modes) > 0 {
					family.Modes = meta.Modes
				}
			}
		}
		byID[id] = family
	}

	root := filepath.Join(s.configSnapshot().DataDir, "themes")
	if entries, err := os.ReadDir(root); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			id := entry.Name()
			if !themeSlugRe.MatchString(id) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, id, "theme.css"))
			if err != nil {
				continue
			}
			modes := themeModesInCSS(string(data), id)
			if len(modes) == 0 {
				continue
			}
			label, icon := themeLabelIcon(id)
			author, version, description := "", "", ""
			if raw, err := os.ReadFile(filepath.Join(root, id, "theme.json")); err == nil {
				var meta themeMetaFile
				if json.Unmarshal(raw, &meta) == nil {
					if meta.Label != "" {
						label = meta.Label
					}
					if meta.Icon != "" {
						icon = meta.Icon
					}
					author = meta.Author
					version = meta.Version
					description = meta.Description
				}
			}
			byID[id] = themeFamily{
				ID: id, Label: label, Icon: icon,
				Author: author, Version: version, Description: description,
				CSSURL: "/themes/" + id + "/theme.css", Embedded: false, Modes: modes,
			}
		}
	}

	out := make([]themeFamily, 0, len(byID))
	for _, family := range byID {
		out = append(out, family)
	}
	sort.Slice(out, func(i, j int) bool {
		oi, iok := builtinThemeOrder[out[i].ID]
		oj, jok := builtinThemeOrder[out[j].ID]
		if iok && jok {
			return oi < oj
		}
		if iok != jok {
			return iok
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Server) handleListThemes(w http.ResponseWriter, r *http.Request) {
	writeSettingsJSON(w, http.StatusOK, s.discoverThemes())
}

// handleThemeCSS serves a runtime theme folder's stylesheet
// (<dataDir>/themes/<family>/theme.css).
func (s *Server) handleThemeCSS(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	if !themeSlugRe.MatchString(folder) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.configSnapshot().DataDir, "themes", folder, "theme.css")
	data, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
