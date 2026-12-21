package backend

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// applyRouteMiddleware wraps a route handler with its auth policy.
// (Authentication itself is wired in auth.go; when auth is disabled or the
// route is public this is the identity.)
func (s *Server) applyRouteMiddleware(rt route, handler http.HandlerFunc) http.Handler {
	return s.requireAuth(rt, handler)
}

// securityHeaders sets conservative response headers on every response.
// The UI uses no inline scripts/handlers (see frontend), so a strict CSP
// is compatible; styles and data: images are allowed for the UI's avatar
// icons and inline-styled components, and the three external image hosts
// are for documentation badges/avatars (img.shields.io, github.com,
// avatars.githubusercontent.com) rendered in the Documentation view.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://img.shields.io https://github.com https://avatars.githubusercontent.com; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'"
		if strings.HasPrefix(r.URL.Path, "/swagger") {
			// http-swagger serves its assets locally but bootstraps
			// via an inline <script> (window.onload -> SwaggerUIBundle);
			// without 'unsafe-inline' script-src the browser blocks
			// it and the UI stays blank. Scoped to /swagger paths
			// only; the app itself keeps the strict CSP above.
			csp = "default-src 'self'; script-src 'self' 'unsafe-inline' https://cdnjs.cloudflare.com; style-src 'self' 'unsafe-inline' https://cdnjs.cloudflare.com; img-src 'self' data: https://cdnjs.cloudflare.com; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'"
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		// CSRF defense in depth (session cookie is SameSite=Lax, which
		// still attaches on same-site cross-origin requests): reject
		// mutating requests whose Origin host is not our own host.
		// Non-browser clients send no Origin and are unaffected.
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "bad origin", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// recoverPanic converts handler panics into 500s instead of dropping the
// connection (and logs the panic via slog).
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("HTTP handler panic", "panic", rec, "path", r.URL.Path)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
