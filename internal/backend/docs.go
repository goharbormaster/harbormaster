package backend

import (
	"mime"
	"net/http"
	"path"
	"sort"
	"strings"

	harbormaster "github.com/goharbormaster/harbormaster"
)

// Documentation endpoints backing the in-app Documentation view.
// The markdown sources are embedded in the binary (see the root
// docs_embed.go), so the view works in every deployment shape.
// Routes are authenticated-only (no specific permission): the
// docs are the operator-facing manuals, not secrets.

// docEntry is one row of the docs index.
type docEntry struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// docIndex lists every embedded document with its first heading
// (or a prettified file name) as the title.
func docIndex() []docEntry {
	var paths []string
	for _, f := range []string{"INSTALL.md", "README.md"} {
		paths = append(paths, f)
	}
	if entries, err := harbormaster.DocsFS.ReadDir("docs"); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				paths = append(paths, "docs/"+e.Name())
			}
		}
	}
	sort.Strings(paths)

	out := make([]docEntry, 0, len(paths))
	for _, p := range paths {
		out = append(out, docEntry{Path: p, Title: docTitle(p)})
	}
	return out
}

func docTitle(p string) string {
	if data, err := harbormaster.DocsFS.ReadFile(p); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "# ") {
				return strings.TrimSpace(strings.TrimPrefix(line, "# "))
			}
		}
	}
	base := strings.TrimSuffix(path.Base(p), ".md")
	return strings.ReplaceAll(base, "-", " ")
}

func (s *Server) handleListDocs(w http.ResponseWriter, r *http.Request) {
	writeSettingsJSON(w, http.StatusOK, docIndex())
}

// docAssetPrefixes are the only embedded trees served as
// documentation assets (images referenced from markdown).
var docAssetPrefixes = []string{"assets/screenshots/", "assets/logos/"}

// handleGetDocAsset serves an embedded image asset referenced by
// a document (e.g. GET /api/docs/assets/logos/icons/logo-128.png).
// The cleaned path must land under an allowed prefix inside the
// embedded FS, so traversal outside the asset trees is
// impossible by construction.
func (s *Server) handleGetDocAsset(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean("/"+r.PathValue("path")), "/")
	full := "assets/" + clean
	allowed := false
	for _, prefix := range docAssetPrefixes {
		if strings.HasPrefix(full, prefix) {
			allowed = true
			break
		}
	}
	if !allowed {
		writeAuthError(w, http.StatusNotFound, "document asset not found")
		return
	}
	data, err := harbormaster.DocsFS.ReadFile(full)
	if err != nil {
		writeAuthError(w, http.StatusNotFound, "document asset not found")
		return
	}
	if ct := mime.TypeByExtension(path.Ext(clean)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleGetDoc(w http.ResponseWriter, r *http.Request) {
	// {path...} captures e.g. "docs/cli.md" verbatim; the clean
	// must land in the embedded set below, so traversal outside
	// the docs tree is impossible by construction.
	clean := strings.TrimPrefix(path.Clean("/"+r.PathValue("path")), "/")
	allowed := false
	for _, e := range docIndex() {
		if e.Path == clean {
			allowed = true
			break
		}
	}
	if !allowed {
		writeAuthError(w, http.StatusNotFound, "document not found")
		return
	}
	data, err := harbormaster.DocsFS.ReadFile(clean)
	if err != nil {
		writeAuthError(w, http.StatusNotFound, "document not found")
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]string{
		"path":    clean,
		"content": string(data),
	})
}
