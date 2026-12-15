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

// JSONGroupStore persists managed groups to one JSON file, mirroring
// JSONClusterStore/JSONTokenStore. Groups are keyed by ID (== name).
func NewJSONGroupStore(filePath string) (*JSONGroupStore, error) {
	s := &JSONGroupStore{
		filePath: filePath,
		groups:   make(map[string]model.UserGroup),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type groupFileEnvelope struct {
	Version int               `json:"version"`
	Groups  []model.UserGroup `json:"groups"`
}

func (s *JSONGroupStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read group store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env groupFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse group store %q: %w", s.filePath, err)
	}
	for _, g := range env.Groups {
		s.groups[g.ID] = cloneUserGroup(g)
	}
	return nil
}

func (s *JSONGroupStore) saveLocked() error {
	list := make([]model.UserGroup, 0, len(s.groups))
	for _, g := range s.groups {
		list = append(list, g)
	}
	slices.SortFunc(list, func(a, b model.UserGroup) int {
		return strings.Compare(a.Name, b.Name)
	})
	data, err := json.Marshal(groupFileEnvelope{Version: 1, Groups: list})
	if err != nil {
		return fmt.Errorf("marshal group store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".groups-*.tmp")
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

func (s *JSONGroupStore) List(ctx context.Context) ([]model.UserGroup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.UserGroup, 0, len(s.groups))
	for _, g := range s.groups {
		res = append(res, cloneUserGroup(g))
	}
	slices.SortFunc(res, func(a, b model.UserGroup) int {
		return strings.Compare(a.Name, b.Name)
	})
	return res, nil
}

func (s *JSONGroupStore) GetByID(ctx context.Context, id string) (model.UserGroup, error) {
	if err := ctx.Err(); err != nil {
		return model.UserGroup{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	g, ok := s.groups[id]
	if !ok {
		return model.UserGroup{}, fmt.Errorf("%w: %q", ErrGroupNotFound, id)
	}
	return cloneUserGroup(g), nil
}

func (s *JSONGroupStore) Upsert(ctx context.Context, group model.UserGroup) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.groups[group.ID]
	s.groups[group.ID] = cloneUserGroup(group)

	if err := s.saveLocked(); err != nil {
		if existed {
			s.groups[group.ID] = prev
		} else {
			delete(s.groups, group.ID)
		}
		return err
	}
	return nil
}

func (s *JSONGroupStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.groups[id]
	if !existed {
		return nil
	}

	delete(s.groups, id)
	if err := s.saveLocked(); err != nil {
		s.groups[id] = prev
		return err
	}
	return nil
}

func (s *JSONGroupStore) Close() error {
	return nil
}

func cloneUserGroup(g model.UserGroup) model.UserGroup {
	cp := g
	cp.Roles = slices.Clone(g.Roles)
	return cp
}
