// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"strings"
	"testing"
)

func scanSpecialSource(t *testing.T, src string) specialAPIUsage {
	t.Helper()
	root := writeMinimalProject(t)
	writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", src)
	return findSpecialAPIUsage(root)
}

func TestSpecialAPIModuleAndMemberProvenance(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"business object", `const preferences = store; preferences.getPreferences(ctx)`},
		{"foreign import", `import {preferences} from './store'; preferences.getPreferences(ctx)`},
		{"type-only", `import {type preferences} from '@kit.ArkData'; preferences.getPreferences(ctx)`},
		{"different kit", `import {preferences} from '@kit.InputKit'; preferences.getPreferences(ctx)`},
		{"same member", `import {preferences} from '@kit.ArkData'; this.preferences.getPreferences(ctx)`},
		{"not called", `import {preferences} from '@kit.ArkData'; const f = preferences.getPreferences`},
		{"unrelated timestamp", `import { fileIo as fs } from '@kit.CoreFileKit'; fs.open(path); log(record.mtime, this.ctime)`},
		{"unrelated stat", `import fs from '@ohos.file.fs'; selected.fs.stat(path); const x = file.stat(path).mtime`},
		{"shadowed variable", `import { preferences as p } from '@kit.ArkData'; function f() { const p = local; p.getPreferences(ctx) }`},
		{"shadowed parameter", `import fs from '@ohos.file.fs'; async function f(fs: Local): Promise<void> { fs.stat(path) }`},
		{"shadowed arrow", `import fs from '@ohos.file.fs'; items.map(fs => fs.stat(path)); const f = (fs: Local) => { fs.stat(path) }`},
		{"reassigned", `import {preferences} from '@kit.ArkData'; let p=preferences; p=local; p.getPreferences(ctx)`},
		{"local stat type", `import fs from './virtual'; function f(record:fs.Stat) { return record.mtime }`},
		{"literals", `import fs from '@ohos.file.fs'
			// fs.stat(path)
			/* fs.stat(path) */
			const quoted = 'fs.stat(path)'; const code = "fs.stat(path)"
			const tpl = ` + "\x60fs.stat(path)\x60" + `
			const example = /fs.stat(path)/g`},
		{"malformed", `import fs from '@ohos.file.fs'; fs.stat(`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := scanSpecialSource(t, tc.source); len(got.matches) != 0 {
				t.Fatalf("unexpected special API matches: %v", got.matches)
			}
		})
	}
}

func TestSpecialAPIKitAndLegacyAliases(t *testing.T) {
	for _, tc := range []struct{ source, pattern string }{
		{"\ufeffimport p from '@ohos.data.preferences'; p.getPreferences(ctx)", "preferences.getPreferences"},
		{`import {preferences as local} from '@kit.ArkData'; local.getPreferences(ctx)`, "preferences.getPreferences"},
		{`import * as data from '@kit.ArkData'; data.sendablePreferences.getPreferences(ctx)`, "sendablePreferences.getPreferences"},
		{`import p from '@ohos.data.preferences'; p?.getPreferences?.(ctx)`, "preferences.getPreferences"},
		{`import {getPreferences as read} from '@ohos.data.preferences'; read(ctx)`, "preferences.getPreferences"},
		{`const {preferences: prefs} = require('@kit.ArkData'); prefs["getPreferences"](ctx)`, "preferences.getPreferences"},
		{`import * as core from '@kit.CoreFileKit'; const disk = core.statfs; disk.getFreeSize(path)`, "statvfs.getFreeSize"},
		{`import { systemDateTime as clock } from '@kit.BasicServicesKit'; clock.getUptime(0)`, "systemDateTime.getUptime"},
		{`import input from '@ohos.multimodalInput.inputDevice'; input.getKeyboardType(id)`, "inputDevice.getKeyboardType"},
		{`import {cloudStorage as storage} from '@kit.CloudFoundationKit'; storage.bucket(id).getMetadata(path)`, "cloudStorage.bucket().getMetadata"},
		{`import file from '@system.file'; file.get(opts)`, "file.get"},
		{`import fs from '@ohos.file.fs'; fs.getxattrSync(path,key)`, "fs.getxattrSync"},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			usage := scanSpecialSource(t, tc.source)
			got := usage.list(specialAPIHigh)
			if len(got) != 1 || got[0].Pattern != tc.pattern || len(usage.matches) != 1 {
				t.Fatalf("unexpected matches: %v", usage.matches)
			}
		})
	}

	usage := scanSpecialSource(t, `import { preferences } from '@kit.ArkData'
		function f(preferences: Local) { preferences.getPreferences(ctx) }
		preferences.getPreferences(ctx)`)
	if got := usage.list(specialAPIHigh); len(got) != 1 || got[0].Line != 3 {
		t.Fatalf("expected the outer call only; got %v", got)
	}
}

