// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harmony-ops/internal/precheck"
	"harmony-ops/internal/release"
)

func writePrecheckProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("AppScope/app.json5", `{"app":{"bundleName":"com.example.precheck","versionCode":100001,"versionName":"1.0.1"}}`)
	write("build-profile.json5", `{"app":{"signingConfigs":[],"products":[{"name":"default","bundleName":"com.example.precheck"}]}}`)
	write("entry/src/main/module.json5", `{"module":{"name":"entry","type":"entry","deviceTypes":["phone"],"requestPermissions":[]}}`)
	write("entry/src/main/ets/pages/Index.ets", `@Entry @Component struct Index { @State show: boolean = false; build() { Column() {}.bindSheet($$this.show, this.buildSheet(), {}) } @Builder buildSheet() { Text('ok') } }`)
	write("entry/src/ohosTest/ets/test/Ability.test.ets", `export default function testsuite() {}`)
	write("docs/review-evidence.json", `{
  "schema": 1,
  "testedAt": "2026-12-22T08:00:00Z",
  "device": {"model": "test-device", "os": "HarmonyOS 7.0.0", "api": "26"},
  "positioning": {
    "oneLine": "Offline field inspection companion",
    "uniqueCapabilities": ["home widget quick capture", "offline conflict recovery"]
  },
  "scenarios": [
    {"id": "login-flow", "status": "pass", "expected": "home appears", "actual": "home appeared"}
  ]
}`)
	return root
}

func runPrecheckCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := New()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(append([]string{"precheck"}, args...))
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func TestPrecheckCommandOfflineAndEvidenceGate(t *testing.T) {
	root := writePrecheckProject(t)
	t.Chdir(root)
	t.Setenv("HOME", t.TempDir())

	out, err := runPrecheckCLI(t, "--require-evidence", "--scenario", "login-flow")
	if err != nil {
		t.Fatalf("clean precheck should succeed with warnings allowed: %v\n%s", err, out)
	}
	var report precheck.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("invalid precheck JSON: %v\n%s", err, out)
	}
	if report.Schema != precheck.SchemaVersion || report.Summary.Fail != 0 ||
		!strings.Contains(out, `"id":"evidence.required_scenarios"`) {
		t.Fatalf("unexpected precheck report: %s", out)
	}

	_, err = runPrecheckCLI(t, "--require-evidence", "--scenario", "missing-scenario")
	if err == nil || !strings.Contains(err.Error(), "precheck blocked") {
		t.Fatalf("missing required scenario must return an error, got %v", err)
	}
}

