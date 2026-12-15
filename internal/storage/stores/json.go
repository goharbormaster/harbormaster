package stores

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func NewJSONClusterStore(filePath string) (*JSONClusterStore, error) {
	s := &JSONClusterStore{
		filePath: filePath,
		clusters: make(map[string]model.ClusterRecord),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *JSONClusterStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read cluster store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, &s.clusters); err != nil {
		return fmt.Errorf("parse cluster store %q: %w", s.filePath, err)
	}
	if s.clusters == nil {
		s.clusters = make(map[string]model.ClusterRecord)
	}
	// Migrate the legacy name-keyed layout to ID-keyed records:
	// clusters created before IDs existed have no ID in their payload
	// and sit under their (formerly unique) name key. Assign IDs and
	// re-key, then persist so the migration happens once.
	migrated := false
	byID := make(map[string]model.ClusterRecord, len(s.clusters))
	for key, rec := range s.clusters {
		if rec.ID == "" {
			id, err := model.GenerateClusterID()
			if err != nil {
				return err
			}
			rec.ID = id
			migrated = true
		}
		if key != rec.ID {
			migrated = true
		}
		byID[rec.ID] = rec
	}
	s.clusters = byID
	if migrated {
		if err := s.saveLocked(); err != nil {
			return err
		}
	}
	return nil
}

func (s *JSONClusterStore) saveLocked() error {
	data, err := json.Marshal(s.clusters)
	if err != nil {
		return fmt.Errorf("marshal cluster store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".clusters-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp store file: %w", err)
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp store file: %w", err)
	}
	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod temp store file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp store file: %w", err)
	}

	if err := os.Rename(tmpPath, s.filePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit store file %q: %w", s.filePath, err)
	}
	return nil
}

func (s *JSONClusterStore) List(ctx context.Context) ([]model.ClusterRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.ClusterRecord, 0, len(s.clusters))
	for _, c := range s.clusters {
		res = append(res, cloneClusterRecord(c))
	}
	slices.SortFunc(res, func(a, b model.ClusterRecord) int {
		if a.CreatedAt.Equal(b.CreatedAt) {
			return strings.Compare(a.ID, b.ID)
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		return 1
	})
	return res, nil
}

func (s *JSONClusterStore) Get(ctx context.Context, id string) (model.ClusterRecord, error) {
	if err := ctx.Err(); err != nil {
		return model.ClusterRecord{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	c, ok := s.clusters[id]
	if !ok {
		return model.ClusterRecord{}, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	return cloneClusterRecord(c), nil
}

func (s *JSONClusterStore) GetByName(ctx context.Context, name string) ([]model.ClusterRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.ClusterRecord, 0)
	for _, c := range s.clusters {
		if c.Name == name {
			res = append(res, cloneClusterRecord(c))
		}
	}
	slices.SortFunc(res, func(a, b model.ClusterRecord) int {
		if a.CreatedAt.Equal(b.CreatedAt) {
			return strings.Compare(a.ID, b.ID)
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		return 1
	})
	return res, nil
}

func (s *JSONClusterStore) Upsert(ctx context.Context, record model.ClusterRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if record.ID == "" {
		id, err := model.GenerateClusterID()
		if err != nil {
			return err
		}
		record.ID = id
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.clusters[record.ID]
	s.clusters[record.ID] = cloneClusterRecord(record)

	if err := s.saveLocked(); err != nil {
		if existed {
			s.clusters[record.ID] = prev
		} else {
			delete(s.clusters, record.ID)
		}
		return err
	}
	return nil
}

func (s *JSONClusterStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.clusters[id]
	if !existed {
		return nil
	}

	delete(s.clusters, id)
	if err := s.saveLocked(); err != nil {
		s.clusters[id] = prev
		return err
	}
	return nil
}

func (s *JSONClusterStore) Close() error {
	return nil
}

func cloneClusterRecord(rec model.ClusterRecord) model.ClusterRecord {
	cp := rec
	cp.Nodes = slices.Clone(rec.Nodes)
	if rec.PluginConn.Conn != nil {
		cp.PluginConn.Conn = maps.Clone(rec.PluginConn.Conn)
	}
	if rec.PluginConn.Additional != nil {
		cp.PluginConn.Additional = maps.Clone(rec.PluginConn.Additional)
	}

	return cp
}
