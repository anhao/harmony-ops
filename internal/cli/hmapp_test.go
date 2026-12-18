// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"harmony-ops/internal/channels/hmapp"
	"harmony-ops/internal/config"
)

func TestHmappCLIWorkflowAndDoctorIsolation(t *testing.T) {
	tmp := t.TempDir()
	home := t.TempDir()
	t.Chdir(tmp)
	t.Setenv("HOME", home)

	// Minimal HarmonyOS project for auto bundleName detection.
	if err := os.MkdirAll("AppScope", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("AppScope/app.json5", []byte(`{"app":{"bundleName":"com.example.hmpc","versionCode":1,"versionName":"1.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, string, error) {
		cmd := New()
		var out, errBuf bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), errBuf.String(), err
	}

	// 1. Root help separates hmapp into Community & Third-Party Channels.
	rootHelp, _, err := run("--help")
	if err != nil || !strings.Contains(rootHelp, "Community & Third-Party Channels:") || !strings.Contains(rootHelp, "hmapp") {
		t.Fatalf("root help missing community group: %s %v", rootHelp, err)
	}

	// 2. doctor stays completely silent about channels when hmapp is not logged in.
	docBefore, _, err := run("doctor")
	if err != nil || strings.Contains(docBefore, `"channels"`) {
		t.Fatalf("expected doctor to omit channels when hmapp unused, got: %s %v", docBefore, err)
	}

	// 3. Offline licenses & offline dry-run submit (auto-detects bundleName).
	licOut, _, err := run("hmapp", "licenses", "--offline")
	if err != nil || !strings.Contains(licOut, `"Apache-2.0"`) || !strings.Contains(licOut, `"MulanPSL-2.0"`) {
		t.Fatalf("hmapp licenses --offline failed: %s %v", licOut, err)
	}
	dryOut, _, err := run("hmapp", "submit",
		"--mode", "create",
		"--name", "开源工具",
		"--developer", "安好",
		"--version", "1.0.0",
		"--description", "一款专为鸿蒙 PC 打造的开源效率小工具。",
		"--repo-url", "https://atomgit.com/qq_15502821/demo",
		"--license", "Apache-2.0",
		"--file", "demo.app",
		"--icon", "icon.png",
		"--screenshot", "shot1.png",
		"--confirm-rights",
		"--dry-run",
	)
	if err != nil || !strings.Contains(dryOut, `"dryRun":true`) || !strings.Contains(dryOut, `"package_name":"com.example.hmpc"`) {
		t.Fatalf("hmapp submit --dry-run failed: %s %v", dryOut, err)
	}

	// 4. Online mocked server test: apps, status, comments, and doctor with configured hmapp token.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/open/v1/me":
			_ = json.NewEncoder(w).Encode(hmapp.MeResponse{
				User:   hmapp.User{ID: "1", Username: "anhao", DisplayName: "安好"},
				Scopes: []string{"submission:read", "submission:write", "comments:write"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/open/v1/apps":
			_ = json.NewEncoder(w).Encode(hmapp.AppsResponse{
				Items:          []hmapp.App{},
				Total:          0,
				Page:           1,
				PageSize:       20,
				SubmissionMode: "create",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/open/v1/submissions/sub_1":
			_ = json.NewEncoder(w).Encode(hmapp.Submission{
				SubmissionID: "sub_1",
				Mode:         "create",
				Name:         "开源工具",
				PackageName:  "com.example.hmpc",
				Version:      "1.0.0",
				Status:       "approved",
				SubmittedAt:  "2026-12-18T13:00:00Z",
				AppID:        "131",
				AppURL:       "https://hmapp.atomgit.com/apps/131",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/apps/131/comments":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "感谢反馈") {
				t.Fatalf("unexpected comment body: %s", string(body))
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(hmapp.Comment{
				ID:        "c_99",
				AppID:     "131",
				Author:    "安好",
				Content:   "感谢反馈",
				CreatedAt: "2026-12-18T13:05:00Z",
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	store, err := hmapp.CurrentStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(config.Global, hmapp.StoredSession{
		BaseURL:          srv.URL,
		TokenType:        "Bearer",
		AccessToken:      "hmapp_at_test_token",
		RefreshToken:     "hmapp_rt_test_refresh",
		Scope:            hmapp.DefaultScope,
		User:             hmapp.User{ID: "1", Username: "anhao", DisplayName: "安好"},
		ExpiresAt:        time.Now().UTC().Add(time.Hour),
		RefreshExpiresAt: time.Now().UTC().Add(24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	appsOut, _, err := run("hmapp", "apps", "--from-project")
	if err != nil || !strings.Contains(appsOut, `"submission_mode":"create"`) {
		t.Fatalf("hmapp apps --from-project failed: %s %v", appsOut, err)
	}

	statusOut, _, err := run("hmapp", "status", "sub_1")
	if err != nil || !strings.Contains(statusOut, `"status":"approved"`) || !strings.Contains(statusOut, `"app_url":"https://hmapp.atomgit.com/apps/131"`) {
		t.Fatalf("hmapp status failed: %s %v", statusOut, err)
	}

	replyOut, _, err := run("hmapp", "comments", "reply", "131", "--content", "感谢反馈")
	if err != nil || !strings.Contains(replyOut, `"id":"c_99"`) {
		t.Fatalf("hmapp comments reply failed: %s %v", replyOut, err)
	}

	// 5. doctor now includes channels.hmapp when logged in (and never leaks raw tokens).
	docAfter, _, err := run("doctor")
	if err != nil || !strings.Contains(docAfter, `"channel":"hmapp"`) || strings.Contains(docAfter, "hmapp_at_test_token") {
		t.Fatalf("unexpected doctor output with hmapp configured: %s %v", docAfter, err)
	}
}
