// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/smallstep/pkcs7"
)

func runPC(t *testing.T, wantErr string, args ...string) string {
	t.Helper()
	cmd := New()
	var out, diag bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&diag)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	if strings.Contains(fmt.Sprint(err, out.String(), diag.String()), "PRIVATE_FIXTURE") {
		t.Fatal("leaked configuration or tool output")
	}
	if wantErr != "" {
		if err == nil || !strings.Contains(err.Error(), wantErr) || out.Len() != 0 {
			t.Fatalf("%v: want %q, got %v %s", args, wantErr, err, out.String())
		}
	} else if err != nil || !json.Valid(out.Bytes()) {
		t.Fatalf("%v: %v %s", args, err, out.String())
	}
	return out.String()
}

func pcFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// Use short-lived local fixtures, never developer keys or live services.
func pcProfile(t *testing.T, distribution, bundle string, expires time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	leaf := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	doc := fmt.Sprintf(`{"type":"release","app-distribution-type":%q,"validity":{"not-before":%d,"not-after":%d},"bundle-info":{"bundle-name":%q,"distribution-certificate":%q}}`, distribution, template.NotBefore.Unix(), expires.Unix(), bundle, leaf)
	sd, err := pkcs7.NewSignedData([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := sd.AddSigner(cert, key, pkcs7.SignerInfoConfig{}); err != nil {
		t.Fatal(err)
	}
	raw, err := sd.Finish()
	if err != nil {
		t.Fatal(err)
	}
	pcFile(t, "ohos/dev.cer", leaf)
	pcFile(t, "ohos/dev.p7b", raw)
}

func pcProject(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	pcFile(t, "pubspec.yaml", nil)
	pcFile(t, "ohos/AppScope/app.json5", []byte(`{app:{bundleName:"com.example.mobile"}}`))
	pcFile(t, "ohos/build-profile.json5", []byte(`{
		app: {
			products: [{name:"default"}, {name:"pc",bundleName:"com.example.pc",signingConfig:"dev",buildOption:{packOptions:{installerMode:true}}}],
			signingConfigs: [{name:"dev",material:{certpath:"dev.cer",profile:"dev.p7b",storeFile:"dev.p12",storePassword:"PRIVATE_FIXTURE"}}],
		},
		modules:[{srcPath:"./entry"},{srcPath:"./mobile",targets:[{applyToProducts:["default"]}]}]
	}`))
	pcFile(t, "ohos/entry/src/main/module.json5", []byte(`{module:{type:'entry',deviceTypes:['2in1']}}`))
	pcFile(t, "ohos/dev.p12", []byte("PRIVATE_FIXTURE"))
	pcProfile(t, "developer_id", "com.example.pc", time.Now().Add(time.Hour))
}

func TestPCSigningPreflight(t *testing.T) {
	pcProject(t)
	runPC(t, "installerMode", "sideload", "check")
	runPC(t, "--product", "sideload", "check", "--product", "unknown")
	args := []string{"sideload", "check", "--product", "pc"}
	if out := runPC(t, "", args...); !strings.Contains(out, `"bundleName":"com.example.pc"`) || strings.Contains(out, "dev.p12") {
		t.Fatal(out)
	}
	end := time.Now().Add(time.Hour)
	pcProfile(t, "app_gallery", "com.example.pc", end)
	runPC(t, "Developer ID release", args...)
	pcProfile(t, "developer_id", "com.example.other", end)
	runPC(t, "bundleName", args...)
	pcProfile(t, "developer_id", "com.example.pc", time.Now().Add(-time.Minute))
	runPC(t, "validity", args...)
	pcProfile(t, "developer_id", "com.example.pc", end)
	pcFile(t, "ohos/dev.cer", []byte("bad cert"))
	runPC(t, "does not match", args...)
	pcFile(t, "ohos/dev.p7b", []byte("not signed"))
	runPC(t, "CMS signature", args...)
	pcFile(t, "ohos/entry/src/main/module.json5", []byte(`{module:{type:'entry',deviceTypes:['phone']}}`))
	runPC(t, "2in1", args...)
}

func TestPCInstallerFlow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX stand-ins for Hvigor and the SDK")
	}
	pcProject(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	pcFile(t, "my tool.jar", []byte("fixture"))
	script := func(name, body string) {
		t.Helper()
		pcFile(t, name, []byte("#!/bin/sh\nset -eu\necho PRIVATE_FIXTURE >&2\n"+body))
		if err := os.Chmod(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	script("hvigorw", `test "$PWD" = "$FIXTURE/ohos"
test "$*" = "assembleApp --mode project -p product=pc -p buildMode=release"
mkdir -p build/outputs/pc
cp ../fixture.app "build/outputs/pc/PC test.app"`)
	script("java", `test "$1" = -jar && test "$2" = "$FIXTURE/my tool.jar" && test "$3" = verify-app || exit 1
test -f "$5"
echo 'CN=Test' > "$7"
cat "$FIXTURE/ohos/dev.cer" >> "$7"
cp "$FIXTURE/ohos/dev.p7b" "$9"`)
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	for name, data := range map[string]string{
		"manifest.json":           `{"distributionType":"developer_id","apps":[{"coreApp":true,"path":"Contents/demo","bundleName":"com.example.pc","versionName":"1.2.3","versionCode":123}]}`,
		"Contents/demo/entry.hap": "fixture",
	} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	pcFile(t, "fixture.app", archive.Bytes())
	build := []string{"sideload", "build", "--product", "pc", "--sign-tool", "my tool.jar"}
	var result struct{ File, SHA256 string }
	if err := json.Unmarshal([]byte(runPC(t, "", build...)), &result); err != nil || len(result.SHA256) != 64 {
		t.Fatalf("%+v: %v", result, err)
	}
	script("hvigorw", "exit 0")
	runPC(t, "no new .app", build...)
	script("hvigorw", "exit 1")
	runPC(t, "assembleApp failed", build...)
	dest := t.TempDir()
	install := []string{"sideload", "install", "--file", result.File, "--sign-tool", "my tool.jar", "--to", dest}
	if out := runPC(t, "", install...); !strings.Contains(out, "awaiting_user_install") {
		t.Fatal(out)
	}
	runPC(t, "file exists", install...)
	got, err := os.ReadFile(filepath.Join(dest, "PC test.app"))
	if err != nil || !bytes.Equal(got, archive.Bytes()) {
		t.Fatal("copy failed or overwritten")
	}
	submit := []string{"hmapp", "submit", "--mode", "update", "--name", "Demo", "--developer", "Demo", "--license", "MIT", "--description", "Example PC utility", "--repo-url", "https://example.org/demo", "--file", result.File, "--sideload", "--sign-tool", "my tool.jar", "--confirm-rights", "--dry-run"}
	out := runPC(t, "", submit...)
	if !strings.Contains(out, `"package_name":"com.example.pc"`) || !strings.Contains(out, `"version":"1.2.3"`) {
		t.Fatal(out)
	}
	runPC(t, "differs", append(submit, "--version", "1.2.4")...)
	script("java", "exit 1")
	runPC(t, "verify-app failed", submit...)
	runPC(t, "verify-app failed", install...)
}
