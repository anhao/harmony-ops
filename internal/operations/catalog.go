// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package operations describes and executes the published Huawei API contracts.
package operations

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"io"
)

//go:embed catalog.json
var catalogData []byte

type Operation struct {
	Group, Name, Title, Method, Path, Auth, Result, Doc string
	Header, Query, BodyFields                           []string
}

var Catalog []Operation

func init() {
	if err := json.Unmarshal(catalogData, &Catalog); err != nil {
		panic(err)
	}
}
func Find(group, name string) (Operation, bool) {
	for _, op := range Catalog {
		if op.Group == group && op.Name == name {
			return op, true
		}
	}
	return Operation{}, false
}

var placeholder = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

func (op Operation) Parameters() []string {
	fields := append([]string{}, op.Header...)
	fields = append(fields, op.Query...)
	for _, m := range placeholder.FindAllStringSubmatch(op.Path, -1) {
		fields = append(fields, m[1]+"!")
	}
	return fields
}

type Caller interface {
	Request(context.Context, string, string, url.Values, http.Header, io.Reader, string) ([]byte, error)
}

func (op Operation) Call(ctx context.Context, client Caller, params url.Values, body json.RawMessage) ([]byte, error) {
	headers := http.Header{}
	query := url.Values{}
	path := op.Path
	known := map[string]bool{}
	for _, field := range op.Parameters() {
		k := strings.TrimSuffix(field, "!")
		known[k] = true
		if strings.HasSuffix(field, "!") && params.Get(k) == "" {
			return nil, fmt.Errorf("missing parameter %s", k)
		}
	}
	for k := range params {
		if !known[k] {
			return nil, fmt.Errorf("unknown parameter %q for %s %s", k, op.Group, op.Name)
		}
	}
	for _, field := range op.Header {
		k := strings.TrimSuffix(field, "!")
		if v := params[k]; len(v) > 0 {
			if len(v) != 1 {
				return nil, fmt.Errorf("duplicate header %s", k)
			}
			headers.Set(k, v[0])
		}
	}
	for _, field := range op.Query {
		k := strings.TrimSuffix(field, "!")
		if v := params[k]; len(v) > 0 {
			query[k] = v
		}
	}
	for _, m := range placeholder.FindAllStringSubmatch(path, -1) {
		v := params.Get(m[1])
		if strings.ContainsAny(v, "/\\") || v == "." || v == ".." {
			return nil, errors.New("invalid path parameter")
		}
		path = strings.ReplaceAll(path, m[0], url.PathEscape(v))
	}
	if len(body) > 0 && !json.Valid(body) {
		return nil, errors.New("invalid JSON request body")
	}
	raw, err := client.Request(ctx, op.Method, path, query, headers, bytes.NewReader(body), "application/json")
	if err != nil {
		return nil, err
	}
	if op.Result == "file" {
		if len(bytes.TrimSpace(raw)) == 0 {
			return nil, errors.New("empty verification file")
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) == nil && obj["ret"] != nil {
			return nil, errors.New("expected a verification file, received a Connect API result envelope")
		}
		return raw, nil
	}
	if err := op.validate(raw); err != nil {
		return raw, err
	}
	return raw, nil
}

