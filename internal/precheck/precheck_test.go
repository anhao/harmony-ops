// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func writeMinimalProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "AppScope/app.json5", `{"app":{"bundleName":"com.example.precheck","versionCode":100001,"versionName":"1.0.1"}}`)
	writeTestFile(t, root, "build-profile.json5", `{"app":{"signingConfigs":[],"products":[{"name":"default","bundleName":"com.example.precheck"}]}}`)
	writeTestFile(t, root, "entry/src/main/module.json5", `{"module":{"name":"entry","type":"entry","deviceTypes":["phone"],"requestPermissions":[]}}`)
	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", `@Entry @Component struct Index { @State show: boolean = false; build() { Column() {}.bindSheet($$this.show, this.buildSheet(), {}) } @Builder buildSheet() { Text('ok') } }`)
	writeTestFile(t, root, "entry/src/ohosTest/ets/test/Ability.test.ets", `export default function testsuite() {}`)
	writeTestFile(t, root, ".gitignore", "/.harmony-ops\n")
	return root
}

func writeEvidence(t *testing.T, root string, oneMoreScenario bool) string {
	t.Helper()
	content := `{
  "schema": 1,
  "testedAt": "2026-12-22T08:00:00Z",
  "device": {"model": "test-device", "os": "HarmonyOS 7.0.0", "api": "26"},
  "positioning": {
    "oneLine": "Offline subscription companion",
    "uniqueCapabilities": ["cost-per-use insight", "offline cancellation playbooks"]
  },
  "scenarios": [
    {"id": "add-subscription", "status": "pass", "expected": "sheet opens", "actual": "sheet opened"}
  ]
}
`
	if oneMoreScenario {
		content = `{
  "schema": 1,
  "testedAt": "2026-12-22T08:00:00Z",
  "device": {"model": "test-device", "os": "HarmonyOS 7.0.0", "api": "26"},
  "positioning": {
    "oneLine": "Offline subscription companion",
    "uniqueCapabilities": ["cost-per-use insight", "offline cancellation playbooks"]
  },
  "scenarios": [
    {"id": "add-subscription", "status": "pass", "expected": "sheet opens", "actual": "sheet opened"},
    {"id": "demo-add-subscription", "status": "pass", "expected": "sheet still opens", "actual": "sheet opened"}
  ]
}
`
	}
	path := filepath.Join(root, "docs", "review-evidence.json")
	writeTestFile(t, root, "docs/review-evidence.json", content)
	return path
}

func hasCheck(report Report, id, status string) bool {
	for _, check := range report.Checks {
		if check.ID == id && check.Status == status {
			return true
		}
	}
	return false
}

func TestRunPassesCleanProjectWithEvidence(t *testing.T) {
	root := writeMinimalProject(t)
	evidence := writeEvidence(t, root, true)
	now, _ := time.Parse(time.RFC3339, "2026-12-23T08:00:00Z")

	report := Run(Options{
		Root:              root,
		EvidencePath:      evidence,
		RequireEvidence:   true,
		RequiredScenarios: []string{"add-subscription", "demo-add-subscription"},
		Now:               now,
	})

	if report.Status == StatusFail || report.Summary.Fail != 0 {
		t.Fatalf("clean project should not fail: %+v", report)
	}
	if !hasCheck(report, "evidence.scenarios", StatusPass) ||
		!hasCheck(report, "evidence.required_scenarios", StatusPass) ||
		!hasCheck(report, "product.differentiation", StatusPass) ||
		!hasCheck(report, "interaction.chained_bind_sheet", StatusPass) {
		t.Fatalf("expected core checks to pass: %+v", report.Checks)
	}
}

