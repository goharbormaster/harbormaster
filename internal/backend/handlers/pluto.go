package handlers

import (
	"context"
	"net/http"
	"time"
)

const plutoDownloadTimeout = 3 * time.Minute

// HandleGetPlutoStatus reports the currently resolved Pluto binary
// (Settings → Pluto status line) without downloading anything.
func (s *Server) HandleGetPlutoStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.appsMgr.PlutoStatus())
}

// HandleGetPlutoDownloadProgress reports bytes downloaded / total for
// the running Pluto binary download (Settings → Pluto progress ring).
func (s *Server) HandleGetPlutoDownloadProgress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.appsMgr.PlutoDownloadProgress())
}

// HandleDownloadPluto downloads the latest Pluto release into the
// cache directory (Settings → Pluto button) and returns the new
// status. Downloads are SHA-256-verified by the pluto package.
func (s *Server) HandleDownloadPluto(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), plutoDownloadTimeout)
	defer cancel()
	status, err := s.appsMgr.DownloadPluto(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}
