// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package hmapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"harmony-ops/internal/config"
	"harmony-ops/internal/fsutil"
)

const tokenRelPath = "channels/hmapp/token.json"

// TokenStore manages hmapp session tokens under private .harmony-ops/channels/hmapp/.
type TokenStore struct {
	ProjectDir string
	GlobalDir  string
}

// CurrentStore returns the TokenStore bound to cwd and user home directories.
func CurrentStore() (TokenStore, error) {
	base, err := config.Current()
	if err != nil {
		return TokenStore{}, err
	}
	return TokenStore{
		ProjectDir: base.ProjectDir,
		GlobalDir:  base.GlobalDir,
	}, nil
}

// SessionLocation pairs a loaded session with its storage scope and file path.
type SessionLocation struct {
	Scope   config.Scope
	Path    string
	Session StoredSession
}

func (s TokenStore) tokenPath(scope config.Scope) (string, error) {
	switch scope {
	case config.Project:
		return filepath.Join(s.ProjectDir, filepath.FromSlash(tokenRelPath)), nil
	case config.Global:
		return filepath.Join(s.GlobalDir, filepath.FromSlash(tokenRelPath)), nil
	default:
		return "", fmt.Errorf("invalid scope %q (use global or project)", scope)
	}
}

// Resolve loads the active hmapp token, preferring project scope over global scope.
func (s TokenStore) Resolve() (SessionLocation, error) {
	for _, scope := range []config.Scope{config.Project, config.Global} {
		loc, err := s.Load(scope)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return SessionLocation{}, err
		}
		return loc, nil
	}
	return SessionLocation{}, fmt.Errorf("hmapp not logged in (run 'harmony-ops hmapp login'): %w", fs.ErrNotExist)
}

// Load reads the session stored in a specific scope.
func (s TokenStore) Load(scope config.Scope) (SessionLocation, error) {
	path, err := s.tokenPath(scope)
	if err != nil {
		return SessionLocation{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return SessionLocation{}, err
	}
	if !info.Mode().IsRegular() {
		return SessionLocation{}, fmt.Errorf("expected regular token file at %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return SessionLocation{}, err
	}
	var session StoredSession
	if err := json.Unmarshal(data, &session); err != nil {
		return SessionLocation{}, fmt.Errorf("invalid hmapp token file %s: %w", path, err)
	}
	if strings.TrimSpace(session.AccessToken) == "" {
		return SessionLocation{}, fmt.Errorf("hmapp token file %s missing access_token", path)
	}
	return SessionLocation{Scope: scope, Path: path, Session: session}, nil
}

// Save atomically persists the hmapp session with 0700 directories and 0600 file permissions.
func (s TokenStore) Save(scope config.Scope, session StoredSession) (string, error) {
	baseStore := config.Store{ProjectDir: s.ProjectDir, GlobalDir: s.GlobalDir}
	if _, err := baseStore.Init(scope); err != nil {
		return "", err
	}
	path, err := s.tokenPath(scope)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	_ = os.Chmod(filepath.Dir(dir), 0700)
	_ = os.Chmod(dir, 0700)

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return "", err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := fsutil.ChmodFile(tmp, 0600); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	return path, nil
}

// Delete removes the stored token for a specific scope.
func (s TokenStore) Delete(scope config.Scope) (string, error) {
	path, err := s.tokenPath(scope)
	if err != nil {
		return "", err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return path, nil
}
