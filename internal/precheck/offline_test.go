// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetworkPermissionScope(t *testing.T) {
	for _, tc := range []struct {
		text string
		want string
	}{
		{"本应用并非完全离线", StatusInfo},
		{"本应用不是“完全离线”应用。", StatusInfo},
		{"编辑器完全离线，云同步需要联网", StatusInfo},
		{"支持完全离线使用，部分增值功能需要联网", StatusInfo},
		{"绘图功能完全离线。", StatusInfo},
		{"完全离线运行，部分功能需联网。", StatusInfo},
		{"This app isn't 100% offline.", StatusInfo},
		{"The app is not fully offline.", StatusInfo},
		{"The editor is 100% offline, cloud sync requires internet.", StatusInfo},
		{"示例：完全离线", StatusInfo},
		{"```text\n完全离线\n```\n~~~\n100% offline\n~~~", StatusInfo},
		{"`完全离线` <!-- no network permissions -->", StatusInfo},
		{"本应用完全离线运行，不需要联网。", StatusWarn},
		{"云同步需要联网。本应用完全离线。", StatusWarn},
		{"本应用所有功能完全离线。", StatusWarn},
		{"从不联网。", StatusWarn},
		{"零联网", StatusWarn},
		{"本应用不申请网络权限，部分功能需联网。", StatusWarn},
		{"100% offline, no network permissions.", StatusWarn},
		{"No internet permission.", StatusWarn},
		{"This app is not fully offline. No network permissions.", StatusWarn},
		{"本应用并非完全离线。\n不申请网络权限。", StatusWarn},
	} {
		t.Run(tc.text, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, "README.md", tc.text)
			check := networkPermissionCheck(root)
			if check.Status != tc.want || (check.ID == "privacy.offline_claim_conflict") != (tc.want == StatusWarn) {
				t.Errorf("unexpected check: %+v", check)
			}
		})
	}
}

func TestNetworkPermissionEvidence(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"docs/.test/隐私.md", "docs/build/privacy.md", "docs/other.md", "docs/privacy.js", "vendor/PRIVACY.md"} {
		writeTestFile(t, root, path, "完全离线")
	}
	_ = os.Symlink(filepath.Join(root, "docs/other.md"), filepath.Join(root, "docs/policy.md"))
	if check := networkPermissionCheck(root); check.Status != StatusInfo || len(check.Evidence) != 0 {
		t.Fatalf("unrelated documents should not affect the assessment: %+v", check)
	}
	writeTestFile(t, root, "docs/zh/隐私政策.markdown", "# 标题\n\n完全离线，不显示额外的文本。")
	check := networkPermissionCheck(root)
	if check.Status != StatusWarn || len(check.Evidence) != 1 ||
		check.Evidence[0] != "docs/zh/隐私政策.markdown:3 (完全离线)" ||
		!strings.Contains(check.Detail, "ohos.permission.INTERNET") {
		t.Fatalf("expected a bounded path, line and claim: %+v", check)
	}
}

func TestNetworkCheckRequiresInternetDeclaration(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "PRIVACY_POLICY.md", "Zero network")
	report := Run(Options{Root: root})
	if checkStatus(report, "privacy.offline_claim_conflict") != "" || checkStatus(report, "privacy.network_permission") != "" {
		t.Fatal("documentation alone should not raise a network finding")
	}
}
