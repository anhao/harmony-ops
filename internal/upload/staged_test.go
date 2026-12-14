// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"harmony-ops/internal/connect"
)

func writeTestZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReadPackageMeta(t *testing.T) {
	dir := t.TempDir()

	appPath := filepath.Join(dir, "release.app")
	writeTestZip(t, appPath, map[string]string{
		"pack.info": `{"summary":{"app":{"bundleName":"com.example.demo","version":{"code":9007199254740993,"name":"2.3.4"}}}}`,
	})
	meta := ReadPackageMeta(appPath)
	if meta.BundleName != "com.example.demo" || meta.VersionName != "2.3.4" || meta.VersionCode != "9007199254740993" {
		t.Fatalf("unexpected pack.info meta: %+v", meta)
	}

	hapPath := filepath.Join(dir, "entry.hap")
	writeTestZip(t, hapPath, map[string]string{
		"module.json": `{"app":{"bundleName":"com.example.hap","versionName":"1.0.5","versionCode":10005}}`,
	})
	meta = ReadPackageMeta(hapPath)
	if meta.BundleName != "com.example.hap" || meta.VersionName != "1.0.5" || meta.VersionCode != "10005" {
		t.Fatalf("unexpected module.json meta: %+v", meta)
	}

	corruptPath := filepath.Join(dir, "bad.app")
	if err := os.WriteFile(corruptPath, []byte("not a zip archive"), 0600); err != nil {
		t.Fatal(err)
	}
	if meta := ReadPackageMeta(corruptPath); meta != (PackageMeta{}) {
		t.Fatalf("corrupt archive should yield empty meta, got %+v", meta)
	}
}

func TestStagedStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	store := NewStagedStore(dir)
	t0 := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)

	rec1 := StagedUpload{
		AppID:       "10001",
		FileName:    "app-1.0.0.app",
		FilePath:    filepath.Join(dir, "app-1.0.0.app"),
		ObjectID:    "obj-old",
		Size:        100,
		SHA256:      strings.Repeat("a", 64),
		UploadedAt:  t0,
		BundleName:  "com.example.app",
		VersionName: "1.0.0",
		VersionCode: "100",
	}
	if err := store.Upsert(t.Context(), rec1); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(store.Path())
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("expected 0600 permissions on staged store, got %v %v", info, err)
		}
	}

	// Re-uploading the exact same (appId, sha256) deduplicates and replaces obj-old.
	rec1New := rec1
	rec1New.ObjectID = "obj-1"
	rec1New.UploadedAt = t0.Add(10 * time.Minute)
	if err := store.Upsert(t.Context(), rec1New); err != nil {
		t.Fatal(err)
	}

	// Different sha256 is kept alongside.
	rec2 := StagedUpload{
		AppID:       "10001",
		FileName:    "app-1.1.0.app",
		FilePath:    filepath.Join(dir, "app-1.1.0.app"),
		ObjectID:    "obj-2",
		Size:        200,
		SHA256:      strings.Repeat("b", 64),
		UploadedAt:  t0.Add(20 * time.Minute),
		BundleName:  "com.example.app",
		VersionName: "1.1.0",
		VersionCode: "110",
	}
	if err := store.Upsert(t.Context(), rec2); err != nil {
		t.Fatal(err)
	}

	list, err := store.List("10001", false)
	if err != nil || len(list) != 2 || list[0].ObjectID != "obj-2" || list[1].ObjectID != "obj-1" {
		t.Fatalf("unexpected deduped list: %+v %v", list, err)
	}

	view := list[0].View(t0.Add(2*time.Hour + 35*time.Minute))
	if view.Age != "2h15m" || view.AgeSeconds != 8100 {
		t.Fatalf("unexpected age view: %+v", view)
	}

	// Ambiguous selection without --latest fails with candidate details.
	if _, err := store.SelectStaged(SelectStagedOptions{AppID: "10001"}); err == nil {
		t.Fatal("expected ambiguous error for two candidates")
	} else {
		var amb *AmbiguousStagedError
		if !errors.As(err, &amb) || len(amb.Candidates) != 2 {
			t.Fatalf("expected AmbiguousStagedError with 2 candidates, got %v", err)
		}
	}

	// Selecting by version, sha256 prefix, or --latest resolves uniquely.
	sel, err := store.SelectStaged(SelectStagedOptions{AppID: "10001", Version: "1.0.0"})
	if err != nil || sel.ObjectID != "obj-1" {
		t.Fatalf("version select failed: %+v %v", sel, err)
	}
	sel, err = store.SelectStaged(SelectStagedOptions{AppID: "10001", SHA256: "bbbbbb"})
	if err != nil || sel.ObjectID != "obj-2" {
		t.Fatalf("sha256 select failed: %+v %v", sel, err)
	}
	sel, err = store.SelectStaged(SelectStagedOptions{AppID: "10001", Latest: true})
	if err != nil || sel.ObjectID != "obj-2" {
		t.Fatalf("latest select failed: %+v %v", sel, err)
	}

	// MarkBound moves record out of pending list and keeps it in --all.
	updated, err := store.MarkBound(t.Context(), "10001", "obj-1", "", "pkg-1", t0.Add(30*time.Minute))
	if err != nil || !updated {
		t.Fatalf("MarkBound failed: %v %v", updated, err)
	}
	pending, err := store.List("10001", false)
	if err != nil || len(pending) != 1 || pending[0].ObjectID != "obj-2" {
		t.Fatalf("expected only obj-2 pending, got %+v %v", pending, err)
	}
	all, err := store.List("10001", true)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 total records, got %+v %v", all, err)
	}

	// Default prune removes only bound records.
	removed, remaining, err := store.Prune(t.Context(), PruneOptions{AppID: "10001"})
	if err != nil || removed != 1 || remaining != 1 {
		t.Fatalf("default prune: removed=%d remaining=%d err=%v", removed, remaining, err)
	}
	// ClearAll removes the rest.
	removed, remaining, err = store.Prune(t.Context(), PruneOptions{AppID: "10001", ClearAll: true})
	if err != nil || removed != 1 || remaining != 0 {
		t.Fatalf("clear prune: removed=%d remaining=%d err=%v", removed, remaining, err)
	}
}

