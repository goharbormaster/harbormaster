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

// newJSONEntityStore loads one JSON envelope file and returns its list of
// entries plus a save callback - the shared shape of the small entity
// stores below (pools, DNS records, zones).
func newJSONEntityStore[T any](path, key string) ([]T, func([]T) error, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}
	data, err := os.ReadFile(path)
	items := []T{}
	if err == nil && len(bytes.TrimSpace(data)) > 0 {
		var env map[string]json.RawMessage
		if err := json.Unmarshal(data, &env); err != nil {
			return nil, nil, fmt.Errorf("parse store %q: %w", path, err)
		}
		if raw, ok := env[key]; ok {
			if err := json.Unmarshal(raw, &items); err != nil {
				return nil, nil, fmt.Errorf("parse %s in %q: %w", key, path, err)
			}
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("read store %q: %w", path, err)
	}

	save := func(next []T) error {
		data, err := json.Marshal(map[string]any{"version": 1, key: next})
		if err != nil {
			return fmt.Errorf("marshal store: %w", err)
		}
		dir := filepath.Dir(path)
		tmp, err := os.CreateTemp(dir, ".store-*.tmp")
		if err != nil {
			return fmt.Errorf("create temp store file: %w", err)
		}
		tmpPath := tmp.Name()
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return fmt.Errorf("write temp store file: %w", err)
		}
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return fmt.Errorf("chmod temp store file: %w", err)
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("close temp store file: %w", err)
		}
		if err := os.Rename(tmpPath, path); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("commit store file %q: %w", path, err)
		}
		return nil
	}
	return items, save, nil
}

// --- Network pools ---------------------------------------------------------

func NewJSONNetworkPoolStore(path string) (*JSONNetworkPoolStore, error) {
	items, save, err := newJSONEntityStore[model.NetworkPool](path, "pools")
	if err != nil {
		return nil, err
	}
	s := &JSONNetworkPoolStore{path: path, pools: map[string]model.NetworkPool{}, saveFn: save}
	for _, p := range items {
		s.pools[p.ID] = p
	}
	return s, nil
}

