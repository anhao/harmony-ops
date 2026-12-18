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
	"strings"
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

func TestDeveloperIDCertAndProfileCommands(t *testing.T) {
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
	sa, _ := json.Marshal(map[string]string{"key_id": "devid-test", "sub_account": "issuer", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}))})
	accountFile := filepath.Join(t.TempDir(), "account.json")
	if err = os.WriteFile(accountFile, sa, 0600); err != nil {
		t.Fatal(err)
	}

	makePair := func(serial int64, csrFile string) []byte {
		t.Helper()
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
		if err != nil {
			t.Fatal(err)
		}
		rawCSR, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, k)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(csrFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: rawCSR}), 0600); err != nil {
			t.Fatal(err)
		}
		return der
	}
	der1 := makePair(101, "devid1.csr")
	der2 := makePair(102, "devid2.csr")

	type mockCert struct {
		id  string
		der []byte
	}
	var devCerts []mockCert
	denyCertList := false
	denyProfileApp := ""

	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var data []byte
		switch r.URL.String() {
		case "https://connect-api.cloud.huawei.com/api/publish/v3/cert/list":
			var req struct{ CertType int }
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.CertType != 6 {
				t.Fatalf("expected certType 6, got %d", req.CertType)
			}
			if denyCertList {
				data = []byte(`{"ret":{"code":204144856,"msg":"[AppGalleryConnectProvisionService]no permission."}}`)
			} else {
				items := []map[string]any{}
				for _, c := range devCerts {
					items = append(items, map[string]any{
						"id":              c.id,
						"certName":        "devid-" + c.id,
						"certType":        6,
						"certDownloadUrl": "https://storage.example.test/" + c.id,
					})
				}
				data, _ = json.Marshal(map[string]any{"ret": map[string]any{"code": 0}, "certList": items})
			}
		case "https://connect-api.cloud.huawei.com/api/publish/v3/cert":
			var req struct {
				CertType int    `json:"certType"`
				CertName string `json:"certName"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.CertType != 6 {
				t.Fatalf("expected certType 6 on create, got %d", req.CertType)
			}
			id := fmt.Sprintf("devid-%d", len(devCerts)+1)
			certDER := der1
			if len(devCerts) == 1 {
				certDER = der2
			}
			devCerts = append(devCerts, mockCert{id: id, der: certDER})
			data, _ = json.Marshal(map[string]any{
				"ret": map[string]any{"code": 0},
				"certInfo": map[string]any{
					"id":              id,
					"certName":        req.CertName,
					"certType":        6,
					"certDownloadUrl": "https://storage.example.test/" + id,
				},
			})
		case "https://connect-api.cloud.huawei.com/api/publish/v3/provision":
			var req struct {
				AppID         string `json:"appId"`
				CertID        string `json:"certId"`
				ProvisionName string `json:"provisionName"`
				ProvisionType int    `json:"provisionType"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.ProvisionType != 9 {
				t.Fatalf("expected provisionType 9, got %d", req.ProvisionType)
			}
			if req.AppID == denyProfileApp {
				data = []byte(`{"ret":{"code":204144803,"msg":"the user is not an internal developer of the enterprise."}}`)
			} else {
				data, _ = json.Marshal(map[string]any{
					"ret": map[string]any{"code": 0, "msg": "success"},
					"provisionInfo": map[string]any{
						"id":            "9001",
						"appId":         req.AppID,
						"certName":      req.CertID,
						"provisionName": req.ProvisionName,
						"provisionType": 9,
					},
				})
			}
		default:
			if id, ok := strings.CutPrefix(r.URL.String(), "https://storage.example.test/"); ok {
				for _, c := range devCerts {
					if c.id == id {
						data = c.der
					}
				}
			} else {
				t.Fatalf("unexpected endpoint %s", r.URL.String())
			}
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

	// Whitelist error on cert list --type developer-id includes email + official doc URL.
	denyCertList = true
	if _, err := execCmd("cert", "list", "--type", "developer-id"); err == nil || !strings.Contains(err.Error(), "agconnect@huawei.com") || !strings.Contains(err.Error(), "hdc-developerid-cert-0000002794640291") {
		t.Fatalf("expected whitelist guidance error, got: %v", err)
	}
	denyCertList = false

	// Developer ID ensure must refuse implicit production.cer reuse without --csr or --certificate.
	if _, err := execCmd("cert", "ensure", "--type", "developer-id"); err == nil || !strings.Contains(err.Error(), "--csr") {
		t.Fatalf("expected error requiring --csr or --certificate, got: %v", err)
	}

	// Create first Developer ID cert, reuse it, then create a second one with a different CSR.
	out1, err := execCmd("cert", "ensure", "--type", "developer-id", "--csr", "devid1.csr")
	if err != nil {
		t.Fatal(err)
	}
	var res1 map[string]any
	if err := json.Unmarshal([]byte(out1), &res1); err != nil || res1["action"] != "created" {
		t.Fatalf("unexpected first devid ensure: %s (%v)", out1, err)
	}
	out1Reuse, err := execCmd("cert", "ensure", "--type", "developer-id", "--csr", "devid1.csr")
	if err != nil {
		t.Fatal(err)
	}
	var res1Reuse map[string]any
	if err := json.Unmarshal([]byte(out1Reuse), &res1Reuse); err != nil || res1Reuse["action"] != "reused" {
		t.Fatalf("unexpected devid reuse: %s (%v)", out1Reuse, err)
	}
	out2, err := execCmd("cert", "ensure", "--type", "developer-id", "--csr", "devid2.csr", "--name", "SecondDevID")
	if err != nil {
		t.Fatal(err)
	}
	var res2 map[string]any
	if err := json.Unmarshal([]byte(out2), &res2); err != nil || res2["action"] != "created" {
		t.Fatalf("unexpected second devid ensure: %s (%v)", out2, err)
	}

	// List Developer ID certs returns both certType=6 records.
	listOut, err := execCmd("cert", "list", "--type", "developer-id")
	if err != nil {
		t.Fatal(err)
	}
	var listRes struct {
		Certificates []struct {
			ID   string `json:"id"`
			Type int    `json:"certType"`
		} `json:"certificates"`
	}
	if err := json.Unmarshal([]byte(listOut), &listRes); err != nil || len(listRes.Certificates) != 2 || listRes.Certificates[0].Type != 6 {
		t.Fatalf("unexpected cert list output: %s (%v)", listOut, err)
	}

	// provision profile-create shortcut flags for Developer ID (provisionType=9).
	profOut, err := execCmd("provision", "profile-create", "--app-id", "6917591073038843606", "--name", "PC_DevID", "--type", "developer-id", "--cert-id", "devid-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(profOut, `"provisionType":9`) {
		t.Fatalf("unexpected profile-create output: %s", profOut)
	}

	// Unwhitelisted APP ID returns readable per-APP-ID whitelist guidance.
	denyProfileApp = "6917000000000000000"
	if _, err := execCmd("provision", "profile-create", "--app-id", denyProfileApp, "--name", "PC_DevID", "--type", "developer-id", "--cert-id", "devid-1"); err == nil || !strings.Contains(err.Error(), "APP ID") || !strings.Contains(err.Error(), "agconnect@huawei.com") {
		t.Fatalf("expected per-APP-ID whitelist error, got: %v", err)
	}
}
