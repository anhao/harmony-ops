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
    "oneLine": "Offline subscription companion",
    "uniqueCapabilities": ["cost-per-use insight", "cancellation playbooks"]
  },
  "scenarios": [
    {"id": "add-subscription", "status": "pass", "expected": "sheet opens", "actual": "sheet opened"}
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

	out, err := runPrecheckCLI(t, "--require-evidence", "--scenario", "add-subscription")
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

func TestOnlinePrecheckHelpers(t *testing.T) {
	state := CheckForOnlineState("上架审核不通过", 1)
	if state.Status != precheck.StatusWarn || !strings.Contains(state.Recommendation, "Resolve") {
		t.Fatalf("rejected version should be a warning: %+v", state)
	}
	underReview := CheckForOnlineState("审核中", 1)
	if underReview.Status != precheck.StatusSkip {
		t.Fatalf("under-review version should not be submitted again: %+v", underReview)
	}
	store := CheckOnlineStoreCopy("1.0.1", []StoreLanguage{
		{Lang: "zh-CN", NewFeatures: "1.0.1 修复新增订阅无响应，并增加年化成本与退订指南"},
	})
	if store.Status != precheck.StatusPass {
		t.Fatalf("matching store copy should pass: %+v", store)
	}
	empty := CheckOnlineStoreCopy("1.0.1", []StoreLanguage{{Lang: "zh-CN"}})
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
