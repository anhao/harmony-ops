// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

func appendInteractionChecks(report *Report, root, harmonyRoot string) {
	var evidence []string
	_ = filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != harmonyRoot && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSourceFile(path) || !isMainSource(path, harmonyRoot) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		for _, line := range findChainedBindSheets(string(data)) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			evidence = append(evidence, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), line))
		}
		return nil
	})
	if len(evidence) > 0 {
		report.AddCheck(Check{
			ID:             "interaction.chained_bind_sheet",
			Category:       "interaction",
			Status:         StatusFail,
			Title:          "Multiple bindSheet calls are chained on one component",
			Detail:         "ArkUI keeps only the last chained bindSheet in common cases, which can make an earlier action appear unresponsive.",
			Recommendation: "Use one bindSheet and switch its builder by explicit state; add a UI test for every primary action.",
			Evidence:       evidence,
		})
	} else {
		report.AddCheck(Check{
			ID:       "interaction.chained_bind_sheet",
			Category: "interaction",
			Status:   StatusPass,
			Title:    "No chained bindSheet pattern was detected",
		})
	}
}

func findChainedBindSheets(src string) []int {
	var lines []int
	for offset := 0; offset < len(src); {
		rel := strings.Index(src[offset:], ".bindSheet(")
		if rel < 0 {
			break
		}
		start := offset + rel
		open := start + len(".bindSheet")
		close, ok := matchingParen(src, open)
		if !ok {
			break
		}
		next := close + 1
		for next < len(src) && unicode.IsSpace(rune(src[next])) {
			next++
		}
		if strings.HasPrefix(src[next:], ".bindSheet(") {
			lines = append(lines, lineNumber(src, start))
		}
		offset = close + 1
	}
	return lines
}

func matchingParen(src string, open int) (int, bool) {
	if open < 0 || open >= len(src) || src[open] != '(' {
		return -1, false
	}
	depth := 0
	var quote byte
	escaped := false
	lineComment := false
	blockComment := false
	for i := open; i < len(src); i++ {
		c := src[i]
		if lineComment {
			if c == '\n' {
				lineComment = false
			}
			continue
		}
		if blockComment {
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				blockComment = false
				i++
			}
			continue
		}
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '/' && i+1 < len(src) {
			switch src[i+1] {
			case '/':
				lineComment = true
				i++
				continue
			case '*':
				blockComment = true
				i++
				continue
			}
		}
		if c == '\'' || c == '"' || c == '`' {
			quote = c
			continue
		}
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return -1, false
}

func lineNumber(src string, offset int) int {
	if offset > len(src) {
		offset = len(src)
	}
	return 1 + strings.Count(src[:offset], "\n")
}