func TestBindErrorClassification(t *testing.T) {
	cases := []struct {
		name            string
		apiErr          error
		raw             string
		wantUnavailable bool
	}{
		{
			name:            "huawei ret code expired",
			raw:             `{"ret":{"code":204144727,"msg":"file has expired"}}`,
			wantUnavailable: true,
		},
		{
			name:            "huawei ret msg chinese missing",
			raw:             `{"ret":{"code":204199999,"msg":"文件不存在或已过期"}}`,
			wantUnavailable: true,
		},
		{
			name:            "http 404",
			apiErr:          &connect.HTTPError{Status: 404, Operation: "PUT /api/publish/v3/app-package-info"},
			wantUnavailable: true,
		},
		{
			name:            "http 400 object expired",
			apiErr:          &connect.HTTPError{Status: 400, Operation: "PUT /api/publish/v3/app-package-info", Detail: "object expired"},
			wantUnavailable: true,
		},
		{
			name:            "under review must not trigger fallback",
			raw:             `{"ret":{"code":204144660,"msg":"app version is currently under review"}}`,
			wantUnavailable: false,
		},
		{
			name:            "http 403 permission denied must not trigger fallback",
			apiErr:          &connect.HTTPError{Status: 403, Operation: "PUT /api/publish/v3/app-package-info", Detail: "permission denied"},
			wantUnavailable: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := Sender{API: fakeAPI(func(path string, _ url.Values, _ http.Header, _ io.Reader, _ string) ([]byte, error) {
				if tc.apiErr != nil {
					return nil, tc.apiErr
				}
				return []byte(tc.raw), nil
			})}
			_, err := s.BindAndWait(context.Background(), "app-1", Result{ObjectID: "obj-expired", FileName: "v1.app"}, 0)
			if err == nil {
				t.Fatal("expected bind error")
			}
			if got := IsObjectUnavailable(err); got != tc.wantUnavailable {
				t.Fatalf("IsObjectUnavailable(%v) = %v, want %v", err, got, tc.wantUnavailable)
			}
		})
	}
}
