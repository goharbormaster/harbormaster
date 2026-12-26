package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Managed-directory administration (see auth/directory.go):
//
//	GET    /api/users                     list managed users (never password hashes)
//	POST   /api/users                     create user {username,email,password,profile…,groups,disabled}
//	PUT    /api/users/{id}                update user (empty password = keep current)
//	DELETE /api/users/{id}                delete user + revoke their tokens
//	GET    /api/users/{id}/tokens         a managed user's token metadata
//	DELETE /api/users/{id}/tokens/{tokenId} revoke one of their tokens
//	GET    /api/groups | POST /api/groups
//	PUT    /api/groups/{name}             update description/roles (name immutable)
//	DELETE /api/groups/{name}             delete group (strips memberships)
//
// Read routes need users:read, write routes users:write — any role can
// be granted them (admin holds both via "*").

type userRequest struct {
	Username    string   `json:"username"`
	Email       string   `json:"email"`
	Password    string   `json:"password"`
	DisplayName string   `json:"displayName"`
	FirstName   string   `json:"firstName"`
	LastName    string   `json:"lastName"`
	Title       string   `json:"title"`
	Bio         string   `json:"bio"`
	Disabled    bool     `json:"disabled"`
	Groups      []string `json:"groups"`
	// Domains, when present (non-nil), replaces the user's managed
	// domain memberships (synced into the domain records).
	Domains *[]string `json:"domains"`
}

func (r userRequest) toInput() auth.UserInput {
	return auth.UserInput{
		Username: r.Username, Email: r.Email, Password: r.Password,
		DisplayName: r.DisplayName, FirstName: r.FirstName, LastName: r.LastName,
		Title: r.Title, Bio: r.Bio, Disabled: r.Disabled, Groups: r.Groups,
	}
}

type groupRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions"`
}

func writeDirectoryError(w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, storage.ErrUserNotFound):
		writeAuthError(w, http.StatusNotFound, "user not found")
	case errors.Is(err, storage.ErrGroupNotFound):
		writeAuthError(w, http.StatusNotFound, "group not found")
	case errors.Is(err, auth.ErrValidation):
		writeAuthError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), auth.ErrValidation.Error()+": "))
	case errors.Is(err, auth.ErrUserConflict), errors.Is(err, auth.ErrGroupConflict):
		writeAuthError(w, http.StatusConflict, err.Error())
	default:
		slog.Warn("managed directory operation failed", "operation", what, "error", err)
		writeAuthError(w, http.StatusInternalServerError, "failed to "+what)
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid JSON payload")
		return false
	}
	return true
}

