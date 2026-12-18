// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package sideload

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectNonInstallersBeforeSDK(t *testing.T) {
	const app = `{"coreApp":true,"bundleName":"com.example.pc","versionCode":1,"versionName":"1.0","path":"Contents/demo"}`
	const valid = `{"distributionType":"developer_id","apps":[` + app + `]}`
	const hap = "Contents/demo/entry.hap"
	t.Setenv("DEVECO_SDK_HOME", "")
	for _, tc := range []struct {
		name, module, want string
		manifests          []string
	}{
		{"store", "entry.hap", "installer manifest", nil},
		{"wrong distribution", hap, "Developer ID", []string{strings.Replace(valid, "developer_id", "app_gallery", 1)}},
		{"different directory", "Contents/other/entry.hap", "missing core", []string{valid}},
		{"duplicate core", hap, "duplicate core", []string{strings.Replace(valid, app, app+","+app, 1)}},
		{"no version code", hap, "invalid", []string{strings.Replace(valid, `"versionCode":1,`, "", 1)}},
		{"duplicate manifest", hap, "duplicate", []string{valid, valid}},
		{"unsafe path", "Contents/../entry.hap", "unsafe", []string{valid}},
		{"oversized", hap, "oversized", []string{strings.Repeat(" ", 1<<20) + valid}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "installer.app")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			add := func(name, contents string) {
				t.Helper()
				w, err := z.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte(contents)); err != nil {
					t.Fatal(err)
				}
			}
			add(tc.module, "fixture")
			for _, m := range tc.manifests {
				add("manifest.json", m)
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := Verify(t.Context(), path, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestCopyRejectsChangedPackage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "demo.app")
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	pkg := Package{File: file, SHA256: "old digest"}
	dir := t.TempDir()
	if _, err := pkg.CopyTo(dir); err == nil {
		t.Fatal("copied changed package")
	}
	if _, err := os.Stat(filepath.Join(dir, "demo.app")); !os.IsNotExist(err) {
		t.Fatal("left an unverified package")
	}
}
