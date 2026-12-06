// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"harmony-ops/internal/config"
)

func selfSignedCertPEM(t *testing.T, notAfter time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Harmony Release"},
		NotBefore:    notAfter.Add(-48 * time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestDoctorFlutterProjectWithExpiringCertAndProfileMismatch(t *testing.T) {
	root := t.TempDir()
	global := t.TempDir()
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	// Flutter HarmonyOS project layout.
	if err := os.WriteFile(filepath.Join(root, "pubspec.yaml"), []byte("name: demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "ohos", "AppScope"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ohos", "AppScope", "app.json5"), []byte(`{app:{bundleName:'com.example.flutter'}}`), 0600); err != nil {
		t.Fatal(err)
	}

	store := config.Store{
		ProjectDir: filepath.Join(root, ".harmony-ops"),
		GlobalDir:  global,
	}
	if _, _, err := store.SetProjectSetting("app-id", "6917560123456789012"); err != nil {
		t.Fatal(err)
	}
	certPEM := selfSignedCertPEM(t, now.Add(10*24*time.Hour))
	if _, err := store.Import(config.Global, "certificate", config.ProductionCertificate, certPEM, true); err != nil {
		t.Fatal(err)
	}

	// Stored profile manifest with mismatched bundle name.
	profDir := filepath.Join(store.ProjectDir, "profiles")
	if err := os.MkdirAll(profDir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{
		"profileId":   "prof-1",
		"appId":       "6917560123456789012",
		"bundleName":  "com.example.other",
		"profileType": "release",
		"product":     "release",
		"profile":     "prof-1.p7b",
		"expiresAt":   now.Add(90 * 24 * time.Hour),
	})
	if err := os.WriteFile(filepath.Join(profDir, "prof-1.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}

	rep := Run(Options{
		Root:       root,
		Store:      store,
		Executable: "/opt/homebrew/Cellar/harmony-ops/0.1.0/bin/harmony-ops",
		Now:        now,
		Creds:      []CredentialCheck{{Kind: "service-account", Configured: true, Source: "global", Path: filepath.Join(global, "service-account.json")}},
	})

	if rep.CLI.InstallMethod != "homebrew" {
		t.Fatalf("expected homebrew install method, got %+v", rep.CLI)
	}
	if !rep.Project.Detected || rep.Project.Framework != "flutter" || rep.Project.BundleName != "com.example.flutter" {
		t.Fatalf("unexpected project report: %+v", rep.Project)
	}
	if rep.Project.Settings.AppID != "6917560123456789012" {
		t.Fatalf("missing configured app_id: %+v", rep.Project.Settings)
	}
	if rep.Signing.DefaultCertificate.Status != "expiring_soon" {
		t.Fatalf("expected expiring_soon cert, got %+v", rep.Signing.DefaultCertificate)
	}
	if len(rep.Signing.Profiles) != 1 || rep.Signing.Profiles[0].Status != "bundle_mismatch" {
		t.Fatalf("expected bundle_mismatch profile, got %+v", rep.Signing.Profiles)
	}
}
