// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEnsureCommandWithConfiguredAssets(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Chdir(project)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HARMONY_OPS_CREDENTIALS", "")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	sa, _ := json.Marshal(map[string]string{"key_id": "test", "sub_account": "issuer", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}))})
	accountFile := filepath.Join(t.TempDir(), "account.json")
	if err = os.WriteFile(accountFile, sa, 0600); err != nil {
		t.Fatal(err)
	}
	signing, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &signing.PublicKey, signing)
	if err != nil {
		t.Fatal(err)
	}
	rawCSR, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, signing)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("release.csr", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: rawCSR}), 0600); err != nil {
		t.Fatal(err)
	}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	created := 0
	const entry = `{"id":"42","certType":2,"certDownloadUrl":"https://storage.example.test/signed"}`
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var data []byte
		switch r.URL.String() {
		case "https://connect-api.cloud.huawei.com/api/publish/v3/cert/list":
			items := ""
			if created > 0 {
				items = entry
			}
			data = []byte(fmt.Sprintf(`{"ret":{"code":0},"certInfo":[%s]}`, items))
		case "https://connect-api.cloud.huawei.com/api/publish/v3/cert":
			created++
			data = []byte(`{"ret":{"code":0},"certInfo":` + entry + `}`)
		case "https://storage.example.test/signed":
			data = der
		default:
			t.Fatalf("unexpected endpoint %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{}, Request: r}, nil
	})
	run := func(args ...string) map[string]any {
		t.Helper()
		cmd := New()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(context.Background()); err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	run("config", "import", "service-account", accountFile, "--scope", "global")
	first := run("cert", "ensure", "--csr", "release.csr", "--scope", "global")
	second := run("cert", "ensure", "--certificate", "42.cer")
	third := run("cert", "ensure", "--csr", "release.csr", "--cert-id", "42")
	selected := run("cert", "set-default", "--cert-id", "42", "--scope", "global")
	defaultLocation := run("config", "resolve", "certificate")
	reused := run("cert", "ensure")
	if defaultLocation["source"] != "global" || filepath.Base(defaultLocation["path"].(string)) != "production.cer" || selected["sha256"] != first["sha256"] || reused["sha256"] != selected["sha256"] || reused["action"] != "reused" {
		t.Fatal("default certificate was not selected and reused")
	}
	if created != 1 || first["action"] != "created" || second["action"] != "reused" || third["action"] != "reused" {
		t.Fatal("unexpected create/reuse results")
	}
	for _, dir := range []string{home, project} {
		saved, err := os.ReadFile(filepath.Join(dir, ".harmony-ops", "certificates", "42.cer"))
		if err != nil || !bytes.Equal(saved, der) {
			t.Fatalf("bad stored certificate: %v", err)
		}
	}
}
