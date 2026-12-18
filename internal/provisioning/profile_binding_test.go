// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"bytes"
	"context"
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
	"testing"
	"time"

	"github.com/smallstep/pkcs7"

	"harmony-ops/internal/config"
	"harmony-ops/internal/project"
)

type profileFixture struct {
	aclFixture
	data []byte
}

func (f profileFixture) Download(context.Context, string, int64) ([]byte, error) { return f.data, nil }

func TestSignedBundleAndBuildBinding(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	end := now.Add(time.Hour)
	template := x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: now.Add(-time.Hour), NotAfter: end}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	doc := fmt.Sprintf(`{"type":"release","validity":{"not-before":%d,"not-after":%d},"bundle-info":{"app-identifier":"a","bundle-name":"com.example.app","distribution-certificate":%q}}`, template.NotBefore.Unix(), end.Unix(), certPEM)
	signed, err := pkcs7.NewSignedData([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err = signed.AddSigner(cert, key, pkcs7.SignerInfoConfig{}); err != nil {
		t.Fatal(err)
	}
	data, err := signed.Finish()
	if err != nil {
		t.Fatal(err)
	}
	f := profileFixture{aclFixture(fmt.Sprintf(`{"ret":{"code":0},"provisionList":[{"id":"p","appId":"a","certId":"c","expireTime":%d}]}`, end.UnixMilli())), data}
	if _, err := FetchProfile(t.Context(), f, "a", "p", project.Products{"default": "com.example.app", "release": "com.example.other"}, ""); err == nil {
		t.Fatal("accepted mismatched signed bundle")
	}
	p, err := FetchProfile(t.Context(), f, "a", "p", project.Products{"default": "com.example.app", "release": "com.example.app"}, "")
	if err != nil {
		t.Fatal(err)
	}
	store := config.Store{ProjectDir: filepath.Join(t.TempDir(), ".harmony-ops"), GlobalDir: filepath.Join(t.TempDir(), ".harmony-ops")}
	if _, err := SaveProfileFiles(store, config.Project, p, "absent.cer"); err == nil {
		t.Fatal("missing explicit certificate accepted")
	}
	if _, err := os.Stat(store.ProjectDir); !os.IsNotExist(err) {
		t.Fatal("failed verification created project files")
	}
	for _, useDefault := range []bool{false, true, true} {
		if useDefault {
			if _, err = store.Import(config.Global, "certificate", config.ProductionCertificate, der, true); err != nil {
				t.Fatal(err)
			}
		}
		files, err := SaveProfileFiles(store, config.Project, p, "")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(files.BindingPath)
		if err != nil {
			t.Fatal(err)
		}
		var binding struct {
			ProfileArtifact
			CertPath, Profile string
		}
		if err = json.Unmarshal(raw, &binding); err != nil {
			t.Fatal(err)
		}
		if binding.Product != "release" || binding.CertID != "c" || binding.Bundle != p.Bundle || binding.SHA256 != p.SHA256 || binding.CertificateSHA256 != p.CertificateSHA256 {
			t.Fatal("lost verified identity")
		}
		base := filepath.Dir(files.BindingPath)
		actual, err := os.ReadFile(filepath.Join(base, binding.Profile))
		if err != nil || !bytes.Equal(actual, data) {
			t.Fatal("incorrect profile snapshot")
		}
		expected := certPEM
		if useDefault {
			expected = der
		}
		actual, err = os.ReadFile(filepath.Join(base, binding.CertPath))
		if err != nil || !bytes.Equal(actual, expected) {
			t.Fatal("incorrect certificate snapshot")
		}
	}
}

func TestDeveloperIDProfileFetchIgnoresProductionDefault(t *testing.T) {
	prodKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	devKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	end := now.Add(time.Hour)
	prodTmpl := x509.Certificate{SerialNumber: big.NewInt(10), NotBefore: now.Add(-time.Hour), NotAfter: end}
	prodDER, err := x509.CreateCertificate(rand.Reader, &prodTmpl, &prodTmpl, &prodKey.PublicKey, prodKey)
	if err != nil {
		t.Fatal(err)
	}
	devTmpl := x509.Certificate{SerialNumber: big.NewInt(11), NotBefore: now.Add(-time.Hour), NotAfter: end}
	devDER, err := x509.CreateCertificate(rand.Reader, &devTmpl, &devTmpl, &devKey.PublicKey, devKey)
	if err != nil {
		t.Fatal(err)
	}
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}
	devPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: devDER})
	doc := fmt.Sprintf(`{"type":"release","app-distribution-type":"developer_id","validity":{"not-before":%d,"not-after":%d},"bundle-info":{"app-identifier":"a","bundle-name":"com.example.pc","distribution-certificate":%q}}`, devTmpl.NotBefore.Unix(), end.Unix(), devPEM)
	signed, err := pkcs7.NewSignedData([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err = signed.AddSigner(devCert, devKey, pkcs7.SignerInfoConfig{}); err != nil {
		t.Fatal(err)
	}
	data, err := signed.Finish()
	if err != nil {
		t.Fatal(err)
	}
	f := profileFixture{aclFixture(fmt.Sprintf(`{"ret":{"code":0},"provisionList":[{"id":"p-devid","appId":"a","certId":"cert-devid","expireTime":%d}]}`, end.UnixMilli())), data}
	p, err := FetchProfile(t.Context(), f, "a", "p-devid", project.Products{"pc": "com.example.pc"}, "pc")
	if err != nil {
		t.Fatal(err)
	}
	if p.DistributionType != "developer_id" {
		t.Fatalf("expected distributionType=developer_id, got %q", p.DistributionType)
	}
	store := config.Store{ProjectDir: filepath.Join(t.TempDir(), ".harmony-ops"), GlobalDir: filepath.Join(t.TempDir(), ".harmony-ops")}
	// Configure an unrelated AppGallery production.cer — Developer ID profile fetch must NOT fail against it.
	if _, err = store.Import(config.Global, "certificate", config.ProductionCertificate, prodDER, true); err != nil {
		t.Fatal(err)
	}
	files, err := SaveProfileFiles(store, config.Project, p, "")
	if err != nil {
		t.Fatalf("Developer ID profile save unexpectedly failed with unrelated production.cer: %v", err)
	}
	raw, err := os.ReadFile(files.BindingPath)
	if err != nil {
		t.Fatal(err)
	}
	var binding struct {
		ProfileArtifact
		CertPath string
	}
	if err = json.Unmarshal(raw, &binding); err != nil {
		t.Fatal(err)
	}
	if binding.DistributionType != "developer_id" || binding.Product != "pc" {
		t.Fatalf("unexpected binding metadata: %+v", binding)
	}
	// When <certId>.cer is saved by `cert ensure --type developer-id`, prefer that stored file (e.g., full chain).
	if _, err = store.SaveCertificate(config.Project, "cert-devid", devDER); err != nil {
		t.Fatal(err)
	}
	files2, err := SaveProfileFiles(store, config.Project, p, "")
	if err != nil {
		t.Fatal(err)
	}
	raw2, err := os.ReadFile(files2.BindingPath)
	if err != nil {
		t.Fatal(err)
	}
	var binding2 struct {
		CertPath string
	}
	if err = json.Unmarshal(raw2, &binding2); err != nil {
		t.Fatal(err)
	}
	savedCert, err := os.ReadFile(filepath.Join(filepath.Dir(files2.BindingPath), binding2.CertPath))
	if err != nil || !bytes.Equal(savedCert, devDER) {
		t.Fatalf("expected Developer ID saved cert snapshot to match stored certId.cer, err=%v", err)
	}
}
