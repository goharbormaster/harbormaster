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

// JSONTokenStore persists personal API tokens to one JSON file, mirroring
// JSONClusterStore. The on-disk envelope ({version, tokens}) matches the
// pre-storage-layer api-tokens.json format, so an existing file in the
// default location keeps working unchanged.
func NewJSONTokenStore(filePath string) (*JSONTokenStore, error) {
	s := &JSONTokenStore{
		filePath: filePath,
		tokens:   make(map[string]model.APIToken),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *JSONTokenStore) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read token store %q: %w", s.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var env tokenFileEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("parse token store %q: %w", s.filePath, err)
	}
	for _, tok := range env.Tokens {
		s.tokens[tok.ID] = cloneAPIToken(tok)
	}
	return nil
}

type tokenFileEnvelope struct {
	Version int              `json:"version"`
	Tokens  []model.APIToken `json:"tokens"`
}

func (s *JSONTokenStore) saveLocked() error {
	list := make([]model.APIToken, 0, len(s.tokens))
	for _, tok := range s.tokens {
		list = append(list, tok)
	}
	slices.SortFunc(list, func(a, b model.APIToken) int {
		if a.CreatedAt.Equal(b.CreatedAt) {
			return 0
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		return 1
	})
	data, err := json.Marshal(tokenFileEnvelope{Version: 1, Tokens: list})
	if err != nil {
		return fmt.Errorf("marshal token store: %w", err)
	}

	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create store directory %q: %w", dir, err)
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".api-tokens-*.tmp")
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

func (s *JSONTokenStore) List(ctx context.Context) ([]model.APIToken, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]model.APIToken, 0, len(s.tokens))
	for _, tok := range s.tokens {
		res = append(res, cloneAPIToken(tok))
	}
	slices.SortFunc(res, func(a, b model.APIToken) int {
		if a.CreatedAt.Equal(b.CreatedAt) {
			return 0
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		return 1
	})
	return res, nil
}

func (s *JSONTokenStore) GetByID(ctx context.Context, id string) (model.APIToken, error) {
	if err := ctx.Err(); err != nil {
		return model.APIToken{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	tok, ok := s.tokens[id]
	if !ok {
		return model.APIToken{}, fmt.Errorf("%w: %q", ErrTokenNotFound, id)
	}
	return cloneAPIToken(tok), nil
}

func (s *JSONTokenStore) GetByHash(ctx context.Context, hash string) (model.APIToken, error) {
	if err := ctx.Err(); err != nil {
		return model.APIToken{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, tok := range s.tokens {
		if tok.Hash == hash {
			return cloneAPIToken(tok), nil
		}
	}
	return model.APIToken{}, fmt.Errorf("%w: hash mismatch", ErrTokenNotFound)
}

func (s *JSONTokenStore) Upsert(ctx context.Context, token model.APIToken) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, existed := s.tokens[token.ID]
	s.tokens[token.ID] = cloneAPIToken(token)

	if err := s.saveLocked(); err != nil {
		if existed {
			s.tokens[token.ID] = prev
		} else {
			delete(s.tokens, token.ID)
		}
		return err
	}
	return nil
}

func (s *JSONTokenStore) Close() error {
	return nil
}

func cloneAPIToken(tok model.APIToken) model.APIToken {
	cp := tok
	cp.Groups = slices.Clone(tok.Groups)
	return cp
}
