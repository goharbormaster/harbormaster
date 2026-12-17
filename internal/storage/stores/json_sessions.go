package stores

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// NewJSONSessionStore persists login sessions to one JSON file,
// mirroring JSONTokenStore: a {version, sessions} envelope written
// atomically with 0600 permissions.
func NewJSONSessionStore(filePath string) (*JSONSessionStore, error) {
	s := &JSONSessionStore{
		filePath: filePath,
		sessions: make(map[string]model.Session),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *JSONSessionStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read session store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env sessionFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse session store %q: %w", s.filePath, err)
	}
	for _, sess := range env.Sessions {
		s.sessions[sess.ID] = cloneSession(sess)
	}
	return nil
}

type sessionFileEnvelope struct {
	Version  int             `json:"version"`
	Sessions []model.Session `json:"sessions"`
}

func (s *JSONSessionStore) saveLocked() error {
	list := make([]model.Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sess)
	}
	slices.SortFunc(list, func(a, b model.Session) int {
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	data, err := json.Marshal(sessionFileEnvelope{Version: 1, Sessions: list})
	if err != nil {
		return fmt.Errorf("marshal session store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".sessions-*.tmp")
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

func (s *JSONSessionStore) List(ctx context.Context) ([]model.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		res = append(res, cloneSession(sess))
	}
	slices.SortFunc(res, func(a, b model.Session) int {
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	return res, nil
}

func (s *JSONSessionStore) Put(ctx context.Context, sess model.Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.sessions[sess.ID]
	s.sessions[sess.ID] = cloneSession(sess)
	if err := s.saveLocked(); err != nil {
		if existed {
			s.sessions[sess.ID] = prev
		} else {
			delete(s.sessions, sess.ID)
		}
		return err
	}
	return nil
}

func (s *JSONSessionStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.sessions[id]
	if !existed {
		return nil
	}
	delete(s.sessions, id)
	if err := s.saveLocked(); err != nil {
		s.sessions[id] = prev
		return err
	}
	return nil
}

func (s *JSONSessionStore) DeleteExpired(ctx context.Context, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	removed := false
	for id, sess := range s.sessions {
		if !now.Before(sess.Expiry) {
			delete(s.sessions, id)
			removed = true
		}
	}
	if !removed {
		return nil
	}
	return s.saveLocked()
}

func (s *JSONSessionStore) Close() error {
	return nil
}

func cloneSession(sess model.Session) model.Session {
	cp := sess
	cp.Identity = slices.Clone(sess.Identity)
	return cp
}