// handleUpdateMeProfile lets a managed user edit their own display
// profile (PUT /api/auth/me). Username/password/groups/disabled stay
// administrator-controlled; the env local user keeps using
// settings.localUser instead.
func (s *Server) handleUpdateMeProfile(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	identity, ok := s.authenticate(r)
	if svc == nil || !ok || identity == nil || identity.Provider != "managed" {
		writeAuthError(w, http.StatusForbidden, "profile editing is only available for managed users")
		return
	}
	userID, isManaged := strings.CutPrefix(identity.Subject, "user:")
	if !isManaged || userID == "" {
		writeAuthError(w, http.StatusForbidden, "profile editing is only available for managed users")
		return
	}
	var req struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
		FirstName   string `json:"firstName"`
		LastName    string `json:"lastName"`
		Title       string `json:"title"`
		Bio         string `json:"bio"`
		ShowConsole *bool  `json:"showConsole"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	user, err := svc.UpdateManagedProfile(r.Context(), userID, auth.ProfileInput{
		Email: req.Email, DisplayName: req.DisplayName, FirstName: req.FirstName,
		LastName: req.LastName, Title: req.Title, Bio: req.Bio, ShowConsole: req.ShowConsole,
	})
	if err != nil {
		writeDirectoryError(w, err, "update profile")
		return
	}
	s.notify("user.updated", "info", fmt.Sprintf("User %q updated", user.Username), "",
		map[string]string{"user": user.ID, "username": user.Username})
	writeSettingsJSON(w, http.StatusOK, user)
}

// handleListPermissions returns the grantable permission catalog
// ("*" plus every concrete permission) for group permission pickers.
func (s *Server) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	if s.authService() == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	perms := make([]string, 0, len(auth.AllPermissions)+1)
	perms = append(perms, string(auth.PermWildcard))
	for _, p := range auth.AllPermissions {
		perms = append(perms, string(p))
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{"permissions": perms})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	users, err := svc.ListUsers(r.Context())
	if err != nil {
		writeDirectoryError(w, err, "list users")
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	var req userRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	user, err := svc.CreateUser(r.Context(), req.toInput())
	if err != nil {
		writeDirectoryError(w, err, "create user")
		return
	}
	if req.Domains != nil {
		if err := s.h.SyncUserDomains(r.Context(), user.ID, *req.Domains); err != nil {
			slog.Warn("sync user domains after create failed", "user", user.ID, "error", err)
			writeAuthError(w, http.StatusInternalServerError, "user created but domain assignment failed: "+err.Error())
			return
		}
	}
	s.notify("user.created", "info", fmt.Sprintf("User %q created", user.Username), "",
		map[string]string{"user": user.ID, "username": user.Username})
	writeSettingsJSON(w, http.StatusCreated, user)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	var req userRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	// Refuse self-disable (self-delete is refused in the auth layer).
	if req.Disabled {
		if identity, ok := s.authenticate(r); ok && identity != nil && identity.Subject == auth.ManagedSubject(id) {
			writeAuthError(w, http.StatusBadRequest, "you cannot disable your own account")
			return
		}
	}
	user, err := svc.UpdateUser(r.Context(), id, req.toInput())
	if err != nil {
		writeDirectoryError(w, err, "update user")
		return
	}
	if req.Domains != nil {
		if err := s.h.SyncUserDomains(r.Context(), id, *req.Domains); err != nil {
			slog.Warn("sync user domains after update failed", "user", id, "error", err)
			writeAuthError(w, http.StatusInternalServerError, "user updated but domain assignment failed: "+err.Error())
			return
		}
	}
	writeSettingsJSON(w, http.StatusOK, user)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	actor := ""
	if identity, ok := s.authenticate(r); ok && identity != nil {
		actor = identity.Subject
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := svc.DeleteUser(r.Context(), actor, id); err != nil {
		writeDirectoryError(w, err, "delete user")
		return
	}
	// Best-effort: drop the user's domain memberships everywhere.
	if err := s.h.SyncUserDomains(r.Context(), id, nil); err != nil {
		slog.Warn("remove user from domains after delete failed", "user", id, "error", err)
	}
	s.notify("user.deleted", "warning", fmt.Sprintf("User %s deleted", id), "",
		map[string]string{"user": id})
	writeSettingsJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListUserTokens(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, err := svc.GetUser(r.Context(), id); err != nil {
		writeDirectoryError(w, err, "load user")
		return
	}
	tokens, err := svc.ListTokensForUser(r.Context(), id)
	if err != nil {
		writeDirectoryError(w, err, "list user tokens")
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleRevokeUserToken(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	tokenID := strings.TrimSpace(r.PathValue("tokenId"))
	revoked, err := svc.RevokeTokenForUser(r.Context(), id, tokenID)
	if err != nil {
		writeDirectoryError(w, err, "revoke user token")
		return
	}
	if !revoked {
		writeAuthError(w, http.StatusNotFound, "token not found")
		return
	}
	s.notify("token.revoked", "warning", fmt.Sprintf("User %s token %s revoked", id, tokenID), "",
		map[string]string{"user": id, "token": tokenID})
	writeSettingsJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	groups, err := svc.ListGroups(r.Context())
	if err != nil {
		writeDirectoryError(w, err, "list groups")
		return
	}
	// Builtin groups are permanent presets: flag them so the UI never
	// offers editing or deletion for them.
	type groupDTO struct {
		model.UserGroup
		Builtin bool `json:"builtin,omitempty"`
	}
	out := make([]groupDTO, 0, len(groups))
	for _, g := range groups {
		out = append(out, groupDTO{UserGroup: g, Builtin: auth.IsBuiltinGroup(g.Name)})
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{"groups": out})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	var req groupRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	group, err := svc.CreateGroup(r.Context(), auth.GroupInput{
		Name: req.Name, Description: req.Description, Roles: req.Roles, Permissions: req.Permissions,
	})
	if err != nil {
		writeDirectoryError(w, err, "create group")
		return
	}
	s.notify("group.created", "info", fmt.Sprintf("Group %q created", group.Name), "",
		map[string]string{"group": group.ID})
	writeSettingsJSON(w, http.StatusCreated, group)
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	var req groupRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	group, err := svc.UpdateGroup(r.Context(), name, auth.GroupInput{
		Description: req.Description, Roles: req.Roles, Permissions: req.Permissions,
	})
	if err != nil {
		writeDirectoryError(w, err, "update group")
		return
	}
	s.notify("group.updated", "info", fmt.Sprintf("Group %q updated", group.Name), "",
		map[string]string{"group": group.ID})
	writeSettingsJSON(w, http.StatusOK, group)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	svc := s.authService()
	if svc == nil {
		writeAuthError(w, http.StatusInternalServerError, "auth unavailable")
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if err := svc.DeleteGroup(r.Context(), name); err != nil {
		writeDirectoryError(w, err, "delete group")
		return
	}
	s.notify("group.deleted", "warning", fmt.Sprintf("Group %q deleted", name), "",
		map[string]string{"group": name})
	writeSettingsJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
