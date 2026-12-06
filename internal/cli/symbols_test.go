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
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResumeSymbolsAfterRestart(t *testing.T) {
	for _, firstStatus := range []int{400, 503} {
		t.Run(fmt.Sprint(firstStatus), func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("HOME", t.TempDir())
			for path, content := range map[string]string{"api.json": `{"client_id":"client","client_secret":"private-secret"}`, "other.json": `{"client_id":"other","client_secret":"other-secret"}`, "release.map": "map bytes"} {
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			previous := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = previous })
			plans, puts, notifications := 0, 0, 0
			http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
				var raw string
				status := 200
				headers := http.Header{}
				switch {
				case strings.HasSuffix(r.URL.Path, "/token"):
					raw = `{"access_token":"private-token"}`
				case strings.HasSuffix(r.URL.Path, "/upload-url/"):
					plans++
					raw = `{"reason":"success","objectId":"obj","uploadId":"no multipart upload","data":{"1":{"method":"PUT","url":"https://storage.invalid/file?signature=private-url","headers":{"Authorization":"private-storage"}}}}`
				case r.URL.Host == "storage.invalid":
					puts++
					if r.Method != "PUT" || r.Header.Get("Authorization") != "private-storage" {
						t.Fatal("invalid storage request")
					}
					headers.Set("ETag", `"test-etag"`)
				case strings.HasSuffix(r.URL.Path, "/upload-notify/"):
					notifications++
					b, _ := io.ReadAll(r.Body)
					if r.Header.Get("x-file-size") != "9" || len(r.Header.Get("x-file-sha256")) != 64 || r.Header.Get("x-object-id") != "obj" || !bytes.Contains(b, []byte("test-etag")) {
						t.Fatal("incomplete notification")
					}
					if notifications == 1 {
						status = firstStatus
						raw = `{"message":"Parameter is [x-file-sha256]. Message is [Parameter is required.]"}`
					} else {
						raw = `{"reason":"success","data":{"recordId":"record-1"}}`
					}
				default:
					t.Fatalf("unexpected endpoint %s", r.URL.Path)
				}
				return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})
			run := func(cred string, args ...string) (string, error) {
				cmd := New()
				var out bytes.Buffer
				cmd.SetOut(&out)
				cmd.SetErr(io.Discard)
				cmd.SetArgs(append([]string{"--api-client", cred, "reports"}, args...))
				err := cmd.ExecuteContext(t.Context())
				return out.String(), err
			}
			start := []string{"upload-symbols", "--file", "release.map", "--app-id", "a", "--package-name", "com.example", "--project-id", "p", "--app-version", "1.0", "--upload-date", "2026-12-06"}
			_, err := run("api.json", start...)
			if err == nil || !strings.Contains(err.Error(), "resume-symbols") || !strings.Contains(err.Error(), "x-file-sha256") {
				t.Fatalf("missing recovery instructions: %v", err)
			}
			paths, _ := filepath.Glob(".harmony-ops/apms-*.json")
			if len(paths) != 1 {
				t.Fatal(paths)
			}
			path := paths[0]
			mode, err := os.Stat(path)
			if err != nil || (runtime.GOOS != "windows" && mode.Mode().Perm() != 0600) {
				t.Fatal("receipt permissions")
			}
			b, err := os.ReadFile(path)
			if err != nil || bytes.Contains(b, []byte("private-")) || bytes.Contains(b, []byte("https://")) {
				t.Fatal("receipt contains credentials or signed URLs")
			}
			resume := []string{"resume-symbols", "--receipt", path}
			if _, err = run("other.json", resume...); err == nil || notifications != 1 {
				t.Fatal("wrong account accepted")
			}
			if firstStatus == 503 {
				if _, err = run("api.json", start...); err == nil || !strings.Contains(err.Error(), "confirmed-absent") || notifications != 1 {
					t.Fatal("ambiguous notification was repeated")
				}
				resume = append(resume, "--confirmed-absent")
			}
			if err = os.Remove("release.map"); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				out, err := run("api.json", resume...)
				var receipt struct{ RecordID string }
				if err != nil || json.Unmarshal([]byte(out), &receipt) != nil || receipt.RecordID != "record-1" {
					t.Fatalf("resume: %q %v", out, err)
				}
			}
			if err := os.WriteFile("release.map", []byte("map bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = run("api.json", start...); err != nil {
				t.Fatal("repeated upload after completion", err)
			}
			if plans != 1 || puts != 1 || notifications != 2 {
				t.Fatalf("plans=%d PUTs=%d notifications=%d", plans, puts, notifications)
			}
		})
	}
}
