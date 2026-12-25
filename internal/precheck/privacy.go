// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/titanous/json5"

	"harmony-ops/internal/apps"
)

var sensitivePermissions = map[string]bool{
	"ohos.permission.LOCATION":               true,
	"ohos.permission.APPROXIMATELY_LOCATION": true,
	"ohos.permission.CAMERA":                 true,
	"ohos.permission.MICROPHONE":             true,
	"ohos.permission.READ_MEDIA":             true,
	"ohos.permission.WRITE_MEDIA":            true,
	"ohos.permission.READ_CALENDAR":          true,
	"ohos.permission.WRITE_CALENDAR":         true,
	"ohos.permission.READ_CONTACTS":          true,
	"ohos.permission.READ_MESSAGES":          true,
	"ohos.permission.RECEIVE_SMS":            true,
	"ohos.permission.READ_PASTEBOARD":        true,
	"ohos.permission.DISTRIBUTED_DATASYNC":   true,
}

func appendPermissionChecks(report *Report, state projectState) {
	if len(state.permissions) == 0 {
		report.AddCheck(Check{
			ID:       "privacy.permissions",
			Category: "privacy",
			Status:   StatusPass,
			Title:    "No requestPermissions are declared",
		})
		return
	}
	var sensitive []string
	for _, permission := range state.permissions {
		if sensitivePermissions[permission] {
			sensitive = append(sensitive, permission)
		}
	}
	if len(sensitive) > 0 {
		report.AddCheck(Check{
			ID:             "privacy.sensitive_permissions",
			Category:       "privacy",
			Status:         StatusWarn,
			Title:          "Sensitive permissions need matching user-facing disclosure",
			Detail:         strings.Join(sensitive, ", "),
			Recommendation: "Confirm each sensitive permission has an in-app rationale, privacy-policy disclosure and a graceful denial path.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "privacy.permissions",
			Category: "privacy",
			Status:   StatusPass,
			Title:    "Declared permissions contain no high-risk sensitive permissions",
			Detail:   strings.Join(state.permissions, ", "),
		})
	}

	hasInternet := false
	for _, permission := range state.permissions {
		if permission == "ohos.permission.INTERNET" {
			hasInternet = true
			break
		}
	}
	if hasInternet {
		if projectClaimsOffline(state.info.Root) {
			report.AddCheck(Check{
				ID:             "privacy.offline_claim_conflict",
				Category:       "privacy",
				Status:         StatusFail,
				Title:          "Project declares INTERNET while documentation claims offline-only operation",
				Detail:         "An offline/zero-network claim conflicts with ohos.permission.INTERNET.",
				Recommendation: "Remove the permission or correct the offline claim so the store listing and package agree.",
			})
		} else {
			report.AddCheck(Check{
				ID:             "privacy.network_permission",
				Category:       "privacy",
				Status:         StatusWarn,
				Title:          "Network permission is declared",
				Detail:         "Review whether every network request is necessary and disclosed.",
				Recommendation: "Verify privacy labels, SDK data sharing and user consent before submission.",
			})
		}
	}
}

func projectClaimsOffline(root string) bool {
	var combined strings.Builder
	appendCappedDocument(&combined, filepath.Join(root, "README.md"))
	for _, name := range []string{"PRIVACY.md", "PRIVACY_POLICY.md"} {
		appendCappedDocument(&combined, filepath.Join(root, name))
	}
	docsRoot := filepath.Join(root, "docs")
	_ = filepath.WalkDir(docsRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != docsRoot && (skipBuildOrDependencyDir(d.Name()) || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if isPrivacyDocument(d.Name()) {
			appendCappedDocument(&combined, path)
		}
		return nil
	})
	text := strings.ToLower(combined.String())
	for _, phrase := range []string{"100% offline", "zero network", "no network permissions", "不申请网络权限", "零联网", "完全离线"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func appendCappedDocument(destination *strings.Builder, path string) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = io.CopyN(destination, file, 1<<20)
	destination.WriteByte('\n')
}

func isPrivacyDocument(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".md"), strings.HasSuffix(lower, ".markdown"), strings.HasSuffix(lower, ".txt"):
	default:
		return false
	}
	return strings.Contains(lower, "privacy") || strings.Contains(lower, "policy") || strings.Contains(name, "隐私")
}

