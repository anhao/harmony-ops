// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestLinkOrRenameFallsBackWithoutHardLinks(t *testing.T) {
	old := linkFile
	linkFile = func(_, _ string) error { return syscall.EPERM }
	defer func() { linkFile = old }()

	dir := t.TempDir()
	tmp := filepath.Join(dir, ".import-1")
	if err := os.WriteFile(tmp, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "asset")
	if err := LinkOrRename(tmp, dst); err != nil {
		t.Fatalf("fallback publish: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "first" {
		t.Fatalf("published content: %q (%v)", got, err)
	}

	tmp2 := filepath.Join(dir, ".import-2")
	if err := os.WriteFile(tmp2, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LinkOrRename(tmp2, dst); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("expected fs.ErrExist, got %v", err)
	}
	got, _ = os.ReadFile(dst)
	if string(got) != "first" {
		t.Fatalf("existing file overwritten: %q", got)
	}
}

func TestLinkOrRenameKeepsOtherErrors(t *testing.T) {
	old := linkFile
	linkFile = func(_, _ string) error { return syscall.EXDEV }
	defer func() { linkFile = old }()

	tmp := filepath.Join(t.TempDir(), ".import-1")
	if err := os.WriteFile(tmp, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LinkOrRename(tmp, filepath.Join(filepath.Dir(tmp), "asset")); !errors.Is(err, syscall.EXDEV) {
		t.Fatalf("expected EXDEV to surface, got %v", err)
	}
}

func TestChmodIgnoresUnsupportedFilesystem(t *testing.T) {
	oldPath, oldFile := chmodPath, chmodFile
	defer func() { chmodPath, chmodFile = oldPath, oldFile }()

	chmodPath = func(string, fs.FileMode) error { return syscall.EPERM }
	if err := Chmod("ignored", 0700); err != nil {
		t.Fatalf("expected EPERM chmod to be tolerated, got %v", err)
	}

	f, err := os.CreateTemp(t.TempDir(), "chmod-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	chmodFile = func(*os.File, fs.FileMode) error { return syscall.EOPNOTSUPP }
	if err := ChmodFile(f, 0600); err != nil {
		t.Fatalf("expected EOPNOTSUPP chmod to be tolerated, got %v", err)
	}

	chmodPath = func(string, fs.FileMode) error { return syscall.EACCES }
	if err := Chmod("denied", 0700); !errors.Is(err, syscall.EACCES) {
		t.Fatalf("expected EACCES to surface, got %v", err)
	}
}
