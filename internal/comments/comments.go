// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package comments implements date-range conversion, multi-window merging,
// and reply payload helpers for Huawei AppGallery Connect reviews and ratings APIs.
package comments

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// DateLayout is the canonical user-facing date format for --from/--to.
	DateLayout = "2006-01-02"
	// CompactDateLayout is accepted as an alias for --from/--to.
	CompactDateLayout = "20060102"
	// MaxWindowSpan is the maximum inclusive time span per Huawei reviews/ratings request (90 days).
	MaxWindowSpan = 90*24*time.Hour - time.Millisecond
	// DefaultCountry is the default ISO 3166-1 alpha-2 country/region code.
	DefaultCountry = "CN"
	// DefaultLang is the default reply language code.
	DefaultLang = "zh"
)

// ValidLangs lists the exact language enum values accepted by Huawei's review reply API.
var ValidLangs = []string{"zh", "en", "bo", "ug"}

var compactDateRe = regexp.MustCompile(`^(19|20)[0-9]{6}$`)

// TimeWindow describes one millisecond-bounded query window sent to Huawei.
type TimeWindow struct {
	BeginTime int64  `json:"beginTime"`
	EndTime   int64  `json:"endTime"`
	From      string `json:"from"`
	To        string `json:"to"`
}

// WindowResult pairs a queried TimeWindow with its validated JSON response payload.
type WindowResult struct {
	Window TimeWindow
	Raw    []byte
}

// ParseDate parses YYYY-MM-DD (or YYYYMMDD) as a UTC midnight time.
func ParseDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, errors.New("date cannot be empty")
	}
	if t, err := time.Parse(DateLayout, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(CompactDateLayout, s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid date %q (expected YYYY-MM-DD)", raw)
}

// ResolveTimeRange converts high-level --days / --from / --to flags into inclusive
// 13-digit UTC millisecond timestamps.
func ResolveTimeRange(days int, fromStr, toStr string, now time.Time) (beginMs, endMs int64, err error) {
	if fromStr == "" && days < 1 {
		return 0, 0, errors.New("--days must be positive")
	}
	nowUTC := now.UTC().Truncate(time.Millisecond)
	var end time.Time
	if strings.TrimSpace(toStr) != "" {
		toDate, parseErr := ParseDate(toStr)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("--to: %w", parseErr)
		}
		end = toDate.Add(24*time.Hour - time.Millisecond)
	} else {
		end = nowUTC
	}

	var start time.Time
	if strings.TrimSpace(fromStr) != "" {
		fromDate, parseErr := ParseDate(fromStr)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("--from: %w", parseErr)
		}
		start = fromDate
	} else {
		endDay := end.UTC().Truncate(24 * time.Hour)
		start = endDay.AddDate(0, 0, -(days - 1))
	}

	if end.Before(start) {
		return 0, 0, errors.New("start date after end date")
	}
	return start.UnixMilli(), end.UnixMilli(), nil
}

// ValidateRawMillis validates raw -p beginTime=... / endTime=... values and rejects
// common YYYY-MM-DD and YYYYMMDD mistakes that Huawei either rejects with HTTP 400
// or silently interprets as 1970 timestamps.
func ValidateRawMillis(field, raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("%s cannot be empty", field)
	}
	if strings.Contains(s, "-") {
		return 0, fmt.Errorf("%s must be a 13-digit Unix millisecond timestamp (got %q); use --from YYYY-MM-DD / --to YYYY-MM-DD / --days instead", field, s)
	}
	if compactDateRe.MatchString(s) {
		return 0, fmt.Errorf("%s %q looks like YYYYMMDD rather than a 13-digit Unix millisecond timestamp (Huawei treats 8-digit values as 1970 and returns empty results); use --from YYYY-MM-DD / --to YYYY-MM-DD / --days instead", field, s)
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s must be a non-negative Unix millisecond integer (got %q); use --from YYYY-MM-DD / --to YYYY-MM-DD / --days instead", field, s)
	}
	return v, nil
}

