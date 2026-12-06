// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type capture struct {
	method, path, body, reply string
	h                         http.Header
	q                         url.Values
}

func (c *capture) Request(_ context.Context, m, p string, q url.Values, h http.Header, b io.Reader, _ string) ([]byte, error) {
	c.method, c.path, c.q, c.h = m, p, q, h
	data, _ := io.ReadAll(b)
	c.body = string(data)
	return []byte(c.reply), nil
}
func TestCatalogContracts(t *testing.T) {
	counts := map[string]int{}
	ids := map[string]bool{}
	for _, op := range Catalog {
		key := op.Group + " " + op.Name
		if ids[key] || !strings.HasPrefix(op.Doc, "https://developer.huawei.com/") || !strings.HasPrefix(op.Path, "/api/") {
			t.Fatalf("invalid operation %s", key)
		}
		ids[key] = true
		counts[op.Group]++
		q := url.Values{}
		for _, v := range op.Parameters() {
			q.Set(strings.TrimRight(v, "!"), "example")
		}
		c := capture{reply: map[string]string{"ret": `{"ret":{"code":0}}`, "error": `{"error":{"errorCode":0}}`, "rtnCode": `{"rtnCode":0}`, "reason": `{"reason":"success"}`, "field:packageType": `{"packageType":"harmony"}`, "field:aclPermissionList": `{"aclPermissionList":[]}`, "file": "verification-token"}[op.Result]}
		if _, err := op.Call(t.Context(), &c, q, nil); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if c.method != op.Method || strings.Contains(c.path, "{") {
			t.Fatalf("unresolved API route %s", key)
		}
		for _, h := range op.Header {
			if c.h.Get(strings.TrimRight(h, "!")) != "example" {
				t.Fatal("missing header", key, h)
			}
		}
		for _, k := range op.Query {
			if c.q.Get(strings.TrimRight(k, "!")) != "example" {
				t.Fatal("missing query", key, k)
			}
		}
	}
	expected := map[string]int{"testing": 27, "app": 31, "upload": 4, "provision": 17, "domain": 5, "reports": 9, "comments": 4, "products": 21, "assets": 8}
	for g, n := range expected {
		if counts[g] != n {
			t.Fatalf("%s: %d", g, counts[g])
		}
	}
}
func TestPartialReceipt(t *testing.T) {
	op, _ := Find("products", "activate")
	c := capture{reply: `{"error":{"errorCode":0},"failedNumber":1,"resultInfo":[{"productId":"a"}]}`}
	raw, err := op.Call(t.Context(), &c, url.Values{"appId": {"a"}}, json.RawMessage("{}"))
	if err == nil || !strings.Contains(string(raw), "resultInfo") {
		t.Fatalf("missing partial receipt: %s %v", raw, err)
	}
}
func TestTestingLifecycle(t *testing.T) {
	steps := []struct{ name, reply, body string }{{"create", `{"ret":{"code":0},"versionId":"v"}`, `{"releaseType":6,"testType":3,"testDesc":"test"}`}, {"add-package", `{"ret":{"code":0},"pkgVersion":["p"]}`, `{"distributeMode":1,"file":{"fileName":"app.app","objectId":"o"}}`}, {"submit", `{"ret":{"code":0}}`, `{"versionId":"v"}`}, {"feedback-dimensions", `{"rtnCode":0,"dimensionData":[]}`, `{}`}, {"feedback-list", `{"rtnCode":0,"feedbackInfos":[]}`, `{"startTime":1,"endTime":2,"appVersions":["1.0"],"currentPage":1,"pageSize":10}`}}
	for _, s := range steps {
		op, _ := Find("testing", s.name)
		c := capture{reply: s.reply}
		_, err := op.Call(t.Context(), &c, url.Values{"appId": {"app"}}, json.RawMessage(s.body))
		if err != nil || c.body != s.body {
			t.Fatal(s.name, err)
		}
	}
}
func TestDomainCategories(t *testing.T) {
	for cat, kind := range map[string]string{"server": "httpRequest", "business": "webView"} {
		op, _ := Find("domain", "update")
		body := fmt.Sprintf(`{"domains":[{"type":"%s","value":"https://example.org"}]}`, kind)
		c := capture{reply: `{"ret":{"code":0}}`}
		_, err := op.Call(t.Context(), &c, url.Values{"appId": {"a"}, "category": {cat}}, json.RawMessage(body))
		if err != nil || c.q.Get("category") != cat || c.h.Get("appId") != "a" || c.body != body {
			t.Fatal(c, err)
		}
	}
}
