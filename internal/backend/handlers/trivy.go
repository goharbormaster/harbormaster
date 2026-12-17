package handlers

import (
	"context"
	"net/http"
	"time"
)

const trivyDownloadTimeout = 3 * time.Minute

// HandleGetTrivyStatus reports the currently resolved Trivy binary
// (Settings → Trivy status line) without downloading anything.
func (s *Server) HandleGetTrivyStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.appsMgr.TrivyStatus())
}

// HandleGetTrivyDownloadProgress reports bytes downloaded / total for
// the running Trivy binary download (Settings → Trivy progress ring).
func (s *Server) HandleGetTrivyDownloadProgress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.appsMgr.TrivyDownloadProgress())
}

// HandleDownloadTrivy downloads the latest Trivy release into the
// cache directory (Settings → Trivy button) and returns the new
// status. Downloads are SHA-256-verified by the trivy package.
func (s *Server) HandleDownloadTrivy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), trivyDownloadTimeout)
	defer cancel()
	status, err := s.appsMgr.DownloadTrivy(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}
