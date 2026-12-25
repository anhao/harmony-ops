// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPermissionVideoHelpers(t *testing.T) {
	got, err := parsePermissionVideoDevices(nil)
	if err != nil || len(got) != 1 || got[0] != 4 {
		t.Fatalf("default device should be [4], got %v (%v)", got, err)
	}
	got, err = parsePermissionVideoDevices([]string{"phone,tablet", "2in1", "4", "PC"})
	if err != nil || len(got) != 3 || got[0] != 4 || got[1] != 5 || got[2] != 19 {
		t.Fatalf("unexpected parsed devices: %v (%v)", got, err)
	}
	if _, err := parsePermissionVideoDevices([]string{"fridge"}); err == nil {
		t.Fatal("expected error for unknown device")
	}
	if normalizePermissionVideoLang("zh_CN") != "zh-CN" || normalizePermissionVideoLang("") != "zh-CN" {
		t.Fatalf("unexpected lang normalization")
	}

	dir := t.TempDir()
	badExt := filepath.Join(dir, "demo.avi")
	if err := os.WriteFile(badExt, []byte("avi"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := validatePermissionVideoFile(badExt); err == nil || !strings.Contains(err.Error(), ".mp4 or .mov") {
		t.Fatalf("expected format error, got %v", err)
	}
	emptyMP4 := filepath.Join(dir, "empty.mp4")
	if err := os.WriteFile(emptyMP4, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := validatePermissionVideoFile(emptyMP4); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty file error, got %v", err)
	}
	goodMOV := filepath.Join(dir, "demo.MOV")
	if err := os.WriteFile(goodMOV, []byte("fake-mov-data"), 0644); err != nil {
		t.Fatal(err)
	}
	if info, err := validatePermissionVideoFile(goodMOV); err != nil || info.Size() != 13 {
		t.Fatalf("valid .MOV failed: %v", err)
	}
}

func TestAppPermissionVideoCLI(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	videoFile := filepath.Join(dir, "float_ball.mp4")
	if err := os.WriteFile(videoFile, []byte("fake-mp4-bytes"), 0644); err != nil {
		t.Fatal(err)
	}

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	var calls []string
	var lastFileUpdateBody string
	var lastFileUpdateQuery string
	var failFileUpdate bool

	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/publish/v3/app-info"):
			calls = append(calls, "app-show")
			raw = `{
				"appInfo": {
					"versionId": "2113051115623816896",
					"versionNumber": "1.0.0",
					"defaultLang": "zh-CN",
					"deviceTypes": [{"deviceType": 19}, {"deviceType": 4}, {"deviceType": 5}],
					"aclPermission": [
						{"id": "ohos.permission.CAMERA", "reason": "扫码"},
						{"id": "ohos.permission.USE_FLOAT_BALL", "aclType": 0, "reason": "闪控球", "videoObjectId": "CN/2026091714/old.mp4"}
					]
				},
				"ret": {"code": 0, "msg": "success"}
			}`
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/publish/v2/upload-url/for-obs"):
			calls = append(calls, "upload-url")
			raw = `{"urlInfo":{"url":"https://obs.example.com/upload/demo.mp4","method":"PUT","objectId":"CN/2026122502/uploaded-demo.mp4","headers":{"x-test":"1"}},"ret":{"code":0,"msg":"success"}}`
		case r.Method == "PUT" && r.URL.Host == "obs.example.com":
			calls = append(calls, "obs-put")
			return &http.Response{StatusCode: 200, Header: http.Header{"Etag": {"\"etag1\""}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/publish/v3/app-file-info"):
			calls = append(calls, "file-update")
			lastFileUpdateBody = string(b)
			lastFileUpdateQuery = r.URL.RawQuery
			if failFileUpdate {
				raw = `{"ret":{"code":204144641,"msg":"bad object"}}`
			} else {
				raw = `{"ret":{"code":0,"msg":"success"}}`
			}
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})

	run := func(args ...string) (string, error) {
		cmd := New()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), err
	}

	// 1. Offline dry-run makes zero network calls.
	dryOut, err := run("app", "permission-video",
		"--permission", "ohos.permission.USE_FLOAT_BALL",
		"--file", videoFile,
		"--device", "phone,pc",
		"--lang", "zh_CN",
		"--dry-run")
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("dry-run must not make network calls, got %v", calls)
	}
	if !strings.Contains(dryOut, `"dryRun":true`) || !strings.Contains(dryOut, `"deviceTypes":[4,19]`) || !strings.Contains(dryOut, `"lang":"zh-CN"`) {
		t.Fatalf("unexpected dry-run output: %s", dryOut)
	}

	// 2. Flag validation checks.
	if _, err := run("app", "permission-video", "--list", "--file", videoFile); err == nil {
		t.Fatal("expected error when combining --list and --file")
	}
	if _, err := run("app", "permission-video", "--permission", "ohos.permission.USE_FLOAT_BALL"); err == nil {
		t.Fatal("expected error when neither --file nor --object-id is provided")
	}
	if _, err := run("app", "permission-video", "--permission", "ohos.permission.USE_FLOAT_BALL", "--file", videoFile, "--object-id", "CN/1.mp4"); err == nil {
		t.Fatal("expected error when combining --file and --object-id")
	}

	// 3. --list reads app show and puts restricted permissions first.
	listOut, err := run("--api-client", "api.json", "app", "permission-video", "--app-id", "6917611454581383153", "--list")
	if err != nil {
		t.Fatalf("--list failed: %v", err)
	}
	var listRes struct {
		RestrictedCount int                     `json:"restrictedCount"`
		TotalCount      int                     `json:"totalCount"`
		Permissions     []appShowPermissionItem `json:"permissions"`
		DeviceTypes     []appShowDeviceTypeItem `json:"deviceTypes"`
	}
	if err := json.Unmarshal([]byte(listOut), &listRes); err != nil {
		t.Fatalf("invalid list JSON: %v (%s)", err, listOut)
	}
	if listRes.RestrictedCount != 1 || listRes.TotalCount != 2 || listRes.Permissions[0].ID != "ohos.permission.USE_FLOAT_BALL" || !listRes.Permissions[0].Restricted {
		t.Fatalf("unexpected list output: %+v", listRes)
	}
	if len(listRes.DeviceTypes) != 3 || listRes.DeviceTypes[0].Name != "phone" || listRes.DeviceTypes[2].Name != "pc" {
		t.Fatalf("unexpected deviceTypes: %+v", listRes.DeviceTypes)
	}

	// 4. Full one-step upload + bind flow.
	calls = nil
	out, err := run("--api-client", "api.json", "app", "permission-video",
		"--app-id", "6917611454581383153",
		"--permission", "ohos.permission.USE_FLOAT_BALL",
		"--file", videoFile,
		"--device", "phone",
		"--device", "tablet")
	if err != nil {
		t.Fatalf("upload+bind failed: %v", err)
	}
	if strings.Join(calls, ",") != "upload-url,obs-put,file-update" {
		t.Fatalf("unexpected call sequence: %v", calls)
	}
	if !strings.Contains(lastFileUpdateQuery, "appId=6917611454581383153") {
		t.Fatalf("unexpected file-update query: %s", lastFileUpdateQuery)
	}
	var sent struct {
		List []permissionIntroVideoItem `json:"packagePermissionIntroVideoList"`
	}
	if err := json.Unmarshal([]byte(lastFileUpdateBody), &sent); err != nil {
		t.Fatalf("invalid file-update body: %v (%s)", err, lastFileUpdateBody)
	}
	if len(sent.List) != 2 || sent.List[0].DeviceType != 4 || sent.List[1].DeviceType != 5 || sent.List[0].ObjectID != "CN/2026122502/uploaded-demo.mp4" {
		t.Fatalf("unexpected packagePermissionIntroVideoList: %+v", sent.List)
	}
	if !strings.Contains(out, `"bound":true`) || !strings.Contains(out, `"uploaded":true`) {
		t.Fatalf("unexpected command output: %s", out)
	}

	// 5. Reuse existing --object-id without re-uploading.
	calls = nil
	out, err = run("--api-client", "api.json", "app", "permission-video",
		"--app-id", "6917611454581383153",
		"--permission", "ohos.permission.USE_FLOAT_BALL",
		"--object-id", "CN/2026091714/existing.mp4",
		"--release-type", "7")
	if err != nil {
		t.Fatalf("--object-id bind failed: %v", err)
	}
	if strings.Join(calls, ",") != "file-update" {
		t.Fatalf("expected only file-update call, got %v", calls)
	}
	if !strings.Contains(lastFileUpdateQuery, "releaseType=7") || !strings.Contains(out, `"uploaded":false`) {
		t.Fatalf("unexpected reuse output/query: %s | %s", lastFileUpdateQuery, out)
	}

	// 6. Upload succeeds but binding fails: error preserves objectId for retry.
	failFileUpdate = true
	_, err = run("--api-client", "api.json", "app", "permission-video",
		"--app-id", "6917611454581383153",
		"--permission", "ohos.permission.USE_FLOAT_BALL",
		"--file", videoFile)
	if err == nil || !strings.Contains(err.Error(), "CN/2026122502/uploaded-demo.mp4") {
		t.Fatalf("expected retryable objectId in error, got %v", err)
	}
}
