// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package comments

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestResolveTimeRangeAndSplit(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)

	beginMs, endMs, err := ResolveTimeRange(7, "", "", now)
	if err != nil {
		t.Fatal(err)
	}
	wantBegin := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli()
	if beginMs != wantBegin || endMs != now.UnixMilli() {
		t.Fatalf("7-day range got [%d, %d], want [%d, %d]", beginMs, endMs, wantBegin, now.UnixMilli())
	}
	if ws := SplitWindows(beginMs, endMs, MaxWindowSpan); len(ws) != 1 {
		t.Fatalf("expected 1 window for 7 days, got %d", len(ws))
	}

	// 181 calendar days should split cleanly into 3 contiguous <=90-day windows.
	b2, e2, err := ResolveTimeRange(7, "2026-01-01", "2026-06-30", now)
	if err != nil {
		t.Fatal(err)
	}
	ws := SplitWindows(b2, e2, MaxWindowSpan)
	if len(ws) != 3 {
		t.Fatalf("expected 3 windows for 181 days, got %d: %+v", len(ws), ws)
	}
	if ws[0].BeginTime != b2 || ws[len(ws)-1].EndTime != e2 {
		t.Fatalf("window bounds mismatch: %+v", ws)
	}
	for i := 1; i < len(ws); i++ {
		if ws[i].BeginTime != ws[i-1].EndTime+1 {
			t.Fatalf("windows not contiguous: %+v", ws)
		}
		if ws[i].EndTime-ws[i].BeginTime > MaxWindowSpan.Milliseconds() {
			t.Fatalf("window %d exceeds max span", i)
		}
	}

	if _, _, err := ResolveTimeRange(7, "2026-12-10", "2026-12-01", now); err == nil {
		t.Fatal("expected error for inverted range")
	}
}

func TestValidateRawMillis(t *testing.T) {
	if _, err := ValidateRawMillis("beginTime", "2026-12-01"); err == nil || !strings.Contains(err.Error(), "13-digit") {
		t.Fatalf("expected YYYY-MM-DD rejection, got %v", err)
	}
	if _, err := ValidateRawMillis("beginTime", "20261201"); err == nil || !strings.Contains(err.Error(), "1970") {
		t.Fatalf("expected YYYYMMDD 1970-trap rejection, got %v", err)
	}
	for _, valid := range []string{"0", "1", "1765929600000"} {
		if _, err := ValidateRawMillis("beginTime", valid); err != nil {
			t.Fatalf("valid timestamp %s rejected: %v", valid, err)
		}
	}
}

func TestNormalizeLangAndReplyBody(t *testing.T) {
	cases := map[string]string{
		"":        "zh",
		"zh":      "zh",
		"zh-CN":   "zh",
		"zh_CN":   "zh",
		"zh-Hans": "zh",
		"EN-US":   "en",
		"en_GB":   "en",
		"bo":      "bo",
		"ug-CN":   "ug",
	}
	for in, want := range cases {
		got, err := NormalizeLang(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeLang(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeLang("ja"); err == nil || !strings.Contains(err.Error(), "zh, en, bo, ug") {
		t.Fatalf("expected invalid lang error listing enum, got %v", err)
	}

	body, err := BuildReplyBody("5765880207855650001", "9007199254740993", "感谢反馈", "cn", "zh_CN", "")
	if err != nil {
		t.Fatal(err)
	}
	var parsed ReplyRequest
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.AppID != "5765880207855650001" || parsed.ReviewID != "9007199254740993" || parsed.CountryCode != "CN" || parsed.Lang != "zh" || parsed.DevReplyContent != "感谢反馈" {
		t.Fatalf("unexpected reply payload: %+v", parsed)
	}
}

func TestMergeResponses(t *testing.T) {
	w1 := TimeWindow{BeginTime: 1000, EndTime: 2000, From: "2026-01-01T00:00:00Z", To: "2026-03-31T23:59:59Z"}
	w2 := TimeWindow{BeginTime: 2001, EndTime: 3000, From: "2026-04-01T00:00:00Z", To: "2026-06-30T23:59:59Z"}

	// Case 1: data is an object with list + total and overlapping reviewId.
	merged, err := MergeResponses([]WindowResult{
		{Window: w1, Raw: []byte(`{"rtnCode":0,"data":{"total":2,"list":[{"reviewId":"9007199254740993","content":"a"},{"reviewId":"9007199254740994","content":"b"}]}}`)},
		{Window: w2, Raw: []byte(`{"rtnCode":0,"data":{"total":2,"list":[{"reviewId":"9007199254740994","content":"b"},{"reviewId":"9007199254740995","content":"c"}]}}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		RtnCode     int  `json:"rtnCode"`
		Merged      bool `json:"merged"`
		TotalMerged int  `json:"totalMerged"`
		Windows     []struct {
			Count int `json:"count"`
		} `json:"windows"`
		Data struct {
			List []struct {
				ReviewID string `json:"reviewId"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(merged, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Merged || out.TotalMerged != 3 || len(out.Data.List) != 3 || len(out.Windows) != 2 || out.Data.List[0].ReviewID != "9007199254740993" {
		t.Fatalf("unexpected merged object response: %s", string(merged))
	}

	// Case 2: data is a top-level array.
	mergedArr, err := MergeResponses([]WindowResult{
		{Window: w1, Raw: []byte(`{"rtnCode":0,"data":[{"id":1001},{"id":1002}]}`)},
		{Window: w2, Raw: []byte(`{"rtnCode":0,"data":[{"id":1003}]}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var outArr struct {
		Merged      bool  `json:"merged"`
		TotalMerged int   `json:"totalMerged"`
		Data        []any `json:"data"`
	}
	if err := json.Unmarshal(mergedArr, &outArr); err != nil || !outArr.Merged || outArr.TotalMerged != 3 || len(outArr.Data) != 3 {
		t.Fatalf("unexpected merged array response: %s %v", string(mergedArr), err)
	}
}
