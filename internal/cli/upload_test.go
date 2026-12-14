// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeAppArchive(t *testing.T, path, bundleName, versionName, versionCode, extra string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("pack.info")
	if err != nil {
		t.Fatal(err)
	}
	packJSON := fmt.Sprintf(`{"summary":{"app":{"bundleName":%q,"version":{"code":%s,"name":%q}}}}`, bundleName, versionCode, versionName)
	if _, err := io.WriteString(w, packJSON); err != nil {
		t.Fatal(err)
	}
	if extra != "" {
		ew, err := zw.Create("payload.bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(ew, extra); err != nil {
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

type uploadMockState struct {
	obsUploads    int
	bindCalls     int
	compileCalls  int
	nextObjectSeq int
	expiredObjs   map[string]bool
	boundObjIDs   []string
}

func setupUploadTestEnv(t *testing.T, st *uploadMockState) func(args ...string) (string, string, error) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevInterval := bindPollInterval
	bindPollInterval = time.Millisecond
	t.Cleanup(func() { bindPollInterval = prevInterval })

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	if st.expiredObjs == nil {
		st.expiredObjs = map[string]bool{}
	}

	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		status := 200
		headers := http.Header{}
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case strings.HasSuffix(r.URL.Path, "/upload-url/for-obs"):
			st.nextObjectSeq++
			objID := fmt.Sprintf("obj-%d", st.nextObjectSeq)
			raw = fmt.Sprintf(`{"ret":{"code":0},"urlInfo":{"url":"https://storage.invalid/%s","method":"PUT","objectId":%q,"headers":{"Authorization":"obs-sig"}}}`, objID, objID)
		case r.URL.Host == "storage.invalid":
			st.obsUploads++
			_, _ = io.ReadAll(r.Body)
			headers.Set("ETag", `"etag-1"`)
		case strings.HasSuffix(r.URL.Path, "/app-package-info"):
			st.bindCalls++
			var body struct {
				ObjectID string `json:"objectId"`
				FileName string `json:"fileName"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.boundObjIDs = append(st.boundObjIDs, body.ObjectID)
			if st.expiredObjs[body.ObjectID] {
				raw = `{"ret":{"code":204144727,"msg":"file does not exist or has expired"}}`
			} else {
				raw = fmt.Sprintf(`{"ret":{"code":0},"packageId":"pkg-%s"}`, body.ObjectID)
			}
		case strings.HasSuffix(r.URL.Path, "/package/compile/status"):
			st.compileCalls++
			pkgID := r.URL.Query().Get("pkgIds")
			raw = fmt.Sprintf(`{"ret":{"code":0},"pkgStateList":[{"pkgId":%q,"successStatus":0}]}`, pkgID)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})

	return func(args ...string) (string, string, error) {
		cmd := New()
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(append([]string{"--api-client", "api.json"}, args...))
		err := cmd.ExecuteContext(t.Context())
		return out.String(), errOut.String(), err
	}
}

func TestUploadPrestageListBindPruneWorkflow(t *testing.T) {
	st := &uploadMockState{}
	run := setupUploadTestEnv(t, st)

	writeAppArchive(t, "release-1.0.2.app", "com.example.demo", "1.0.2", "1000002", "v102")
	if err := os.WriteFile("screenshot.png", []byte("png-bytes"), 0600); err != nil {
		t.Fatal(err)
	}

	// Non-package asset upload must not create staged package records.
	if _, _, err := run("upload", "file", "--app-id", "5765880207855650001", "--file", "screenshot.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(".harmony-ops/staged-uploads.json"); !os.IsNotExist(err) {
		t.Fatalf("non-package upload should not stage a record: %v", err)
	}

	// Pre-upload .app without --bind-package.
	out, _, err := run("upload", "file", "--app-id", "5765880207855650001", "--file", "release-1.0.2.app")
	if err != nil {
		t.Fatalf("pre-upload failed: %v", err)
	}
	var preResp struct {
		File struct {
			ObjectID   string `json:"objectId"`
			FileName   string `json:"fileName"`
			SHA256     string `json:"sha256"`
			UploadedAt string `json:"uploadedAt"`
		} `json:"file"`
		UploadedAt string `json:"uploadedAt"`
		Staged     struct {
			AppID       string `json:"appId"`
			BundleName  string `json:"bundleName"`
			VersionName string `json:"versionName"`
			VersionCode string `json:"versionCode"`
		} `json:"staged"`
	}
	if err := json.Unmarshal([]byte(out), &preResp); err != nil {
		t.Fatalf("invalid pre-upload JSON %q: %v", out, err)
	}
	if preResp.File.ObjectID != "obj-2" || preResp.Staged.BundleName != "com.example.demo" || preResp.Staged.VersionName != "1.0.2" || preResp.Staged.VersionCode != "1000002" {
		t.Fatalf("unexpected pre-upload response: %+v", preResp)
	}
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(".harmony-ops/staged-uploads.json")
		if statErr != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("staged-uploads.json mode: %v %v", info, statErr)
		}
	}
	gitignore, err := os.ReadFile(".harmony-ops/.gitignore")
	if err != nil || strings.TrimSpace(string(gitignore)) != "*" {
		t.Fatalf(".harmony-ops/.gitignore missing wildcard ignore: %q %v", string(gitignore), err)
	}

	// List staged uploads.
	listOut, _, err := run("upload", "list")
	if err != nil {
		t.Fatal(err)
	}
	var listResp struct {
		Count   int `json:"count"`
		Uploads []struct {
			ObjectID    string `json:"objectId"`
			VersionName string `json:"versionName"`
			Age         string `json:"age"`
		} `json:"uploads"`
	}
	if err := json.Unmarshal([]byte(listOut), &listResp); err != nil || listResp.Count != 1 || listResp.Uploads[0].ObjectID != "obj-2" || listResp.Uploads[0].Age == "" {
		t.Fatalf("unexpected upload list output: %s %v", listOut, err)
	}

	// Bind unique staged upload without re-uploading to OBS.
	uploadsBeforeBind := st.obsUploads
	bindOut, _, err := run("upload", "bind", "--app-id", "5765880207855650001")
	if err != nil {
		t.Fatalf("upload bind failed: %v", err)
	}
	if st.obsUploads != uploadsBeforeBind {
		t.Fatalf("upload bind re-uploaded to OBS: before=%d after=%d", uploadsBeforeBind, st.obsUploads)
	}
	var bindResp struct {
		File struct {
			ObjectID string `json:"objectId"`
			FileName string `json:"fileName"`
		} `json:"file"`
		Package struct {
			PackageID    string `json:"packageId"`
			CompileState int    `json:"compileState"`
		} `json:"package"`
		UploadedAt   string `json:"uploadedAt"`
		ReusedStaged bool   `json:"reusedStaged"`
	}
	if err := json.Unmarshal([]byte(bindOut), &bindResp); err != nil {
		t.Fatalf("invalid bind JSON %q: %v", bindOut, err)
	}
	if bindResp.File.ObjectID != "obj-2" || bindResp.Package.PackageID != "pkg-obj-2" || bindResp.Package.CompileState != 0 || bindResp.UploadedAt == "" || !bindResp.ReusedStaged {
		t.Fatalf("unexpected bind response: %+v", bindResp)
	}

	// Pending list should now be empty, --all should show 1 bound record, and prune cleans it.
	listOut, _, err = run("upload", "list")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(listOut), &listResp); err != nil || listResp.Count != 0 {
		t.Fatalf("expected 0 pending after bind: %s", listOut)
	}
	listAllOut, _, err := run("upload", "list", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(listAllOut), &listResp); err != nil || listResp.Count != 1 {
		t.Fatalf("expected 1 total record with --all: %s", listAllOut)
	}
	pruneOut, _, err := run("upload", "prune")
	if err != nil {
		t.Fatal(err)
	}
	var pruneResp struct {
		Removed   int `json:"removed"`
		Remaining int `json:"remaining"`
	}
	if err := json.Unmarshal([]byte(pruneOut), &pruneResp); err != nil || pruneResp.Removed != 1 || pruneResp.Remaining != 0 {
		t.Fatalf("unexpected prune output: %s %v", pruneOut, err)
	}
}

func TestUploadBindMultiCandidateAndFallback(t *testing.T) {
	st := &uploadMockState{}
	run := setupUploadTestEnv(t, st)

	writeAppArchive(t, "v1.app", "com.example.demo", "1.0.0", "100", "body-v1")
	writeAppArchive(t, "v2.app", "com.example.demo", "2.0.0", "200", "body-v2")

	if _, _, err := run("upload", "file", "--app-id", "app-1", "--file", "v1.app"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if _, _, err := run("upload", "file", "--app-id", "app-1", "--file", "v2.app"); err != nil {
		t.Fatal(err)
	}

	// Multiple candidates without selector must fail and list both candidates without calling API.
	if _, _, err := run("upload", "bind", "--app-id", "app-1"); err == nil || !strings.Contains(err.Error(), "obj-1") || !strings.Contains(err.Error(), "obj-2") {
		t.Fatalf("expected ambiguity error listing candidates, got %v", err)
	}
	if st.bindCalls != 0 {
		t.Fatalf("ambiguous bind should not call Huawei API, got %d calls", st.bindCalls)
	}

	// Mark obj-2 as expired on Huawei side.
	st.expiredObjs["obj-2"] = true

	// Without fallback flag, expired error gives clear actionable hint and does not upload.
	uploadsBefore := st.obsUploads
	if _, _, err := run("upload", "bind", "--app-id", "app-1", "--latest"); err == nil || !strings.Contains(err.Error(), "expired or not found") || !strings.Contains(err.Error(), "--fallback-reupload") {
		t.Fatalf("expected actionable expired error, got %v", err)
	}
	if st.obsUploads != uploadsBefore {
		t.Fatal("expired bind without fallback must not re-upload")
	}

	// Modify v2.app locally: --fallback-reupload must refuse because SHA-256 changed.
	writeAppArchive(t, "v2.app", "com.example.demo", "2.0.0", "200", "tampered-v2")
	if _, _, err := run("upload", "bind", "--app-id", "app-1", "--latest", "--fallback-reupload"); err == nil || !strings.Contains(err.Error(), "sha256 changed") {
		t.Fatalf("expected sha256 mismatch protection on --fallback-reupload, got %v", err)
	}
	if st.obsUploads != uploadsBefore {
		t.Fatal("tampered local file must not be uploaded by --fallback-reupload")
	}

	// Explicit --fallback-file uploads the specified file and binds it.
	out, _, err := run("upload", "bind", "--app-id", "app-1", "--latest", "--fallback-file", "v2.app")
	if err != nil {
		t.Fatalf("fallback-file bind failed: %v", err)
	}
	if st.obsUploads != uploadsBefore+1 {
		t.Fatalf("expected 1 fallback OBS upload, got %d", st.obsUploads-uploadsBefore)
	}
	var resp struct {
		File               struct{ ObjectID string } `json:"file"`
		Package            struct{ PackageID string } `json:"package"`
		FallbackReuploaded bool                      `json:"fallbackReuploaded"`
		PreviousObjectID   string                    `json:"previousObjectId"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || !resp.FallbackReuploaded || resp.PreviousObjectID != "obj-2" || resp.File.ObjectID != "obj-3" || resp.Package.PackageID != "pkg-obj-3" {
		t.Fatalf("unexpected fallback response: %s %v", out, err)
	}

	// Mark obj-1 expired too, verify --fallback-reupload succeeds when local file SHA-256 still matches.
	st.expiredObjs["obj-1"] = true
	uploadsBefore = st.obsUploads
	out, _, err = run("upload", "bind", "--app-id", "app-1", "--version", "1.0.0", "--fallback-reupload")
	if err != nil {
		t.Fatalf("fallback-reupload bind failed: %v", err)
	}
	if st.obsUploads != uploadsBefore+1 {
		t.Fatalf("expected 1 fallback-reupload OBS upload, got %d", st.obsUploads-uploadsBefore)
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || !resp.FallbackReuploaded || resp.PreviousObjectID != "obj-1" {
		t.Fatalf("unexpected fallback-reupload response: %s %v", out, err)
	}

	// Explicit --object-id requires --file-name when not in staged records.
	if _, _, err := run("upload", "bind", "--app-id", "app-1", "--object-id", "obj-manual"); err == nil || !strings.Contains(err.Error(), "--file-name") {
		t.Fatalf("expected missing --file-name error, got %v", err)
	}
	out, _, err = run("upload", "bind", "--app-id", "app-1", "--object-id", "obj-manual", "--file-name", "manual.app")
	if err != nil {
		t.Fatalf("explicit object-id bind failed: %v", err)
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || resp.File.ObjectID != "obj-manual" || resp.Package.PackageID != "pkg-obj-manual" {
		t.Fatalf("unexpected explicit bind response: %s %v", out, err)
	}
}

func TestUploadFileBindPackageReusesStagedAndFallback(t *testing.T) {
	st := &uploadMockState{}
	run := setupUploadTestEnv(t, st)

	writeAppArchive(t, "release.app", "com.example.demo", "3.0.0", "300", "v300")

	// Pre-upload once (obj-1).
	if _, _, err := run("upload", "file", "--app-id", "app-reuse", "--file", "release.app"); err != nil {
		t.Fatal(err)
	}
	if st.obsUploads != 1 {
		t.Fatalf("expected 1 OBS upload, got %d", st.obsUploads)
	}

	// Calling upload file --bind-package reuses obj-1 without uploading again.
	out, _, err := run("upload", "file", "--app-id", "app-reuse", "--file", "release.app", "--bind-package")
	if err != nil {
		t.Fatalf("reuse bind failed: %v", err)
	}
	if st.obsUploads != 1 {
		t.Fatalf("expected zero duplicate OBS uploads, got %d", st.obsUploads)
	}
	var resp struct {
		File               struct{ ObjectID string } `json:"file"`
		Package            struct{ PackageID string } `json:"package"`
		ReusedStaged       bool                      `json:"reusedStaged"`
		FallbackReuploaded bool                      `json:"fallbackReuploaded"`
		PreviousObjectID   string                    `json:"previousObjectId"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || !resp.ReusedStaged || resp.File.ObjectID != "obj-1" || resp.Package.PackageID != "pkg-obj-1" {
		t.Fatalf("unexpected reuse response: %s %v", out, err)
	}

	// Pre-upload a new build (obj-2), then expire obj-2 on Huawei side:
	// upload file --bind-package tries obj-2, detects expiry, and automatically falls back to uploading obj-3.
	writeAppArchive(t, "release-v4.app", "com.example.demo", "4.0.0", "400", "v400")
	if _, _, err := run("upload", "file", "--app-id", "app-reuse", "--file", "release-v4.app"); err != nil {
		t.Fatal(err)
	}
	st.expiredObjs["obj-2"] = true
	uploadsBefore := st.obsUploads
	out, errOut, err := run("upload", "file", "--app-id", "app-reuse", "--file", "release-v4.app", "--bind-package")
	if err != nil {
		t.Fatalf("auto-fallback bind failed: %v", err)
	}
	if st.obsUploads != uploadsBefore+1 {
		t.Fatalf("expected 1 fallback OBS upload, got %d", st.obsUploads-uploadsBefore)
	}
	if !strings.Contains(errOut, "obj-2") {
		t.Fatalf("expected fallback diagnostic warning on stderr, got %q", errOut)
	}
	resp = struct {
		File               struct{ ObjectID string } `json:"file"`
		Package            struct{ PackageID string } `json:"package"`
		ReusedStaged       bool                      `json:"reusedStaged"`
		FallbackReuploaded bool                      `json:"fallbackReuploaded"`
		PreviousObjectID   string                    `json:"previousObjectId"`
	}{}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || !resp.FallbackReuploaded || resp.PreviousObjectID != "obj-2" || resp.File.ObjectID != "obj-3" {
		t.Fatalf("unexpected auto-fallback response: %s %v", out, err)
	}

	// Pre-upload v5 (obj-4), then force fresh upload with --reuse-staged=false -> uploads obj-5 directly.
	writeAppArchive(t, "release-v5.app", "com.example.demo", "5.0.0", "500", "v500")
	if _, _, err := run("upload", "file", "--app-id", "app-reuse", "--file", "release-v5.app"); err != nil {
		t.Fatal(err)
	}
	uploadsBefore = st.obsUploads
	out, _, err = run("upload", "file", "--app-id", "app-reuse", "--file", "release-v5.app", "--bind-package", "--reuse-staged=false")
	if err != nil {
		t.Fatalf("--reuse-staged=false bind failed: %v", err)
	}
	if st.obsUploads != uploadsBefore+1 {
		t.Fatalf("expected forced OBS upload with --reuse-staged=false")
	}
	resp = struct {
		File               struct{ ObjectID string } `json:"file"`
		Package            struct{ PackageID string } `json:"package"`
		ReusedStaged       bool                      `json:"reusedStaged"`
		FallbackReuploaded bool                      `json:"fallbackReuploaded"`
		PreviousObjectID   string                    `json:"previousObjectId"`
	}{}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || resp.ReusedStaged || resp.FallbackReuploaded || resp.File.ObjectID != "obj-5" {
		t.Fatalf("unexpected forced upload response: %s %v", out, err)
	}

	// Confirm staged-uploads.json still exists under .harmony-ops and v5 was marked bound (0 pending).
	listOut, _, err := run("upload", "list")
	if err != nil {
		t.Fatal(err)
	}
	var listResp struct {
		Path  string `json:"path"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal([]byte(listOut), &listResp); err != nil || listResp.Count != 0 || filepath.Base(listResp.Path) != "staged-uploads.json" {
		t.Fatalf("expected 0 pending records after forced bind: %s", listOut)
	}
}
