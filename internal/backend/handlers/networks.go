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

// Network inventory API (underlay address pools): CRUD plus a computed
// usage view. Clusters consume pool addresses through their ControlVIP and
// node IPs; nothing is allocated implicitly here.

func (s *Server) networkPoolsOrError(w http.ResponseWriter) storage.NetworkPoolStore {
	if s.networkPools == nil {
		writeError(w, http.StatusServiceUnavailable, "network pool store unavailable")
		return nil
	}
	return s.networkPools
}

// HandleListNetworkPools serves GET /api/networks.
func (s *Server) HandleListNetworkPools(w http.ResponseWriter, r *http.Request) {
	store := s.networkPoolsOrError(w)
	if store == nil {
		return
	}
	pools, err := store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list network pools: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pools)
}

// HandleGetNetworkPool serves GET /api/networks/{id}.
func (s *Server) HandleGetNetworkPool(w http.ResponseWriter, r *http.Request) {
	store := s.networkPoolsOrError(w)
	if store == nil {
		return
	}
	pool, err := store.GetByID(r.Context(), strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		if errors.Is(err, storage.ErrNetworkPoolNotFound) {
			writeError(w, http.StatusNotFound, "Network pool not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to read network pool: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pool)
}

// HandleCreateNetworkPool serves POST /api/networks.
func (s *Server) HandleCreateNetworkPool(w http.ResponseWriter, r *http.Request) {
	store := s.networkPoolsOrError(w)
	if store == nil {
		return
	}
	var pool model.NetworkPool
	if err := json.NewDecoder(r.Body).Decode(&pool); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create network pool: "+err.Error())
		return
	}
	now := time.Now().UTC()
	pool.ID = id
	pool.CreatedAt, pool.UpdatedAt = now, now
	normalizePool(&pool)
	if err := model.ValidateNetworkPool(pool); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := s.poolOverlapConflict(r, store, pool); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if err := store.Upsert(r.Context(), pool); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save network pool: "+err.Error())
		return
	}
	s.dispatchEvent("network.pool-created", "info", fmt.Sprintf("Network pool %q created", pool.Name), pool.CIDR, "create", nil,
		map[string]string{"pool": pool.ID, "cidr": pool.CIDR})
	writeJSON(w, http.StatusCreated, pool)
}

// HandleUpdateNetworkPool serves PUT /api/networks/{id}.
func (s *Server) HandleUpdateNetworkPool(w http.ResponseWriter, r *http.Request) {
	store := s.networkPoolsOrError(w)
	if store == nil {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	existing, err := store.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNetworkPoolNotFound) {
			writeError(w, http.StatusNotFound, "Network pool not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to read network pool: "+err.Error())
		return
	}
	var pool model.NetworkPool
	if err := json.NewDecoder(r.Body).Decode(&pool); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	pool.ID = existing.ID
	pool.CreatedAt = existing.CreatedAt
	pool.UpdatedAt = time.Now().UTC()
	normalizePool(&pool)
	if err := model.ValidateNetworkPool(pool); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := s.poolOverlapConflict(r, store, pool); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if err := store.Upsert(r.Context(), pool); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save network pool: "+err.Error())
		return
	}
	s.dispatchEvent("network.pool-updated", "info", fmt.Sprintf("Network pool %q updated", pool.Name), pool.CIDR, "update", nil,
		map[string]string{"pool": pool.ID, "cidr": pool.CIDR})
	writeJSON(w, http.StatusOK, pool)
}

// HandleDeleteNetworkPool serves DELETE /api/networks/{id}; a pool still
// holding cluster addresses cannot be deleted.
func (s *Server) HandleDeleteNetworkPool(w http.ResponseWriter, r *http.Request) {
	store := s.networkPoolsOrError(w)
	if store == nil {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	pool, err := store.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNetworkPoolNotFound) {
			writeError(w, http.StatusNotFound, "Network pool not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to read network pool: "+err.Error())
		return
	}
	usage, err := s.poolUsage(r, pool)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to compute pool usage: "+err.Error())
		return
	}
	if usage.Used > 0 {
		writeError(w, http.StatusConflict,
			"Network pool is in use by cluster addresses; reassign them first")
		return
	}
	if err := store.Delete(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete network pool: "+err.Error())
		return
	}
	s.dispatchEvent("network.pool-deleted", "warning", fmt.Sprintf("Network pool %q deleted", pool.Name), pool.CIDR, "delete", nil,
		map[string]string{"pool": pool.ID, "cidr": pool.CIDR})
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// HandleGetNetworkPoolUsage serves GET /api/networks/{id}/usage.
func (s *Server) HandleGetNetworkPoolUsage(w http.ResponseWriter, r *http.Request) {
	store := s.networkPoolsOrError(w)
	if store == nil {
		return
	}
	pool, err := store.GetByID(r.Context(), strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		if errors.Is(err, storage.ErrNetworkPoolNotFound) {
			writeError(w, http.StatusNotFound, "Network pool not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to read network pool: "+err.Error())
		return
	}
	usage, err := s.poolUsage(r, pool)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to compute pool usage: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

// poolUsage computes a pool's usage from the cluster records.
func (s *Server) poolUsage(r *http.Request, pool model.NetworkPool) (model.PoolUsage, error) {
	clusters, err := s.store.List(r.Context())
	if err != nil {
		return model.PoolUsage{}, err
	}
	return model.ComputePoolUsage(pool, clusters)
}

// poolOverlapConflict returns a message when the pool's CIDR overlaps
// another pool in the same scope (same domain, or either global).
func (s *Server) poolOverlapConflict(r *http.Request, store storage.NetworkPoolStore, pool model.NetworkPool) string {
	pools, err := store.List(r.Context())
	if err != nil {
		return ""
	}
	for _, other := range pools {
		if other.ID == pool.ID {
			continue
		}
		sameScope := other.Domain == pool.Domain || other.Domain == "" || pool.Domain == ""
		if sameScope && model.PoolsOverlap(pool, other) {
			return "CIDR " + pool.CIDR + " overlaps pool " + other.Name + " (" + other.CIDR + ")"
		}
	}
	return ""
}

func normalizePool(pool *model.NetworkPool) {
	pool.Name = strings.TrimSpace(pool.Name)
	pool.Domain = model.NormalizeDNSDomain(pool.Domain)
	pool.CIDR = strings.TrimSpace(pool.CIDR)
	pool.Gateway = strings.TrimSpace(pool.Gateway)
	pool.Range = strings.TrimSpace(pool.Range)
	for i, ex := range pool.Excluded {
		pool.Excluded[i] = strings.TrimSpace(ex)
	}
}
