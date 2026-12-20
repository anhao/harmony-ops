// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package distribution

import (
	"bytes"
	"debug/elf"
	"fmt"
	"os"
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

// OS reports the release platform name. HarmonyOS PC reports "ohos" even
// though Go's runtime.GOOS is "linux", so installers, self-upgrade and
// diagnostics select the code-signed ohos artifact instead of the unsigned
// Linux one.
func OS() string { return platformOS() }

// HasCodeSignature reports whether data is an ELF carrying a HarmonyOS
// .codesign section written by binary-sign-tool (self-signed or certificate).
func HasCodeSignature(data []byte) bool {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return false
	}
	for _, section := range f.Sections {
		if section.Name == ".codesign" {
			return true
		}
	}
	return false
}

// FileHasCodeSignature reports whether the ELF file at path is code-signed.
func FileHasCodeSignature(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return HasCodeSignature(data)
}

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
