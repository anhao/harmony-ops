// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func appendInteractionChecks(report *Report, root, harmonyRoot string) {
	check := Check{ID: "interaction.chained_bind_sheet", Category: "interaction",
		Status: StatusPass, Title: "No chained bindSheet pattern was detected in inspected sources"}
	_ = walkProject(harmonyRoot, false, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !releaseSource(path) || !isMainSource(path, harmonyRoot) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(data, []byte("bindSheet")) {
			return nil
		}
		for _, line := range findChainedBindSheets(string(data)) {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				rel = path
			}
			check.Evidence = append(check.Evidence, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), line))
		}
		return nil
	})
	if len(check.Evidence) > 0 {
		check.Status = StatusWarn
		check.Title = "Multiple bindSheet calls appear in one modifier chain"
		check.Detail = "Static analysis cannot determine the effective binding or behavior on the target SDK."
		check.Recommendation = "Test each trigger and dismissal on target devices. If bindings interfere, switch builders using explicit state."
	}
	report.AddCheck(check)
}

// Compare only complete calls in the same expression. Jump over arguments,
// including builders and callbacks, and stop at a statement or receiver change.
func findChainedBindSheets(src string) []int {
	t := tokenizeSource(src)
	var lines []int
	// Carry the first binding forward across intervening chained modifiers.
	chain := make(map[int]int)
	for i := range t {
		if t.code(i) != "." || !t.identifier(i+1) || t.code(i+2) != "(" {
			continue
		}
		end := t.pair(i + 2)
		if end < 0 {
			continue
		}
		first, found := chain[i-1]
		if t.code(i+1) == "bindSheet" {
			// ArkUI modifiers follow a component call, its child block or
			// another modifier. An arbitrary object's method is ambiguous.
			if !found && i > 0 && t.code(i-1) != ")" && t.code(i-1) != "}" {
				continue
			}
			if !found {
				first = t[i].line
			} else if first != 0 {
				lines = append(lines, first)
				first = 0 // already reported this chain
			}
			found = true
		}
		if found {
			chain[end] = first
		}
	}
	return lines
}
