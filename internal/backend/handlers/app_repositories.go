package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
)

// App repository endpoints (Settings → Apps): statuses are
// read-only views over the apps manager's sync state; sync fetches
// every configured repository (git clone/pull or local directory
// validation) and refreshes the catalog. Syncing is gated by
// apps:catalog (same bar as uploading catalog packages) because a
// repository's contents become installable catalog entries.

func (s *Server) HandleGetAppRepositoryStatuses(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.appsMgr.AppRepositoryStatuses())
}

func (s *Server) HandleSyncAppRepositories(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	statuses, err := s.appsMgr.SyncAppRepositories(ctx)
	if err != nil {
		if errors.Is(err, apps.ErrAppRepoSyncInProgress) {
			writeError(w, http.StatusConflict, "App repository sync already in progress")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to sync app repositories: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, statuses)
}
