package stores

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// NewJSONBlueprintStore persists saved cluster blueprints to one JSON
// file, mirroring JSONGroupStore/JSONClusterStore.
func NewJSONBlueprintStore(filePath string) (*JSONBlueprintStore, error) {
	s := &JSONBlueprintStore{
		filePath:   filePath,
		blueprints: make(map[string]model.ClusterBlueprint),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type blueprintFileEnvelope struct {
	Version    int                      `json:"version"`
	Blueprints []model.ClusterBlueprint `json:"blueprints"`
}

func (s *JSONBlueprintStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read blueprint store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env blueprintFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse blueprint store %q: %w", s.filePath, err)
	}
	for _, bp := range env.Blueprints {
		s.blueprints[bp.ID] = bp
	}
	return nil
}

func (s *JSONBlueprintStore) saveLocked() error {
	list := make([]model.ClusterBlueprint, 0, len(s.blueprints))
	for _, bp := range s.blueprints {
		list = append(list, bp)
	}
	slices.SortFunc(list, func(a, b model.ClusterBlueprint) int {
		return strings.Compare(a.Name, b.Name)
	})
	data, err := json.Marshal(blueprintFileEnvelope{Version: 1, Blueprints: list})
	if err != nil {
		return fmt.Errorf("marshal blueprint store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".blueprints-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp store file: %w", err)
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp store file: %w", err)
	}
	if err := tmpFile.Chmod(0o600); err != nil {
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

func (s *JSONBlueprintStore) List(ctx context.Context) ([]model.ClusterBlueprint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.ClusterBlueprint, 0, len(s.blueprints))
	for _, bp := range s.blueprints {
		res = append(res, bp)
	}
	slices.SortFunc(res, func(a, b model.ClusterBlueprint) int {
		return strings.Compare(a.Name, b.Name)
	})
	return res, nil
}

func (s *JSONBlueprintStore) GetByID(ctx context.Context, id string) (model.ClusterBlueprint, error) {
	if err := ctx.Err(); err != nil {
		return model.ClusterBlueprint{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	bp, ok := s.blueprints[id]
	if !ok {
		return model.ClusterBlueprint{}, fmt.Errorf("%w: %q", ErrBlueprintNotFound, id)
	}
	return bp, nil
}

func (s *JSONBlueprintStore) Upsert(ctx context.Context, bp model.ClusterBlueprint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.blueprints[bp.ID]
	s.blueprints[bp.ID] = bp
	if err := s.saveLocked(); err != nil {
		if existed {
			s.blueprints[bp.ID] = prev
		} else {
			delete(s.blueprints, bp.ID)
		}
		return err
	}
	return nil
}

func (s *JSONBlueprintStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.blueprints[id]
	if !existed {
		return nil
	}
	delete(s.blueprints, id)
	if err := s.saveLocked(); err != nil {
		s.blueprints[id] = prev
		return err
	}
	return nil
}

func (s *JSONBlueprintStore) Close() error {
	return nil
}
