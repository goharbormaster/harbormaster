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

	"github.com/goharbormaster/harbormaster/internal/model"
)

// JSONBareMetalHostStore persists the bare-metal host inventory to
// one JSON file, mirroring JSONTokenStore.
func NewJSONBareMetalHostStore(filePath string) (*JSONBareMetalHostStore, error) {
	s := &JSONBareMetalHostStore{
		filePath: filePath,
		hosts:    make(map[string]model.BareMetalHost),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type bareMetalFileEnvelope struct {
	Version int                   `json:"version"`
	Hosts   []model.BareMetalHost `json:"hosts"`
}

func (s *JSONBareMetalHostStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read bare-metal host store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env bareMetalFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse bare-metal host store %q: %w", s.filePath, err)
	}
	for _, h := range env.Hosts {
		s.hosts[h.ID] = cloneBareMetalHost(h)
	}
	return nil
}

// saveLocked persists the whole inventory atomically
// (temp file + rename, 0600). Caller holds mu (write).
func (s *JSONBareMetalHostStore) saveLocked() error {
	list := make([]model.BareMetalHost, 0, len(s.hosts))
	for _, h := range s.hosts {
		list = append(list, cloneBareMetalHost(h))
	}
	slices.SortFunc(list, func(a, b model.BareMetalHost) int {
		if a.Hostname != b.Hostname {
			if a.Hostname < b.Hostname {
				return -1
			}
			return 1
		}
		return 0
	})
	data, err := json.Marshal(bareMetalFileEnvelope{Version: 1, Hosts: list})
	if err != nil {
		return fmt.Errorf("marshal bare-metal host store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".baremetal-hosts-*.tmp")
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

func (s *JSONBareMetalHostStore) List(ctx context.Context) ([]model.BareMetalHost, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.BareMetalHost, 0, len(s.hosts))
	for _, h := range s.hosts {
		res = append(res, cloneBareMetalHost(h))
	}
	slices.SortFunc(res, func(a, b model.BareMetalHost) int {
		if a.Hostname != b.Hostname {
			if a.Hostname < b.Hostname {
				return -1
			}
			return 1
		}
		return 0
	})
	return res, nil
}

func (s *JSONBareMetalHostStore) GetByID(ctx context.Context, id string) (model.BareMetalHost, error) {
	if err := ctx.Err(); err != nil {
		return model.BareMetalHost{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	h, ok := s.hosts[id]
	if !ok {
		return model.BareMetalHost{}, fmt.Errorf("%w: %q", ErrBareMetalHostNotFound, id)
	}
	return cloneBareMetalHost(h), nil
}

func (s *JSONBareMetalHostStore) Upsert(ctx context.Context, host model.BareMetalHost) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.hosts[host.ID]
	s.hosts[host.ID] = cloneBareMetalHost(host)
	if err := s.saveLocked(); err != nil {
		if existed {
			s.hosts[host.ID] = prev
		} else {
			delete(s.hosts, host.ID)
		}
		return err
	}
	return nil
}

func (s *JSONBareMetalHostStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.hosts[id]
	if !existed {
		return fmt.Errorf("%w: %q", ErrBareMetalHostNotFound, id)
	}
	delete(s.hosts, id)
	if err := s.saveLocked(); err != nil {
		s.hosts[id] = prev
		return err
	}
	return nil
}

func (s *JSONBareMetalHostStore) Close() error { return nil }

func cloneBareMetalHost(h model.BareMetalHost) model.BareMetalHost {
	cp := h
	if h.Labels != nil {
		cp.Labels = maps.Clone(h.Labels)
	}
	return cp
}
