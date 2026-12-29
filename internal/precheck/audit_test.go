// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadinessSeverityAndCaps(t *testing.T) {
	for _, tc := range []struct {
		fail, warn, score int
		status            string
	}{
		{0, 0, 100, StatusPass}, {0, 1, 96, StatusWarn}, {0, 60, 80, StatusWarn},
		{1, 0, 75, StatusFail}, {1, 2, 67, StatusFail}, {5, 10, 0, StatusFail},
	} {
		var r Report
		for range 100 {
			r.AddCheck(Check{Status: StatusInfo, Title: "advice", Recommendation: "optional"})
		}
		for range tc.warn {
			r.AddCheck(Check{Status: StatusWarn, Title: "warning"})
		}
		for range tc.fail {
			r.AddCheck(Check{Status: StatusFail, Title: "block"})
		}
		r.Finalize()
		r.Finalize()
		if r.Score != tc.score || r.Status != tc.status || r.Summary.Info != 100 || r.Summary.Warn != tc.warn || r.Summary.Fail != tc.fail ||
			slices.Contains(r.Warnings, "advice") || len(r.NextSteps) > 0 {
			t.Fatalf("%+v: %+v, score %d", tc, r.Summary, r.Score)
		}
	}
}

func TestPACExplicitFormatErrorsAndAdvice(t *testing.T) {
	root := writeMinimalProject(t)
	for _, bad := range []string{"{", "null", "[]", "{}", "{specialAPIs: {}}", "{dataProcess:[],specialAPIs:[]}", "{specialAPIs:[{apiType:'File timestamp APIs'}]}",
		"{specialAPIs:[{apiType:'File timestamp APIs', reasons:['Access preferences data in-app']}]}"} {
		writeTestFile(t, root, "AppScope/pac.json5", bad)
		report := Run(Options{Root: root})
		if report.Status != StatusFail || !hasCheck(report, "privacy.pac_manifest", StatusFail) {
			t.Errorf("invalid manifest accepted: %s", bad)
		}
	}
	writeTestFile(t, root, "AppScope/pac.json5", `{specialAPIs:[{apiType:"User preferences APIs",reasons:["Access preferences data in-app","Access preferences data in-app"]}]}`)
	if r := Run(Options{Root: root}); r.Status != StatusPass || !hasCheck(r, "privacy.pac_duplicates", StatusInfo) {
		t.Errorf("duplicate advice: %+v", r.Summary)
	}
}

func TestChainedBindSheetTokenBoundaries(t *testing.T) {
	for _, src := range []string{
		"// .bindSheet(a).bindSheet(b)", "/* .bindSheet(a).bindSheet(b) */",
		"'x.bindSheet(a).bindSheet(b)'", "`x.bindSheet(a).bindSheet(b)`",
		"const desc = /x.bindSheet(a).bindSheet(b)/g",
		"Column().bindSheet(a); Row().bindSheet(b)",
		"manager.bindSheet(a).bindSheet(b)",
		"this.sheets.bindSheet(a).bindSheet(b)",
		"Column().bindSheet(a)\nRow().bindSheet(b)",
		"Column().bindSheet(a, () => Row().bindSheet(b))",
		"Column().bindSheet(a).bindSheet", "Column().bindSheet(a).bindSheet(",
		"Column().bindSheet(a).other; Row().bindSheet(b)",
	} {
		if got := findChainedBindSheets(src); len(got) != 0 {
			t.Errorf("false positive for %q: %v", src, got)
		}
	}
	src := "Column() {}\n  .bindSheet /* open */ (a, () => value(')'))\n   .height(20) // note\n .bindSheet(b).bindSheet(c)"
	if got := findChainedBindSheets(src); !slices.Equal(got, []int{2}) {
		t.Fatalf("chain locations: %v", got)
	}
}

const sdkAndChain = `import { preferences as p } from '@kit.ArkData'; p.getPreferences(ctx); Column().bindSheet(a).bindSheet(b)`