func TestSpecialAPIFileMetadataContext(t *testing.T) {
	for _, tc := range []struct {
		source, evidence string
		confidence       specialAPIConfidence
	}{
		{`const s = await files.stat(path); return s.size`, "size observed", specialAPIReview},
		{`const {size} = await files.stat(path)`, "size observed", specialAPIReview},
		{`const s = (await files.stat(path)).size`, "size observed", specialAPIReview},
		{`const s = await files.stat(path); log(record.mtime)`, "timestamp access unconfirmed", specialAPIReview},
		{`const stamp = convert(await files.stat(path)).mtime`, "timestamp access unconfirmed", specialAPIReview},
		{`files.stat(path, cb)`, "timestamp access unconfirmed", specialAPIReview},
		{`function readDate(s:files.Stat) { return s.mtime }`, "typed member", specialAPIReview},
		{`let s = await files.stat(path); s = business; log(s.mtime)`, "timestamp access unconfirmed", specialAPIReview},
		{`const s = files.statSync(path); log(s.mtime)`, "related SDK variant", specialAPIReview},
		{`const s: files.Stat = await files.stat(path); log(s.size, s.mtime)`, "→ mtime", specialAPIHigh},
		{`const s = await files.lstat(path); const a = s; log(a.ctime)`, "→ ctime", specialAPIHigh},
		{`const {mtime: modified} = await files.stat(path)`, "→ mtime", specialAPIHigh},
		{`const stamp=(await files.stat(path))["mtime"]`, "→ mtime", specialAPIHigh},
	} {
		t.Run(tc.evidence, func(t *testing.T) {
			usage := scanSpecialSource(t, "import { fileIo as files } from '@kit.CoreFileKit'\n"+tc.source)
			got := usage.list(tc.confidence)
			if len(got) != 1 || len(usage.matches) != 1 || got[0].APIType != "File timestamp APIs" || !strings.Contains(got[0].Pattern, tc.evidence) || got[0].Line != 2 {
				t.Fatalf("unexpected metadata matches: %v", usage.matches)
			}
		})
	}
}

func TestSpecialAPIMissingPACNeedsReview(t *testing.T) {
	for _, src := range []string{
		`import fs from '@ohos.file.fs'; const size = (await fs.stat(path)).size`,
		`import {preferences as prefs} from '@kit.ArkData'; prefs.getPreferences(ctx)`,
		`import p from '@ohos.data.preferences'; p.getPreferencesSync(ctx)`,
	} {
		root := writeMinimalProject(t)
		writeTestFile(t, root, "entry/src/main/ets/pages/Index.ets", src)
		report := Run(Options{Root: root})
		if !hasCheck(report, "privacy.special_api_manifest", StatusWarn) || report.Summary.Fail != 0 {
			t.Fatalf("missing PAC must warn: %v", report.Checks)
		}
	}
}

func TestSpecialAPITemplateInterpolation(t *testing.T) {
	const header = "import { preferences as p } from '@kit.ArkData'\nimport fs from '@ohos.file.fs'\n"
	for _, tc := range []struct {
		name, source string
		line         int
	}{
		{"plain", "const text = `p.getPreferences(ctx) and fs.stat(path)`", 0},
		{"escaped delimiters", "const text = `\\` \\${p.getPreferences(ctx)} \\${fs.stat(path)}`", 0},
		{"quoted expression", "const text = `${'p.getPreferences(ctx)'} ${`p.getPreferences(ctx)`}`", 0},
		{"not joined", "const text = `${p}.getPreferences(ctx) ${p.getPreferences}(ctx)`", 0},
		{"shadowed", "const text = `${items.map(p => p.getPreferences(ctx))}`", 0},
		{"direct", "const text = `prefix ${p.getPreferences(ctx)} suffix`", 3},
		{"escaped backslash", "const text = `\\\\${p.getPreferences(ctx)}`", 3},
		{"multiline", "const text = `prefix\n${\n  p.getPreferences(ctx)\n} suffix`", 5},
		{"nested", "const text = `outer ${`inner\n${p.getPreferences(ctx)}`} fs.stat(path)`", 4},
		{"braces", "const text = `${format({key:'}', re: /[}]/})} \n${ /* } */ p.getPreferences(ctx) }`", 4},
		{"scope restored", "const text = `${(() => {const p = local; return p.getPreferences(ctx)})()}`\np.getPreferences(ctx)", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage := scanSpecialSource(t, header+tc.source)
			if tc.line == 0 {
				if len(usage.matches) != 0 {
					t.Fatalf("unexpected match in template: %v", usage.matches)
				}
				return
			}
			got := usage.list(specialAPIHigh)
			if len(usage.matches) != 1 || len(got) != 1 || got[0].Pattern != "preferences.getPreferences" || got[0].Line != tc.line {
				t.Fatalf("expected SDK call on line %d, got %v", tc.line, usage.matches)
			}
		})
	}
	usage := scanSpecialSource(t, header+"const text = `size = ${(await fs.stat(path)).size}`")
	if got := usage.list(specialAPIReview); len(got) != 1 || !strings.Contains(got[0].Pattern, "size observed") {
		t.Fatalf("missing metadata context in interpolation: %v", usage.matches)
	}
}