func TestRunFindsChainedBindSheetPrivacyAndSigningRisks(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/module.json5", `{"module":{"name":"entry","type":"entry","deviceTypes":["phone"],"requestPermissions":[{"name":"ohos.permission.INTERNET"}]}}`)
	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", `
@Entry @Component struct Index {
  @State first: boolean = false
  @State second: boolean = false
  build() {
    Column() {}
      .bindSheet(this.first, this.buildFirst(), {})
      .bindSheet(this.second, this.buildSecond(), {})
  }
}`)
	writeTestFile(t, root, "entry/src/main/ets/services/Store.ets", `import { preferences } from '@kit.ArkData'; preferences.getPreferences({}, 'x')`)
	writeTestFile(t, root, "build-profile.json5", `{"app":{"signingConfigs":[{"name":"release","keyAlias":"secret"}],"products":[]}}`)
	writeTestFile(t, root, "README.md", "# Demo\n\n100% offline, no network permissions.\n")

	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	for _, id := range []string{
		"interaction.chained_bind_sheet",
		"privacy.special_api_manifest",
		"privacy.offline_claim_conflict",
		"security.signing_material",
	} {
		if !hasCheck(report, id, StatusFail) {
			t.Errorf("expected %s to fail; checks=%+v", id, report.Checks)
		}
	}
	if report.Status != StatusFail || report.Score >= 100 {
		t.Fatalf("expected blocked report: %+v", report)
	}
}

func TestPACManifestMissingUsedSpecialAPIFails(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "AppScope/pac.json5", `{
  "specialAPIs": [{
    "apiType": "File timestamp APIs",
    "reasons": ["Display to user on-device"]
  }]
}`)
	writeTestFile(t, root, "entry/src/main/ets/services/Store.ets", `import { preferences } from '@kit.ArkData'; preferences.getPreferences({}, 'x')`)

	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "privacy.pac_manifest", StatusPass) ||
		!hasCheck(report, "privacy.special_api_manifest", StatusFail) {
		t.Fatalf("expected valid PAC plus missing special API failure: %+v", report.Checks)
	}
}

func TestEvidenceRejectsMissingRequiredScenario(t *testing.T) {
	root := writeMinimalProject(t)
	writeEvidence(t, root, false)
	report := Run(Options{
		Root:              root,
		RequireEvidence:   true,
		RequiredScenarios: []string{"demo-add-subscription"},
		Now:               time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC),
	})
	if !hasCheck(report, "evidence.required_scenarios", StatusFail) {
		t.Fatalf("missing required scenario must block: %+v", report.Checks)
	}
}

func TestRequiredEvidenceRejectsStaleIncompleteAndUndetailedProof(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "docs/review-evidence.json", `{
  "schema": 1,
  "testedAt": "2026-01-01T08:00:00Z",
  "device": {"model": "", "os": "HarmonyOS 7.0.0", "api": "26"},
  "positioning": {"uniqueCapabilities": ["one", "two"]},
  "scenarios": [{"id": "add-subscription", "status": "pass"}]
}`)

	report := Run(Options{
		Root:            root,
		RequireEvidence: true,
		Now:             time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC),
	})
	for _, id := range []string{
		"evidence.device_acceptance",
		"evidence.scenario_details",
		"evidence.device_context",
	} {
		if !hasCheck(report, id, StatusFail) {
			t.Errorf("expected %s to fail under --require-evidence; checks=%+v", id, report.Checks)
		}
	}
}

func TestHarmonyOpsGitignorePatterns(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".gitignore", "/.harmony-ops/\n")
	if !gitignoreMentionsHarmonyOps(root) {
		t.Fatal("directory ignore pattern with trailing slash should be accepted")
	}
	writeTestFile(t, root, ".gitignore", "!.harmony-ops\n")
	if gitignoreMentionsHarmonyOps(root) {
		t.Fatal("negated ignore rule must not be accepted")
	}
}

func TestAppPackageRequiresOuterSignature(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "build/outputs/default/app-test-unsigned.app", "unsigned inner hap container")
	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "package.app_outer_signature", StatusFail) {
		t.Fatalf("unsigned .app must fail outer-signature check: %+v", report.Checks)
	}

	writeTestFile(t, root, "build/outputs/default/app-test-unsigned.app", "prefix <hap sign block> suffix")
	report = Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "package.app_outer_signature", StatusPass) {
		t.Fatalf("outer-signed .app must pass: %+v", report.Checks)
	}

	writeTestFile(t, root, "build/outputs/default/app-test-signed.app", "prefix <hap sign block> suffix")
	writeTestFile(t, root, "build/outputs/default/app-test-unsigned.app", "unsigned intermediate")
	report = Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "package.app_outer_signature", StatusPass) {
		t.Fatalf("unsigned intermediates must not block when a signed .app exists: %+v", report.Checks)
	}
}

func TestRunFailsOutsideProject(t *testing.T) {
	report := Run(Options{Root: t.TempDir()})
	if !hasCheck(report, "project.detected", StatusFail) || report.Status != StatusFail {
		t.Fatalf("missing project must block: %+v", report)
	}
}

func TestFindChainedBindSheets(t *testing.T) {
	src := `Column() {}
  .bindSheet($$this.first, this.firstSheet(), {
    height: SheetSize.LARGE
  })
  .bindSheet($$this.second, this.secondSheet(), {})`
	if got := findChainedBindSheets(src); len(got) != 1 || got[0] != 2 {
		t.Fatalf("expected one chain at line 2, got %v", got)
	}
}
