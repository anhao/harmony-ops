// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAppAgeRatingCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevNow := ageRatingNow
	ageRatingNow = func() time.Time { return time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { ageRatingNow = prevNow })

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	var capturedHeaderAppID, capturedBody string
	calls := 0
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/app-age-rating"):
			calls++
			capturedHeaderAppID = r.Header.Get("appId")
			b, _ := io.ReadAll(r.Body)
			capturedBody = string(b)
			raw = `{"ret":{"code":0,"msg":"success"},"ratingResult":1}`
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
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), err
	}

	// 1. --questions works offline without credentials.
	qOut, err := run("app", "age-rating", "--questions")
	if err != nil || !strings.Contains(qOut, "171592594061778711") || calls != 0 {
		t.Fatalf("--questions failed: %v (calls=%d)", err, calls)
	}

	// 2. --dry-run works offline without credentials and previews rating.
	dryOut, err := run("app", "age-rating", "--collect-info", "--iap", "--dry-run")
	if err != nil || calls != 0 {
		t.Fatalf("--dry-run failed: %v (calls=%d)", err, calls)
	}
	var dryResp struct {
		DryRun         bool   `json:"dryRun"`
		ComputedRating int    `json:"computedRating"`
		ComputedLabel  string `json:"computedLabel"`
		AnsweredCount  int    `json:"answeredCount"`
	}
	if err := json.Unmarshal([]byte(dryOut), &dryResp); err != nil || !dryResp.DryRun || dryResp.ComputedRating != 1 || dryResp.ComputedLabel != "3+" || dryResp.AnsweredCount != 13 {
		t.Fatalf("unexpected --dry-run output: %s %v", dryOut, err)
	}

	// Hidden answers must stop both previews and submissions before sending a request.
	for _, flags := range [][]string{{"--dry-run"}, {"--api-client", "api.json", "--app-id", "app-1"}} {
		args := append([]string{"app", "age-rating", "--collect-info", "--answer", "Q33=1"}, flags...)
		if out, err := run(args...); err == nil || !strings.Contains(err.Error(), "Q31=1") || out != "" || calls != 0 {
			t.Fatalf("expected Q33 dependency failure before submission, got %v (calls=%d)", err, calls)
		}
	}

	// 3. Rejects service-account credential because age-rating requires API Client.
	if _, err := run("--credentials", "wrong.json", "app", "age-rating", "--app-id", "app-1"); err == nil || !strings.Contains(err.Error(), "api-client") {
		t.Fatalf("expected api-client auth rejection, got %v", err)
	}

	// 4. Full submit via shortcut flags sends exact feedback JSON and enriches ratingLabel.
	out, err := run("--api-client", "api.json", "app", "age-rating", "--app-id", "5765880207855650001", "--collect-info", "--iap")
	if err != nil {
		t.Fatalf("age-rating submit failed: %v", err)
	}
	if calls != 1 || capturedHeaderAppID != "5765880207855650001" || !strings.Contains(capturedBody, "171592594061778711") || !strings.Contains(capturedBody, `"optionId\":\"171592594061783921\"`) || !strings.Contains(capturedBody, `"optionId\":\"171592594061783925\"`) {
		t.Fatalf("unexpected submitted request: appId=%s body=%s", capturedHeaderAppID, capturedBody)
	}
	var resp struct {
		RatingResult int    `json:"ratingResult"`
		RatingLabel  string `json:"ratingLabel"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || resp.RatingResult != 1 || resp.RatingLabel != "3+" {
		t.Fatalf("unexpected enriched submit output: %s %v", out, err)
	}

	// 5. Raw --body remains compatible and cannot be mixed with shortcut flags.
	if _, err := run("--api-client", "api.json", "app", "age-rating", "--app-id", "a", "--iap", "--body", `{"feedback":"{}"}`); err == nil || !strings.Contains(err.Error(), "cannot combine") {
		t.Fatalf("expected conflict error when mixing --body and shortcut flags, got %v", err)
	}
	if _, err := run("--api-client", "api.json", "app", "age-rating", "--app-id", "a", "--body", `{"feedback":"{}","expectedRating":1}`); err != nil {
		t.Fatalf("raw --body submit failed: %v", err)
	}
}
