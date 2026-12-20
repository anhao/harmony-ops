// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package fsutil provides filesystem helpers that degrade gracefully on
// sandboxed filesystems such as HarmonyOS hmdfs, which rejects hard links,
// may reject chmod, and reports synthesized ownership and mode bits.
package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// linkFile is overridden in tests to exercise the no-hard-link fallback.
var linkFile = os.Link

// chmodPath and chmodFile are overridden in tests to simulate filesystems that
// reject permission metadata changes.
var (
	chmodPath = os.Chmod
	chmodFile = func(file *os.File, mode fs.FileMode) error { return file.Chmod(mode) }
)

// unsupportedPerm reports whether err means the filesystem refuses ownership or
// permission metadata operations while still accepting plain file I/O.
func unsupportedPerm(err error) bool {
	return errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.EOPNOTSUPP) ||
		errors.Is(err, syscall.ENOSYS)
}

// Chmod applies mode like os.Chmod but ignores filesystems that cannot store
// permission bits (for example HarmonyOS hmdfs, which synthesizes 0660 files
// and 2771 directories regardless of the requested mode).
func Chmod(path string, mode fs.FileMode) error {
	err := chmodPath(path, mode)
	if unsupportedPerm(err) {
		return nil
	}
	return err
}

// ChmodFile is the *os.File variant of Chmod.
func ChmodFile(file *os.File, mode fs.FileMode) error {
	err := chmodFile(file, mode)
	if unsupportedPerm(err) {
		return nil
	}
	return err
}

// LinkOrRename publishes a completed temporary file at path without replacing
// an existing file. Hard links give race-free exclusive semantics where
// supported; filesystems that reject hard links (HarmonyOS hmdfs returns
// EPERM) fall back to an existence check followed by an atomic rename.
func LinkOrRename(tmpName, path string) error {
	err := linkFile(tmpName, path)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	if !unsupportedPerm(err) {
		return err
	}
	if _, statErr := os.Lstat(path); statErr == nil {
		return fs.ErrExist
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	return os.Rename(tmpName, path)
}
