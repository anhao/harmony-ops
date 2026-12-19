// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package knowledge is a minimal client for Huawei's HarmonyOS developer
// knowledge services: the remote Knowledge MCP server (document search and
// full-text retrieval over Streamable HTTP JSON-RPC) and the official
// llms.txt documentation index for AI tools.
package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// MCPURL is the official remote Knowledge MCP endpoint (no auth).
	MCPURL = "https://connect-api.cloud.huawei.com/api/developerknowledge/mcp"
	// LLMsIndexURL is the primary llms.txt documentation index.
	LLMsIndexURL = "https://developer.huawei.com/config/llms.txt"
)

var (
	httpClient   = &http.Client{Timeout: 60 * time.Second}
	mcpURL       = MCPURL
	llmsIndexURL = LLMsIndexURL
)

// SearchHit is one matched document fragment.
type SearchHit struct {
	Parent  string `json:"parent"`
	Name    string `json:"name,omitempty"`
	Content string `json:"content,omitempty"`
	URI     string `json:"uri,omitempty"`
}

// SearchResult groups the hits of one searchDocuments call.
type SearchResult struct {
	ResultList []SearchHit `json:"resultList"`
}

// Document is one full document returned by getDocumentsById.
type Document struct {
	Name    string `json:"name,omitempty"`
	Title   string `json:"title,omitempty"`
	URI     string `json:"uri,omitempty"`
	Parent  string `json:"parent,omitempty"`
	Content string `json:"content,omitempty"`
}

// Call invokes a Knowledge MCP tool via JSON-RPC 2.0 over Streamable HTTP.
func Call(ctx context.Context, tool string, arguments map[string]any) (json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": tool, "arguments": arguments},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("knowledge MCP: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("knowledge MCP: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	raw := sseData(body)
	var envelope struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("knowledge MCP response: %w", err)
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("knowledge MCP: %s", envelope.Error.Message)
	}
	if len(envelope.Result.StructuredContent) > 0 {
		return envelope.Result.StructuredContent, nil
	}
	if len(envelope.Result.Content) == 0 {
		return nil, errors.New("knowledge MCP: empty response")
	}
	return json.RawMessage(envelope.Result.Content[0].Text), nil
}

// sseData extracts the JSON-RPC data frame when the server answers with an
// SSE stream instead of a plain JSON body.
func sseData(body []byte) []byte {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] == '{' {
		return trimmed
	}
	var frames [][]byte
	for _, line := range bytes.Split(trimmed, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if after, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if data := bytes.TrimSpace(after); len(data) > 0 {
				frames = append(frames, data)
			}
		}
	}
	// The last data frame carries the final result.
	if len(frames) > 0 {
		return frames[len(frames)-1]
	}
	return trimmed
}

// Search queries official documentation and returns matching fragments.
func Search(ctx context.Context, query string, topK int) (*SearchResult, error) {
	if topK <= 0 {
		topK = 5
	}
	raw, err := Call(ctx, "searchDocuments", map[string]any{
		"SearchDocumentsReq": map[string]any{"query": query, "topK": topK},
	})
	if err != nil {
		return nil, err
	}
	var result SearchResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("searchDocuments response: %w", err)
	}
	return &result, nil
}

// GetDocuments fetches up to 10 full documents by their parent identifiers.
func GetDocuments(ctx context.Context, parents []string) ([]Document, error) {
	if len(parents) == 0 {
		return nil, errors.New("at least one document identifier is required")
	}
	if len(parents) > 10 {
		return nil, errors.New("getDocumentsById accepts at most 10 document identifiers")
	}
	raw, err := Call(ctx, "getDocumentsById", map[string]any{
		"GetDocumentsByIdRequest": map[string]any{"names": parents},
	})
	if err != nil {
		return nil, err
	}
	var result struct {
		Code       int        `json:"code"`
		Message    string     `json:"message"`
		ResultList []Document `json:"resultList"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("getDocumentsById response: %w", err)
	}
	if result.Code != 0 {
		return nil, fmt.Errorf("getDocumentsById: %s", result.Message)
	}
	return result.ResultList, nil
}

// LLMsIndexEntry is one secondary llms.txt index of the documentation center.
type LLMsIndexEntry struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// LLMsIndex fetches and parses the primary llms.txt index. Lines follow the
// llms.txt Markdown convention: "- [Title](url): description" under "### section".
func LLMsIndex(ctx context.Context) ([]LLMsIndexEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, llmsIndexURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llms.txt index: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("llms.txt index: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var entries []LLMsIndexEntry
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "- [") {
			continue
		}
		title, rest, ok := strings.Cut(strings.TrimPrefix(line, "- ["), "](")
		if !ok {
			continue
		}
		rawURL, desc, ok := strings.Cut(rest, ")")
		if !ok {
			continue
		}
		entry := LLMsIndexEntry{
			Title:       strings.TrimSpace(title),
			URL:         strings.TrimSpace(rawURL),
			Description: strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(desc), ":")),
		}
		if entry.URL != "" {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return nil, errors.New("llms.txt index: no secondary index entries found")
	}
	return entries, nil
}
