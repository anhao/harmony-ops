// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"harmony-ops/internal/config"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	writeTestBytes(t, root, rel, []byte(content))
}

func writeTestBytes(t *testing.T, root, rel string, content []byte) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
}

func writeMinimalProjectAt(t *testing.T, root string) {
	t.Helper()
	writeTestFile(t, root, "AppScope/app.json5", `{"app":{"bundleName":"com.example.precheck","versionCode":100001,"versionName":"1.0.1"}}`)
	writeTestFile(t, root, "build-profile.json5", `{"app":{"signingConfigs":[],"products":[{"name":"default","bundleName":"com.example.precheck"}]}}`)
	writeTestFile(t, root, "entry/src/main/module.json5", `{"module":{"name":"entry","type":"entry","deviceTypes":["phone"],"requestPermissions":[]}}`)
	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", `@Entry @Component struct Index { @State show: boolean = false; build() { Column() {}.bindSheet($$this.show, this.buildSheet(), {}) } @Builder buildSheet() { Text('ok') } }`)
	writeTestFile(t, root, "entry/src/ohosTest/ets/test/Ability.test.ets", `export default function testsuite() {}`)
	writeTestFile(t, root, ".gitignore", "/.harmony-ops\n")
}

func writeMinimalProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeMinimalProjectAt(t, root)
	return root
}

func writeEvidence(t *testing.T, root string, oneMoreScenario bool) string {
	t.Helper()
	content := `{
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
}
`
	if oneMoreScenario {
		content = `{
  "schema": 1,
  "testedAt": "2026-12-22T08:00:00Z",
  "device": {"model": "test-device", "os": "HarmonyOS 7.0.0", "api": "26"},
  "positioning": {
    "oneLine": "Offline field inspection companion",
    "uniqueCapabilities": ["home widget quick capture", "offline conflict recovery"]
  },
  "scenarios": [
    {"id": "login-flow", "status": "pass", "expected": "home appears", "actual": "home appeared"},
    {"id": "core-create-flow", "status": "pass", "expected": "form opens", "actual": "form opened"}
  ]
}
`
	}
	path := filepath.Join(root, "docs", "review-evidence.json")
	writeTestFile(t, root, "docs/review-evidence.json", content)
	return path
}

func initGitAndTrack(t *testing.T, root string, paths ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	addArgs := []string{"add", "--"}
	for _, path := range paths {
		addArgs = append(addArgs, filepath.ToSlash(path))
	}
	run(addArgs...)
}