func (s *JSONNetworkPoolStore) List(ctx context.Context) ([]model.NetworkPool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.NetworkPool, 0, len(s.pools))
	for _, p := range s.pools {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b model.NetworkPool) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *JSONNetworkPoolStore) GetByID(ctx context.Context, id string) (model.NetworkPool, error) {
	if err := ctx.Err(); err != nil {
		return model.NetworkPool{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pools[id]
	if !ok {
		return model.NetworkPool{}, fmt.Errorf("%w: %q", ErrNetworkPoolNotFound, id)
	}
	return p, nil
}

func (s *JSONNetworkPoolStore) Upsert(ctx context.Context, pool model.NetworkPool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.pools[pool.ID]
	s.pools[pool.ID] = pool
	if err := s.persistLocked(); err != nil {
		if existed {
			s.pools[pool.ID] = prev
		} else {
			delete(s.pools, pool.ID)
		}
		return err
	}
	return nil
}

func (s *JSONNetworkPoolStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.pools[id]
	if !existed {
		return nil
	}
	delete(s.pools, id)
	if err := s.persistLocked(); err != nil {
		s.pools[id] = prev
		return err
	}
	return nil
}

func (s *JSONNetworkPoolStore) persistLocked() error {
	list := make([]model.NetworkPool, 0, len(s.pools))
	for _, p := range s.pools {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b model.NetworkPool) int { return strings.Compare(a.ID, b.ID) })
	return s.saveFn(list)
}

func (s *JSONNetworkPoolStore) Close() error { return nil }

// --- DNS records -----------------------------------------------------------

func NewJSONDNSRecordStore(path string) (*JSONDNSRecordStore, error) {
	items, save, err := newJSONEntityStore[model.DNSRecord](path, "records")
	if err != nil {
		return nil, err
	}
	s := &JSONDNSRecordStore{path: path, records: map[string]model.DNSRecord{}, saveFn: save}
	for _, r := range items {
		s.records[r.ID] = r
	}
	return s, nil
}

func (s *JSONDNSRecordStore) List(ctx context.Context) ([]model.DNSRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.DNSRecord, 0, len(s.records))
	for _, r := range s.records {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b model.DNSRecord) int {
		if a.Domain != b.Domain {
			return strings.Compare(a.Domain, b.Domain)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (s *JSONDNSRecordStore) GetByID(ctx context.Context, id string) (model.DNSRecord, error) {
	if err := ctx.Err(); err != nil {
		return model.DNSRecord{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	if !ok {
		return model.DNSRecord{}, fmt.Errorf("%w: %q", ErrDNSRecordNotFound, id)
	}
	return r, nil
}

func (s *JSONDNSRecordStore) Upsert(ctx context.Context, rec model.DNSRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.records[rec.ID]
	s.records[rec.ID] = rec
	if err := s.persistLocked(); err != nil {
		if existed {
			s.records[rec.ID] = prev
		} else {
			delete(s.records, rec.ID)
		}
		return err
	}
	return nil
}

func (s *JSONDNSRecordStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.records[id]
	if !existed {
		return nil
	}
	delete(s.records, id)
	if err := s.persistLocked(); err != nil {
		s.records[id] = prev
		return err
	}
	return nil
}

func (s *JSONDNSRecordStore) persistLocked() error {
	list := make([]model.DNSRecord, 0, len(s.records))
	for _, r := range s.records {
		list = append(list, r)
	}
	slices.SortFunc(list, func(a, b model.DNSRecord) int { return strings.Compare(a.ID, b.ID) })
	return s.saveFn(list)
}

func (s *JSONDNSRecordStore) Close() error { return nil }

// --- DNS zones -------------------------------------------------------------

func NewJSONDNSZoneStore(path string) (*JSONDNSZoneStore, error) {
	items, save, err := newJSONEntityStore[model.DNSZone](path, "zones")
	if err != nil {
		return nil, err
	}
	s := &JSONDNSZoneStore{path: path, zones: map[string]model.DNSZone{}, saveFn: save}
	for _, z := range items {
		s.zones[z.Domain] = z
	}
	return s, nil
}

func (s *JSONDNSZoneStore) List(ctx context.Context) ([]model.DNSZone, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.DNSZone, 0, len(s.zones))
	for _, z := range s.zones {
		out = append(out, z)
	}
	slices.SortFunc(out, func(a, b model.DNSZone) int { return strings.Compare(a.Domain, b.Domain) })
	return out, nil
}

func (s *JSONDNSZoneStore) Get(ctx context.Context, domain string) (model.DNSZone, error) {
	if err := ctx.Err(); err != nil {
		return model.DNSZone{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	z, ok := s.zones[model.NormalizeDNSDomain(domain)]
	if !ok {
		return model.DNSZone{}, fmt.Errorf("%w: %q", ErrDNSZoneNotFound, domain)
	}
	return z, nil
}

func (s *JSONDNSZoneStore) Upsert(ctx context.Context, zone model.DNSZone) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	zone.Domain = model.NormalizeDNSDomain(zone.Domain)
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.zones[zone.Domain]
	s.zones[zone.Domain] = zone
	if err := s.persistLocked(); err != nil {
		if existed {
			s.zones[zone.Domain] = prev
		} else {
			delete(s.zones, zone.Domain)
		}
		return err
	}
	return nil
}

func (s *JSONDNSZoneStore) Delete(ctx context.Context, domain string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := model.NormalizeDNSDomain(domain)
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.zones[key]
	if !existed {
		return nil
	}
	delete(s.zones, key)
	if err := s.persistLocked(); err != nil {
		s.zones[key] = prev
		return err
	}
	return nil
}

func (s *JSONDNSZoneStore) persistLocked() error {
	list := make([]model.DNSZone, 0, len(s.zones))
	for _, z := range s.zones {
		list = append(list, z)
	}
	slices.SortFunc(list, func(a, b model.DNSZone) int { return strings.Compare(a.Domain, b.Domain) })
	return s.saveFn(list)
}

func (s *JSONDNSZoneStore) Close() error { return nil }
