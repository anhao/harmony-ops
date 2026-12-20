// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package config locates and stores local Harmony Ops credentials and signing assets.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"harmony-ops/internal/fsutil"
	"harmony-ops/internal/signing"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const ProductionCertificate = "production.cer"

type Scope string

const (
	Project Scope = "project"
	Global  Scope = "global"
)

type Store struct{ ProjectDir, GlobalDir string }

func Current() (Store, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Store{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, err
	}
	return Store{filepath.Join(cwd, ".harmony-ops"), filepath.Join(home, ".harmony-ops")}, nil
}

func (s Store) dir(scope Scope) (string, error) {
	switch scope {
	case Global:
		return s.GlobalDir, nil
	case Project:
		return s.ProjectDir, nil
	default:
		return "", fmt.Errorf("invalid scope %q (use project or global)", scope)
	}
}

func assetPath(kind, name string) (string, error) {
	switch kind {
	case "service-account", "api-client", "oauth-client":
		if name != "" {
			return "", fmt.Errorf("%s has one fixed name per scope", kind)
		}
		return kind + ".json", nil
	case "certificate", "profile", "keystore":
		if !filepath.IsLocal(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:`) {
			return "", errors.New("provide a plain asset filename")
		}
		if kind == "keystore" {
			ext := strings.ToLower(filepath.Ext(name))
			if ext != ".p12" && ext != ".pfx" {
				return "", errors.New("provide a PKCS#12 keystore filename ending in .p12 or .pfx")
			}
			return filepath.Join("keystores", name), nil
		}
		if kind == "certificate" {
			return filepath.Join("certificates", name), nil
		}
		return filepath.Join("profiles", name), nil
	default:
		return "", fmt.Errorf("unknown asset type %q (use service-account, api-client, oauth-client, certificate, profile or keystore)", kind)
	}
}

// Managed paths must be regular files below real directories. A broken link must
// not be mistaken for a missing project override and silently select another account.
func checkDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a directory at %s", path)
	}
	return nil
}

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := checkDir(path); err != nil {
		return err
	}
	return fsutil.Chmod(path, 0700)
}

func (s Store) Init(scope Scope) (string, error) {
	dir, err := s.dir(scope)
	if err != nil {
		return "", err
	}
	if err = privateDir(dir); err != nil {
		return "", err
	}
	// Ignore assets even when the CLI is invoked in a different Git repository.
	ignore := filepath.Join(dir, ".gitignore")
	err = writePrivate(ignore, []byte("*\n"), false)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return dir, nil
}

// Publish a complete temporary file atomically; concurrent imports cannot
// overwrite each other unless replacement was explicitly requested.
func writePrivate(path string, data []byte, replace bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".import-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if replace {
		return os.Rename(tmp.Name(), path)
	}
	return fsutil.LinkOrRename(tmp.Name(), path)
}

type Location struct {
	Source string `json:"source"`
	Path   string `json:"path"`
}

func (s Store) Import(scope Scope, kind, name string, data []byte, replace bool) (Location, error) {
	rel, err := assetPath(kind, name)
	if err != nil {
		return Location{}, err
	}
	dir, err := s.Init(scope)
	if err != nil {
		return Location{}, err
	}
	path := filepath.Join(dir, rel)
	if sub := filepath.Dir(path); sub != dir {
		if err := privateDir(sub); err != nil {
			return Location{}, err
		}
	}
	if err := writePrivate(path, data, replace); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return Location{}, fmt.Errorf("%s already exists; use --replace to update it: %w", path, fs.ErrExist)
		}
		return Location{}, err
	}
	return Location{Source: string(scope), Path: path}, nil
}

func (s Store) Resolve(kind, name string) (Location, error) {
	if kind == "certificate" && name == "" {
		name = ProductionCertificate
	}
	rel, err := assetPath(kind, name)
	if err != nil {
		return Location{}, err
	}
	return s.resolvePaths([]string{rel})
}

// ResolveCredentials tries all supported kinds in the project before looking
// in the global store. Order breaks ties within the same scope.
func (s Store) ResolveCredentials(kinds []string) (Location, error) {
	var paths []string
	for _, kind := range kinds {
		rel, err := assetPath(kind, "")
		if err != nil {
			return Location{}, err
		}
		paths = append(paths, rel)
	}
	return s.resolvePaths(paths)
}

func (s Store) resolvePaths(paths []string) (Location, error) {
	for _, scope := range []Scope{Project, Global} {
		dir, _ := s.dir(scope)
		if err := checkDir(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return Location{}, err
		}
		for _, rel := range paths {
			path := filepath.Join(dir, rel)
			if sub := filepath.Dir(path); sub != dir {
				if err := checkDir(sub); errors.Is(err, fs.ErrNotExist) {
					continue
				} else if err != nil {
					return Location{}, err
				}
			}
			info, err := os.Lstat(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return Location{}, err
			}
			if !info.Mode().IsRegular() {
				return Location{}, fmt.Errorf("expected regular file at %s", path)
			}
			return Location{Source: string(scope), Path: path}, nil
		}
	}
	return Location{}, fmt.Errorf("%s not found in project or global configuration: %w", strings.Join(paths, " or "), fs.ErrNotExist)
}

// SaveCertificate is idempotent for the same downloaded certificate and scope.
func (s Store) SaveCertificate(scope Scope, id string, der []byte) (Location, error) {
	return s.saveSigningAsset(scope, "certificate", id+".cer", der)
}

func (s Store) SaveProfile(scope Scope, id string, data []byte) (Location, error) {
	return s.saveSigningAsset(scope, "profile", id+".p7b", data)
}

func (s Store) saveSigningAsset(scope Scope, kind, name string, der []byte) (Location, error) {
	loc, err := s.Import(scope, kind, name, der, false)
	if !errors.Is(err, fs.ErrExist) {
		return loc, err
	}
	dir, _ := s.dir(scope)
	rel, _ := assetPath(kind, name)
	path := filepath.Join(dir, rel)
	info, statErr := os.Lstat(path)
	if statErr != nil {
		return Location{}, statErr
	}
	if !info.Mode().IsRegular() {
		return Location{}, errors.New("stored signing asset is not a regular file")
	}
	stored, readErr := os.ReadFile(path)
	if readErr != nil {
		return Location{}, readErr
	}
	if !bytes.Equal(stored, der) {
		if kind != "certificate" {
			return Location{}, err
		}
		existing, e1 := signing.Leaf(stored)
		incoming, e2 := signing.Leaf(der)
		if e1 != nil || e2 != nil || !bytes.Equal(existing.Raw, incoming.Raw) {
			return Location{}, err
		}
	}
	return Location{Source: string(scope), Path: path}, nil
}
