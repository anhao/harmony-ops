// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppPrivacyCreateCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevNow := privacyNow
	privacyNow = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { privacyNow = prevNow })

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	var calls []string
	var lastCreateBody, lastSubmitBody, lastUpdateBody string
	var failSubmit, failBind bool

	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/publish/v2/agreement"):
			calls = append(calls, "create")
			lastCreateBody = string(b)
			if r.Header.Get("appId") != "6917624710989433683" {
				t.Fatalf("unexpected appId header on create: %q", r.Header.Get("appId"))
			}
			raw = `{"id":"2107525826693055872","ret":{"code":0,"msg":"success."}}`
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/publish/v2/agreement/submit"):
			calls = append(calls, "submit")
			lastSubmitBody = string(b)
			if failSubmit {
				raw = `{"ret":{"code":204144780,"msg":"Invoke aas service failed"}}`
			} else {
				raw = `{"ret":{"code":0,"msg":"success."}}`
			}
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/publish/v2/agreement/list"):
			calls = append(calls, "list")
			raw = `{"agreements":[{"id":"2107525826693055872","status":2,"urls":["https://agreement-drcn.hispace.dbankcloud.cn/index.html?lang=zh&agreementId=2107525826693055872"]}],"ret":{"code":0,"msg":"success."},"totalCount":1}`
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/publish/v3/app-info"):
			calls = append(calls, "update")
			lastUpdateBody = string(b)
			if r.URL.Query().Get("appId") != "6917624710989433683" {
				t.Fatalf("unexpected appId query on update: %q", r.URL.RawQuery)
			}
			if failBind {
				raw = `{"ret":{"code":204144799,"msg":"update app info failed"}}`
			} else {
				raw = `{"ret":{"code":0,"msg":"success."}}`
			}
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})

	run := func(args ...string) (string, string, error) {
		cmd := New()
		var out, errBuf bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), errBuf.String(), err
	}

	// 1. Offline --dry-run requires no credentials or appId.
	dryOut, _, err := run("app", "privacy-create",
		"--app-name", "演示应用",
		"--company", "示例科技有限公司",
		"--brief", "工具应用",
		"--email", "support@example.com",
		"--bind",
		"--dry-run",
	)
	if err != nil {
		t.Fatalf("--dry-run failed: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("expected 0 HTTP calls during --dry-run, got %v", calls)
	}
	if !strings.Contains(dryOut, `"dryRun":true`) || !strings.Contains(dryOut, `"storagePeriod":"-1"`) || !strings.Contains(dryOut, `"privacyAgreementId":"<created-agreement-id>"`) {
		t.Fatalf("unexpected dry-run output: %s", dryOut)
	}

	// 2. Flag conflicts: --draft + --bind, and --body + shortcut flags.
	if _, _, err := run("app", "privacy-create", "--app-name", "A", "--company", "C", "--brief", "B", "--email", "a@b.com", "--draft", "--bind"); err == nil {
		t.Fatal("expected error when combining --draft with --bind")
	}
	if _, _, err := run("app", "privacy-create", "--body", `{"type":1}`, "--company", "C"); err == nil {
		t.Fatal("expected error when combining --body with shortcut flags")
	}

	// 3. Full lifecycle: create -> submit (requireConfirm=1) -> list -> bind via app update.
	out, _, err := run("--api-client", "api.json", "app", "privacy-create",
		"--app-id", "6917624710989433683",
		"--app-name", "演示应用",
		"--company", "示例科技有限公司",
		"--brief", "工具应用",
		"--email", "support@example.com",
		"--permission", "ohos.permission.CAMERA=相机权限:用于扫码",
		"--sdk", "演示SDK|示例服务商|1.0.0|https://example.com/sdk|扫码能力",
		"--bind",
	)
	if err != nil {
		t.Fatalf("full privacy-create failed: %v", err)
	}
	if strings.Join(calls, ",") != "create,submit,list,update" {
		t.Fatalf("unexpected call sequence: %v", calls)
	}
	if !strings.Contains(lastCreateBody, `"type":1`) || !strings.Contains(lastCreateBody, `"privacyLabels"`) {
		t.Fatalf("unexpected create body: %s", lastCreateBody)
	}
	if !strings.Contains(lastSubmitBody, `"id":"2107525826693055872"`) || !strings.Contains(lastSubmitBody, `"requireConfirm":1`) {
		t.Fatalf("unexpected submit body: %s", lastSubmitBody)
	}
	if !strings.Contains(lastUpdateBody, `"privacyAgreementId":"2107525826693055872"`) || !strings.Contains(lastUpdateBody, `"defaultLang":"zh-CN"`) || !strings.Contains(lastUpdateBody, `"publishCountry":"CN"`) {
		t.Fatalf("unexpected bind update body: %s", lastUpdateBody)
	}
	var res privacyCreateResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("invalid stdout JSON: %v (%s)", err, out)
	}
	if res.AgreementID != "2107525826693055872" || !res.Submitted || !res.Bound || res.Status != "effective" || len(res.URLs) != 1 || !strings.Contains(res.URLs[0], "agreementId=2107525826693055872") {
		t.Fatalf("unexpected result: %+v", res)
	}
	// Verify URLs are not HTML-escaped in stdout.
	if strings.Contains(out, `\u0026`) {
		t.Fatalf("expected unescaped URL ampersand in stdout: %s", out)
	}

	// 4. --draft skips submit/list/update.
	calls = nil
	draftOut, _, err := run("--api-client", "api.json", "app", "privacy-create",
		"--app-id", "6917624710989433683",
		"--app-name", "草稿应用",
		"--company", "示例科技",
		"--brief", "工具",
		"--email", "a@b.com",
		"--draft",
	)
	if err != nil {
		t.Fatalf("--draft failed: %v", err)
	}
	if strings.Join(calls, ",") != "create" {
		t.Fatalf("expected only create for --draft, got %v", calls)
	}
	if !strings.Contains(draftOut, `"status":"draft"`) || !strings.Contains(draftOut, `"submitted":false`) {
		t.Fatalf("unexpected draft output: %s", draftOut)
	}

	// 5. Partial failure recovery: submit failure preserves agreementId in error and --out receipt.
	calls = nil
	failSubmit = true
	receiptPath := filepath.Join(t.TempDir(), "privacy-receipt.json")
	_, _, err = run("--api-client", "api.json", "app", "privacy-create",
		"--app-id", "6917624710989433683",
		"--body", `{"type":1,"defaultLang":"zh","agreementInfos":[]}`,
		"--out", receiptPath,
	)
	failSubmit = false
	if err == nil || !strings.Contains(err.Error(), "2107525826693055872") || !strings.Contains(err.Error(), "privacy-submit") {
		t.Fatalf("expected error preserving agreementId and retry command, got: %v", err)
	}
	receiptBytes, readErr := os.ReadFile(receiptPath)
	if readErr != nil || !strings.Contains(string(receiptBytes), "2107525826693055872") {
		t.Fatalf("expected partial receipt saved on submit failure, got %q err=%v", string(receiptBytes), readErr)
	}

	// 6. Partial failure recovery: bind failure preserves agreementId and URLs in error.
	calls = nil
	failBind = true
	_, _, err = run("--api-client", "api.json", "app", "privacy-create",
		"--app-id", "6917624710989433683",
		"--app-name", "绑定失败测试",
		"--company", "示例科技",
		"--brief", "工具",
		"--email", "a@b.com",
		"--bind",
	)
	failBind = false
	if err == nil || !strings.Contains(err.Error(), "2107525826693055872") || !strings.Contains(err.Error(), "agreement-drcn.hispace.dbankcloud.cn") {
		t.Fatalf("expected bind failure error with agreementId and URL, got: %v", err)
	}
}