func appendPACChecks(report *Report, state projectState) {
	if state.info.PACManifestPath != "" {
		res, err := apps.ValidatePACFile(state.info.PACManifestPath)
		if err != nil || !res.Valid {
			detail := "pac.json5 could not be parsed"
			if err == nil && len(res.Errors) > 0 {
				detail = strings.Join(res.Errors, "; ")
			}
			report.Project.PACStatus = "invalid"
			report.AddCheck(Check{
				ID:             "privacy.pac_manifest",
				Category:       "privacy",
				Status:         StatusFail,
				Title:          "pac.json5 is invalid",
				Detail:         detail,
				Recommendation: "Fix pac.json5 with 'harmony-ops app pac-check' before packaging.",
			})
			return
		}
		report.Project.PACStatus = "valid"
		report.AddCheck(Check{
			ID:       "privacy.pac_manifest",
			Category: "privacy",
			Status:   StatusPass,
			Title:    "pac.json5 validates against Huawei's bundled schema",
			Detail:   fmt.Sprintf("%d data label(s), %d special API declaration(s)", res.DataLabelCount, res.SpecialAPICount),
		})
		appendSpecialAPIDeclarationCheck(report, state)
		return
	}

	report.Project.PACStatus = "absent"
	usage := findSpecialAPIUsage(state.info.HarmonyRoot)
	highTypes := usage.types(specialAPIHigh)
	reviewTypes := usage.types(specialAPIReview)
	if len(highTypes) > 0 {
		detail := strings.Join(highTypes, ", ")
		if len(reviewTypes) > 0 {
			detail += "; also review: " + strings.Join(reviewTypes, ", ")
		}
		evidence := usage.evidence(specialAPIHigh)
		if len(reviewTypes) > 0 {
			evidence = append(evidence, usage.evidence(specialAPIReview)...)
		}
		report.AddCheck(Check{
			ID:             "privacy.special_api_manifest",
			Category:       "privacy",
			Status:         StatusFail,
			Title:          "Special APIs are used without pac.json5",
			Detail:         detail,
			Recommendation: "Create AppScope/pac.json5 with 'harmony-ops app pac-init' and include every used special API.",
			Evidence:       evidence,
		})
		return
	}
	if len(reviewTypes) > 0 {
		report.AddCheck(Check{
			ID:             "privacy.special_api_manifest",
			Category:       "privacy",
			Status:         StatusWarn,
			Title:          "Possible special API usage was found without pac.json5",
			Detail:         strings.Join(reviewTypes, ", "),
			Recommendation: "Confirm whether the matched member access uses the API; if confirmed, create AppScope/pac.json5 and declare it.",
			Evidence:       usage.evidence(specialAPIReview),
		})
		return
	}
	report.AddCheck(Check{
		ID:             "privacy.pac_manifest",
		Category:       "privacy",
		Status:         StatusWarn,
		Title:          "No pac.json5 is present",
		Detail:         "If the app truly collects no personal data and uses no special API, omit pac.json5 and confirm 'no personal information collection' once in AGC.",
		Recommendation: "If any data is collected or a special API is added, create pac.json5 before the next package upload.",
	})
}

func appendSpecialAPIDeclarationCheck(report *Report, state projectState) {
	raw, readErr := os.ReadFile(state.info.PACManifestPath)
	var manifest apps.PACManifest
	parseErr := json5.Unmarshal(raw, &manifest)
	declared := map[string]bool{}
	if readErr == nil && parseErr == nil {
		for _, api := range manifest.SpecialAPIs {
			declared[strings.TrimSpace(api.APIType)] = true
		}
	}

	usage := findSpecialAPIUsage(state.info.HarmonyRoot)
	missingHigh := usage.missingTypes(declared, specialAPIHigh)
	missingReview := usage.missingTypes(declared, specialAPIReview)
	if len(missingHigh) > 0 {
		detail := strings.Join(missingHigh, ", ")
		if len(missingReview) > 0 {
			detail += "; also review: " + strings.Join(missingReview, ", ")
		}
		evidence := usage.evidenceForTypes(missingHigh, specialAPIHigh)
		if len(missingReview) > 0 {
			evidence = append(evidence, usage.evidenceForTypes(missingReview, specialAPIReview)...)
		}
		report.AddCheck(Check{
			ID:             "privacy.special_api_manifest",
			Category:       "privacy",
			Status:         StatusFail,
			Title:          "Special APIs used in source are missing from pac.json5",
			Detail:         detail,
			Recommendation: "Add every confirmed special API and its valid in-app reason to pac.json5, then run 'harmony-ops app pac-check'.",
			Evidence:       evidence,
		})
		return
	}
	if len(missingReview) > 0 {
		report.AddCheck(Check{
			ID:             "privacy.special_api_manifest",
			Category:       "privacy",
			Status:         StatusWarn,
			Title:          "Possible special API use may be missing from pac.json5",
			Detail:         strings.Join(missingReview, ", "),
			Recommendation: "Confirm whether the matched member access uses the API and declare it if confirmed.",
			Evidence:       usage.evidenceForTypes(missingReview, specialAPIReview),
		})
		return
	}
	report.AddCheck(Check{
		ID:       "privacy.special_api_manifest",
		Category: "privacy",
		Status:   StatusPass,
		Title:    "Special APIs used in source are declared in pac.json5",
		Detail:   fmt.Sprintf("%d special API type(s) declared", len(declared)),
	})
}

