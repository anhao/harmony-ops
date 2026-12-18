// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"harmony-ops/internal/config"
	"harmony-ops/internal/signing"
)

type ProfileFiles struct {
	config.Location
	BindingPath string `json:"bindingPath"`
}

// A configured .cer may include its issuing chain. Prefer that file for builds.
// When only the Profile is available, retain its signed certificate verbatim.
// Developer ID Profiles must not implicitly fall back to AppGallery's production.cer.
func (p ProfileArtifact) buildCertificate(s config.Store, name string) ([]byte, string, error) {
	if name != "" {
		location, err := s.Resolve("certificate", name)
		if err != nil {
			return nil, "", err
		}
		data, err := os.ReadFile(location.Path)
		return data, p.CertificateSHA256, err
	}
	if p.DistributionType == "developer_id" {
		if p.CertID != "" {
			if location, err := s.Resolve("certificate", p.CertID+".cer"); err == nil {
				data, err := os.ReadFile(location.Path)
				return data, p.CertificateSHA256, err
			}
		}
		return p.embeddedCertificate, "embedded-" + p.CertificateSHA256, nil
	}
	if p.Type == "release" {
		location, err := s.Resolve("certificate", "")
		if err == nil {
			data, err := os.ReadFile(location.Path)
			return data, p.CertificateSHA256, err
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, "", err
		}
	}
	return p.embeddedCertificate, "embedded-" + p.CertificateSHA256, nil
}

func SaveProfileFiles(s config.Store, scope config.Scope, p ProfileArtifact, certificate string) (ProfileFiles, error) {
	var files ProfileFiles
	data, key, err := p.buildCertificate(s, certificate)
	if err != nil {
		return files, err
	}
	leaf, err := signing.Leaf(data)
	if err != nil {
		return files, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(leaf.Raw)) != p.CertificateSHA256 {
		return files, errors.New("Profile is bound to a different signing certificate")
	}

	// Publish the binding last. A retry reuses identical artifacts and a
	// conflict leaves any previously published build binding intact.
	profile, err := s.SaveProfile(scope, p.ID, p.Data)
	if err != nil {
		return files, err
	}
	cert, err := s.SaveCertificate(scope, key, data)
	if err != nil {
		return files, err
	}
	binding := struct {
		ProfileArtifact
		Profile  string `json:"profile"`
		CertPath string `json:"certpath"`
	}{p, filepath.Base(profile.Path), "../certificates/" + filepath.Base(cert.Path)}
	encoded, err := json.MarshalIndent(binding, "", "  ")
	if err != nil {
		return files, err
	}
	manifest, err := s.Import(scope, "profile", p.ID+".json", append(encoded, '\n'), true)
	if err != nil {
		return files, err
	}
	return ProfileFiles{profile, manifest.Path}, nil
}
