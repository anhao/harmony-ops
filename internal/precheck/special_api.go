// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"bytes"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"harmony-ops/internal/apps"
)

// Kit exports and legacy module defaults mapped to the names used by the PAC
// catalog. A bare identifier (including "fs") never establishes provenance.
var kitExports = map[string]map[string]string{
	"@kit.ArkData":            {"preferences": "preferences", "sendablePreferences": "sendablePreferences"},
	"@kit.CoreFileKit":        {"fileIo": "fs", "fs": "fs", "statfs": "statvfs", "statvfs": "statvfs"},
	"@kit.BasicServicesKit":   {"systemDateTime": "systemDateTime"},
	"@kit.InputKit":           {"inputDevice": "inputDevice"},
	"@kit.CloudFoundationKit": {"cloudStorage": "cloudStorage"},
}

var sdkDefaults = map[string]string{
	"@ohos.data.preferences":                    "preferences",
	"@ohos.data.sendablePreferences":            "sendablePreferences",
	"@ohos.file.fs":                             "fs",
	"@ohos.fileio":                              "fs",
	"@ohos.file.statvfs":                        "statvfs",
	"@ohos.systemDateTime":                      "systemDateTime",
	"@ohos.multimodalInput.inputDevice":         "inputDevice",
	"@hms.core.deviceCloudGateway.cloudStorage": "cloudStorage",
	"@system.file":                              "file",
}

func findSpecialAPIUsage(harmonyRoot string) specialAPIUsage {
	usage := newSpecialAPIUsage()
	catalog := map[string]string{}
	for _, spec := range apps.PACSpecCatalog().SpecialAPIs {
		for _, api := range spec.APIs {
			catalog[api] = spec.APIType
		}
	}
	usage.unreadable = walkReleaseSources(harmonyRoot, func(path string, data []byte, dependency bool) {
		if !bytes.Contains(data, []byte("@kit.")) && !bytes.Contains(data, []byte("@ohos.")) &&
			!bytes.Contains(data, []byte("@hms.")) && !bytes.Contains(data, []byte("@system.")) {
			return
		}
		rel, err := filepath.Rel(harmonyRoot, path)
		if err != nil {
			rel = path
		}
		s := apiScanner{
			tokens:       tokenizeSource(string(data)),
			catalog:      catalog,
			observations: make(map[int]*statObservation),
			add: func(m specialAPIMatch) {
				m.File = filepath.ToSlash(rel)
				if dependency {
					m.Pattern += " (dependency)"
					m.Confidence = specialAPIReview
				}
				usage.add(m)
			},
		}
		s.scan()
	})
	return usage
}

// Keep the origin of a stat result separate from unrelated member names.
// The SDK returns size alongside timestamps. Calling stat alone cannot show
// which fields are consumed, even when the SDK import is unambiguous.
type statObservation struct {
	match specialAPIMatch
	field string
}

type apiBinding struct {
	path string
	stat *statObservation
}

func sdkModule(name string) apiBinding {
	if kitExports[name] != nil {
		return apiBinding{path: name}
	}
	return apiBinding{path: sdkDefaults[name]}
}

func (b apiBinding) member(name string) apiBinding {
	if b.stat != nil {
		switch name {
		case "mtime", "ctime", "atime", "mtimeNs", "ctimeNs", "atimeNs":
			b.stat.field = name
		case "size":
			if b.stat.field == "" {
				b.stat.field = name
			}
		}
		return apiBinding{}
	}
	if exports := kitExports[b.path]; exports != nil {
		return apiBinding{path: exports[name]}
	}
	if b.path == "" || name == "default" {
		return b
	}
	return apiBinding{path: b.path + "." + name}
}

type apiScanner struct {
	tokens       sourceTokens
	catalog      map[string]string
	add          func(specialAPIMatch)
	observations map[int]*statObservation
	// Active bindings, restored on exit from the block or arrow expression.
	scopes []map[string]apiBinding
}

func (s *apiScanner) lookup(name string) apiBinding {
	for i := len(s.scopes) - 1; i >= 0; i-- {
		if b, ok := s.scopes[i][name]; ok {
			return b
		}
	}
	return apiBinding{}
}

