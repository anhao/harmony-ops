// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

func appendTestSourceChecks(report *Report, harmonyRoot string) {
	found := 0
	_ = walkProject(harmonyRoot, true, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(harmonyRoot, path)
		if err != nil {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if (strings.HasPrefix(slash, "src/ohosTest/") || strings.Contains(slash, "/src/ohosTest/")) && isSourceFile(path) {
			found++
		}
		return nil
	})
	if found == 0 {
		report.AddCheck(Check{
			ID:             "testing.device_source",
			Category:       "testing",
			Status:         StatusInfo,
			Title:          "No ohosTest source was found",
			Recommendation: "Consider device regression tests for key flows in the appropriate framework.",
		})
		return
	}
	report.AddCheck(Check{
		ID:       "testing.device_source",
		Category: "testing",
		Status:   StatusPass,
		Title:    "Device test sources are present",
		Detail:   fmt.Sprintf("%d ohosTest source file(s); execution still requires a signed test build", found),
	})
}