// SplitWindows partitions [beginMs, endMs] into contiguous non-overlapping windows
// each no longer than maxSpan (defaults to MaxWindowSpan = 90 days).
func SplitWindows(beginMs, endMs int64, maxSpan time.Duration) []TimeWindow {
	if maxSpan <= 0 {
		maxSpan = MaxWindowSpan
	}
	maxMs := maxSpan.Milliseconds()
	if maxMs <= 0 {
		maxMs = MaxWindowSpan.Milliseconds()
	}
	if endMs < beginMs {
		return nil
	}
	var windows []TimeWindow
	for cur := beginMs; cur <= endMs; {
		wEnd := min(endMs, cur+maxMs)
		windows = append(windows, TimeWindow{
			BeginTime: cur,
			EndTime:   wEnd,
			From:      time.UnixMilli(cur).UTC().Format(time.RFC3339),
			To:        time.UnixMilli(wEnd).UTC().Format(time.RFC3339),
		})
		if wEnd == endMs {
			break
		}
		cur = wEnd + 1
	}
	return windows
}

// NormalizeCountries normalizes comma-separated ISO 3166-1 alpha-2 country/region codes,
// defaulting to CN when empty.
func NormalizeCountries(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultCountry, nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		code := strings.ToUpper(strings.TrimSpace(p))
		if code == "" {
			continue
		}
		out = append(out, code)
	}
	if len(out) == 0 {
		return "", errors.New("country code cannot be empty (e.g. CN)")
	}
	return strings.Join(out, ","), nil
}

// NormalizeLang normalizes common locale variants (e.g. zh-CN, zh_CN, en-US)
// into Huawei's accepted review reply language enum: zh, en, bo, ug.
func NormalizeLang(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultLang, nil
	}
	norm := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	switch {
	case norm == "zh" || strings.HasPrefix(norm, "zh-"):
		return "zh", nil
	case norm == "en" || strings.HasPrefix(norm, "en-"):
		return "en", nil
	case norm == "bo" || strings.HasPrefix(norm, "bo-"):
		return "bo", nil
	case norm == "ug" || strings.HasPrefix(norm, "ug-"):
		return "ug", nil
	default:
		return "", fmt.Errorf("invalid --lang %q: must be one of [%s]", raw, strings.Join(ValidLangs, ", "))
	}
}

// ReplyRequest holds validated fields for POST /api/marketing-api/v2/reviews/manage/dev/reviews.
type ReplyRequest struct {
	AppID           string `json:"appId"`
	ReviewID        string `json:"reviewId"`
	DevReplyContent string `json:"devReplyContent"`
	CountryCode     string `json:"countryCode"`
	Lang            string `json:"lang"`
	ToReplyID       string `json:"toReplyId,omitempty"`
}

// BuildReplyBody validates and serializes a review reply JSON payload.
func BuildReplyBody(appID, reviewID, content, country, lang, toReplyID string) ([]byte, error) {
	appID = strings.TrimSpace(appID)
	reviewID = strings.TrimSpace(reviewID)
	content = strings.TrimSpace(content)
	toReplyID = strings.TrimSpace(toReplyID)
	if appID == "" {
		return nil, errors.New("appId is required")
	}
	if reviewID == "" {
		return nil, errors.New("--review-id is required")
	}
	if content == "" {
		return nil, errors.New("--content is required")
	}
	normCountry, err := NormalizeCountries(country)
	if err != nil {
		return nil, err
	}
	if strings.Contains(normCountry, ",") {
		return nil, fmt.Errorf("--country for reply must be a single country code (got %q)", country)
	}
	normLang, err := NormalizeLang(lang)
	if err != nil {
		return nil, err
	}
	req := ReplyRequest{
		AppID:           appID,
		ReviewID:        reviewID,
		DevReplyContent: content,
		CountryCode:     normCountry,
		Lang:            normLang,
		ToReplyID:       toReplyID,
	}
	return json.Marshal(req)
}

var listFieldCandidates = []string{"list", "reviews", "ratings", "reviewList", "ratingList"}
var itemIDCandidates = []string{"reviewId", "ratingId", "id"}