type specialAPIConfidence string

const (
	specialAPIHigh   specialAPIConfidence = "high"
	specialAPIReview specialAPIConfidence = "review"
)

type specialAPIMatch struct {
	APIType    string
	Pattern    string
	File       string
	Line       int
	Confidence specialAPIConfidence
}

type specialAPIUsage struct {
	matches map[string]specialAPIMatch
}

func newSpecialAPIUsage() specialAPIUsage {
	return specialAPIUsage{matches: map[string]specialAPIMatch{}}
}

func (u *specialAPIUsage) add(match specialAPIMatch) {
	if u.matches == nil {
		u.matches = map[string]specialAPIMatch{}
	}
	key := match.APIType + "\x00" + match.Pattern + "\x00" + string(match.Confidence)
	if _, exists := u.matches[key]; !exists {
		u.matches[key] = match
	}
}

func (u specialAPIUsage) list(confidence specialAPIConfidence) []specialAPIMatch {
	matches := make([]specialAPIMatch, 0, len(u.matches))
	for _, match := range u.matches {
		if match.Confidence == confidence {
			matches = append(matches, match)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].APIType != matches[j].APIType {
			return matches[i].APIType < matches[j].APIType
		}
		if matches[i].Pattern != matches[j].Pattern {
			return matches[i].Pattern < matches[j].Pattern
		}
		if matches[i].File != matches[j].File {
			return matches[i].File < matches[j].File
		}
		return matches[i].Line < matches[j].Line
	})
	return matches
}

func (u specialAPIUsage) types(confidence specialAPIConfidence) []string {
	seen := map[string]bool{}
	var result []string
	for _, match := range u.list(confidence) {
		if seen[match.APIType] {
			continue
		}
		seen[match.APIType] = true
		result = append(result, match.APIType)
	}
	sort.Strings(result)
	return result
}

func (u specialAPIUsage) missingTypes(declared map[string]bool, confidence specialAPIConfidence) []string {
	seen := map[string]bool{}
	var result []string
	for _, match := range u.list(confidence) {
		if declared[match.APIType] || seen[match.APIType] {
			continue
		}
		seen[match.APIType] = true
		result = append(result, match.APIType)
	}
	sort.Strings(result)
	return result
}

func (u specialAPIUsage) evidence(confidence specialAPIConfidence) []string {
	return u.evidenceForTypes(nil, confidence)
}

func (u specialAPIUsage) evidenceForTypes(apiTypes []string, confidence specialAPIConfidence) []string {
	allowed := map[string]bool{}
	for _, apiType := range apiTypes {
		allowed[apiType] = true
	}
	matches := u.list(confidence)
	result := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(allowed) > 0 && !allowed[match.APIType] {
			continue
		}
		result = append(result, fmt.Sprintf("%s: %s at %s:%d", match.APIType, match.Pattern, match.File, match.Line))
	}
	return result
}

type sourceToken struct {
	text    string
	line    int
	literal bool
}

type compiledAPIPattern struct {
	apiType       string
	pattern       string
	tokens        []sourceToken
	fileTimestamp bool
}

