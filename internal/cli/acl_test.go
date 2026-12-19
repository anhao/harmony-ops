// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestACLWorkflowCommands(t *testing.T) {
	home, projectDir := t.TempDir(), t.TempDir()
	t.Chdir(projectDir)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HARMONY_OPS_CREDENTIALS", "")

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	sa, _ := json.Marshal(map[string]string{
		"key_id":      "acl-test",
		"sub_account": "issuer",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk})),
	})
	accountFile := filepath.Join(t.TempDir(), "account.json")
	if err = os.WriteFile(accountFile, sa, 0600); err != nil {
		t.Fatal(err)
	}

	origPoll := aclPollInterval
	aclPollInterval = 10 * time.Millisecond
	t.Cleanup(func() { aclPollInterval = origPoll })

	var statusCalls atomic.Int32
	var lastEligibleBody map[string]any
	var lastApplyBody map[string]any

	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("appId") != "6917591073038843606" {
			t.Fatalf("unexpected appId header %q for %s", r.Header.Get("appId"), r.URL.Path)
		}
		var data []byte
		switch r.URL.Path {
		case "/api/provision/v1/user/permission/apply/list":
			_ = json.NewDecoder(r.Body).Decode(&lastEligibleBody)
			data = []byte(`{"ret":{"code":0,"msg":"success"},"aclPermissionList":[{"name":"ohos.permission.READ_PASTEBOARD"}]}`)
		case "/api/provision/v1/user/permission/apply":
			_ = json.NewDecoder(r.Body).Decode(&lastApplyBody)
			data = []byte(`{"ret":{"code":0,"msg":"success"}}`)
		case "/api/provision/v1/user/permission/apply/status":
			n := statusCalls.Add(1)
			if n == 1 {
				data = []byte(`{"aclPermissionList":[{"name":"ohos.permission.READ_PASTEBOARD","status":0}]}`)
			} else {
				data = []byte(`{"aclPermissionList":[{"name":"ohos.permission.READ_PASTEBOARD","status":1}]}`)
			}
		case "/api/provision/v1/user/permission":
			data = []byte(`{"ret":{"code":0,"msg":"success"},"aclPermissionList":["ohos.permission.READ_PASTEBOARD"]}`)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{}, Request: r}, nil
	})

	execCmd := func(args ...string) (string, error) {
		t.Helper()
		cmd := New()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		return out.String(), err
	}

	if _, err := execCmd("config", "import", "service-account", accountFile, "--scope", "global"); err != nil {
		t.Fatal(err)
	}
	if _, err := execCmd("config", "set", "app-id", "6917591073038843606"); err != nil {
		t.Fatal(err)
	}

	// acl-eligible normalizes zh-CN -> zh and defaults start=1.
	if _, err := execCmd("provision", "acl-eligible", "--lang", "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if lastEligibleBody["lang"] != "zh" || lastEligibleBody["start"] != float64(1) || lastEligibleBody["pageSize"] != float64(100) {
		t.Fatalf("unexpected acl-eligible payload: %#v", lastEligibleBody)
	}
	if _, err := execCmd("provision", "acl-eligible", "--start", "0"); err == nil {
		t.Fatal("expected --start 0 to fail")
	}

	// acl-apply requires reason for each permission and sends OpenApplyPermissionInfo objects + string attachment.
	if _, err := execCmd("provision", "acl-apply", "--acl", "ohos.permission.READ_PASTEBOARD"); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("expected missing reason error, got: %v", err)
	}
	if _, err := execCmd(
		"provision", "acl-apply",
		"--acl", "ohos.permission.READ_PASTEBOARD",
		"--acl", "ohos.permission.FILE_ACCESS_PERSIST=持久化保存用户所选目录",
		"--reason", "读取剪贴板导入内容",
		"--attachment", "CN/2026121901/proof.zip",
	); err != nil {
		t.Fatal(err)
	}
	if lastApplyBody["attachment"] != "CN/2026121901/proof.zip" {
		t.Fatalf("unexpected attachment: %#v", lastApplyBody["attachment"])
	}
	list, ok := lastApplyBody["aclPermissionList"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("unexpected aclPermissionList: %#v", lastApplyBody["aclPermissionList"])
	}
	first := list[0].(map[string]any)
	second := list[1].(map[string]any)
	if first["name"] != "ohos.permission.READ_PASTEBOARD" || first["reason"] != "读取剪贴板导入内容" ||
		second["name"] != "ohos.permission.FILE_ACCESS_PERSIST" || second["reason"] != "持久化保存用户所选目录" {
		t.Fatalf("unexpected entries: %#v", list)
	}

	// Backward compatibility with raw --body JSON.
	if _, err := execCmd("provision", "acl-apply", "--body", `{"aclPermissionList":[{"name":"ohos.permission.READ_PASTEBOARD","reason":"raw"}]}`); err != nil {
		t.Fatal(err)
	}

	// acl-status --wait polls until status=0 clears to status=1.
	statusOut, err := execCmd("provision", "acl-status", "--wait", "2s")
	if err != nil {
		t.Fatal(err)
	}
	if statusCalls.Load() != 2 || !strings.Contains(statusOut, `"status":1`) {
		t.Fatalf("expected 2 poll calls ending in status=1, got calls=%d out=%s", statusCalls.Load(), statusOut)
	}

	// acl-approved reads default app-id and returns JSON.
	approvedOut, err := execCmd("provision", "acl-approved")
	if err != nil || !strings.Contains(approvedOut, "ohos.permission.READ_PASTEBOARD") {
		t.Fatalf("unexpected acl-approved output: %s (%v)", approvedOut, err)
	}
}
