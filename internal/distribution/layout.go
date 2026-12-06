// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package distribution

import (
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Version is set by the release build.
var Version = "dev"

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func ValidVersion(s string) bool { return stable.MatchString(s) }

func Binary() string { return BinaryFor(runtime.GOOS) }

func BinaryFor(goos string) string {
	if goos == "windows" {
		return "harmony-ops.exe"
	}
	return "harmony-ops"
}

func ArchiveName(tag, goos, goarch string) string {
	if goos == "windows" {
		return fmt.Sprintf("harmony-ops-%s-%s-%s.zip", tag, goos, goarch)
	}
	return fmt.Sprintf("harmony-ops-%s-%s-%s.tar.gz", tag, goos, goarch)
}

func IsHomebrewPath(exePath string) bool {
	p := filepath.ToSlash(filepath.Clean(exePath))
	return strings.Contains(p, "/Cellar/harmony-ops/")
}
