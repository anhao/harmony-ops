// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package connect

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// HTTPError exposes actionable diagnostics without echoing Huawei response text,
// which can contain request values, private URLs or credentials.
type HTTPError struct {
	Status            int
	Operation, Detail string
}

func (e *HTTPError) Error() string {
	s := fmt.Sprintf("Connect API HTTP %d (%s)", e.Status, e.Operation)
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}

var missingField = regexp.MustCompile(`(?i)parameter is \[([a-z][a-z0-9_-]{0,63})\]`)
var numericCode = regexp.MustCompile(`^-?[0-9]{1,12}$`)

func responseError(res *http.Response, method, path string) error {
	e := &HTTPError{Status: res.StatusCode, Operation: method + " " + path}
	const limit = 16 << 10
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit {
		return e
	}
	var reply struct {
		Message          string
		Msg              string
		ErrorDescription string `json:"error_description"`
		RtnDesc          string
		Error            json.RawMessage
		Reason           string
		RtnCode          json.RawMessage
		Code             json.RawMessage
		Ret              struct {
			Code json.RawMessage
			Msg  string
		}
	}
	if json.Unmarshal(b, &reply) != nil {
		return e
	}
	var nested struct {
		Code    json.RawMessage `json:"errorCode"`
		Message string          `json:"errorMsg"`
	}
	_ = json.Unmarshal(reply.Error, &nested)
	var hints []string
	for _, c := range []json.RawMessage{reply.Code, reply.RtnCode, reply.Ret.Code, nested.Code} {
		if v := strings.Trim(string(c), "\""); numericCode.MatchString(v) {
			hints = append(hints, "Huawei code "+v)
			break
		}
	}
	for _, s := range []string{reply.Reason, strings.Trim(string(reply.Error), "\"")} {
		switch s {
		case "invalid_client", "invalid_grant", "unauthorized", "invalid_param", "access_denied", "file_not_found", "rate_limited", "invalid_request", "invalid_token", "insufficient_scope":
			hints = append(hints, s)
		}
	}
	// Classify free-form messages. Never echo arbitrary request values from them.
	for _, message := range []string{reply.Message, reply.Msg, reply.ErrorDescription, reply.RtnDesc, reply.Ret.Msg, nested.Message} {
		lower := strings.ToLower(message)
		if m := missingField.FindStringSubmatch(message); m != nil {
			if strings.Contains(lower, "parameter is required") {
				hints = append(hints, "missing required parameter "+m[1])
				break
			}
			if strings.Contains(lower, "not valid") {
				hints = append(hints, "invalid parameter "+m[1])
				break
			}
		}
		for _, reason := range []string{"client token authorization fail", "permission denied", "access denied", "token expired", "invalid signature", "invalid client", "insufficient permission", "invalid parameter", "too many requests"} {
			if strings.Contains(lower, reason) {
				hints = append(hints, reason)
				break
			}
		}
	}
	e.Detail = strings.Join(hints, ", ")
	return e
}
