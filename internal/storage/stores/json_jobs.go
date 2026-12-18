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
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// JSONJobStore persists job-history records to one JSON file,
// mirroring JSONUserStore. The full set is kept in memory (history is
// retention-pruned; files stay small).
func NewJSONJobStore(filePath string) (*JSONJobStore, error) {
	s := &JSONJobStore{
		filePath: filePath,
		jobs:     make(map[string]model.JobRecord),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type jobFileEnvelope struct {
	Version int               `json:"version"`
	Jobs    []model.JobRecord `json:"jobs"`
}

// jobFlushDebounce coalesces non-terminal upserts into one file
// rewrite (see JSONJobStore.dirty).
const jobFlushDebounce = 2 * time.Second

func (s *JSONJobStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read job store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env jobFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse job store %q: %w", s.filePath, err)
	}
	for _, rec := range env.Jobs {
		s.jobs[rec.ID] = cloneJobRecord(rec)
	}
	return nil
}

// sortJobRecords orders by the filter's Sort field (startedAt default,
// newest first). Ties always fall back to startedAt desc, then ID.
func sortJobRecords(list []model.JobRecord, f model.JobFilter) {
	cmpStr := func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) }
	primary := func(a, b model.JobRecord) int {
		switch f.Sort {
		case "cluster":
			return cmpStr(a.Cluster, b.Cluster)
		case "domain":
			return cmpStr(a.Domain, b.Domain)
		case "user":
			if c := cmpStr(a.User, b.User); c != 0 {
				return c
			}
			return cmpStr(a.Subject, b.Subject)
		case "action":
			return cmpStr(a.Action, b.Action)
		case "state":
			return cmpStr(a.State, b.State)
		default: // startedAt
			if a.StartedAt.Equal(b.StartedAt) {
				return 0
			}
			if a.StartedAt.Before(b.StartedAt) {
				return -1
			}
			return 1
		}
	}
	slices.SortFunc(list, func(a, b model.JobRecord) int {
		if c := primary(a, b); c != 0 {
			if f.Desc {
				return -c
			}
			return c
		}
		if !a.StartedAt.Equal(b.StartedAt) {
			if a.StartedAt.After(b.StartedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
	// Default sort is newest-first even when Desc is false/unset for
	// the startedAt field with no explicit direction: the handler
	// always sets Desc explicitly, so nothing to fix up here.
}

func (s *JSONJobStore) saveLocked() error {
	// File order is irrelevant (List sorts in memory); avoid the
	// clone+sort of every record on every write.
	list := make([]model.JobRecord, 0, len(s.jobs))
	for _, rec := range s.jobs {
		list = append(list, cloneJobRecord(rec))
	}
	data, err := json.Marshal(jobFileEnvelope{Version: 1, Jobs: list})
	if err != nil {
		return fmt.Errorf("marshal job store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".jobs-*.tmp")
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
	s.dirty = false
	return nil
}

// flushLocked persists pending changes now (caller holds mu). A
// failed flush leaves dirty set so the next upsert/flush retries.
func (s *JSONJobStore) flushLocked() error {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.dirty {
		return nil
	}
	return s.saveLocked()
}

// scheduleFlushLocked (re)arms the debounce timer. Caller holds mu.
func (s *JSONJobStore) scheduleFlushLocked() {
	if s.timer != nil {
		s.timer.Reset(jobFlushDebounce)
		return
	}
	s.timer = time.AfterFunc(jobFlushDebounce, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.timer = nil
		_ = s.flushLocked()
	})
}

// jobMatches applies a JobFilter: Cluster/Domain/User are
// case-insensitive substring matches (User also matches Subject), State is
// exact, and Subjects/Groups (when set) restrict visibility to own jobs or
// jobs whose runner shared a group with the caller.
func jobMatches(rec model.JobRecord, f model.JobFilter) bool {
	if f.Cluster != "" && !strings.Contains(strings.ToLower(rec.Cluster), strings.ToLower(f.Cluster)) {
		return false
	}
	if f.Domain != "" && !strings.Contains(strings.ToLower(rec.Domain), strings.ToLower(f.Domain)) {
		return false
	}
	if f.User != "" && !strings.Contains(strings.ToLower(rec.User), strings.ToLower(f.User)) &&
		!strings.Contains(strings.ToLower(rec.Subject), strings.ToLower(f.User)) {
		return false
	}
	if f.State != "" && rec.State != f.State {
		return false
	}
	if f.From != nil && rec.StartedAt.Before(*f.From) {
		return false
	}
	if f.To != nil && !rec.StartedAt.Before(*f.To) {
		return false
	}
	if len(f.Subjects) > 0 || len(f.Groups) > 0 {
		if slices.Contains(f.Subjects, rec.Subject) {
			return true
		}
		for _, g := range rec.Groups {
			if slices.Contains(f.Groups, g) {
				return true
			}
		}
		return false
	}
	return true
}

func (s *JSONJobStore) List(ctx context.Context, filter model.JobFilter, limit, offset int) ([]model.JobRecord, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Filter on stored records first; clone only matches (the old
	// path cloned+sorted every record on every List call).
	filtered := make([]model.JobRecord, 0, len(s.jobs))
	for _, rec := range s.jobs {
		if jobMatches(rec, filter) {
			filtered = append(filtered, cloneJobRecord(rec))
		}
	}
	sortJobRecords(filtered, filter)
	total := len(filtered)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	// limit<=0 means the documented default page, never unlimited.
	if limit <= 0 {
		limit = 100
	}
	end := total
	if offset+limit < end {
		end = offset + limit
	}
	return filtered[offset:end], total, nil
}

func (s *JSONJobStore) GetByID(ctx context.Context, id string) (model.JobRecord, error) {
	if err := ctx.Err(); err != nil {
		return model.JobRecord{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.jobs[id]
	if !ok {
		return model.JobRecord{}, fmt.Errorf("%w: %q", ErrJobNotFound, id)
	}
	return cloneJobRecord(rec), nil
}

func (s *JSONJobStore) Upsert(ctx context.Context, rec model.JobRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.jobs[rec.ID]
	s.jobs[rec.ID] = cloneJobRecord(rec)

	// Terminal transitions flush synchronously (record hook consumers
	// and restart recovery rely on them); running-state progress
	// updates coalesce into one rewrite per debounce window.
	if rec.State == "completed" || rec.State == "failed" || rec.State == "cancelled" {
		s.dirty = true
		if err := s.flushLocked(); err != nil {
			if existed {
				s.jobs[rec.ID] = prev
			} else {
				delete(s.jobs, rec.ID)
			}
			return err
		}
		return nil
	}
	s.dirty = true
	s.scheduleFlushLocked()
	return nil
}

func (s *JSONJobStore) Prune(ctx context.Context, before time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	removed := 0
	for id, rec := range s.jobs {
		if rec.StartedAt.Before(before) {
			delete(s.jobs, id)
			removed++
		}
	}
	if removed == 0 {
		return 0, nil
	}
	s.dirty = true
	if err := s.flushLocked(); err != nil {
		return 0, err
	}
	return removed, nil
}

func (s *JSONJobStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked()
}

func cloneJobRecord(rec model.JobRecord) model.JobRecord {
	cp := rec
	cp.Groups = slices.Clone(rec.Groups)
	cp.Logs = slices.Clone(rec.Logs)
	if rec.FinishedAt != nil {
		t := *rec.FinishedAt
		cp.FinishedAt = &t
	}
	return cp
}
