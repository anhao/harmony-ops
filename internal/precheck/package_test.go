// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestPackageOnlyChecksSelectedArtifact(t *testing.T) {
	root := t.TempDir()
	harmonyRoot := filepath.Join(root, "ohos")
	const old = "ohos/build/outputs/other/old-signed.app"
	const current = "ohos/build/default/outputs/new-unsigned.app"
	const outside = "ci/release.app"
	run := func(target, want string) []string {
		t.Helper()
		var report Report
		appendPackageChecks(&report, harmonyRoot, root, target)
		if !hasCheck(report, "package.app_outer_signature", want) {
			t.Fatalf("%q: expected %s, got %+v", target, want, report.Checks)
		}
		if target == "" && report.Package != nil {
			t.Fatal("implicit candidate supplied version metadata")
		}
		return report.Checks[0].Evidence
	}
	for _, rel := range []string{
		"ohos/.test/build/history.app", "ohos/entry/build/module.app",
		"ohos/build/intermediates/temp.app", "ohos/build/.cache/old.app", "ohos/build/tmp/old.app", outside,
	} {
		writeAppArchive(t, root, rel, []byte("hap"), "<hap sign block>", "")
	}
	run("", StatusSkip)
	writeAppArchive(t, root, old, []byte("hap"), "HAP Sig Block 42", "")
	run("", StatusWarn)
	writeAppArchive(t, root, current, []byte("hap"), "", "")
	if got := run("", StatusWarn); !slices.Equal(got, []string{current, old}) {
		t.Fatalf("unexpected candidates: %v", got)
	}
	if got := run(current, StatusFail); !slices.Equal(got, []string{current}) {
		t.Fatalf("only the selected artifact should supply evidence: %v", got)
	}
	run(filepath.Join(root, outside), StatusPass)
	run("missing.app", StatusFail)
	run("wrong.hap", StatusFail)
	if evidence := run("https://example.invalid/remote.app", StatusFail); len(evidence) > 0 {
		t.Fatal("non-local input was echoed")
	}
	if err := os.Mkdir(filepath.Join(root, "directory.app"), 0755); err != nil {
		t.Fatal(err)
	}
	run("directory.app", StatusFail)
	for i := range maxPackageCandidates + 1 {
		writeTestFile(t, root, "ohos/build/outputs/"+strconv.Itoa(i)+".app", "broken")
	}
	if got := run("", StatusWarn); len(got) != maxPackageCandidates {
		t.Fatalf("expected bounded candidate list, got %v", got)
	}
	run("ohos/build/outputs/0.app", StatusFail)
}

