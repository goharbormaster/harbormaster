package stores

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// JSONQuartermasterStore persists encrypted vault records to one JSON
// file (0600), mirroring JSONBareMetalHostStore. Records contain
// ciphertext + wrapped DEKs only — never plaintext or the KEK.
func NewJSONQuartermasterStore(filePath string) (*JSONQuartermasterStore, error) {
	s := &JSONQuartermasterStore{
		filePath: filePath,
		entries:  make(map[string]model.QuartermasterEntry),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type quartermasterFileEnvelope struct {
	Version        int                        `json:"version"`
	Quartermasters []model.QuartermasterEntry `json:"quartermasters"`
}

func (s *JSONQuartermasterStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read quartermaster store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env quartermasterFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse quartermaster store %q: %w", s.filePath, err)
	}
	for _, c := range env.Quartermasters {
		s.entries[c.ID] = model.CloneQuartermasterEntry(c)
	}
	return nil
}

// saveLocked persists the whole vault atomically (temp file +
// rename, 0600). Caller holds mu (write).
func (s *JSONQuartermasterStore) saveLocked() error {
	list := make([]model.QuartermasterEntry, 0, len(s.entries))
	for _, c := range s.entries {
		list = append(list, model.CloneQuartermasterEntry(c))
	}
	slices.SortFunc(list, func(a, b model.QuartermasterEntry) int {
		if a.Name != b.Name {
			if a.Name < b.Name {
				return -1
			}
			return 1
		}
		return 0
	})
	data, err := json.Marshal(quartermasterFileEnvelope{Version: 1, Quartermasters: list})
	if err != nil {
		return fmt.Errorf("marshal quartermaster store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".quartermasters-*.tmp")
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

func (s *JSONQuartermasterStore) List(ctx context.Context) ([]model.QuartermasterEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.QuartermasterEntry, 0, len(s.entries))
	for _, c := range s.entries {
		res = append(res, model.CloneQuartermasterEntry(c))
	}
	slices.SortFunc(res, func(a, b model.QuartermasterEntry) int {
		if a.Name != b.Name {
			if a.Name < b.Name {
				return -1
			}
			return 1
		}
		return 0
	})
	return res, nil
}

func (s *JSONQuartermasterStore) GetByID(ctx context.Context, id string) (model.QuartermasterEntry, error) {
	if err := ctx.Err(); err != nil {
		return model.QuartermasterEntry{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	c, ok := s.entries[id]
	if !ok {
		return model.QuartermasterEntry{}, fmt.Errorf("%w: %q", ErrQuartermasterEntryNotFound, id)
	}
	return model.CloneQuartermasterEntry(c), nil
}

func (s *JSONQuartermasterStore) Upsert(ctx context.Context, cred model.QuartermasterEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.entries[cred.ID]
	s.entries[cred.ID] = model.CloneQuartermasterEntry(cred)
	if err := s.saveLocked(); err != nil {
		if existed {
			s.entries[cred.ID] = prev
		} else {
			delete(s.entries, cred.ID)
		}
		return err
	}
	return nil
}

func (s *JSONQuartermasterStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.entries[id]
	if !existed {
		return fmt.Errorf("%w: %q", ErrQuartermasterEntryNotFound, id)
	}
	delete(s.entries, id)
	if err := s.saveLocked(); err != nil {
		s.entries[id] = prev
		return err
	}
	return nil
}

func (s *JSONQuartermasterStore) Close() error { return nil }
