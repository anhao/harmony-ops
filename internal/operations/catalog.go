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
		return errors.New("expected JSON object from Connect API")
	}
	// Some operations use a different success shape but still return ret on failure.
	for _, outer := range []string{"ret", "error"} {
		if value, ok := obj[outer]; ok {
			var result map[string]json.RawMessage
			if json.Unmarshal(value, &result) != nil {
				return fmt.Errorf("invalid %s envelope", outer)
			}
			key := "code"
			if outer == "error" {
				key = "errorCode"
			}
			if err := checkZero(result[key], outer+"."+key); err != nil {
				return err
			}
		}
	}
	for _, k := range []string{"rtnCode", "businessCode"} {
		if v, ok := obj[k]; ok {
			if err := checkZero(v, k); err != nil {
				return err
			}
		}
	}
	k := strings.TrimPrefix(op.Result, "field:")
	if _, ok := obj[k]; !ok {
		return fmt.Errorf("response missing %s", k)
	}
	if op.Group == "products" {
		if v, ok := obj["failedNumber"]; ok {
			if err := checkZero(v, "failedNumber"); err != nil {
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
			return fmt.Errorf("quality API reason %q", reason)
		}
	}
	return nil
}

func checkZero(v json.RawMessage, key string) error {
	if string(v) != "0" && string(v) != `"0"` {
		if len(v) == 0 {
			return fmt.Errorf("missing %s", key)
		}
		return fmt.Errorf("Connect API %s=%s", key, v)
	}
	return nil
}
