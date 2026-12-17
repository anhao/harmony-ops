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

	"harmony-ops/internal/config"
)

func TestAppCategoriesAndCreateCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	// Create a minimal HarmonyOS AppScope/app.json5 for auto packageName detection.
	if err := os.MkdirAll("AppScope", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("AppScope/app.json5", []byte(`{"app":{"bundleName":"com.example.autodetect","versionCode":1,"versionName":"1.0.0"}}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	var lastCreateBody, lastCreateQuery string
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/publish/v3/app"):
			lastCreateQuery = r.URL.RawQuery
			b, _ := io.ReadAll(r.Body)
			lastCreateBody = string(b)
			raw = `{"ret":{"code":0,"msg":"success"},"appId":"69123456789012345"}`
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

	// 1. Offline app categories query & summary.
	catOut, err := run("app", "categories", "--query", "AI写作")
	if err != nil || !strings.Contains(catOut, `"harmonyChildType":10000000`) || !strings.Contains(catOut, `"tagId":15000008`) {
		t.Fatalf("unexpected categories output: %s %v", catOut, err)
	}
	sumOut, err := run("app", "categories", "--summary")
	if err != nil || !strings.Contains(sumOut, `"childName":"工具"`) {
		t.Fatalf("unexpected categories summary: %s %v", sumOut, err)
	}

	// 2. app create auto-detects bundleName from AppScope/app.json5, maps --type app -> 13, and --save-default writes project.json.
	out, err := run("--api-client", "api.json", "app", "create", "--name", "演示工具", "--project-id", "proj-1", "--save-default")
	if err != nil {
		t.Fatalf("app create failed: %v", err)
	}
	if !strings.Contains(lastCreateQuery, "projectId=proj-1") || !strings.Contains(lastCreateBody, `"packageName":"com.example.autodetect"`) || !strings.Contains(lastCreateBody, `"parentType":13`) || !strings.Contains(lastCreateBody, `"installationFree":0`) {
		t.Fatalf("unexpected app create request: q=%s body=%s out=%s", lastCreateQuery, lastCreateBody, out)
	}
	store, err := config.Current()
	if err != nil {
		t.Fatal(err)
	}
	ps, err := store.LoadProjectSettings()
	if err != nil || ps.AppID != "69123456789012345" {
		t.Fatalf("expected --save-default to store appId, got %+v %v", ps, err)
	}

	// 3. Atomic service creation sets installationFree=1 and omits packageName; passing --package with --atomic fails.
	if _, err := run("--api-client", "api.json", "app", "create", "--name", "元服务", "--atomic", "--package", "com.bad"); err == nil {
		t.Fatal("expected error when passing --package with --atomic")
	}
	if _, err := run("--api-client", "api.json", "app", "create", "--name", "我的元服务", "--atomic"); err != nil {
		t.Fatalf("atomic create failed: %v", err)
	}
	var atomicPayload map[string]any
	if err := json.Unmarshal([]byte(lastCreateBody), &atomicPayload); err != nil || atomicPayload["installationFree"] != float64(1) || atomicPayload["packageName"] != nil {
		t.Fatalf("unexpected atomic create payload: %s", lastCreateBody)
	}

	// 4. app update --help includes category & enum hints.
	helpOut, err := run("app", "update", "--help")
	if err != nil || !strings.Contains(helpOut, "app categories") || !strings.Contains(helpOut, "harmonyChildType") {
		t.Fatalf("app update help missing category guidance: %s %v", helpOut, err)
	}
}