func TestPackageRejectsCorruptionAndMisplacedMarkers(t *testing.T) {
	root := t.TempDir()
	const marker = "<hap sign block>"
	unsigned := validZIPBytes(t, "entry.hap", []byte("hap-payload"), "")
	badCRC := addOuterSignature(t, unsigned, marker)
	badCRC[bytes.Index(badCRC, []byte("hap-payload"))] ^= 1
	badDirectory := addOuterSignature(t, unsigned, marker)
	badDirectory[bytes.LastIndex(badDirectory, []byte("PK\x01\x02"))] ^= 1
	for name, archive := range map[string][]byte{
		"truncated":      unsigned[:12],
		"missing-hap":    addOuterSignature(t, validZIPBytes(t, "readme.txt", []byte("text"), ""), marker),
		"bad-crc":        badCRC,
		"bad-directory":  badDirectory,
		"comment":        validZIPBytes(t, "entry.hap", []byte("hap"), marker),
		"inner-content":  validZIPBytes(t, "entry.hap", []byte(marker), ""),
		"wrong-position": addOuterSignature(t, unsigned, marker+"extra"),
	} {
		t.Run(name, func(t *testing.T) {
			writeTestBytes(t, root, "target.app", archive)
			var report Report
			appendPackageChecks(&report, root, root, "target.app")
			if !hasCheck(report, "package.app_outer_signature", StatusFail) || report.Package != nil {
				t.Fatalf("invalid artifact passed: %+v", report)
			}
		})
	}
	oversize := &zip.File{FileHeader: zip.FileHeader{UncompressedSize64: maxPackageCRCBytes + 1}}
	if err := checkPackageCRCs([]*zip.File{oversize}); !errors.Is(err, errPackageCRCBudget) {
		t.Fatalf("expected a bounded check, got %v", err)
	}
	unknownCompression := addOuterSignature(t, unsigned, marker)
	binary.LittleEndian.PutUint16(unknownCompression[8:], 99)
	cd := bytes.LastIndex(unknownCompression, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint16(unknownCompression[cd+10:], 99)
	writeTestBytes(t, root, "unreadable.app", unknownCompression)
	var report Report
	appendPackageChecks(&report, root, root, "unreadable.app")
	if !hasCheck(report, "package.app_outer_signature", StatusWarn) {
		t.Fatalf("unknown compression is inconclusive: %+v", report)
	}
}

func TestPackageIdentityPreservesVersionCodeAndWarnsOnProductDifferences(t *testing.T) {
	const code = "9007199254740993"
	root := t.TempDir()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for name, body := range map[string]string{
		"pack.info": `{"summary":{"app":{"bundleName":"com.example.test","version":{"name":"1.0","code":` + code + `}}}}`,
		"entry.hap": "hap",
	} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestBytes(t, root, "target.app", addOuterSignature(t, data.Bytes(), "<hap sign block>"))
	var unspecified Report
	appendPackageChecks(&unspecified, root, root, "")
	if unspecified.Package != nil || !hasCheck(unspecified, "package.app_outer_signature", StatusWarn) {
		t.Fatalf("unspecified target supplied metadata: %+v", unspecified)
	}
	for _, tc := range []struct {
		bundle  string
		version int64
		status  string
	}{
		{"com.example.test", 9007199254740993, StatusPass},
		{"com.example.test", 0, StatusWarn},
		{"com.example.test", 7, StatusWarn},
		{"com.example.other", 9007199254740993, StatusWarn},
	} {
		report := Report{Project: ProjectSummary{BundleName: tc.bundle, VersionCode: tc.version, hasVersionCode: true, VersionName: "1.0"}}
		appendPackageChecks(&report, root, root, "target.app")
		if report.Package == nil || report.Package.VersionCode != code || !hasCheck(report, "package.identity", tc.status) {
			t.Fatalf("unexpected package metadata: %+v, %+v", report.Package, report.Checks)
		}
	}
}

func TestPackageOuterMarkerZIP64(t *testing.T) {
	// Exercise ZIP64 directory addressing without allocating a multi-GiB app.
	data := addOuterSignature(t, validZIPBytes(t, "entry.hap", []byte("hap"), ""), "<hap sign block>")
	end := len(data) - zipEOCDMinSize
	eocd := data[end:]
	record := make([]byte, zip64EOCDSize+zip64LocatorSize)
	copy(record, zip64EOCDSignature)
	order := binary.LittleEndian
	order.PutUint64(record[4:], zip64EOCDSize-12)
	order.PutUint64(record[24:], 1)
	order.PutUint64(record[32:], 1)
	order.PutUint64(record[40:], uint64(order.Uint32(eocd[12:])))
	order.PutUint64(record[48:], uint64(order.Uint32(eocd[16:])))
	locator := record[zip64EOCDSize:]
	copy(locator, zip64EOCDLocationSignature)
	order.PutUint64(locator[8:], uint64(end))
	order.PutUint32(locator[16:], 1)
	order.PutUint32(eocd[16:], zipCentralDirMarker)
	root := t.TempDir()
	writeTestBytes(t, root, "target.app", append(data[:end:end], append(record, eocd...)...))
	if signed, err := inspectAppOuterSignature(filepath.Join(root, "target.app")); err != nil || !signed {
		t.Fatalf("ZIP64 inspection failed: signed=%v, error=%v", signed, err)
	}
}
