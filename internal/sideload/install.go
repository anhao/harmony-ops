// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package sideload

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// CopyTo transfers the verified bytes to a mounted volume or shared folder.
// A pre-existing installer must never be replaced, even on a failed copy.
func (pkg Package) CopyTo(dir string) (string, error) {
	target, err := filepath.Abs(filepath.Join(dir, filepath.Base(pkg.File)))
	if err != nil {
		return "", err
	}
	in, err := os.Open(pkg.File)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && fmt.Sprintf("%x", h.Sum(nil)) != pkg.SHA256 {
		err = errors.New("installer changed during transfer")
	}
	if err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}
