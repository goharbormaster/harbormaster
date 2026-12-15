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

// JSONDomainStore persists managed domain records to one JSON
// file, mirroring JSONBareMetalHostStore. Keys are lowercased
// domain names (domain matching is case-insensitive).
func NewJSONDomainStore(filePath string) (*JSONDomainStore, error) {
	s := &JSONDomainStore{
		filePath: filePath,
		domains:  make(map[string]model.Domain),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type domainFileEnvelope struct {
	Version int            `json:"version"`
	Domains []model.Domain `json:"domains"`
}

func domainKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func (s *JSONDomainStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read domain store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env domainFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse domain store %q: %w", s.filePath, err)
	}
	for _, d := range env.Domains {
		s.domains[domainKey(d.Name)] = d
	}
	return nil
}

// saveLocked persists the whole domain list atomically
// (temp file + rename, 0600). Caller holds mu (write).
func (s *JSONDomainStore) saveLocked() error {
	list := make([]model.Domain, 0, len(s.domains))
	for _, d := range s.domains {
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b model.Domain) int {
		return strings.Compare(a.Name, b.Name)
	})
	data, err := json.Marshal(domainFileEnvelope{Version: 1, Domains: list})
	if err != nil {
		return fmt.Errorf("marshal domain store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".domains-*.tmp")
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

func (s *JSONDomainStore) List(ctx context.Context) ([]model.Domain, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.Domain, 0, len(s.domains))
	for _, d := range s.domains {
		res = append(res, d)
	}
	slices.SortFunc(res, func(a, b model.Domain) int {
		return strings.Compare(a.Name, b.Name)
	})
	return res, nil
}

func (s *JSONDomainStore) GetByName(ctx context.Context, name string) (model.Domain, error) {
	if err := ctx.Err(); err != nil {
		return model.Domain{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	d, ok := s.domains[domainKey(name)]
	if !ok {
		return model.Domain{}, fmt.Errorf("%w: %q", ErrDomainNotFound, name)
	}
	return d, nil
}

func (s *JSONDomainStore) Upsert(ctx context.Context, domain model.Domain) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	key := domainKey(domain.Name)
	prev, existed := s.domains[key]
	s.domains[key] = domain
	if err := s.saveLocked(); err != nil {
		if existed {
			s.domains[key] = prev
		} else {
			delete(s.domains, key)
		}
		return err
	}
	return nil
}

func (s *JSONDomainStore) Delete(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	key := domainKey(name)
	prev, existed := s.domains[key]
	if !existed {
		return fmt.Errorf("%w: %q", ErrDomainNotFound, name)
	}
	delete(s.domains, key)
	if err := s.saveLocked(); err != nil {
		s.domains[key] = prev
		return err
	}
	return nil
}

func (s *JSONDomainStore) Close() error { return nil }
