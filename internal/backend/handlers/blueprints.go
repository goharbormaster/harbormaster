package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// maxBlueprintNameLen matches the cluster name limit.
const maxBlueprintNameLen = 63

// blueprints returns the blueprint store or writes a 503 and returns nil.
func (s *Server) blueprintsOrError(w http.ResponseWriter) storage.BlueprintStore {
	if s.blueprints == nil {
		writeError(w, http.StatusServiceUnavailable, "blueprint store unavailable")
		return nil
	}
	return s.blueprints
}

// sanitizeBlueprint trims and validates a submitted blueprint. Secrets
// are references only: plaintext SSH passwords/keys are dropped here so a
// blueprint can never carry them, only Quartermaster IDs.
func sanitizeBlueprint(bp model.ClusterBlueprint) (model.ClusterBlueprint, error) {
	bp.Name = strings.TrimSpace(bp.Name)
	if bp.Name == "" {
		return bp, fmt.Errorf("name is required")
	}
	if len(bp.Name) > maxBlueprintNameLen {
		return bp, fmt.Errorf("name is too long (max %d characters)", maxBlueprintNameLen)
	}
	bp.Description = strings.TrimSpace(bp.Description)
	bp.Platform = strings.TrimSpace(bp.Platform)
	bp.Cluster.ClusterName = strings.TrimSpace(bp.Cluster.ClusterName)
	bp.Cluster.Provision.SSHConfig.SSHPassword = ""
	bp.Cluster.Provision.SSHConfig.SSHKey = ""
	for i := range bp.Apps {
		bp.Apps[i].AppID = strings.TrimSpace(bp.Apps[i].AppID)
	}
	return bp, nil
}

// redactBlueprint hides secret-looking plugin connection values on the
// way out (same rules as cluster records).
func redactBlueprint(bp model.ClusterBlueprint) model.ClusterBlueprint {
	bp.PluginConn.Conn = redactSecretMap(bp.PluginConn.Conn)
	bp.PluginConn.Additional = redactSecretMap(bp.PluginConn.Additional)
	bp.Cluster = redactClusterConfig(bp.Cluster)
	return bp
}

func decodeBlueprint(w http.ResponseWriter, r *http.Request) (model.ClusterBlueprint, bool) {
	var bp model.ClusterBlueprint
	if err := json.NewDecoder(r.Body).Decode(&bp); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return bp, false
	}
	return bp, true
}

func (s *Server) HandleListBlueprints(w http.ResponseWriter, r *http.Request) {
	store := s.blueprintsOrError(w)
	if store == nil {
		return
	}
	list, err := store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list blueprints: "+err.Error())
		return
	}
	// Starter blueprints ship with the binary; user-saved ones follow.
	list = append(builtinBlueprints(), list...)
	for i := range list {
		list[i] = redactBlueprint(list[i])
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) HandleGetBlueprint(w http.ResponseWriter, r *http.Request) {
	store := s.blueprintsOrError(w)
	if store == nil {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	bp, err := store.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrBlueprintNotFound) {
			if builtin, ok := builtinBlueprint(id); ok {
				writeJSON(w, http.StatusOK, redactBlueprint(builtin))
				return
			}
			writeError(w, http.StatusNotFound, "Blueprint not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to read blueprint: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, redactBlueprint(bp))
}

func (s *Server) HandleCreateBlueprint(w http.ResponseWriter, r *http.Request) {
	store := s.blueprintsOrError(w)
	if store == nil {
		return
	}
	bp, ok := decodeBlueprint(w, r)
	if !ok {
		return
	}
	bp, err := sanitizeBlueprint(bp)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create blueprint: "+err.Error())
		return
	}
	now := time.Now().UTC()
	bp.ID = id
	bp.CreatedAt = now
	bp.UpdatedAt = now
	if err := store.Upsert(r.Context(), bp); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save blueprint: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, redactBlueprint(bp))
}

func (s *Server) HandleUpdateBlueprint(w http.ResponseWriter, r *http.Request) {
	store := s.blueprintsOrError(w)
	if store == nil {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := builtinBlueprint(id); ok {
		writeError(w, http.StatusBadRequest, "Built-in blueprints are read-only; duplicate it to edit")
		return
	}
	existing, err := store.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrBlueprintNotFound) {
			writeError(w, http.StatusNotFound, "Blueprint not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to read blueprint: "+err.Error())
		return
	}
	bp, ok := decodeBlueprint(w, r)
	if !ok {
		return
	}
	bp, err = sanitizeBlueprint(bp)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	bp.ID = existing.ID
	bp.CreatedAt = existing.CreatedAt
	bp.UpdatedAt = time.Now().UTC()
	if err := store.Upsert(r.Context(), bp); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save blueprint: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, redactBlueprint(bp))
}

func (s *Server) HandleDeleteBlueprint(w http.ResponseWriter, r *http.Request) {
	store := s.blueprintsOrError(w)
	if store == nil {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := builtinBlueprint(id); ok {
		writeError(w, http.StatusBadRequest, "Built-in blueprints are read-only; duplicate it to edit")
		return
	}
	if err := store.Delete(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete blueprint: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}
