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

// JSONUserStore persists managed user accounts to one JSON file,
// mirroring JSONClusterStore/JSONTokenStore.
func NewJSONUserStore(filePath string) (*JSONUserStore, error) {
	s := &JSONUserStore{
		filePath: filePath,
		users:    make(map[string]model.UserAccount),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

type userFileEnvelope struct {
	Version int                 `json:"version"`
	Users   []model.UserAccount `json:"users"`
}

func (s *JSONUserStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read user store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env userFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse user store %q: %w", s.filePath, err)
	}
	for _, u := range env.Users {
		s.users[u.ID] = cloneUserAccount(u)
	}
	return nil
}

func (s *JSONUserStore) saveLocked() error {
	list := make([]model.UserAccount, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, u)
	}
	slices.SortFunc(list, func(a, b model.UserAccount) int {
		return strings.Compare(a.Username, b.Username)
	})
	data, err := json.Marshal(userFileEnvelope{Version: 1, Users: list})
	if err != nil {
		return fmt.Errorf("marshal user store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".users-*.tmp")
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

func (s *JSONUserStore) List(ctx context.Context) ([]model.UserAccount, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.UserAccount, 0, len(s.users))
	for _, u := range s.users {
		res = append(res, cloneUserAccount(u))
	}
	slices.SortFunc(res, func(a, b model.UserAccount) int {
		return strings.Compare(a.Username, b.Username)
	})
	return res, nil
}

func (s *JSONUserStore) GetByID(ctx context.Context, id string) (model.UserAccount, error) {
	if err := ctx.Err(); err != nil {
		return model.UserAccount{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, ok := s.users[id]
	if !ok {
		return model.UserAccount{}, fmt.Errorf("%w: %q", ErrUserNotFound, id)
	}
	return cloneUserAccount(u), nil
}

func (s *JSONUserStore) Upsert(ctx context.Context, user model.UserAccount) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.users[user.ID]
	s.users[user.ID] = cloneUserAccount(user)

	if err := s.saveLocked(); err != nil {
		if existed {
			s.users[user.ID] = prev
		} else {
			delete(s.users, user.ID)
		}
		return err
	}
	return nil
}

func (s *JSONUserStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.users[id]
	if !existed {
		return nil
	}

	delete(s.users, id)
	if err := s.saveLocked(); err != nil {
		s.users[id] = prev
		return err
	}
	return nil
}

func (s *JSONUserStore) Close() error {
	return nil
}

func cloneUserAccount(u model.UserAccount) model.UserAccount {
	cp := u
	cp.Groups = slices.Clone(u.Groups)
	if u.LastLoginAt != nil {
		t := *u.LastLoginAt
		cp.LastLoginAt = &t
	}
	return cp
}