// MergeResponses merges multiple sequential window responses into a single JSON object,
// preserving Huawei's response shape (data array, data.list/reviews/ratings object, or top-level list)
// and exact numeric precision while deduplicating overlapping item IDs.
func MergeResponses(results []WindowResult) ([]byte, error) {
	if len(results) == 0 {
		return nil, errors.New("no window responses to merge")
	}
	if len(results) == 1 {
		return results[0].Raw, nil
	}

	var base map[string]any
	var containerKind string // "data-slice", "data-map", "top-map", "fallback"
	var listKey string
	var mergedItems []any
	seenIDs := map[string]bool{}
	var totalSum int64
	hasTotal := false
	totalKey := ""

	type windowMeta struct {
		BeginTime int64  `json:"beginTime"`
		EndTime   int64  `json:"endTime"`
		From      string `json:"from"`
		To        string `json:"to"`
		Count     int    `json:"count"`
	}
	windowSummaries := make([]windowMeta, 0, len(results))

	for idx, wr := range results {
		doc, err := decodeObjectUseNumber(wr.Raw)
		if err != nil {
			return nil, fmt.Errorf("window %d (%s..%s): %w", idx+1, wr.Window.From, wr.Window.To, err)
		}
		items, kind, key, winTotal, winTotalKey, winHasTotal := extractItems(doc)
		if idx == 0 {
			base = doc
			containerKind = kind
			listKey = key
			totalKey = winTotalKey
		} else if containerKind == "fallback" && kind != "fallback" {
			base = doc
			containerKind = kind
			listKey = key
			totalKey = winTotalKey
		}
		if winHasTotal {
			hasTotal = true
			totalSum += winTotal
		}
		added := 0
		for _, item := range items {
			if id := extractItemID(item); id != "" {
				if seenIDs[id] {
					continue
				}
				seenIDs[id] = true
			}
			mergedItems = append(mergedItems, item)
			added++
		}
		windowSummaries = append(windowSummaries, windowMeta{
			BeginTime: wr.Window.BeginTime,
			EndTime:   wr.Window.EndTime,
			From:      wr.Window.From,
			To:        wr.Window.To,
			Count:     added,
		})
	}

	if mergedItems == nil {
		mergedItems = []any{}
	}
	if base == nil {
		base = map[string]any{"rtnCode": 0}
	}

	switch containerKind {
	case "data-slice":
		base["data"] = mergedItems
	case "data-map":
		dataMap, _ := base["data"].(map[string]any)
		if dataMap == nil {
			dataMap = map[string]any{}
		}
		dataMap[listKey] = mergedItems
		if hasTotal && totalKey != "" {
			dataMap[totalKey] = totalSum
		}
		base["data"] = dataMap
	case "top-map":
		base[listKey] = mergedItems
		if hasTotal && totalKey != "" {
			base[totalKey] = totalSum
		}
	default:
		base["data"] = mergedItems
	}

	base["merged"] = true
	base["totalMerged"] = len(mergedItems)
	base["windows"] = windowSummaries
	return json.Marshal(base)
}

func decodeObjectUseNumber(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil || doc == nil {
		return nil, errors.New("expected JSON object response")
	}
	return doc, nil
}

func extractItems(doc map[string]any) (items []any, kind, key string, total int64, totalKey string, hasTotal bool) {
	if rawData, ok := doc["data"]; ok && rawData != nil {
		switch d := rawData.(type) {
		case []any:
			return d, "data-slice", "data", int64(len(d)), "", false
		case map[string]any:
			t, tk, okT := extractTotal(d)
			for _, candidate := range listFieldCandidates {
				if arr, ok := d[candidate].([]any); ok {
					return arr, "data-map", candidate, t, tk, okT
				}
			}
			// Fallback: first slice field inside data map.
			for k, v := range d {
				if arr, ok := v.([]any); ok {
					return arr, "data-map", k, t, tk, okT
				}
			}
		}
	}
	t, tk, okT := extractTotal(doc)
	for _, candidate := range listFieldCandidates {
		if arr, ok := doc[candidate].([]any); ok {
			return arr, "top-map", candidate, t, tk, okT
		}
	}
	return nil, "fallback", "", t, tk, okT
}

func extractTotal(m map[string]any) (int64, string, bool) {
	for _, k := range []string{"total", "totalCount", "count"} {
		v, ok := m[k]
		if !ok {
			continue
		}
		if num, ok := v.(json.Number); ok {
			if n, err := num.Int64(); err == nil {
				return n, k, true
			}
		}
	}
	return 0, "", false
}

func extractItemID(item any) string {
	m, ok := item.(map[string]any)
	if !ok {
		return ""
	}
	for _, k := range itemIDCandidates {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			if x != "" {
				return x
			}
		case json.Number:
			if x.String() != "" {
				return x.String()
			}
		}
	}
	return ""
}