func validZIPBytes(t *testing.T, name string, content []byte, comment string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: name, Method: zip.Store}
	entry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(content); err != nil {
		t.Fatal(err)
	}
	if comment != "" {
		if err := writer.SetComment(comment); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func addOuterSignature(t *testing.T, archive []byte, magic string) []byte {
	t.Helper()
	eocd := bytes.LastIndex(archive, []byte("PK\x05\x06"))
	if eocd < 0 || eocd+22 > len(archive) {
		t.Fatal("test ZIP has no end-of-central-directory record")
	}
	centralDirectory := int(binary.LittleEndian.Uint32(archive[eocd+16 : eocd+20]))
	block := append([]byte(magic), 3, 0, 0, 0)
	signed := make([]byte, 0, len(archive)+len(block))
	signed = append(signed, archive[:centralDirectory]...)
	signed = append(signed, block...)
	signed = append(signed, archive[centralDirectory:]...)
	newEOCD := bytes.LastIndex(signed, []byte("PK\x05\x06"))
	binary.LittleEndian.PutUint32(signed[newEOCD+16:newEOCD+20], uint32(centralDirectory+len(block)))
	return signed
}

func writeAppArchive(t *testing.T, root, rel string, inner []byte, outerMagic, comment string) {
	t.Helper()
	archive := validZIPBytes(t, "entry-default.hap", inner, comment)
	if outerMagic != "" {
		archive = addOuterSignature(t, archive, outerMagic)
	}
	writeTestBytes(t, root, rel, archive)
}

func hasCheck(report Report, id, status string) bool {
	for _, check := range report.Checks {
		if check.ID == id && check.Status == status {
			return true
		}
	}
	return false
}

func checkStatus(report Report, id string) string {
	for _, check := range report.Checks {
		if check.ID == id {
			return check.Status
		}
	}
	return ""
}

func TestRunPassesCleanProjectWithEvidence(t *testing.T) {
	root := writeMinimalProject(t)
	evidence := writeEvidence(t, root, true)
	now, _ := time.Parse(time.RFC3339, "2026-12-23T08:00:00Z")

	report := Run(Options{
		Root:              root,
		EvidencePath:      evidence,
		RequireEvidence:   true,
		RequiredScenarios: []string{"login-flow", "core-create-flow"},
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
	writeTestFile(t, root, "build-profile.json5", `{"app":{"signingConfigs":[{"name":"release","keyPassword":"local-test-password"}],"products":[]}}`)
	writeTestFile(t, root, "README.md", "# Demo\n\n100% offline, no network permissions.\n")
	initGitAndTrack(t, root, "build-profile.json5")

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

func TestPACSpecialAPIsWithUTF8BOM(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/ets/services/Store.ets", `import { preferences } from '@kit.ArkData'; preferences.getPreferences({}, 'x')`)
	const manifest = `{specialAPIs: [{apiType: "User preferences APIs", reasons: ["Access preferences data in-app"]}]}`
	for _, prefix := range []string{"", "\ufeff"} {
		writeTestFile(t, root, "AppScope/pac.json5", prefix+manifest)
		report := Run(Options{Root: root})
		if !hasCheck(report, "privacy.pac_manifest", StatusPass) || !hasCheck(report, "privacy.special_api_manifest", StatusPass) {
			t.Errorf("prefix %q: declared preferences API must be recognized: %+v", prefix, report.Checks)
		}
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
		RequiredScenarios: []string{"core-create-flow"},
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
  "scenarios": [{"id": "login-flow", "status": "pass"}]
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

func TestEvidenceIsSkippedUnlessExplicitlyRequested(t *testing.T) {
	root := writeMinimalProject(t)
	writeEvidence(t, root, true)

	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "evidence.device_acceptance", StatusSkip) {
		t.Fatalf("evidence must be skipped by default even when a local file exists: %+v", report.Checks)
	}
	if checkStatus(report, "evidence.scenarios") != "" {
		t.Fatalf("optional evidence scenarios must not be evaluated without an evidence flag: %+v", report.Checks)
	}
}

func TestRequireEvidenceWithoutFileFails(t *testing.T) {
	root := writeMinimalProject(t)
	report := Run(Options{
		Root:            root,
		RequireEvidence: true,
		Now:             time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC),
	})
	if !hasCheck(report, "evidence.device_acceptance", StatusFail) {
		t.Fatalf("required evidence without a file must fail: %+v", report.Checks)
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

func TestProjectConfigIgnoreInPrecheck(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := writeMinimalProject(t)
	writeTestFile(t, root, ".gitignore", "build/\n")
	store := config.Store{ProjectDir: filepath.Join(root, ".harmony-ops")}
	if _, _, err := store.SetProjectSetting("app-id", "100123456"); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		report := Run(Options{Root: root})
		if !hasCheck(report, "security.harmony_ops_ignore", want) {
			t.Fatalf("expected ignore status %s, got %s", want, checkStatus(report, "security.harmony_ops_ignore"))
		}
	}
	check(StatusPass) // No Git repository yet.
	initGitAndTrack(t, root, "AppScope/app.json5")
	check(StatusPass)
	writeTestFile(t, root, ".harmony-ops/local.json", "{}")
	writeTestFile(t, root, ".harmony-ops/.gitignore", "*\n!local.json\n")
	check(StatusFail)
	// Already tracked files remain exposed even after adding a directory rule.
	if err := exec.Command("git", "-C", root, "add", "--", ".harmony-ops/local.json").Run(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, ".gitignore", "/.harmony-ops/\n")
	check(StatusFail)
}

func TestAppPackageRequiresOuterSignature(t *testing.T) {
	root := writeMinimalProject(t)
	signedInnerHAP := addOuterSignature(
		t,
		validZIPBytes(t, "module.json", []byte("{}"), ""),
		"<hap sign block>",
	)
	writeAppArchive(t, root, "build/outputs/default/app-test-unsigned.app", signedInnerHAP, "", "")
	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "package.app_outer_signature", StatusFail) {
		t.Fatalf("a signed inner HAP stored in an unsigned .app must not satisfy outer-signature check: %+v", report.Checks)
	}

	writeAppArchive(t, root, "build/outputs/default/app-test-unsigned.app", []byte("{}"), "<hap sign block>", "")
	report = Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "package.app_outer_signature", StatusPass) {
		t.Fatalf("outer-signed V3 .app must pass: %+v", report.Checks)
	}

	writeAppArchive(t, root, "build/outputs/default/app-test-signed.app", []byte("{}"), "HAP Sig Block 42", "zip comment")
	writeAppArchive(t, root, "build/outputs/default/app-test-unsigned.app", []byte("{}"), "", "")
	report = Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "package.app_outer_signature", StatusPass) {
		t.Fatalf("unsigned intermediates must not block when a signed V2 .app with ZIP comment exists: %+v", report.Checks)
	}
}

func TestPackageScanUsesHarmonyRoot(t *testing.T) {
	root := t.TempDir()
	writeMinimalProjectAt(t, filepath.Join(root, "apps", "a"))
	writeAppArchive(t, root, "apps/b/build/default/signed.app", []byte("{}"), "<hap sign block>", "")

	report := Run(Options{
		Root:       root,
		HarmonyDir: "apps/a",
		Now:        time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC),
	})
	if !hasCheck(report, "package.app_outer_signature", StatusSkip) {
		t.Fatalf("precheck must not inspect another HarmonyOS project under the same monorepo: %+v", report.Checks)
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

func TestSpecialAPIScannerIgnoresCommentsStringsAndSubstrings(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", `
const systemtime = 1
const alarmtime = 2
const fromtime = 3
const utctime = 4
const synctime = 5
// ctime mtime fs.stat preferences.getPreferences
const note = "ctime .mtime fs.stat preferences.getPreferences"
`)
	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if checkStatus(report, "privacy.special_api_manifest") != "" {
		t.Fatalf("comments, string literals and unrelated identifiers must not trigger special API findings: %+v", report.Checks)
	}
	if !hasCheck(report, "privacy.pac_manifest", StatusWarn) {
		t.Fatalf("the ordinary no-PAC warning should remain: %+v", report.Checks)
	}
}

func TestFileTimestampWithoutImportWarnsAndWithImportFails(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", `const stamp = record.mtime`)
	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "privacy.special_api_manifest", StatusWarn) {
		t.Fatalf("an ambiguous member access without a file API import should warn, not block: %+v", report.Checks)
	}

	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", `
import fs from '@ohos.file.fs'
const stamp = record.mtime
console.log(fs)
`)
	report = Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "privacy.special_api_manifest", StatusFail) {
		t.Fatalf("member access with a file API import should be high-confidence: %+v", report.Checks)
	}
}

func TestLocalSigningConfigWarnsAndTrackedConfigFails(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "build-profile.json5", `{"app":{"signingConfigs":[{"name":"release","keyPassword":"local-test-password"}],"products":[]}}`)
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

	report := Run(Options{Root: root, Now: now})
	if !hasCheck(report, "security.signing_material", StatusWarn) {
		t.Fatalf("untracked local signing config should warn instead of blocking: %+v", report.Checks)
	}

	initGitAndTrack(t, root, "build-profile.json5")
	report = Run(Options{Root: root, Now: now})
	if !hasCheck(report, "security.signing_material", StatusFail) {
		t.Fatalf("tracked signing config must block: %+v", report.Checks)
	}
}

func TestTestSourceScanSkipsDependencies(t *testing.T) {
	root := writeMinimalProject(t)
	if err := os.RemoveAll(filepath.Join(root, "entry", "src", "ohosTest")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "oh_modules/sdk/src/ohosTest/ets/test/Fake.test.ets", `export default function testsuite() {}`)
	writeTestFile(t, root, "node_modules/pkg/src/ohosTest/test.js", `export default function testsuite() {}`)
	writeTestFile(t, root, "build/generated/src/ohosTest/test.ets", `export default function testsuite() {}`)
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

	report := Run(Options{Root: root, Now: now})
	if !hasCheck(report, "testing.device_source", StatusWarn) {
		t.Fatalf("dependency and build directories must not count as project ohosTest sources: %+v", report.Checks)
	}

	writeTestFile(t, root, "entry/src/ohosTest/ets/test/Ability.test.ets", `export default function testsuite() {}`)
	report = Run(Options{Root: root, Now: now})
	if !hasCheck(report, "testing.device_source", StatusPass) {
		t.Fatalf("the project's own ohosTest source should still be detected: %+v", report.Checks)
	}
}

func TestProjectClaimsOfflineUsesGenericPrivacyDocs(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/module.json5", `{"module":{"name":"entry","type":"entry","deviceTypes":["phone"],"requestPermissions":[{"name":"ohos.permission.INTERNET"}]}}`)
	writeTestFile(t, root, "README.md", "# Demo\n")
	writeTestFile(t, root, "docs/privacy-policy.md", "本应用完全离线运行。\n")

	report := Run(Options{Root: root, Now: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)})
	if !hasCheck(report, "privacy.offline_claim_conflict", StatusFail) {
		t.Fatalf("generic privacy-policy docs should participate in offline-claim conflicts: %+v", report.Checks)
	}
}

func TestFinalizeResetsDerivedFields(t *testing.T) {
	report := Report{
		Checks: []Check{{
			Status:         StatusWarn,
			Title:          "synthetic warning",
			Recommendation: "resolve warning",
		}},
	}
	report.Finalize()
	if len(report.Warnings) != 1 || len(report.NextSteps) != 1 {
		t.Fatalf("unexpected initial derived fields: %+v", report)
	}
	report.Checks[0].Status = StatusPass
	report.Finalize()
	if len(report.Warnings) != 0 || len(report.NextSteps) != 0 {
		t.Fatalf("Finalize must reset stale warnings and next steps: %+v", report)
	}
}