func TestSourceBoundariesAndDeclaredDependencies(t *testing.T) {
	root := writeMinimalProject(t)
	for _, base := range []string{"entry/.test/default/cache", "entry/build", "tmp", "temp", "out", ".cache", ".hvigor", "dist", "oh_modules/unused", "node_modules/pkg", "entry/src/ohosTest"} {
		writeTestFile(t, root, base+"/old/src/main/module.json5", "{")
		writeTestFile(t, root, base+"/old/src/main/ets/old.ets", sdkAndChain)
	}
	for _, suffix := range []string{".d.ts", ".test.ets", ".spec.js"} {
		writeTestFile(t, root, "entry/src/main/ets/unused"+suffix, sdkAndChain)
	}
	writeTestFile(t, root, "oh-package.json5", `{devDependencies:{unused:"1"}}`)
	assertClean := func() {
		t.Helper()
		r := Run(Options{Root: root})
		if r.Summary.Fail != 0 || r.Project.Modules != 1 || checkStatus(r, "privacy.special_api_manifest") != "" || !hasCheck(r, "interaction.chained_bind_sheet", StatusPass) {
			t.Fatalf("unexpected built/test/dependency finding: %+v", r.Checks)
		}
	}
	assertClean()
	writeTestFile(t, root, "build-profile.json5", `{modules:[{name:"entry",srcPath:"./entry"}]}`)
	writeTestFile(t, root, "unrelated/src/main/module.json5", "{")
	writeTestFile(t, root, "unrelated/src/main/index.ets", sdkAndChain)
	assertClean()
	writeTestFile(t, root, "entry/oh-package.json5", `{dependencies:{"@team/library":"1.0.0"}}`)
	writeTestFile(t, root, "oh_modules/@team/library/src/main/ets/Service.ets", sdkAndChain)
	writeTestFile(t, root, "oh_modules/@team/library/.test/cache/src/main/test.ets", sdkAndChain)
	usage := findSpecialAPIUsage(root)
	got := usage.list(specialAPIReview)
	if len(got) != 1 || !strings.Contains(got[0].Pattern, "dependency") || !strings.HasSuffix(got[0].File, "Service.ets") || len(usage.list(specialAPIHigh)) != 0 {
		t.Fatalf("dependency evidence: %v", usage)
	}
	writeTestFile(t, root, "entry/src/main/ets/cache/Store.ets", sdkAndChain)
	if r := Run(Options{Root: root}); !hasCheck(r, "interaction.chained_bind_sheet", StatusWarn) || !hasCheck(r, "privacy.special_api_manifest", StatusWarn) || r.Summary.Fail != 0 {
		t.Errorf("real source missed: %+v", r.Checks)
	}
}

func TestLinkedDependenciesStayInProject(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "build-profile.json5", `{modules:[{srcPath:"entry"}]}`)
	writeTestFile(t, root, "entry/oh-package.json5", `{dependencies:{linked:"file:../shared",outside:"1"}}`)
	writeTestFile(t, root, "shared/src/main/ets/Service.ets", sdkAndChain)
	outside := t.TempDir()
	writeTestFile(t, outside, "src/main/ets/External.ets", sdkAndChain)
	modules := filepath.Join(root, "entry", "oh_modules")
	if err := os.MkdirAll(modules, 0755); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"linked": filepath.Join(root, "shared"), "outside": outside} {
		if err := os.Symlink(path, filepath.Join(modules, name)); err != nil {
			t.Skip("symlinks not available")
		}
	}
	u := findSpecialAPIUsage(root)
	if got := u.list(specialAPIReview); len(got) != 1 || got[0].File != "shared/src/main/ets/Service.ets" || len(u.unreadable) != 1 {
		t.Fatalf("links: %+v", u)
	}
	if r := Run(Options{Root: root}); !hasCheck(r, "privacy.source_coverage", StatusWarn) {
		t.Fatal("missing coverage warning")
	}
}

