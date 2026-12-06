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

// Bundle reads the selected product's override, falling back to AppScope.
func Bundle(root, product string) (string, error) {
	var manifest struct {
		App struct{ BundleName string }
	}
	if err := readConfig(filepath.Join(root, "AppScope", "app.json5"), &manifest); err != nil {
		return "", fmt.Errorf("read HarmonyOS application manifest from the project root: %w", err)
	}
	var build struct {
		App struct {
			Products []struct{ Name, BundleName string }
		}
	}
	err := readConfig(filepath.Join(root, "build-profile.json5"), &build)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	bundle := manifest.App.BundleName
	found := false
	for _, p := range build.App.Products {
		if p.Name == product {
			if found {
				return "", fmt.Errorf("ambiguous product %q", product)
			}
			found = true
			if p.BundleName != "" {
				bundle = p.BundleName
			}
		}
	}
	if product == "" || (!found && (product != "default" || len(build.App.Products) > 0)) {
		return "", fmt.Errorf("unknown HarmonyOS product %q", product)
	}
	if bundle == "" {
		return "", fmt.Errorf("missing bundleName for product %q", product)
	}
	return bundle, nil
}
