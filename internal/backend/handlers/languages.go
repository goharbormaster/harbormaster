package handlers

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"sync"

	frontendreact "github.com/goharbormaster/harbormaster/frontend-react"
)

// Language packs are pluggable folders under frontend-react/packs/<dir>/,
// each carrying its own metadata file (lang.json: {"id","label"})
// next to the pack (index.js exporting STRINGS). Adding a language =
// drop a folder; no manifest edits anywhere. This endpoint reports
// the discovered packs to the React app, which loads pack modules
// lazily by dir from /js/i18n/<dir>/index.js.

type languageMeta struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type languageInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Dir   string `json:"dir"`
}

var (
	languagesOnce sync.Once
	languagesList []languageInfo
)

func discoverLanguages() []languageInfo {
	languagesOnce.Do(func() {
		root, err := fs.Sub(frontendreact.FS, "packs")
		if err != nil {
			languagesList = []languageInfo{{ID: "en", Label: "English", Dir: "en"}}
			return
		}
		entries, err := fs.ReadDir(root, ".")
		if err != nil {
			languagesList = []languageInfo{{ID: "en", Label: "English", Dir: "en"}}
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			dir := entry.Name()
			data, err := fs.ReadFile(root, dir+"/lang.json")
			if err != nil {
				continue
			}
			var meta languageMeta
			if json.Unmarshal(data, &meta) != nil || strings.TrimSpace(meta.ID) == "" {
				continue
			}
			if meta.Label == "" {
				meta.Label = meta.ID
			}
			languagesList = append(languagesList, languageInfo{ID: meta.ID, Label: meta.Label, Dir: dir})
		}
		sort.Slice(languagesList, func(i, j int) bool {
			if languagesList[i].ID == "en" {
				return true
			}
			if languagesList[j].ID == "en" {
				return false
			}
			return languagesList[i].ID < languagesList[j].ID
		})
	})
	return languagesList
}

// HandleListLanguages serves the discovered language packs:
// GET /api/i18n/languages -> [{id, label, dir}, ...] (en first).
func (s *Server) HandleListLanguages(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, discoverLanguages())
}
