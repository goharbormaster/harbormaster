package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

var errReadFileFailed = errors.New("failed to read uploaded file")

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readUploadedFormFile(r *http.Request, field string) ([]byte, string, error) {
	file, header, err := r.FormFile(field)
	if err != nil {
		return nil, "", fmt.Errorf("missing %q field in upload", field)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", errReadFileFailed, err)
	}

	return data, header.Filename, nil
}

// resolveCluster resolves a cluster reference — an ID (primary) or a
// cluster name when it is unique — to its record. Multiple clusters
// sharing a name yield ErrAmbiguousCluster (wrapped, listing the
// candidate IDs); no match yields ErrNotFound (wrapped).
func (s *Server) resolveCluster(ctx context.Context, ref string) (model.ClusterRecord, error) {
	ref = strings.TrimSpace(ref)
	if rec, err := s.store.Get(ctx, ref); err == nil {
		return s.withResolvedKubeconfig(rec), nil
	} else if !errors.Is(err, storage.ErrNotFound) {
		return model.ClusterRecord{}, err
	}

	matches, err := s.store.GetByName(ctx, ref)
	if err != nil {
		return model.ClusterRecord{}, err
	}
	switch len(matches) {
	case 0:
		return model.ClusterRecord{}, fmt.Errorf("%w: %q", storage.ErrNotFound, ref)
	case 1:
		return s.withResolvedKubeconfig(matches[0]), nil
	default:
		ids := make([]string, len(matches))
		for i, m := range matches {
			ids[i] = m.ID
		}
		return model.ClusterRecord{}, fmt.Errorf("%w: %q matches %d clusters (ids: %s); use a cluster ID",
			storage.ErrAmbiguousCluster, ref, len(matches), strings.Join(ids, ", "))
	}
}

// writeClusterResolveError maps resolveCluster errors to HTTP codes.
func writeClusterResolveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrAmbiguousCluster):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, http.StatusNotFound, "Cluster not found")
	default:
		writeError(w, http.StatusInternalServerError, "Failed to load cluster: "+err.Error())
	}
}

func (s *Server) getClusterRecord(w http.ResponseWriter, r *http.Request) (model.ClusterRecord, bool) {
	ref := strings.TrimSpace(r.PathValue("id"))
	if ref == "" {
		writeError(w, http.StatusBadRequest, "Cluster id or name is required")
		return model.ClusterRecord{}, false
	}

	rec, err := s.resolveCluster(r.Context(), ref)
	if err != nil {
		writeClusterResolveError(w, err)
		return model.ClusterRecord{}, false
	}

	return rec, true
}

func (s *Server) getClusterWithKubeconfig(w http.ResponseWriter, r *http.Request) (model.ClusterRecord, bool) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return model.ClusterRecord{}, false
	}

	if rec.Kubeconfig == "" {
		writeError(w, http.StatusBadRequest, "Cluster has no kubeconfig")
		return model.ClusterRecord{}, false
	}

	return rec, true
}

func (s *Server) connectClusterFromRequest(w http.ResponseWriter, r *http.Request) (*k8s.Client, bool) {
	ref := strings.TrimSpace(r.PathValue("id"))
	if ref == "" {
		writeError(w, http.StatusBadRequest, "Cluster id or name is required")
		return nil, false
	}

	client, err := s.ConnectCluster(r.Context(), ref)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}

	return client, true
}
