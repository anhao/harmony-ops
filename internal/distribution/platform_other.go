// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package distribution

import "runtime"

func platformOS() string { return runtime.GOOS }
