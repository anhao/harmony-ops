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
)

func TestAppStoreCopyCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case strings.HasSuffix(r.URL.Path, "/publish/v3/app-info"):
			raw = `{"ret":{"code":0,"msg":"success"},"appInfo":{"defaultLang":"zh-CN","versionNumber":"4.4.1","publishCountry":"CN,US"},"languages":[{"lang":"zh-CN","appName":"易调","appDesc":"很长的应用描述","briefInfo":"开源API调试工具","newFeatures":"版本更新说明（V4.4.1）\n1、新增 DeepSeek 与华为云 MaaS 默认端点"}]}`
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

	out, err := run("app", "store-copy", "--app-id", "6917620276786602857", "--api-client", "api.json")
	if err != nil {
		t.Fatalf("app store-copy: %v", err)
	}
	var report storeCopyReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("invalid store-copy JSON: %v (%s)", err, out)
	}
	if report.Count != 1 || report.DefaultLang != "zh-CN" {
		t.Fatalf("unexpected store-copy report: %+v", report)
	}
	got := report.Languages[0]
	if got.AppName != "易调" || got.BriefInfo != "开源API调试工具" {
		t.Fatalf("store copy missing name/brief: %+v", got)
	}
	if !strings.Contains(got.NewFeatures, "V4.4.1") {
		t.Fatalf("store copy must preserve full newFeatures: %+v", got)
	}
	if got.AppDesc != "" {
		t.Fatalf("appDesc must be omitted by default: %+v", got)
	}
	if summary := storeCopySummary(report); !strings.Contains(summary, "V4.4.1") {
		t.Fatalf("summary must include release notes: %s", summary)
	}

	out, err = run("app", "store-copy", "--app-id", "6917620276786602857", "--api-client", "api.json", "--app-desc")
	if err != nil {
		t.Fatalf("app store-copy --app-desc: %v", err)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Languages[0].AppDesc, "很长") {
		t.Fatalf("--app-desc should include full description: %+v", report.Languages[0])
	}
}

func TestReleaseCheckIncludesStoreCopy(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case strings.HasSuffix(r.URL.Path, "/publish/v3/app-info"):
			raw = `{"ret":{"code":0},"appInfo":{"versionId":"v","versionNumber":"4.4.1","onShelfVersionNumber":"4.4.0","defaultLang":"zh-CN"},"languages":[{"lang":"zh-CN","appName":"易调","newFeatures":"版本更新说明（V4.4.1）","appDesc":"长描述"}]}`
		case strings.HasSuffix(r.URL.Path, "/publish/v3/version/brief-info/list"):
			raw = `{"ret":{"code":0},"versionList":[{"versionId":"v","state":7,"releaseType":1,"packageList":[{"packageId":"p"}]}]}`
		case strings.HasSuffix(r.URL.Path, "/publish/v3/package/compile/status"):
			raw = `{"ret":{"code":0},"pkgStateList":[{"pkgId":"p","successStatus":0}]}`
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})

	cmd := New()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"release", "check", "--app-id", "app", "--api-client", "api.json", "--version-id", "v", "--package-id", "p"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("release check: %v", err)
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["ready"] != true {
		t.Fatalf("check should be ready: %s", out.String())
	}
	summary, ok := result["storeCopySummary"].(string)
	if !ok || !strings.Contains(summary, "V4.4.1") {
		t.Fatalf("check must surface store copy summary: %s", out.String())
	}
	if result["currentVersionName"] != "4.4.1" || result["onlineVersionName"] != "4.4.0" {
		t.Fatalf("check must surface version names: %s", out.String())
	}
	copyObj, ok := result["storeCopy"].(map[string]any)
	if !ok || copyObj["count"] != float64(1) {
		t.Fatalf("check must include compact storeCopy: %s", out.String())
	}
	if strings.Contains(out.String(), "长描述") {
		t.Fatalf("check must not include full appDesc: %s", out.String())
	}
}
