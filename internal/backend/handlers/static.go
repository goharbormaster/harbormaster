package handlers

import (
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"

	frontendreact "github.com/goharbormaster/harbormaster/frontend-react"
)

// Favicon variants (mirroring the website's link pattern): the
// bright-letters PNG is the unconditional fallback — including at
// the legacy /favicon.ico and /favicon.png paths, which browsers
// probe by default — and both SVGs serve their color schemes.
var cachedFaviconData = sync.OnceValue(func() []byte {
	data, _ := fs.ReadFile(frontendreact.FS, "dist/favicon-dark.png")
	return data
})

var cachedFaviconSVGData = sync.OnceValue(func() []byte {
	data, _ := fs.ReadFile(frontendreact.FS, "dist/favicon.svg")
	return data
})

var cachedFaviconDarkSVGData = sync.OnceValue(func() []byte {
	data, _ := fs.ReadFile(frontendreact.FS, "dist/favicon-dark.svg")
	return data
})

var cachedLogo128DarkData = sync.OnceValue(func() []byte {
	data, _ := fs.ReadFile(frontendreact.FS, "dist/logo-128-dark.png")
	return data
})

// HandleIndex serves the React SPA entry (frontend-react/dist/index.html)
// for /, /cluster, /login and the legacy /v2 aliases. Routing inside
// the SPA (view param, cluster ref, auth gate) is the app's job.
// "GET /" is a subtree pattern in net/http, so non-SPA paths that
// reach here get the 404 variant instead of a misleading 200.
func (s *Server) HandleIndex(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/", "/cluster", "/login", "/v2", "/v2/":
		s.serveReactIndex(w, r, http.StatusOK)
	default:
		s.HandleNotFound(w, r)
	}
}

func (s *Server) HandleNotFound(w http.ResponseWriter, r *http.Request) {
	s.serveReactIndex(w, r, http.StatusNotFound)
}

func (s *Server) serveReactIndex(w http.ResponseWriter, r *http.Request, status int) {
	content, err := fs.ReadFile(frontendreact.FS, "dist/index.html")
	if err != nil {
		http.Error(w, "React frontend not built (run npm run build in frontend-react/)", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	_, _ = w.Write(content)
}

// HandleReactAssets serves the React build's hashed assets under
// /assets/ (and the pre-cutover /v2/assets/ alias for stale tabs).
func (s *Server) HandleReactAssets(w http.ResponseWriter, r *http.Request) {
	base, err := fs.Sub(frontendreact.FS, "dist/assets")
	if err != nil {
		http.Error(w, "React frontend not built", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	prefix := "/assets/"
	if strings.HasPrefix(r.URL.Path, "/v2/assets/") {
		prefix = "/v2/assets/"
	}
	http.StripPrefix(prefix, http.FileServer(http.FS(base))).ServeHTTP(w, r)
}

// HandleI18nPacks serves the pluggable language packs
// (frontend-react/packs/<dir>/index.js + lang.json) under /js/i18n/,
// the stable URL the React i18n loader imports pack modules from.
func (s *Server) HandleI18nPacks(w http.ResponseWriter, r *http.Request) {
	base, err := fs.Sub(frontendreact.FS, "packs")
	if err != nil {
		http.Error(w, "language packs unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.StripPrefix("/js/i18n/", http.FileServer(http.FS(base))).ServeHTTP(w, r)
}

func serveCachedIcon(w http.ResponseWriter, r *http.Request, data []byte, contentType string) {
	if len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

func (s *Server) HandleFaviconSVG(w http.ResponseWriter, r *http.Request) {
	serveCachedIcon(w, r, cachedFaviconSVGData(), "image/svg+xml")
}

func (s *Server) HandleFaviconDarkSVG(w http.ResponseWriter, r *http.Request) {
	serveCachedIcon(w, r, cachedFaviconDarkSVGData(), "image/svg+xml")
}

// HandleFaviconPNG serves the bright PNG fallback (also at the
// legacy /favicon.ico probe path).
func (s *Server) HandleFaviconPNG(w http.ResponseWriter, r *http.Request) {
	serveCachedIcon(w, r, cachedFaviconData(), "image/png")
}

func (s *Server) HandleFaviconDarkPNG(w http.ResponseWriter, r *http.Request) {
	serveCachedIcon(w, r, cachedFaviconData(), "image/png")
}

func (s *Server) HandleLogo128Dark(w http.ResponseWriter, r *http.Request) {
	serveCachedIcon(w, r, cachedLogo128DarkData(), "image/png")
}