func TestFrameworkAndVersionBoundaries(t *testing.T) {
	for _, tc := range []struct{ framework, marker, value, subdir, override string }{
		{"flutter", "pubspec.yaml", "name: demo", "ohos", ""},
		{"react-native", "package.json", `{"dependencies":{"react-native":"1"}}`, "harmony/app", ""},
		{"custom", "", "", "modules/client", "modules/client"},
	} {
		root := t.TempDir()
		if tc.marker != "" {
			writeTestFile(t, root, tc.marker, tc.value)
		}
		writeMinimalProjectAt(t, filepath.Join(root, tc.subdir))
		writeTestFile(t, root, "other/src/main/module.json5", "{")
		r := Run(Options{Root: root, HarmonyDir: tc.override})
		if r.Project.Framework != tc.framework || r.Project.Modules != 1 || r.Summary.Fail != 0 {
			t.Errorf("%s: %+v", tc.framework, r.Summary)
		}
	}
	root := t.TempDir()
	writeTestFile(t, root, "manifest.json", `{appid:"__UNI__DEMO",versionCode:"1",versionName:"1.0","app-harmony":{distribute:{bundleName:"com.example.demo"}}}`)
	if r := Run(Options{Root: root}); r.Summary.Fail != 0 || !hasCheck(r, "project.modules", StatusSkip) || !hasCheck(r, "privacy.special_api_manifest", StatusSkip) {
		t.Fatalf("uni-app before generation: %+v", r.Checks)
	}
	root = writeMinimalProject(t)
	for _, tc := range []struct{ value, status string }{{"0", StatusPass}, {"2147483647", StatusPass}, {"-1", StatusFail}, {"2147483648", StatusFail}, {"null", StatusFail}} {
		writeTestFile(t, root, "AppScope/app.json5", fmt.Sprintf(`{app:{bundleName:"com.example.demo",versionName:"1.0",versionCode:%s}}`, tc.value))
		if r := Run(Options{Root: root}); !hasCheck(r, "project.identity", tc.status) {
			t.Errorf("versionCode %s: %+v", tc.value, r.Checks)
		}
	}
	root = writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/module.json5", `{module:{name:"entry",requestPermissions:[{}]}}`)
	if r := Run(Options{Root: root}); r.Status != StatusFail {
		t.Fatal("missing permission name was ignored")
	}
}

func TestEvidenceCannotHideFailuresAndAdviceNeverBlocks(t *testing.T) {
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	root := writeMinimalProject(t)
	const one = `{"id":"open","status":"pass","expected":"ok","actual":"ok"}`
	const fail = `{"id":"open","status":"fail"}`
	for _, tc := range []struct {
		items   string
		require bool
		status  string
	}{
		{one, true, StatusPass}, {one + "," + one, true, StatusFail}, {one + "," + one, false, StatusWarn},
		{fail + "," + one, false, StatusFail}, {one + "," + fail, true, StatusFail},
		{`{"id":"","status":"pass"}`, true, StatusFail}, {`{"id":"open","status":"skip"}`, false, StatusWarn},
		{"", false, StatusWarn}, {"", true, StatusFail},
	} {
		writeTestFile(t, root, "e.json", `{"schema":1,"testedAt":"2026-12-22T08:00:00Z","device":{"model":"phone","os":"test","api":"26"},"scenarios":[`+tc.items+`]}`)
		r := Run(Options{Root: root, EvidencePath: "e.json", Now: now, RequireEvidence: tc.require})
		if !hasCheck(r, "evidence.scenarios", tc.status) || !hasCheck(r, "product.differentiation", StatusInfo) || tc.status == StatusPass && r.Summary.Fail != 0 {
			t.Errorf("%+v: %+v", tc, r.Checks)
		}
	}
	r := Run(Options{Root: root, EvidencePath: "e.json", Now: now, RequiredScenarios: []string{"open"}})
	if !hasCheck(r, "evidence.required_scenarios", StatusFail) {
		t.Fatal("required scenario missing")
	}
}

func TestSigningMalformedWorkingCopyCannotMaskStagedValue(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "build-profile.json5", syntheticProfile)
	initGitAndTrack(t, root, "build-profile.json5")
	writeTestFile(t, root, "build-profile.json5", "{")
	assertSecurityResult(t, root, "security.signing_material", StatusFail, "index")
	for range 64 {
		if inspectCredentials([]byte(`{app:{signingConfigs:[{material:{keyPassword:"`+signingCanary+`"}}]},storePassword:{}}`), false) != credentialFound {
			t.Fatal("an unrelated unsupported field masked a confirmed credential")
		}
	}
}
