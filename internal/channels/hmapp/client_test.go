// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package hmapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"harmony-ops/internal/config"
)

func TestDeviceLoginRefreshUploadAndSubmit(t *testing.T) {
	tmp := t.TempDir()
	projRoot := filepath.Join(tmp, "proj")
	homeRoot := filepath.Join(tmp, "home")
	if err := os.MkdirAll(projRoot, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(homeRoot, 0755); err != nil {
		t.Fatal(err)
	}
	store := TokenStore{
		ProjectDir: filepath.Join(projRoot, ".harmony-ops"),
		GlobalDir:  filepath.Join(homeRoot, ".harmony-ops"),
	}

	var pollCalls atomic.Int32
	var refreshCalls atomic.Int32
	var uploadedBytes []byte
	var lastSubmit SubmissionRequest
	var uploadTicketSeen string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/auth/device/code":
			_ = json.NewEncoder(w).Encode(DeviceCodeResponse{
				DeviceCode:              "dev_123",
				UserCode:                "ABCD-1234",
				VerificationURI:         srv.URL + "/cli/auth",
				VerificationURIComplete: srv.URL + "/cli/auth?code=ABCD-1234",
				ExpiresIn:               600,
				Interval:                1,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/auth/device/token":
			n := pollCalls.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "AUTHORIZATION_PENDING", "message": "pending", "requestId": "req1", "error": "authorization_pending"})
				return
			}
			if n == 2 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "SLOW_DOWN", "message": "slow", "requestId": "req2", "error": "slow_down", "interval": 2})
				return
			}
			_ = json.NewEncoder(w).Encode(TokenResponse{
				TokenType:        "Bearer",
				AccessToken:      "hmapp_at_initial_token",
				ExpiresIn:        3600,
				RefreshToken:     "hmapp_rt_initial_refresh",
				RefreshExpiresIn: 86400,
				Scope:            DefaultScope,
				User:             User{ID: "42", Username: "anhao", DisplayName: "安好"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/auth/token/refresh":
			refreshCalls.Add(1)
			_ = json.NewEncoder(w).Encode(TokenResponse{
				TokenType:        "Bearer",
				AccessToken:      "hmapp_at_rotated_token",
				ExpiresIn:        7200,
				RefreshToken:     "hmapp_rt_rotated_refresh",
				RefreshExpiresIn: 86400,
				Scope:            DefaultScope,
				User:             User{ID: "42", Username: "anhao", DisplayName: "安好"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/open/v1/me":
			if r.Header.Get("Authorization") == "Bearer hmapp_at_initial_token" {
				// Simulate expired access token -> triggers locked refresh.
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "UNAUTHORIZED", "message": "expired", "requestId": "req3"})
				return
			}
			if r.Header.Get("Authorization") != "Bearer hmapp_at_rotated_token" {
				t.Fatalf("unexpected auth header on /me: %q", r.Header.Get("Authorization"))
			}
			_ = json.NewEncoder(w).Encode(MeResponse{
				User:   User{ID: "42", Username: "anhao", DisplayName: "安好"},
				Scopes: []string{"submission:read", "submission:write", "comments:write"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/uploads/presign":
			if r.Header.Get("Authorization") != "Bearer hmapp_at_rotated_token" {
				t.Fatalf("unexpected auth header on presign: %q", r.Header.Get("Authorization"))
			}
			var pre PresignRequest
			_ = json.NewDecoder(r.Body).Decode(&pre)
			_ = json.NewEncoder(w).Encode(PresignResponse{
				FileID:       "file_" + pre.Purpose,
				UploadMethod: http.MethodPut,
				UploadURL:    srv.URL + "/api/open/v1/uploads/file_" + pre.Purpose,
				Headers: map[string]string{
					"Authorization": "Bearer hmapp_up_ticket_secret",
					"Content-Type":  "application/octet-stream",
				},
				ExpiresIn: 900,
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/open/v1/uploads/"):
			uploadTicketSeen = r.Header.Get("Authorization")
			uploadedBytes, _ = io.ReadAll(r.Body)
			sum := sha256.Sum256(uploadedBytes)
			_ = json.NewEncoder(w).Encode(UploadResult{
				FileID:    filepath.Base(r.URL.Path),
				FileSize:  int64(len(uploadedBytes)),
				SHA256:    hex.EncodeToString(sum[:]),
				ExpiresIn: 900,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/submissions":
			_ = json.NewDecoder(r.Body).Decode(&lastSubmit)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(Submission{
				SubmissionID: "sub_99",
				Mode:         lastSubmit.Mode,
				Name:         lastSubmit.Name,
				PackageName:  lastSubmit.PackageName,
				Version:      lastSubmit.Version,
				Status:       "pending_review",
				SubmittedAt:  "2026-12-18T13:00:00Z",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/open/v1/auth/revoke":
			_ = json.NewEncoder(w).Encode(RevokeResponse{Revoked: true})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, store)
	client.HTTP = srv.Client()
	client.Sleep = func(context.Context, time.Duration) error { return nil }
	var openedURL string
	client.OpenURL = func(u string) error { openedURL = u; return nil }

	// 1. Login with device flow (pending -> slow_down -> success).
	loginRes, err := client.Login(t.Context(), LoginOptions{Scope: "global"})
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if !strings.Contains(openedURL, "ABCD-1234") || loginRes.User.Username != "anhao" || loginRes.StorageScope != "global" {
		t.Fatalf("unexpected login result: opened=%q res=%+v", openedURL, loginRes)
	}
	if pollCalls.Load() != 3 {
		t.Fatalf("expected 3 poll calls, got %d", pollCalls.Load())
	}

	// 2. Me hits 401 -> locked refresh rotates tokens atomically -> retries and succeeds.
	me, err := client.Me(t.Context())
	if err != nil || me.User.ID != "42" || refreshCalls.Load() != 1 {
		t.Fatalf("Me with auto-refresh failed: me=%+v refreshes=%d err=%v", me, refreshCalls.Load(), err)
	}
	loc, err := store.Load(config.Global)
	if err != nil || loc.Session.AccessToken != "hmapp_at_rotated_token" || loc.Session.RefreshToken != "hmapp_rt_rotated_refresh" {
		t.Fatalf("expected rotated token persisted on disk, got %+v %v", loc, err)
	}

	// 3. Upload .app package with presign + PUT.
	appPath := filepath.Join(tmp, "demo.app")
	if err := os.WriteFile(appPath, []byte("fake-app-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := client.UploadFileWithSHA256(t.Context(), "package", "com.example.demo", appPath, "different-digest"); err == nil || !strings.Contains(err.Error(), "changed after verification") {
		t.Fatalf("expected changed installer to be rejected before upload, got %v", err)
	}
	upRes, err := client.UploadFile(t.Context(), "package", "com.example.demo", appPath)
	if err != nil || upRes.FileID != "file_package" || uploadTicketSeen != "Bearer hmapp_up_ticket_secret" || string(uploadedBytes) != "fake-app-bytes" {
		t.Fatalf("UploadFile failed: res=%+v ticket=%q err=%v", upRes, uploadTicketSeen, err)
	}

	// 4. Submit update.
	sub, err := client.Submit(t.Context(), SubmissionRequest{
		Mode:          "update",
		Name:          "演示应用",
		PackageName:   "com.example.demo",
		Developer:     "演示团队",
		Version:       "1.2.0",
		Description:   "这是一个用于鸿蒙 PC 的开源演示工具应用。",
		RepoURL:       "https://atomgit.com/example/demo",
		License:       "Apache-2.0",
		PackageFileID: upRes.FileID,
		ConfirmRights: true,
	})
	if err != nil || sub.SubmissionID != "sub_99" || lastSubmit.Mode != "update" {
		t.Fatalf("Submit failed: sub=%+v req=%+v err=%v", sub, lastSubmit, err)
	}

	// 5. Logout revokes and deletes local token file.
	out, err := client.Logout(t.Context(), "")
	if err != nil || out["remote_revoked"] != true || out["local_removed"] != true {
		t.Fatalf("Logout failed: %+v %v", out, err)
	}
	if _, err := store.Resolve(); err == nil {
		t.Fatal("expected Resolve to fail after Logout")
	}
}

func TestTokenScopePrecedenceAndSecretRedaction(t *testing.T) {
	tmp := t.TempDir()
	projRoot := filepath.Join(tmp, "proj")
	homeRoot := filepath.Join(tmp, "home")
	if err := os.MkdirAll(projRoot, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(homeRoot, 0755); err != nil {
		t.Fatal(err)
	}
	store := TokenStore{
		ProjectDir: filepath.Join(projRoot, ".harmony-ops"),
		GlobalDir:  filepath.Join(homeRoot, ".harmony-ops"),
	}
	if _, err := store.Save(config.Global, StoredSession{AccessToken: "hmapp_at_global", User: User{Username: "global-user"}}); err != nil {
		t.Fatal(err)
	}
	loc, err := store.Resolve()
	if err != nil || loc.Scope != config.Global || loc.Session.User.Username != "global-user" {
		t.Fatalf("expected global scope fallback, got %+v %v", loc, err)
	}
	if _, err := store.Save(config.Project, StoredSession{AccessToken: "hmapp_at_project", User: User{Username: "project-user"}}); err != nil {
		t.Fatal(err)
	}
	loc, err = store.Resolve()
	if err != nil || loc.Scope != config.Project || loc.Session.User.Username != "project-user" {
		t.Fatalf("expected project scope precedence, got %+v %v", loc, err)
	}

	redacted := RedactSecrets("Bearer hmapp_at_abc123 and hmapp_rt_xyz789 and hmapp_up_ticket000")
	if strings.Contains(redacted, "abc123") || strings.Contains(redacted, "xyz789") || strings.Contains(redacted, "ticket000") {
		t.Fatalf("secrets were not redacted: %q", redacted)
	}
}

func TestValidateSubmissionRules(t *testing.T) {
	base := SubmissionRequest{
		Mode:          "create",
		Name:          "演示应用",
		PackageName:   "com.example.demo",
		Developer:     "开发团队",
		Version:       "1.0.0",
		Description:   "一个符合规范的开源鸿蒙 PC 应用简介说明。",
		RepoURL:       "https://atomgit.com/example/demo",
		License:       "MIT",
		PackageFileID: "f1",
		IconFileID:    "f2",
		ScreenshotFileIDs: []string{"f3"},
		ConfirmRights: true,
	}
	if err := ValidateSubmission(base, true); err != nil {
		t.Fatalf("expected valid create submission, got %v", err)
	}

	badVersion := base
	badVersion.Version = "v1.0.0"
	if err := ValidateSubmission(badVersion, true); err == nil || !strings.Contains(err.Error(), "without leading 'v'") {
		t.Fatalf("expected version error for v1.0.0, got %v", err)
	}

	noRights := base
	noRights.ConfirmRights = false
	if err := ValidateSubmission(noRights, true); err == nil || !strings.Contains(err.Error(), "--confirm-rights") {
		t.Fatalf("expected --confirm-rights error, got %v", err)
	}

	badLic := base
	badLic.License = "WTFPL"
	if err := ValidateSubmission(badLic, true); err == nil || !strings.Contains(err.Error(), "--license") {
		t.Fatalf("expected license error, got %v", err)
	}
}