func findSpecialAPIUsage(harmonyRoot string) specialAPIUsage {
	usage := newSpecialAPIUsage()
	var patterns []compiledAPIPattern
	for _, spec := range apps.PACSpecCatalog().SpecialAPIs {
		for _, api := range spec.APIs {
			patterns = append(patterns, compiledAPIPattern{
				apiType:       spec.APIType,
				pattern:       api,
				tokens:        tokensForPattern(api),
				fileTimestamp: spec.APIType == "File timestamp APIs",
			})
		}
	}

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
		tokens := tokenizeSource(string(data))
		hasFileImport := importsFileTimestampAPI(tokens)
		rel, relErr := filepath.Rel(harmonyRoot, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		for _, pattern := range patterns {
			start, ok := matchSpecialAPIPattern(tokens, pattern.tokens)
			if !ok {
				continue
			}
			confidence := specialAPIHigh
			if pattern.fileTimestamp && !hasFileImport {
				confidence = specialAPIReview
			}
			usage.add(specialAPIMatch{
				APIType:    pattern.apiType,
				Pattern:    pattern.pattern,
				File:       rel,
				Line:       tokens[start].line,
				Confidence: confidence,
			})
		}
		return nil
	})
	return usage
}

func tokensForPattern(pattern string) []sourceToken {
	source := tokenizeSource(pattern)
	out := make([]sourceToken, 0, len(source))
	for _, token := range source {
		if !token.literal {
			out = append(out, token)
		}
	}
	return out
}

func tokenizeSource(src string) []sourceToken {
	var tokens []sourceToken
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		if c == '\n' {
			line++
			i++
			continue
		}
		if c == '/' && i+1 < len(src) {
			switch src[i+1] {
			case '/':
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				continue
			case '*':
				i += 2
				for i < len(src) {
					if src[i] == '\n' {
						line++
					}
					if src[i] == '*' && i+1 < len(src) && src[i+1] == '/' {
						i += 2
						break
					}
					i++
				}
				continue
			}
		}
		if c == '\'' || c == '"' || c == '`' {
			quote := c
			startLine := line
			i++
			var value strings.Builder
			for i < len(src) {
				ch := src[i]
				if ch == '\\' && i+1 < len(src) {
					value.WriteByte(src[i+1])
					i += 2
					continue
				}
				if ch == quote {
					i++
					break
				}
				if ch == '\n' {
					line++
				}
				value.WriteByte(ch)
				i++
			}
			tokens = append(tokens, sourceToken{text: value.String(), line: startLine, literal: true})
			continue
		}
		if isIdentifierStart(c) {
			start := i
			startLine := line
			i++
			for i < len(src) && isIdentifierPart(src[i]) {
				i++
			}
			tokens = append(tokens, sourceToken{text: src[start:i], line: startLine})
			continue
		}
		switch c {
		case '.', '(', ')':
			tokens = append(tokens, sourceToken{text: string(c), line: line})
			i++
		default:
			i++
		}
	}
	return tokens
}

func isIdentifierStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentifierPart(c byte) bool {
	return isIdentifierStart(c) || (c >= '0' && c <= '9')
}

func matchSpecialAPIPattern(tokens, pattern []sourceToken) (int, bool) {
	if len(pattern) == 0 {
		return 0, false
	}
	if len(pattern) == 1 {
		for i := 1; i < len(tokens); i++ {
			if tokens[i].literal || tokens[i].text != pattern[0].text {
				continue
			}
			if tokens[i-1].text == "." {
				return i, true
			}
		}
		return 0, false
	}
	for start := 0; start+len(pattern) <= len(tokens); start++ {
		if tokens[start].literal || (start > 0 && tokens[start-1].text == ".") {
			continue
		}
		matched := true
		for offset := range pattern {
			token := tokens[start+offset]
			if token.literal || token.text != pattern[offset].text {
				matched = false
				break
			}
		}
		if matched {
			return start, true
		}
	}
	return 0, false
}

func importsFileTimestampAPI(tokens []sourceToken) bool {
	for i, token := range tokens {
		if token.literal {
			continue
		}
		switch token.text {
		case "from":
			if i+1 < len(tokens) && tokens[i+1].literal && isFileTimestampModule(tokens[i+1].text) {
				return true
			}
		case "require":
			j := i + 1
			if j < len(tokens) && tokens[j].text == "(" {
				j++
			}
			if j < len(tokens) && tokens[j].literal && isFileTimestampModule(tokens[j].text) {
				return true
			}
		}
	}
	return false
}

func isFileTimestampModule(module string) bool {
	switch strings.TrimSpace(module) {
	case "@kit.CoreFileKit", "@ohos.file.fs":
		return true
	default:
		return false
	}
}
