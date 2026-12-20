// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package distribution

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// platformOS maps the kernel sysname to the release platform name. HarmonyOS PC
// keeps a Linux-compatible syscall surface, so runtime.GOOS is "linux" while
// uname reports "HarmonyOS"; OpenHarmony reports "OpenHarmony".
func platformOS() string {
	var uts unix.Utsname
	if err := unix.Uname(&uts); err != nil {
		return runtime.GOOS
	}
	switch utsString(uts.Sysname[:]) {
	case "HarmonyOS", "OpenHarmony":
		return "ohos"
	default:
		return runtime.GOOS
	}
}

func utsString(field []byte) string {
	buf := make([]byte, 0, len(field))
	for _, c := range field {
		if c == 0 {
			break
		}
		buf = append(buf, c)
	}
	return string(buf)
}
