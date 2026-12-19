// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAndGetDocuments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		switch req.Params.Name {
		case "searchDocuments":
			// Test SSE stream with multiple data frames; last frame carries final result.
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"content\":[{\"text\":\"{\\\"resultList\\\":[]}\"}]}}\n\n"))
			_, _ = w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"structuredContent\":{\"resultList\":[{\"parent\":\"doc-1\",\"name\":\"AGC Guide\",\"content\":\"privacy policy\",\"uri\":\"https://developer.huawei.com/doc-1\"}]}}}\n\n"))
		case "getDocumentsById":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"text":"{\"code\":0,\"message\":\"ok\",\"resultList\":[{\"parent\":\"doc-1\",\"title\":\"Privacy Guide\",\"uri\":\"https://developer.huawei.com/doc-1\",\"content\":\"# Privacy\"}]}"}]}}`))
		default:
			t.Fatalf("unexpected MCP tool %q", req.Params.Name)
		}
	}))
	defer srv.Close()

	origMCP := mcpURL
	mcpURL = srv.URL
	t.Cleanup(func() { mcpURL = origMCP })

	res, err := Search(context.Background(), "隐私政策", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ResultList) != 1 || res.ResultList[0].Parent != "doc-1" {
		t.Fatalf("unexpected search hits: %+v", res)
	}

	docs, err := GetDocuments(context.Background(), []string{"doc-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || docs[0].Title != "Privacy Guide" || docs[0].Content != "# Privacy" {
		t.Fatalf("unexpected docs: %+v", docs)
	}

	if _, err := GetDocuments(context.Background(), nil); err == nil {
		t.Fatal("expected empty parents to fail")
	}
	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = "id"
	}
	if _, err := GetDocuments(context.Background(), tooMany); err == nil {
		t.Fatal("expected >10 parents to fail")
	}
}

func TestLLMsIndexParsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Join([]string{
			"# HarmonyOS Docs",
			"### Guides",
			"- [AppGallery Connect](https://developer.huawei.com/config/docs-agc.txt): AGC publish & ops docs",
			"- [ArkTS Basics](https://developer.huawei.com/config/docs-arkts.txt)",
			"not a link",
		}, "\n")))
	}))
	defer srv.Close()

	origURL := llmsIndexURL
	llmsIndexURL = srv.URL
	t.Cleanup(func() { llmsIndexURL = origURL })

	entries, err := LLMsIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %+v", entries)
	}
	if entries[0].Title != "AppGallery Connect" || entries[0].URL != "https://developer.huawei.com/config/docs-agc.txt" || entries[0].Description != "AGC publish & ops docs" {
		t.Fatalf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Title != "ArkTS Basics" || entries[1].URL != "https://developer.huawei.com/config/docs-arkts.txt" || entries[1].Description != "" {
		t.Fatalf("unexpected second entry (trailing paren must be stripped): %+v", entries[1])
	}
}