func (s *apiScanner) scan() {
	t := s.tokens
	s.scopes = append(s.scopes, map[string]apiBinding{})
	var ends []int
	for i := 0; i < len(t); i++ {
		for len(ends) > 0 && i >= ends[len(ends)-1] {
			s.scopes = s.scopes[:len(s.scopes)-1]
			ends = ends[:len(ends)-1]
		}
		scope := s.scopes[len(s.scopes)-1]
		switch t.code(i) {
		case "import":
			if t.code(i+1) != "(" {
				i = s.bindImport(i, scope)
			}
		case "const", "var", "let":
			i = s.bindVariable(i+1, scope)
		case "{":
			s.scopes = append(s.scopes, s.parameters(i))
			ends = append(ends, t.pair(i))
		case ">":
			if t.code(i-1) == "=" && t.code(i+1) != "{" {
				s.scopes = append(s.scopes, s.parameters(i+1))
				ends = append(ends, t.arrowEnd(i+1))
			}
		case "=":
			// A mutable local alias may be reassigned to a business object.
			if t.identifier(i-1) && t.code(i+1) != "=" && t.code(i+1) != ">" {
				switch t.code(i - 2) {
				case ".", ":", "(", ",", "const", "var", "let":
				default:
					scope[t.code(i-1)] = s.expression(i + 1)
				}
			}
		default:
			if t.identifier(i) && t.code(i-1) != "." {
				s.expression(i)
			}
		}
	}
	// Keep the first source location deterministic for repeated observations.
	for _, pos := range slices.Sorted(maps.Keys(s.observations)) {
		observation := s.observations[pos]
		m := observation.match
		switch observation.field {
		case "":
			m.Pattern += " (file metadata, timestamp access unconfirmed)"
			m.Confidence = specialAPIReview
		case "size":
			m.Pattern += " (size observed, timestamp access unconfirmed)"
			m.Confidence = specialAPIReview
		default:
			m.Pattern += " → " + observation.field
		}
		s.add(m)
	}
}

func (t sourceTokens) arrowEnd(start int) int {
	for i := start; i < len(t); i++ {
		switch t.code(i) {
		case ",", ";", ")", "}", "]":
			return i
		}
		if i > start && t[i].line > t[i-1].line && t.code(i) != "." && t.identifier(i) {
			return i
		}
		if t.pair(i) > i {
			i = t.pair(i)
		}
	}
	return len(t)
}

// bindList handles named imports and simple destructuring, including aliases.
func (t sourceTokens) bindList(start, end int, from apiBinding, scope map[string]apiBinding) {
	for i := start + 1; i < end; i++ {
		if t.code(i) == "type" {
			for i < end && t.code(i) != "," {
				i++
			}
			continue
		}
		if !t.identifier(i) {
			continue
		}
		b := from.member(t.code(i))
		if t.code(i+1) == "as" || t.code(i+1) == ":" {
			i += 2
		}
		if i < end && t.identifier(i) {
			scope[t.code(i)] = b
		}
	}
}

func (s *apiScanner) bindImport(i int, scope map[string]apiBinding) int {
	t := s.tokens
	start := i + 1
	if t.code(start) == "type" {
		return i
	}
	for j := start; j < len(t) && t.code(j) != ";" && t.code(j) != "import"; j++ {
		if t[j].literal {
			if t.code(j-1) != "from" {
				return j
			}
			from := sdkModule(t[j].text)
			if t.identifier(start) {
				scope[t.code(start)] = from
				start += 2
			}
			switch t.code(start) {
			case "*":
				if t.code(start+1) == "as" && t.identifier(start+2) {
					scope[t.code(start+2)] = from
				}
			case "{":
				t.bindList(start, j-2, from, scope)
			}
			return j
		}
	}
	return i
}

func (s *apiScanner) bindVariable(i int, scope map[string]apiBinding) int {
	t := s.tokens
	end := i
	if t.code(i) == "{" {
		end = t.pair(i)
		if end <= i {
			return i - 1
		}
	} else if !t.identifier(i) {
		return i - 1
	}
	rhs := end + 1
	if t.code(rhs) == ":" {
		for rhs < len(t) && (t.identifier(rhs) || t.code(rhs) == "." || t.code(rhs) == ":") {
			rhs++
		}
	}
	var from apiBinding
	if t.code(rhs) == "=" && t.code(rhs+1) != ">" {
		from = s.expression(rhs + 1)
	}
	if end == i {
		if from == (apiBinding{}) {
			from = s.typedBinding(i)
		}
		scope[t.code(i)] = from
	} else {
		t.bindList(i, end, from, scope)
	}
	return end
}