func (op Operation) validate(raw []byte) error {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return fmt.Errorf("expected JSON object from Connect API (raw: %s)", safeRawSnippet(raw))
	}
	// Some operations use a different success shape but still return ret/error/code on failure.
	for _, outer := range []string{"ret", "error"} {
		value, ok := obj[outer]
		if !ok {
			continue
		}
		var result map[string]json.RawMessage
		if json.Unmarshal(value, &result) == nil && result != nil {
			key := "code"
			msgKeys := []string{"msg", "message", "desc", "rtnDesc"}
			if outer == "error" {
				if _, hasErrCode := result["errorCode"]; hasErrCode {
					key = "errorCode"
				}
				msgKeys = []string{"errorMsg", "message", "msg", "desc"}
			}
			if err := checkCode(result[key], outer+"."+key, firstMessage(result, msgKeys...)); err != nil {
				return err
			}
			continue
		}
		var strErr string
		if outer == "error" && json.Unmarshal(value, &strErr) == nil && strings.TrimSpace(strErr) != "" {
			desc := firstMessage(obj, "error_description", "msg", "message", "rtnDesc")
			return formatAPIError("error", strErr, desc)
		}
		return fmt.Errorf("invalid %s envelope (raw: %s)", outer, safeRawSnippet(raw))
	}
	for _, item := range []struct {
		key     string
		msgKeys []string
	}{
		{"rtnCode", []string{"rtnDesc", "rtnMsg", "msg", "message", "desc"}},
		{"businessCode", []string{"businessMsg", "msg", "message", "rtnDesc", "desc"}},
	} {
		if v, ok := obj[item.key]; ok {
			if err := checkCode(v, item.key, firstMessage(obj, item.msgKeys...)); err != nil {
				return err
			}
		}
	}
	k := strings.TrimPrefix(op.Result, "field:")
	_, hasExpected := obj[k]
	if v, ok := obj["code"]; ok {
		rawCode := unquoteScalar(v)
		if isNumericScalar(rawCode) || !hasExpected {
			if err := checkCode(v, "code", firstMessage(obj, "msg", "message", "rtnDesc", "desc", "error_description")); err != nil {
				return err
			}
		}
	}
	if !hasExpected {
		return fmt.Errorf("response missing %s (raw: %s)", k, safeRawSnippet(raw))
	}
	if op.Group == "products" {
		if v, ok := obj["failedNumber"]; ok {
			if err := checkCode(v, "failedNumber", firstMessage(obj, "msg", "message")); err != nil {
				return err
			}
		}
	}
	if k == "reason" {
		var reason string
		_ = json.Unmarshal(obj[k], &reason)
		switch strings.ToLower(reason) {
		case "ok", "success":
		default:
			return fmt.Errorf("quality API reason %q (raw: %s)", reason, safeRawSnippet(raw))
		}
	}
	return nil
}

var numericScalarRe = regexp.MustCompile(`^-?[0-9]{1,18}$`)

func isNumericScalar(s string) bool {
	return numericScalarRe.MatchString(s)
}

func unquoteScalar(v json.RawMessage) string {
	v = bytes.TrimSpace(v)
	if len(v) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(string(v))
}

func firstMessage(obj map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := obj[k]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			s = cleanDiagnosticText(s, 300)
			if s != "" {
				return s
			}
		}
	}
	return ""
}

func checkCode(v json.RawMessage, key, msg string) error {
	trimmed := bytes.TrimSpace(v)
	if string(trimmed) != "0" && string(trimmed) != `"0"` {
		if len(trimmed) == 0 {
			return fmt.Errorf("missing %s", key)
		}
		return formatAPIError(key, string(trimmed), msg)
	}
	return nil
}

func formatAPIError(key, code, msg string) error {
	cleanCode := strings.Trim(strings.TrimSpace(code), `"`)
	hint := knownCodeHint(cleanCode)
	var b strings.Builder
	fmt.Fprintf(&b, "Connect API %s=%s", key, strings.TrimSpace(code))
	if msg != "" {
		fmt.Fprintf(&b, ": %s", msg)
	}
	if hint != "" {
		fmt.Fprintf(&b, " (%s)", hint)
	}
	return errors.New(b.String())
}

func knownCodeHint(code string) string {
	switch code {
	case "50010034":
		return "query time span exceeds Huawei API limit (max 90 days per request); narrow beginTime/endTime or use --days/--from/--to to split automatically"
	default:
		return ""
	}
}

func cleanDiagnosticText(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "..."
	}
	return s
}

func safeRawSnippet(raw []byte) string {
	const maxRunes = 512
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "<empty>"
	}
	d := json.NewDecoder(bytes.NewReader(trimmed))
	d.UseNumber()
	var parsed any
	if err := d.Decode(&parsed); err == nil {
		if scrubbed, err := json.Marshal(scrubSnippetValue(parsed)); err == nil {
			return cleanDiagnosticText(string(scrubbed), maxRunes)
		}
	}
	return cleanDiagnosticText(string(trimmed), maxRunes)
}

func scrubSnippetValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			lower := strings.ToLower(k)
			if strings.Contains(lower, "password") || strings.Contains(lower, "secret") || lower == "authorization" || lower == "private_key" || lower == "oauth2token" || lower == "access_token" {
				out[k] = "[redacted]"
				continue
			}
			out[k] = scrubSnippetValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = scrubSnippetValue(x[i])
		}
		return out
	case string:
		if u, err := url.Parse(x); err == nil && u.Host != "" && u.RawQuery != "" {
			for k := range u.Query() {
				lower := strings.ToLower(k)
				if strings.Contains(lower, "signature") || lower == "token" || lower == "x-amz-credential" || lower == "hw-cc-sign" {
					u.RawQuery = ""
					u.Fragment = ""
					return u.String() + "?[redacted]"
				}
			}
		}
		return x
	default:
		return v
	}
}
