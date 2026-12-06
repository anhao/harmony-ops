// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package project reads the bundle identity used by HarmonyOS builds.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/titanous/json5"
)

func readConfig(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json5.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), dest); err != nil {
		// Build configuration can contain signing credentials.
		return fmt.Errorf("invalid JSON5 configuration in %s", path)
	}
	return nil
}

// Products maps each declared product to its effective bundle name.
type Products map[string]string

func readNativeProducts(root string) (string, Products, error) {
	var manifest struct {
		App struct{ BundleName string }
	}
	if err := readConfig(filepath.Join(root, "AppScope", "app.json5"), &manifest); err != nil {
		return "", nil, fmt.Errorf("read HarmonyOS application manifest from the project root: %w", err)
	}
	var build struct {
		App struct {
			Products []struct{ Name, BundleName string }
		}
	}
	err := readConfig(filepath.Join(root, "build-profile.json5"), &build)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", nil, err
	}
	products := Products{}
	if len(build.App.Products) == 0 {
		products["default"] = manifest.App.BundleName
	}
	for _, p := range build.App.Products {
		if _, exists := products[p.Name]; exists || p.Name == "" {
			return "", nil, fmt.Errorf("missing or duplicate HarmonyOS product name %q", p.Name)
		}
		bundle := p.BundleName
		if bundle == "" {
			bundle = manifest.App.BundleName
		}
		products[p.Name] = bundle
	}
	return manifest.App.BundleName, products, nil
}

func ReadProducts(root string) (Products, error) {
	if hasNativeManifest(root) {
		_, products, err := readNativeProducts(root)
		return products, err
	}
	info, err := Detect(root, "")
	if err != nil {
		return nil, err
	}
	if info.Detected && len(info.Products) > 0 {
		return info.Products, nil
	}
	_, products, err := readNativeProducts(root)
	return products, err
}

// Match uses the signed Profile type to disambiguate products that share a bundle.
func (products Products) Match(requested, profileType, signedBundle string) (string, error) {
	name := requested
	if name == "" {
		switch profileType {
		case "release":
			name = "release"
		case "debug":
			name = "default"
		default:
			return "", fmt.Errorf("specify --product for Profile type %q", profileType)
		}
	}
	bundle, exists := products[name]
	if !exists {
		return "", fmt.Errorf("project has no product %q; specify the intended --product", name)
	}
	if bundle == "" || bundle != signedBundle {
		return "", fmt.Errorf("signed Profile bundleName %q does not match project bundleName %q for product %q", signedBundle, bundle, name)
	}
	return name, nil
}
