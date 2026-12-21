package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/auth"
)

// Personal API token endpoints (see auth/tokens.go for semantics; the
// tokens themselves live in the shared storage backend):
//
//	POST   /api/auth/tokens        {label?} -> {token (shown once), ...meta}
//	GET    /api/auth/tokens        -> own token metadata list (never hashes)
//	DELETE /api/auth/tokens/{id}   -> revoke one of the caller's tokens
//
// Any authenticated identity may manage only its own tokens; the
// resulting bearer token authenticates as that identity (roles are
// re-resolved from the stored group snapshot at use time).

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	identity, ok := s.authenticate(r)
	if svc == nil || !ok || identity == nil {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	plaintext, meta, err := svc.CreatePersonalToken(r.Context(), *identity, strings.TrimSpace(req.Label))
	if err != nil {
		if errors.Is(err, auth.ErrTooManyTokens) {
			writeAuthError(w, http.StatusBadRequest, err.Error())
			return
		}
		slog.Warn("create api token failed", "error", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to create token")
		return
	}
	resp := map[string]any{
		"token":     plaintext,
		"id":        meta.ID,
		"label":     meta.Label,
		"subject":   meta.Subject,
		"userId":    meta.UserID,
		"provider":  meta.Provider,
		"createdAt": meta.CreatedAt,
	}
	s.notify("token.created", "info",
		fmt.Sprintf("API token %q created", meta.Label), "subject "+meta.Subject,
		map[string]string{"token": meta.ID, "subject": meta.Subject})
	writeSettingsJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	identity, ok := s.authenticate(r)
	if svc == nil || !ok || identity == nil {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tokens, err := svc.ListPersonalTokens(r.Context(), identity.Subject)
	if err != nil {
		slog.Warn("list api tokens failed", "error", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to list tokens")
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{
		"tokens": tokens,
	})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	identity, ok := s.authenticate(r)
	if svc == nil || !ok || identity == nil {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	revoked, err := svc.RevokePersonalToken(r.Context(), identity.Subject, id)
	if err != nil {
		slog.Warn("revoke api token failed", "error", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to revoke token")
		return
	}
	if id == "" || !revoked {
		writeAuthError(w, http.StatusNotFound, "token not found")
		return
	}
	s.notify("token.revoked", "warning",
		fmt.Sprintf("API token %s revoked", id), "",
		map[string]string{"token": id, "subject": identity.Subject})
	writeSettingsJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}
