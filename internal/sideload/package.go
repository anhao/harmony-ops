// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package sideload prepares Developer ID installers for HarmonyOS PC.
package sideload

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"harmony-ops/internal/provisioning"
	"harmony-ops/internal/signing"
)

type Package struct {
	File              string `json:"file"`
	BundleName        string `json:"bundleName"`
	VersionName       string `json:"versionName"`
	VersionCode       int64  `json:"versionCode"`
	SHA256            string `json:"sha256"`
	CertificateSHA256 string `json:"certificateSHA256"`
}

// Read only the bounded installer manifest. Never extract user-supplied ZIP paths.
func manifest(file *os.File, size int64) (Package, error) {
	z, err := zip.NewReader(file, size)
	if err != nil {
		return Package{}, errors.New("cannot read .app archive")
	}

	var entry *zip.File
	for _, f := range z.File {
		if !fs.ValidPath(strings.TrimSuffix(f.Name, "/")) || strings.Contains(f.Name, "\\") {
			return Package{}, errors.New("unsafe installer archive path")
		}
		if f.Name == "manifest.json" {
			if entry != nil || f.UncompressedSize64 > 1<<20 {
				return Package{}, errors.New("duplicate or oversized installer manifest")
			}
			entry = f
		}
	}
	if entry == nil {
		return Package{}, errors.New("no installer manifest.json: build APP(s) with installerMode=true")
	}
	r, err := entry.Open()
	if err != nil {
		return Package{}, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, 1<<20+1))
	var doc struct {
		DistributionType string
		Apps             []struct {
			CoreApp                       bool
			BundleName, VersionName, Path string
			VersionCode                   *int64
		}
	}
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &doc) != nil || doc.DistributionType != "developer_id" {
		return Package{}, errors.New("invalid Developer ID installer manifest")
	}
	var pkg Package
	var dir string
	for _, app := range doc.Apps {
		if !app.CoreApp {
			continue
		}
		if dir != "" || app.BundleName == "" || app.VersionName == "" ||
			app.VersionCode == nil || *app.VersionCode < 0 ||
			!fs.ValidPath(app.Path) || !strings.HasPrefix(app.Path, "Contents/") {
			return Package{}, errors.New("invalid or duplicate core application in installer")
		}
		dir = app.Path + "/"
		pkg = Package{
			File: file.Name(), BundleName: app.BundleName,
			VersionName: app.VersionName, VersionCode: *app.VersionCode,
		}
	}
	for _, f := range z.File {
		if dir != "" && strings.HasPrefix(f.Name, dir) && strings.HasSuffix(f.Name, ".hap") && f.UncompressedSize64 > 0 {
			return pkg, nil
		}
	}
	return Package{}, errors.New("missing core application or HAP in installer")
}

// The SDK writes distinguished names between PEM blocks in -outCertChain.
// Normalize that output only, keeping the project's strict certificate reader.
func checkIdentity(profilePath, certPath, bundle string, sdkOutput bool) (string, error) {
	data, err := os.ReadFile(profilePath)
	if err != nil {
		return "", errors.New("cannot read Developer ID Profile")
	}
	cert, err := provisioning.DeveloperIDCertificate(data, bundle)
	if err != nil {
		return "", err
	}
	chain, err := os.ReadFile(certPath)
	if err != nil {
		return "", errors.New("cannot read Developer ID certificate")
	}
	if sdkOutput {
		var normalized []byte
		for block, rest := pem.Decode(chain); block != nil; block, rest = pem.Decode(rest) {
			normalized = append(normalized, pem.EncodeToMemory(block)...)
		}
		chain = normalized
	}
	leaf, err := signing.Leaf(chain)
	if err != nil || !cert.Equal(leaf) {
		return "", errors.New("signing certificate does not match the Developer ID Profile")
	}
	return fmt.Sprintf("%x", sha256.Sum256(cert.Raw)), nil
}

func signTool(jar string) (string, error) {
	if jar == "" {
		if sdk := os.Getenv("DEVECO_SDK_HOME"); sdk != "" {
			jar = filepath.Join(sdk, "default", "openharmony", "toolchains", "lib", "hap-sign-tool.jar")
		}
	}
	if info, err := os.Stat(jar); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("set DEVECO_SDK_HOME or specify the SDK hap-sign-tool.jar with --sign-tool")
	}
	return filepath.Abs(jar)
}

// Verify delegates whole-package signature verification to DevEco and checks
// the extracted Profile against the signed manifest. Trust is decided on PC.
func Verify(ctx context.Context, file, jar string) (Package, error) {
	if filepath.Ext(file) != ".app" {
		return Package{}, errors.New("provide a local PC installer .app with --file")
	}
	path, err := filepath.Abs(file)
	if err != nil {
		return Package{}, err
	}
	before, err := os.Stat(path)
	if err != nil || !before.Mode().IsRegular() {
		return Package{}, errors.New("expected a regular .app file")
	}
	f, err := os.Open(path)
	if err != nil {
		return Package{}, err
	}
	defer f.Close()
	pkg, err := manifest(f, before.Size())
	if err != nil {
		return Package{}, err
	}
	jar, err = signTool(jar)
	if err != nil {
		return Package{}, err
	}
	tmp, err := os.MkdirTemp("", "harmony-ops-verify-*")
	if err != nil {
		return Package{}, err
	}
	defer os.RemoveAll(tmp)
	cert := filepath.Join(tmp, "signer.cer")
	profile := filepath.Join(tmp, "profile.p7b")
	cmd := exec.CommandContext(ctx, "java", "-jar", jar, "verify-app", "-inFile", path, "-outCertChain", cert, "-outProfile", profile)
	cmd.Dir = tmp
	// SDK diagnostics can contain certificate subjects and other private data.
	if err := cmd.Run(); err != nil {
		return Package{}, fmt.Errorf("SDK verify-app failed (check Java, SDK and package signature): %w", err)
	}
	pkg.CertificateSHA256, err = checkIdentity(profile, cert, pkg.BundleName, true)
	if err != nil {
		return Package{}, err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return Package{}, err
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return Package{}, errors.New("installer changed during verification")
	}
	pkg.SHA256 = fmt.Sprintf("%x", h.Sum(nil))
	return pkg, nil
}