// Follow only direct SDK member chains. Never infer a system API from a
// matching property on an arbitrary object or a reference without a call.
func (s *apiScanner) expression(i int) apiBinding {
	t := s.tokens
	for t.code(i) == "await" || t.code(i) == "(" {
		i++
	}
	if t.code(i+1) == "=" && t.code(i+2) == ">" {
		return apiBinding{}
	}
	b := s.lookup(t.code(i))
	line := i
	if (t.code(i) == "require" || t.code(i) == "import") && t.code(i+1) == "(" && i+3 < len(t) && t[i+2].literal && t.code(i+3) == ")" {
		b = sdkModule(t[i+2].text)
		i += 3
	}
	for i++; i < len(t) && (b.path != "" || b.stat != nil); i++ {
		if t.code(i) == "?" && t.code(i+1) == "." {
			i++
			if t.code(i+1) == "(" || t.code(i+1) == "[" {
				i++
			}
		}
		switch t.code(i) {
		case ".":
			if !t.identifier(i + 1) {
				return apiBinding{}
			}
			i++
			if b.path == "fs.Stat" && (t.code(i) == "mtime" || t.code(i) == "ctime") {
				s.add(specialAPIMatch{APIType: s.catalog[t.code(i)], Pattern: "fs.Stat." + t.code(i) + " (typed member)", Line: t[i].line, Confidence: specialAPIReview})
				return apiBinding{}
			}
			b = b.member(t.code(i))
		case "[":
			if i+2 >= len(t) || !t[i+1].literal || t.code(i+2) != "]" {
				return apiBinding{}
			}
			b = b.member(t[i+1].text)
			i += 2
		case "(":
			end := t.pair(i)
			if end <= i {
				return apiBinding{}
			}
			if b.path == "cloudStorage.bucket" {
				b.path += "()"
			} else {
				b = s.call(b.path, i, t[line].line)
			}
			i = end
		case ")":
			// Parentheses in (await fs.stat(...)).size are transparent,
			// but transform(await fs.stat(...)).mtime has a new receiver.
			before := t.pair(i) - 1
			if b.stat == nil || (t.identifier(before) && t.code(before) != "await" && t.code(before) != "return") {
				return b
			}
		default:
			return b
		}
	}
	return b
}

func (s *apiScanner) call(path string, pos, line int) apiBinding {
	m := specialAPIMatch{APIType: s.catalog[path], Pattern: path, Line: line, Confidence: specialAPIHigh}
	if m.APIType == "" {
		// Synchronous variants are present in newer SDKs but aren't all
		// individually named in the bundled catalog. Flag only for review.
		switch path {
		case "fs.statSync", "fs.lstatSync", "preferences.getPreferencesSync", "sendablePreferences.getPreferencesSync",
			"statvfs.getFreeSizeSync", "statvfs.getTotalSizeSync", "inputDevice.getKeyboardTypeSync":
			m.APIType = s.catalog[strings.TrimSuffix(path, "Sync")]
			m.Confidence = specialAPIReview
			m.Pattern += " (related SDK variant)"
		default:
			return apiBinding{}
		}
	}
	switch path {
	case "fs.stat", "fs.lstat", "fs.statSync", "fs.lstatSync":
		if s.observations[pos] == nil {
			s.observations[pos] = &statObservation{match: m}
		}
		return apiBinding{stat: s.observations[pos]}
	}
	s.add(m)
	return apiBinding{}
}

type sourceToken struct {
	text    string
	line    int
	literal bool
	partner int
}

type sourceTokens []sourceToken

// code excludes literals even when their contents look like syntax.
func (t sourceTokens) code(i int) string {
	if i >= 0 && i < len(t) && !t[i].literal {
		return t[i].text
	}
	return ""
}

func (t sourceTokens) pair(i int) int {
	if i >= 0 && i < len(t) {
		return t[i].partner
	}
	return -1
}

func (t sourceTokens) identifier(i int) bool {
	name := t.code(i)
	return name != "" && isIdentifierStart(name[0])
}