func TestPrecheckCommandFailsOnChainedBindSheet(t *testing.T) {
	root := writePrecheckProject(t)
	t.Chdir(root)
	t.Setenv("HOME", t.TempDir())
	index := filepath.Join(root, "entry/src/main/ets/pages/Index.ets")
	content := `@Entry @Component struct Index {
  @State first: boolean = false
  @State second: boolean = false
  build() {
    Column() {}
      .bindSheet(this.first, this.buildFirst(), {})
      .bindSheet(this.second, this.buildSecond(), {})
  }
}`
	if err := os.WriteFile(index, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := runPrecheckCLI(t)
	if err == nil || !strings.Contains(err.Error(), "precheck blocked") {
		t.Fatalf("chained bindSheet must fail: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"id":"interaction.chained_bind_sheet"`) ||
		!strings.Contains(out, `"status":"fail"`) {
		t.Fatalf("JSON must identify the blocking check: %s", out)
	}
}

func TestOnlineVersionState(t *testing.T) {
	for _, tc := range []struct {
		state int
		label string
		want  string
	}{
		{0, "已上架", precheck.StatusSkip},
		{1, "上架审核不通过", precheck.StatusWarn},
		{2, "已下架", precheck.StatusWarn},
		{3, "待上架或预约上架", precheck.StatusSkip},
		{4, "审核中", precheck.StatusSkip},
		{5, "升级审核中", precheck.StatusSkip},
		{6, "申请下架", precheck.StatusWarn},
		{7, "草稿", precheck.StatusPass},
		{8, "升级审核不通过", precheck.StatusWarn},
		{9, "下架审核不通过", precheck.StatusWarn},
		{10, "开发者下架", precheck.StatusWarn},
		{11, "撤销上架", precheck.StatusPass},
		{12, "预审中", precheck.StatusSkip},
		{13, "预审不通过", precheck.StatusWarn},
		{99, "未知", precheck.StatusWarn},
	} {
		for _, typ := range []int{1, 7} {
			check := CheckForOnlineState(release.Version{Type: typ, State: &tc.state, Label: tc.label})
			if check.ID != "online.version_state" || check.Detail != tc.label || check.Status != tc.want ||
				strings.Contains(check.Title, "editable for submission") != (tc.want == precheck.StatusPass) {
				t.Errorf("type %d state %d: expected %s, got %+v", typ, tc.state, tc.want, check)
			}
			switch tc.state {
			case 0:
				if !strings.Contains(check.Title, "already published") {
					t.Errorf("published version should be identified: %+v", check)
				}
			case 1, 8, 13:
				if !strings.Contains(check.Recommendation, "Resolve") {
					t.Errorf("rejected version should include remediation advice: %+v", check)
				}
			case 4, 5, 12:
				if !strings.Contains(check.Recommendation, "monitor") {
					t.Errorf("under-review version should include monitoring advice: %+v", check)
				}
			}
		}
	}
	if check := CheckForOnlineState(release.Version{}); check.Status != precheck.StatusWarn {
		t.Fatalf("missing version should be a warning: %+v", check)
	}
	if check := CheckForOnlineState(release.Version{Type: 6, State: new(7)}); check.Status != precheck.StatusSkip {
		t.Fatalf("test release should be skipped: %+v", check)
	}
}

func TestOnlinePrecheckHelpers(t *testing.T) {
	store := CheckOnlineStoreCopy("1.0.1", "1.0.0", []StoreLanguage{
		{Lang: "zh-CN", NewFeatures: "V1.0.1 修复主流程无响应并优化交互"},
	})
	if store.Status != precheck.StatusPass {
		t.Fatalf("matching store copy should pass: %+v", store)
	}
	genericNotes := CheckOnlineStoreCopy("1.0.1", "1.0.0", []StoreLanguage{
		{Lang: "zh-CN", NewFeatures: "修复已知问题，优化交互体验"},
	})
	if genericNotes.Status != precheck.StatusPass {
		t.Fatalf("release notes without a version number should pass: %+v", genericNotes)
	}
	stale := CheckOnlineStoreCopy("1.0.1", "1.0.0", []StoreLanguage{
		{Lang: "zh-CN", NewFeatures: "V1.0.0 修复已知问题"},
	})
	if stale.Status != precheck.StatusWarn {
		t.Fatalf("release notes that explicitly reference only the on-shelf version should warn: %+v", stale)
	}
	notStale := CheckOnlineStoreCopy("1.0.1", "1.0.0", []StoreLanguage{
		{Lang: "zh-CN", NewFeatures: "11.0.0 配套说明"},
	})
	if notStale.Status != precheck.StatusPass {
		t.Fatalf("version matching must respect token boundaries: %+v", notStale)
	}
	empty := CheckOnlineStoreCopy("1.0.1", "1.0.0", []StoreLanguage{{Lang: "zh-CN"}})
	if empty.Status != precheck.StatusWarn {
		t.Fatalf("empty release notes should warn: %+v", empty)
	}
	missingPrivacy := CheckOnlinePrivacyPolicy("", "")
	if missingPrivacy.Status != precheck.StatusFail {
		t.Fatalf("missing privacy policy must block release submit: %+v", missingPrivacy)
	}
	boundPrivacy := CheckOnlinePrivacyPolicy("https://example.com/privacy", "")
	if boundPrivacy.Status != precheck.StatusPass {
		t.Fatalf("bound privacy policy should pass: %+v", boundPrivacy)
	}
}
