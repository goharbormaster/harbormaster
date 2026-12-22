package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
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
	// Expiry/rotation hints (metadata only, set by the operator).
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	RotateAfterDays int        `json:"rotateAfterDays,omitempty"`
}

func toQuartermasterDTO(c model.QuartermasterEntry) quartermasterDTO {
	return quartermasterDTO{
		ID: c.ID, Name: c.Name, Kind: c.Kind, System: c.System,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, LastUsedAt: c.LastUsedAt,
		ExpiresAt: c.ExpiresAt, RotateAfterDays: c.RotateAfterDays,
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
		// Optional expiry/rotation hints (metadata, not secret material).
		ExpiresAt       *string `json:"expiresAt"`
		RotateAfterDays *int    `json:"rotateAfterDays"`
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
	if req.ExpiresAt != nil || req.RotateAfterDays != nil {
		expires, days, perr := mergedMetadata(cred, req.ExpiresAt, req.RotateAfterDays)
		if perr != nil {
			writeAuthError(w, http.StatusBadRequest, perr.Error())
			return
		}
		if updated, merr := s.quartermaster.SetMetadata(r.Context(), cred.ID, expires, days); merr == nil {
			cred = updated
		}
	}
	s.recordAuditEvent(r, "quartermaster.rotate", fmt.Sprintf("quartermaster entry %s (%s) %s", cred.ID, cred.Kind, cred.Name))
	s.notify("quartermaster.credential-rotated", "info", fmt.Sprintf("Credential %q rotated", cred.Name), cred.Kind,
		map[string]string{"credential": cred.ID, "kind": cred.Kind})
	writeSettingsJSON(w, http.StatusOK, toQuartermasterDTO(cred))
}

// mergedMetadata applies an optional expiresAt/rotateAfterDays patch to a
// credential's current hints (nil patch field = keep).
func mergedMetadata(cred model.QuartermasterEntry, expiresAt *string, rotateAfterDays *int) (*time.Time, int, error) {
	expires := cred.ExpiresAt
	if expiresAt != nil {
		raw := strings.TrimSpace(*expiresAt)
		if raw == "" {
			expires = nil
		} else {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return nil, 0, fmt.Errorf("expiresAt must be RFC3339: %w", err)
			}
			expires = &parsed
		}
	}
	days := cred.RotateAfterDays
	if rotateAfterDays != nil {
		if *rotateAfterDays < 0 {
			return nil, 0, fmt.Errorf("rotateAfterDays must be >= 0")
		}
		days = *rotateAfterDays
	}
	return expires, days, nil
}

// handleSetQuartermasterMetadata updates expiry/rotation hints without
// touching the secret.
func (s *Server) handleSetQuartermasterMetadata(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		ExpiresAt       *string `json:"expiresAt"`
		RotateAfterDays *int    `json:"rotateAfterDays"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	cred, err := s.quartermaster.GetByID(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, storage.ErrQuartermasterEntryNotFound) {
			status = http.StatusNotFound
		}
		writeAuthError(w, status, err.Error())
		return
	}
	expires, days, err := mergedMetadata(cred, req.ExpiresAt, req.RotateAfterDays)
	if err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.quartermaster.SetMetadata(r.Context(), id, expires, days)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, quartermaster.ErrSystemEntry) {
			status = http.StatusForbidden
		}
		writeAuthError(w, status, err.Error())
		return
	}
	writeSettingsJSON(w, http.StatusOK, toQuartermasterDTO(updated))
}

// handleGetQuartermasterReferences lists the places that still use a
// credential (same scan as delete refusal).
func (s *Server) handleGetQuartermasterReferences(w http.ResponseWriter, r *http.Request) {
	if s.quartermasterUnavailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, err := s.quartermaster.GetByID(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, storage.ErrQuartermasterEntryNotFound) {
			status = http.StatusNotFound
		}
		writeAuthError(w, status, err.Error())
		return
	}
	refs := s.quartermasterReferences(r.Context(), id)
	if refs == nil {
		refs = []string{}
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{"references": refs})
}

// quartermasterReferences lists human-readable targets still
// referencing a vault credential (cluster SSH config, node SSH,
// bare-metal hosts, webhook secrets, plugin/barrelman configs and the
// persisted settings) so deletion can be refused with context.
func (s *Server) quartermasterReferences(ctx context.Context, id string) []string {
	var refs []string
	ref := quartermaster.ReferencePrefix + id
	hasRef := func(values ...string) bool {
		for _, v := range values {
			if strings.TrimSpace(v) == ref || strings.TrimSpace(v) == id {
				return true
			}
		}
		return false
	}
	configRefs := func(configs map[string]map[string]string) bool {
		for _, values := range configs {
			for _, v := range values {
				if strings.TrimSpace(v) == ref {
					return true
				}
			}
		}
		return false
	}
	pluginRefs := func(cfg model.PluginConfig) bool {
		for _, section := range []map[string]string{cfg.Conn, cfg.Additional, cfg.Settings} {
			for _, v := range section {
				if strings.TrimSpace(v) == ref {
					return true
				}
			}
		}
		return false
	}

	if s.storeBackend != nil {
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
					if hasRef(rec.Config.WebhookAuth.Secret) {
						refs = append(refs, fmt.Sprintf("cluster %q webhook secret", rec.Name))
					}
					if pluginRefs(rec.PluginConn) {
						refs = append(refs, fmt.Sprintf("cluster %q drydock config", rec.Name))
					}
					if configRefs(rec.Config.Barrelmen.Configs) {
						refs = append(refs, fmt.Sprintf("cluster %q barrelmen config", rec.Name))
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
		if s.storeBackend.Domains != nil {
			if domains, err := s.storeBackend.Domains.List(ctx); err == nil {
				for _, d := range domains {
					if configRefs(d.Barrelmen.Configs) {
						refs = append(refs, fmt.Sprintf("domain %q barrelmen config", d.Name))
					}
				}
			}
		}
	}
	// Persisted settings: OIDC/LDAP/Redis/ExternalDNS secrets, global plugin
	// settings and the global barrelman configs.
	if s.settingsStore != nil {
		if st, _, err := s.settingsStore.Load(); err == nil {
			externalDNSToken := ""
			if st.Networks.ExternalDNSToken != nil {
				externalDNSToken = *st.Networks.ExternalDNSToken
			}
			for _, f := range []struct{ label, value string }{
				{"settings oidc client secret", st.OIDC.ClientSecret},
				{"settings LDAP bind password", st.LDAP.BindPassword},
				{"settings Redis URL", st.Sessions.RedisURL},
				{"settings ExternalDNS token", externalDNSToken},
			} {
				if hasRef(f.value) {
					refs = append(refs, f.label)
				}
			}
			for name, values := range st.Plugins {
				for key, v := range values {
					if strings.TrimSpace(v) == ref {
						refs = append(refs, fmt.Sprintf("settings plugin %q field %q", name, key))
					}
				}
			}
			for name, values := range st.Barrelmen.Configs {
				for key, v := range values {
					if strings.TrimSpace(v) == ref {
						refs = append(refs, fmt.Sprintf("settings barrelman %q field %q", name, key))
					}
				}
			}
		}
	}
	sort.Strings(refs)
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