// A typed Stat parameter can be supplied by code outside this source file.
// Its fields are weaker evidence than a visible stat call and result use.
func (s *apiScanner) typedBinding(i int) apiBinding {
	t := s.tokens
	if t.code(i+1) == ":" && t.code(i+3) == "." && t.code(i+4) == "Stat" && s.lookup(t.code(i+2)).path == "fs" {
		return apiBinding{path: "fs.Stat"}
	}
	return apiBinding{}
}

func (s *apiScanner) parameters(body int) map[string]apiBinding {
	t := s.tokens
	scope := map[string]apiBinding{}
	end := body - 1
	if t.code(end) == ">" && t.code(end-1) == "=" {
		end -= 2
		if t.identifier(end) && t.code(end-1) != ":" {
			scope[t.code(end)] = apiBinding{}
			return scope
		}
	}
	// Skip return type annotations such as ": Promise<void>".
	for end >= 0 && (t.identifier(end) || t.code(end) == "<" || t.code(end) == ">" || t.code(end) == ".") {
		end--
	}
	if t.code(end) == ":" {
		end--
	}
	if t.code(end) != ")" || t.pair(end) < 0 {
		return scope
	}
	start := t.pair(end)
	switch t.code(start - 1) {
	case "if", "while", "for", "switch", "with":
		return scope
	}
	for i := start + 1; i < end; i++ {
		if t.identifier(i) && (i == start+1 || t.code(i-1) == ",") {
			scope[t.code(i)] = s.typedBinding(i)
		}
		if t.pair(i) > i {
			i = t.pair(i)
		}
	}
	return scope
}

func tokenizeSource(src string) sourceTokens {
	src = strings.TrimPrefix(src, "\ufeff")
	var tokens sourceTokens
	// Each active template interpolation records the number of ordinary
	// nested braces in its expression. Braces inside literals and comments
	// never reach this stack.
	var interpolations []int
	line := 1
scan:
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
			// Only a slash in expression-start position can open a regular
			// expression. Keep division followed by real SDK calls visible.
			switch tokens.code(len(tokens) - 1) {
			case "=", "(", "[", "{", ",", ":", ";", "return", "!", "?", ">":
				if end := regexEnd(src, i+1); end > i {
					tokens = append(tokens, sourceToken{literal: true, line: line})
					i = end
					continue
				}
			}
		}
		if n := len(interpolations); n > 0 {
			switch c {
			case '{':
				interpolations[n-1]++
			case '}':
				if interpolations[n-1] > 0 {
					interpolations[n-1]--
				} else {
					interpolations = interpolations[:n-1]
					tokens = append(tokens, sourceToken{text: "}", line: line})
					c = '`' // resume template text immediately after this brace
				}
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
					if src[i+1] == '\n' {
						line++
					}
					value.WriteByte(src[i+1])
					i += 2
					continue
				}
				if ch == quote {
					i++
					break
				}
				if quote == '`' && ch == '$' && i+1 < len(src) && src[i+1] == '{' {
					// Keep a literal boundary so separate expressions cannot
					// accidentally join into a call or a modifier chain.
					tokens = append(tokens, sourceToken{literal: true, line: startLine})
					tokens = append(tokens, sourceToken{text: "{", line: line})
					interpolations = append(interpolations, 0)
					i += 2
					continue scan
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
		if c > ' ' {
			tokens = append(tokens, sourceToken{text: src[i : i+1], line: line})
		}
		i++
	}
	var stack []int
	for i := range tokens {
		tokens[i].partner = -1
		switch tokens.code(i) {
		case "(", "[", "{":
			stack = append(stack, i)
		case ")", "]", "}":
			if len(stack) == 0 {
				continue
			}
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if pair := tokens[j].text + tokens[i].text; pair == "()" || pair == "[]" || pair == "{}" {
				tokens[i].partner = j
				tokens[j].partner = i
			}
		}
	}
	return tokens
}

func regexEnd(src string, start int) int {
	inClass := false
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '\n', '\r':
			return -1
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return i + 1
			}
		}
	}
	return -1
}

func isIdentifierStart(c byte) bool {
	return c >= 0x80 || c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentifierPart(c byte) bool {
	return isIdentifierStart(c) || (c >= '0' && c <= '9')
}
