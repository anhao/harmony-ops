// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"path/filepath"
	"testing"
)

func uniAppProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "src/manifest.json", `{
		"appid":"__UNI__DEMO", "versionName":"1.0.1", "versionCode":"101",
		"app-harmony":{"distribute":{"bundleName":"com.example.notes"}}
	}`)
	writeTestFile(t, root, "harmony-configs/AppScope/pac.json5",
		`{specialAPIs:[{apiType:'User preferences APIs',reasons:['Access preferences data in-app']}]}`)
	return root
}

func TestUniAppChecksPACWithoutNativeManifest(t *testing.T) {
	root := uniAppProject(t)
	report := Run(Options{Root: root})
	p := report.Project
	if report.Status != StatusPass || !p.Detected || p.Framework != "uniapp" ||
		p.ManifestPath != filepath.Join(root, "src", "manifest.json") ||
		p.BundleName != "com.example.notes" || p.VersionName != "1.0.1" || p.VersionCode != 101 ||
		p.PACStatus != "valid" || !hasCheck(report, "privacy.pac_manifest", StatusPass) {
		t.Fatalf("unexpected uni-app report: %+v", report)
	}
	for _, id := range []string{"project.modules", "privacy.permissions", "security.signing_material",
		"privacy.special_api_manifest", "interaction.chained_bind_sheet", "testing.device_source"} {
		if !hasCheck(report, id, StatusSkip) {
			t.Errorf("expected %s to be skipped, got %q", id, checkStatus(report, id))
		}
	}

	writeTestFile(t, root, "harmony-configs/AppScope/pac.json5", `{}`)
	report = Run(Options{Root: root, RequireEvidence: true})
	if report.Project.PACStatus != "invalid" || !hasCheck(report, "privacy.pac_manifest", StatusFail) ||
		!hasCheck(report, "evidence.device_acceptance", StatusFail) {
		t.Fatalf("invalid PAC or missing evidence was ignored: %+v", report.Checks)
	}
}

func TestUniAppChecksAvailableNativeInputs(t *testing.T) {
	root := uniAppProject(t)
	writeTestFile(t, root, "src/manifest.json", `{versionName:'1.0',versionCode:100,'app-plus':{distribute:{harmony:{bundleName:'com.example.notes'}}}}`)
	writeTestFile(t, root, "harmony-configs/entry/src/main/module.json5",
		`{module:{name:'entry',requestPermissions:[{name:'ohos.permission.CAMERA'}]}}`)
	writeTestFile(t, root, "harmony-configs/entry/src/main/ets/Store.ets",
		`import { systemDateTime } from '@kit.BasicServicesKit'; systemDateTime.getUptime();`)
	writeTestFile(t, root, "harmony-configs/entry/src/ohosTest/ets/Ability.test.ets", `export default function test() {}`)
	report := Run(Options{Root: root})
	if report.Project.VersionCode != 100 || report.Project.Modules != 1 ||
		!hasCheck(report, "privacy.sensitive_permissions", StatusWarn) ||
		!hasCheck(report, "privacy.special_api_manifest", StatusFail) ||
		!hasCheck(report, "testing.device_source", StatusPass) {
		t.Fatalf("available uni-app inputs were ignored: %+v", report)
	}
}

func TestUniAppDoesNotHideBrokenProjects(t *testing.T) {
	for _, tc := range []struct{ path, content, check string }{
		{"src/manifest.json", `{appid:'__UNI__DEMO'}`, "project.identity"},
		{"src/manifest.json", `{`, "project.detected"},
		{"harmony-configs/AppScope/app.json5", `{`, "project.detected"},
		{"harmony-configs/AppScope/app.json5", `{app:{bundleName:'com.example.native',versionName:'1.0',versionCode:1}}`, "project.modules"},
		{"harmony-configs/entry/src/main/module.json5", `{}`, "project.detected"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			root := uniAppProject(t)
			writeTestFile(t, root, tc.path, tc.content)
			if report := Run(Options{Root: root}); !hasCheck(report, tc.check, StatusFail) {
				t.Fatalf("missing %s failure: %+v", tc.check, report.Checks)
			}
		})
	}
}
