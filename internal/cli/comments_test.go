// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCommentsListRatingsAndReplyCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevNow := commentsNow
	commentsNow = func() time.Time { return time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { commentsNow = prevNow })

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	var reviewQueries []string
	var ratingQueries []string
	var lastReplyBody string
	replyErrorMode := false

	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/reviews"):
			idx := len(reviewQueries) + 1
			reviewQueries = append(reviewQueries, r.URL.RawQuery)
			raw = fmt.Sprintf(`{"rtnCode":0,"data":{"total":1,"list":[{"reviewId":"rev-%d","content":"hello-%d"}]}}`, idx, idx)
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/ratings"):
			idx := len(ratingQueries) + 1
			ratingQueries = append(ratingQueries, r.URL.RawQuery)
			raw = fmt.Sprintf(`{"rtnCode":0,"data":[{"ratingId":"rat-%d","rating":5}]}`, idx)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/reviews"):
			b, _ := io.ReadAll(r.Body)
			lastReplyBody = string(b)
			if replyErrorMode {
				raw = `{"code":20770003,"msg":"lang must be one of [zh,en,bo,ug]."}`
			} else {
				raw = `{"rtnCode":0,"rtnDesc":"success"}`
			}
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})

	run := func(args ...string) (string, error) {
		cmd := New()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(append([]string{"--api-client", "api.json"}, args...))
		err := cmd.ExecuteContext(t.Context())
		return out.String(), err
	}

	// 1. Default comments list uses 7 days + CN and converts to 13-digit ms timestamps.
	out, err := run("comments", "list", "--app-id", "app-1")
	if err != nil {
		t.Fatalf("default comments list failed: %v", err)
	}
	if len(reviewQueries) != 1 || !strings.Contains(reviewQueries[0], "countries=CN") || !strings.Contains(reviewQueries[0], "beginTime=1796947200000") {
		t.Fatalf("unexpected default query: %v (out=%s)", reviewQueries, out)
	}

	// 2. Date range > 90 days automatically splits into 3 windows and merges items.
	reviewQueries = nil
	out, err = run("comments", "list", "--app-id", "app-1", "--from", "2026-01-01", "--to", "2026-06-30", "--country", "cn,us")
	if err != nil {
		t.Fatalf("multi-window comments list failed: %v", err)
	}
	if len(reviewQueries) != 3 {
		t.Fatalf("expected 3 split queries for 181 days, got %d: %v", len(reviewQueries), reviewQueries)
	}
	if !strings.Contains(reviewQueries[0], "countries=CN%2CUS") {
		t.Fatalf("expected normalized CN,US country param, got %s", reviewQueries[0])
	}
	var merged struct {
		Merged      bool `json:"merged"`
		TotalMerged int  `json:"totalMerged"`
		Windows     []any `json:"windows"`
		Data        struct {
			List []struct{ ReviewID string } `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &merged); err != nil || !merged.Merged || merged.TotalMerged != 3 || len(merged.Windows) != 3 || len(merged.Data.List) != 3 {
		t.Fatalf("unexpected merged comments list output: %s %v", out, err)
	}

	// 3. comments ratings with --days 100 splits into 2 windows and merges array data.
	out, err = run("comments", "ratings", "--app-id", "app-1", "--days", "100")
	if err != nil {
		t.Fatalf("comments ratings failed: %v", err)
	}
	if len(ratingQueries) != 2 {
		t.Fatalf("expected 2 split queries for --days 100, got %d", len(ratingQueries))
	}
	var mergedRatings struct {
		Merged      bool  `json:"merged"`
		TotalMerged int   `json:"totalMerged"`
		Data        []any `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &mergedRatings); err != nil || !mergedRatings.Merged || mergedRatings.TotalMerged != 2 || len(mergedRatings.Data) != 2 {
		t.Fatalf("unexpected merged ratings output: %s %v", out, err)
	}

	// 4. Rejects raw YYYY-MM-DD and YYYYMMDD before making network requests.
	callsBefore := len(reviewQueries)
	if _, err := run("comments", "list", "--app-id", "app-1", "-p", "beginTime=2026-12-01", "-p", "endTime=2026-12-07"); err == nil || !strings.Contains(err.Error(), "13-digit") {
		t.Fatalf("expected YYYY-MM-DD rejection, got %v", err)
	}
	if _, err := run("comments", "list", "--app-id", "app-1", "-p", "beginTime=20261201", "-p", "endTime=20261207"); err == nil || !strings.Contains(err.Error(), "1970") {
		t.Fatalf("expected YYYYMMDD rejection, got %v", err)
	}
	if len(reviewQueries) != callsBefore {
		t.Fatal("invalid raw timestamps must fail before calling Huawei")
	}

	// 5. comments reply shortcut flags normalize zh-CN -> zh and cn -> CN.
	out, err = run("comments", "reply", "--app-id", "app-1", "--review-id", "9007199254740993", "--content", "感谢反馈", "--lang", "zh-CN", "--country", "cn")
	if err != nil {
		t.Fatalf("comments reply failed: %v", err)
	}
	if !strings.Contains(lastReplyBody, `"lang":"zh"`) || !strings.Contains(lastReplyBody, `"countryCode":"CN"`) || !strings.Contains(lastReplyBody, `"reviewId":"9007199254740993"`) {
		t.Fatalf("unexpected reply body: %s (out=%s)", lastReplyBody, out)
	}

	// 6. Invalid --lang fails fast with enum values.
	if _, err := run("comments", "reply", "--app-id", "app-1", "--review-id", "123", "--content", "hi", "--lang", "fr"); err == nil || !strings.Contains(err.Error(), "zh, en, bo, ug") {
		t.Fatalf("expected invalid lang error, got %v", err)
	}

	// 7. Raw --body returning {"code":20770003,"msg":"lang must be one of [zh,en,bo,ug]."} surfaces real reason.
	replyErrorMode = true
	if _, err := run("comments", "reply", "--app-id", "app-1", "--body", `{"reviewId":"123","devReplyContent":"hi","countryCode":"CN","lang":"zh-CN"}`); err == nil || !strings.Contains(err.Error(), "20770003") || !strings.Contains(err.Error(), "lang must be one of [zh,en,bo,ug].") {
		t.Fatalf("expected code/msg error surfaced, got %v", err)
	}

	// 8. Verify --help documents timestamp format, 50010034, and lang enum.
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"comments", "list", "--help"}, []string{"--days", "--from", "13-digit", "50010034"}},
		{[]string{"comments", "ratings", "--help"}, []string{"--days", "--from", "13-digit", "50010034"}},
		{[]string{"comments", "reply", "--help"}, []string{"--review-id", "--content", "zh|en|bo|ug", "zh-CN"}},
	} {
		cmd := New()
		var helpBuf bytes.Buffer
		cmd.SetOut(&helpBuf)
		cmd.SetArgs(tc.args)
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("%v help failed: %v", tc.args, err)
		}
		for _, w := range tc.want {
			if !strings.Contains(helpBuf.String(), w) {
				t.Fatalf("%v help missing %q:\n%s", tc.args, w, helpBuf.String())
			}
		}
	}
}
