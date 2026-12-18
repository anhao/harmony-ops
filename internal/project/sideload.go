// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// LocalSigning contains only the public material needed to check a PC product.
// Do not decode passwords or expose the full signing configuration.
type LocalSigning struct {
	Certpath, Profile, StoreFile string
}

func (info Info) PCSigning(product string) (LocalSigning, error) {
	var build struct {
		App struct {
			Products []struct {
				Name, SigningConfig string
				BuildOption         struct {
					PackOptions struct{ InstallerMode bool }
				}
			}
			SigningConfigs []struct {
				Name     string
				Material LocalSigning
			}
		}
		Modules []struct {
			SrcPath string
			Targets []struct{ ApplyToProducts []string }
		}
	}
	if info.BuildProfilePath == "" {
		return LocalSigning{}, errors.New("need a HarmonyOS project with build-profile.json5 (check config harmony-dir)")
	}
	if err := readConfig(info.BuildProfilePath, &build); err != nil {
		return LocalSigning{}, err
	}
	var config string
	for _, p := range build.App.Products {
		if p.Name == product {
			if !p.BuildOption.PackOptions.InstallerMode {
				return LocalSigning{}, fmt.Errorf("set buildOption.packOptions.installerMode=true for product %q", product)
			}
			config = p.SigningConfig
		}
	}
	if info.Products[product] == "" || !filepath.IsLocal(product) || filepath.Base(product) != product || product == "." {
		return LocalSigning{}, errors.New("select a declared --product with a bundleName")
	}
	entry := false
	for _, m := range build.Modules {
		included := len(m.Targets) == 0
		for _, target := range m.Targets {
			if len(target.ApplyToProducts) == 0 || slices.Contains(target.ApplyToProducts, product) {
				included = true
			}
		}
		if !included {
			continue
		}
		path := filepath.Join(info.HarmonyRoot, m.SrcPath, "src", "main", "module.json5")
		var doc struct {
			Module struct {
				Type        string
				DeviceTypes []string
			}
		}
		if err := readConfig(path, &doc); err != nil {
			return LocalSigning{}, err
		}
		if doc.Module.Type == "entry" || doc.Module.Type == "feature" {
			if !slices.Contains(doc.Module.DeviceTypes, "2in1") {
				return LocalSigning{}, fmt.Errorf("%s: include 2in1 in module.deviceTypes", path)
			}
			entry = entry || doc.Module.Type == "entry"
		}
	}
	if !entry {
		return LocalSigning{}, errors.New("no 2in1 entry module for selected product")
	}
	var material LocalSigning
	found := false
	for _, sc := range build.App.SigningConfigs {
		if config != "" && sc.Name == config {
			if found {
				return LocalSigning{}, errors.New("duplicate signingConfig for selected product")
			}
			material, found = sc.Material, true
		}
	}
	for _, field := range []*string{&material.Certpath, &material.Profile, &material.StoreFile} {
		if !filepath.IsAbs(*field) {
			*field = filepath.Join(info.HarmonyRoot, *field)
		}
		if stat, err := os.Stat(*field); err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 {
			return LocalSigning{}, errors.New("configure Developer ID signingConfig with readable certpath, profile and storeFile in DevEco Studio")
		}
	}
	return material, nil
}
