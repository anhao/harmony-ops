// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package sideload

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"harmony-ops/internal/project"
)

type Plan struct {
	Root              string `json:"harmonyRoot"`
	Product           string `json:"product"`
	BundleName        string `json:"bundleName"`
	CertificateSHA256 string `json:"certificateSHA256"`
}

func Check(info project.Info, product string) (Plan, error) {
	material, err := info.PCSigning(product)
	if err != nil {
		return Plan{}, err
	}
	bundle := info.Products[product]
	fingerprint, err := checkIdentity(material.Profile, material.Certpath, bundle, false)
	if err != nil {
		return Plan{}, err
	}
	return Plan{info.HarmonyRoot, product, bundle, fingerprint}, nil
}

func (p Plan) outputs(file string) (map[string]os.FileInfo, error) {
	result := make(map[string]os.FileInfo)
	if file != "" {
		stat, err := os.Stat(file)
		if err == nil {
			result[file] = stat
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		return result, nil
	}
	dir := filepath.Join(p.Root, "build", "outputs", p.Product)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && filepath.Ext(e.Name()) == ".app" && !strings.HasSuffix(e.Name(), "-unsigned.app") {
			stat, err := e.Info()
			if err != nil {
				return nil, err
			}
			result[filepath.Join(dir, e.Name())] = stat
		}
	}
	return result, nil
}

// Build runs only the selected product. Never pick the newest file from
// another build or pass unfiltered Hvigor logs (which can include secrets).
func (p Plan) Build(ctx context.Context, hvigor, file, jar string) (Package, error) {
	jar, err := signTool(jar)
	if err != nil {
		return Package{}, err
	}
	if file != "" && filepath.Ext(file) != ".app" {
		return Package{}, errors.New("--file must point to the expected .app output")
	}
	if filepath.Base(hvigor) != hvigor {
		hvigor, err = filepath.Abs(hvigor)
		if err != nil {
			return Package{}, err
		}
	}
	before, err := p.outputs(file)
	if err != nil {
		return Package{}, err
	}
	cmd := exec.CommandContext(ctx, hvigor, "assembleApp", "--mode", "project", "-p", "product="+p.Product, "-p", "buildMode=release")
	cmd.Dir = p.Root
	if err := cmd.Run(); err != nil {
		return Package{}, fmt.Errorf("Hvigor assembleApp failed (check --hvigorw, installerMode and signing in DevEco Studio): %w", err)
	}
	after, err := p.outputs(file)
	if err != nil {
		return Package{}, err
	}
	var output string
	for path, stat := range after {
		if old := before[path]; old != nil && os.SameFile(old, stat) && old.ModTime().Equal(stat.ModTime()) && old.Size() == stat.Size() {
			continue
		}
		if output != "" {
			return Package{}, errors.New("multiple new .app files: specify the intended build output with --file")
		}
		output = path
	}
	if output == "" {
		return Package{}, errors.New("no new .app in selected output: check --file or verify an existing build with sideload install --file")
	}
	pkg, err := Verify(ctx, output, jar)
	if err != nil {
		return Package{}, err
	}
	if pkg.BundleName != p.BundleName || pkg.CertificateSHA256 != p.CertificateSHA256 {
		return Package{}, errors.New("built installer differs from the selected product or Developer ID certificate")
	}
	return pkg, nil
}
