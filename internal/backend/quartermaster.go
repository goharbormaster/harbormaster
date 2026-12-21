package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Quartermaster API (write-only): secrets are never returned in
// responses — list/get expose metadata only, for every role.

type quartermasterDTO struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	System     bool       `json:"system,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

func toQuartermasterDTO(c model.QuartermasterEntry) quartermasterDTO {
	return quartermasterDTO{
		ID: c.ID, Name: c.Name, Kind: c.Kind, System: c.System,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, LastUsedAt: c.LastUsedAt,
	}
}

func (s *Server) quartermasterUnavailable(w http.ResponseWriter) bool {
	if s.quartermaster == nil {
		writeAuthError(w, http.StatusServiceUnavailable, "quartermaster is not available")
		return true
	}
	return false
}

func (s *Server) handleListQuartermasters(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	list, err := s.quartermaster.List(r.Context())
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "failed to list quartermaster entries: "+err.Error())
		return
	}
	dtos := make([]quartermasterDTO, 0, len(list))
	for _, c := range list {
		dtos = append(dtos, toQuartermasterDTO(c))
	}
	slices.SortFunc(dtos, func(a, b quartermasterDTO) int {
		if a.Name != b.Name {
			if a.Name < b.Name {
				return -1
			}
			return 1
		}
		return 0
	})
	writeSettingsJSON(w, http.StatusOK, map[string]any{"quartermasters": dtos})
}

func (s *Server) handleCreateQuartermaster(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	var req struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	cred, err := s.quartermaster.Create(r.Context(), req.Name, req.Kind, req.Secret)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, quartermaster.ErrSystemEntry) {
			status = http.StatusForbidden
		}
		writeAuthError(w, status, err.Error())
		return
	}
	s.recordAuditEvent(r, "quartermaster.create", fmt.Sprintf("quartermaster entry %s (%s) %s", cred.ID, cred.Kind, cred.Name))
	s.notify("quartermaster.credential-created", "info", fmt.Sprintf("Credential %q created", cred.Name), cred.Kind,
		map[string]string{"credential": cred.ID, "kind": cred.Kind})
	writeSettingsJSON(w, http.StatusCreated, toQuartermasterDTO(cred))
}

func (s *Server) handleGetQuartermaster(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	cred, err := s.quartermaster.GetByID(r.Context(), strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		if errors.Is(err, storage.ErrQuartermasterEntryNotFound) {
			writeAuthError(w, http.StatusNotFound, "quartermaster entry not found")
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "failed to load quartermaster entry: "+err.Error())
		return
	}
	writeSettingsJSON(w, http.StatusOK, toQuartermasterDTO(cred))
}

func (s *Server) handleRotateQuartermaster(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	cred, err := s.quartermaster.Rotate(r.Context(), id, req.Secret)
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, storage.ErrQuartermasterEntryNotFound):
			status = http.StatusNotFound
		case errors.Is(err, quartermaster.ErrSystemEntry):
			status = http.StatusForbidden
		}
		writeAuthError(w, status, err.Error())
		return
	}
	s.recordAuditEvent(r, "quartermaster.rotate", fmt.Sprintf("quartermaster entry %s (%s) %s", cred.ID, cred.Kind, cred.Name))
	s.notify("quartermaster.credential-rotated", "info", fmt.Sprintf("Credential %q rotated", cred.Name), cred.Kind,
		map[string]string{"credential": cred.ID, "kind": cred.Kind})
	writeSettingsJSON(w, http.StatusOK, toQuartermasterDTO(cred))
}

// quartermasterReferences lists human-readable targets still
// referencing a vault credential (cluster SSH config, node SSH,
// bare-metal hosts) so deletion can be refused with context.
func (s *Server) quartermasterReferences(ctx context.Context, id string) []string {
	var refs []string
	if s.storeBackend == nil {
		return refs
	}
	if s.storeBackend.Clusters != nil {
		if clusters, err := s.storeBackend.Clusters.List(ctx); err == nil {
			for _, rec := range clusters {
				cfg := rec.Config.Provision.SSHConfig
				if cfg.SSHPasswordQuartermasterID == id || cfg.SSHKeyQuartermasterID == id {
					refs = append(refs, fmt.Sprintf("cluster %q SSH config", rec.Name))
				}
				for _, n := range rec.Nodes {
					if n.SSHPasswordQuartermasterID == id || n.SSHKeyQuartermasterID == id {
						refs = append(refs, fmt.Sprintf("cluster %q node %s", rec.Name, n.Name))
					}
				}
			}
		}
	}
	if s.storeBackend.BareMetalHosts != nil {
		if hosts, err := s.storeBackend.BareMetalHosts.List(ctx); err == nil {
			for _, h := range hosts {
				if h.SSHPasswordQuartermasterID == id || h.SSHKeyQuartermasterID == id {
					refs = append(refs, fmt.Sprintf("bare-metal host %q", h.Hostname))
				}
			}
		}
	}
	return refs
}

func (s *Server) handleDeleteQuartermaster(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	cred, err := s.quartermaster.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrQuartermasterEntryNotFound) {
			writeAuthError(w, http.StatusNotFound, "quartermaster entry not found")
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "failed to load quartermaster entry: "+err.Error())
		return
	}
	if refs := s.quartermasterReferences(r.Context(), id); len(refs) > 0 {
		writeAuthError(w, http.StatusConflict, fmt.Sprintf("quartermaster entry %q is still referenced by: %s", cred.Name, strings.Join(refs, ", ")))
		return
	}
	if err := s.quartermaster.Delete(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, quartermaster.ErrSystemEntry) {
			status = http.StatusForbidden
		}
		writeAuthError(w, status, err.Error())
		return
	}
	s.recordAuditEvent(r, "quartermaster.delete", fmt.Sprintf("quartermaster entry %s (%s) %s", cred.ID, cred.Kind, cred.Name))
	s.notify("quartermaster.credential-deleted", "warning", fmt.Sprintf("Credential %q deleted", cred.Name), cred.Kind,
		map[string]string{"credential": cred.ID, "kind": cred.Kind})
	writeSettingsJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}
