// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Info describes a detected HarmonyOS project layout, covering native DevEco Studio
// projects as well as cross-platform frameworks (Flutter, React Native, uni-app, etc.).
type Info struct {
	Detected         bool     `json:"detected"`
	Framework        string   `json:"framework"`
	Root             string   `json:"root"`
	HarmonyRoot      string   `json:"harmony_root,omitempty"`
	ManifestPath     string   `json:"manifest_path,omitempty"`
	BuildProfilePath string   `json:"build_profile_path,omitempty"`
	PACManifestPath  string   `json:"pac_manifest_path,omitempty"`
	BundleName       string   `json:"bundle_name,omitempty"`
	Products         Products `json:"products,omitempty"`
	Notes            []string `json:"notes,omitempty"`
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func hasNativeManifest(dir string) bool {
	return fileExists(filepath.Join(dir, "AppScope", "app.json5"))
}

// Detect inspects root (or an explicit harmonyDir override) to identify the HarmonyOS
// framework, manifest files, bundle name, and declared build products.
func Detect(root, harmonyDirOverride string) (Info, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return Info{}, err
	}
	info := Info{Root: absRoot, Framework: "unknown"}

	// Explicit override takes priority for custom monorepos.
	if strings.TrimSpace(harmonyDirOverride) != "" {
		hRoot := harmonyDirOverride
		if !filepath.IsAbs(hRoot) {
			hRoot = filepath.Join(absRoot, hRoot)
		}
		hRoot = filepath.Clean(hRoot)
		if !hasNativeManifest(hRoot) {
			return info, fmt.Errorf("configured harmony-dir %s does not contain AppScope/app.json5", hRoot)
		}
		info.Detected = true
		info.Framework = inferOuterFramework(absRoot, "custom")
		return populateNative(info, hRoot)
	}

	// 1. Native ArkTS / DevEco Studio project at root.
	if hasNativeManifest(absRoot) {
		info.Detected = true
		info.Framework = "native"
		return populateNative(info, absRoot)
	}

	// 2. Flutter for HarmonyOS: pubspec.yaml + ohos/.
	if fileExists(filepath.Join(absRoot, "pubspec.yaml")) {
		ohosDir := filepath.Join(absRoot, "ohos")
		if hasNativeManifest(ohosDir) {
			info.Detected = true
			info.Framework = "flutter"
			return populateNative(info, ohosDir)
		}
		if dirExists(ohosDir) {
			info.Detected = true
			info.Framework = "flutter"
			info.HarmonyRoot = ohosDir
			info.Notes = append(info.Notes, "found ohos/ directory without AppScope/app.json5")
			return info, nil
		}
	}

	// 3. uni-app / uni-app x: manifest.json or src/manifest.json.
	for _, rel := range []string{"manifest.json", filepath.Join("src", "manifest.json")} {
		manifestPath := filepath.Join(absRoot, rel)
		if fileExists(manifestPath) {
			if detected, ok, err := detectUniApp(info, absRoot, manifestPath); ok || err != nil {
				return detected, err
			}
		}
	}

	// 4. React Native for HarmonyOS (RNOH) or other cross-platform frameworks with standard subdirs.
	isRN := isReactNativeProject(absRoot)
	for _, sub := range []string{"harmony", "ohos", "harmonyos"} {
		candidate := filepath.Join(absRoot, sub)
		if hasNativeManifest(candidate) {
			info.Detected = true
			if isRN {
				info.Framework = "react-native"
			} else {
				info.Framework = "subproject"
			}
			return populateNative(info, candidate)
		}
		// Some RNOH templates nest the ArkTS project one level deeper under harmony/<appName>/AppScope/app.json5.
		if dirExists(candidate) {
			if nested := findNestedNativeRoot(candidate); nested != "" {
				info.Detected = true
				if isRN {
					info.Framework = "react-native"
				} else {
					info.Framework = "subproject"
				}
				return populateNative(info, nested)
			}
		}
	}

	return info, nil
}

func inferOuterFramework(absRoot, fallback string) string {
	if fileExists(filepath.Join(absRoot, "pubspec.yaml")) {
		return "flutter"
	}
	if fileExists(filepath.Join(absRoot, "manifest.json")) || fileExists(filepath.Join(absRoot, "src", "manifest.json")) {
		return "uniapp"
	}
	if isReactNativeProject(absRoot) {
		return "react-native"
	}
	return fallback
}

func isReactNativeProject(absRoot string) bool {
	pkgPath := filepath.Join(absRoot, "package.json")
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return false
	}
	s := string(data)
	return strings.Contains(s, `"react-native"`) || strings.Contains(s, `react-native-harmony`)
}

func findNestedNativeRoot(parent string) string {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return ""
	}
	var matches []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(parent, e.Name())
		if hasNativeManifest(dir) {
			matches = append(matches, dir)
		}
	}
	if len(matches) == 1 {
		return matches[0]
	}
	return ""
}

func populateNative(info Info, harmonyRoot string) (Info, error) {
	info.HarmonyRoot = harmonyRoot
	info.ManifestPath = filepath.Join(harmonyRoot, "AppScope", "app.json5")
	if bp := filepath.Join(harmonyRoot, "build-profile.json5"); fileExists(bp) {
		info.BuildProfilePath = bp
	}
	if pac := filepath.Join(harmonyRoot, "AppScope", "pac.json5"); fileExists(pac) {
		info.PACManifestPath = pac
	}
	bundle, products, err := readNativeProducts(harmonyRoot)
	if err != nil {
		return info, err
	}
	info.BundleName = bundle
	info.Products = products
	return info, nil
}

func detectUniApp(info Info, absRoot, manifestPath string) (Info, bool, error) {
	var manifest struct {
		Name       string `json:"name"`
		AppID      string `json:"appid"`
		AppHarmony struct {
			Distribute struct {
				BundleName string `json:"bundleName"`
			} `json:"distribute"`
		} `json:"app-harmony"`
		AppPlus struct {
			Distribute struct {
				Harmony struct {
					BundleName string `json:"bundleName"`
				} `json:"harmony"`
			} `json:"distribute"`
		} `json:"app-plus"`
	}
	if err := readConfig(manifestPath, &manifest); err != nil {
		// If manifest.json is not valid JSON5, don't block other detections unless harmony-configs exists.
		if !dirExists(filepath.Join(absRoot, "harmony-configs")) {
			return info, false, nil
		}
		return info, true, err
	}

	harmonyConfigs := filepath.Join(absRoot, "harmony-configs")
	hasHarmonyConfigs := dirExists(harmonyConfigs)
	bundleFromManifest := strings.TrimSpace(manifest.AppHarmony.Distribute.BundleName)
	if bundleFromManifest == "" {
		bundleFromManifest = strings.TrimSpace(manifest.AppPlus.Distribute.Harmony.BundleName)
	}

	// Distinguish uni-app projects from generic PWA manifest.json files.
	isUniApp := hasHarmonyConfigs || bundleFromManifest != "" || strings.HasPrefix(manifest.AppID, "__UNI__") || fileExists(filepath.Join(absRoot, "pages.json")) || fileExists(filepath.Join(absRoot, "src", "pages.json"))
	if !isUniApp {
		return info, false, nil
	}

	info.Detected = true
	info.Framework = "uniapp"
	info.ManifestPath = manifestPath
	info.BundleName = bundleFromManifest

	if hasHarmonyConfigs {
		info.HarmonyRoot = harmonyConfigs
		// pac-init can create the privacy manifest before a native project is generated.
		if pac := filepath.Join(harmonyConfigs, "AppScope", "pac.json5"); fileExists(pac) {
			info.PACManifestPath = pac
		}
		if hasNativeManifest(harmonyConfigs) {
			info.ManifestPath = filepath.Join(harmonyConfigs, "AppScope", "app.json5")
			bundle, products, err := readNativeProducts(harmonyConfigs)
			if err != nil {
				return info, true, err
			}
			if bundle != "" {
				info.BundleName = bundle
			}
			if len(products) > 0 {
				info.Products = products
			}
			if bp := filepath.Join(harmonyConfigs, "build-profile.json5"); fileExists(bp) {
				info.BuildProfilePath = bp
			}
		} else if bp := filepath.Join(harmonyConfigs, "build-profile.json5"); fileExists(bp) {
			info.BuildProfilePath = bp
			products, err := readProductsWithFallbackBundle(bp, info.BundleName)
			if err != nil {
				return info, true, err
			}
			info.Products = products
		}
	}

	if len(info.Products) == 0 && info.BundleName != "" {
		info.Products = Products{"default": info.BundleName, "release": info.BundleName}
	}
	if info.BundleName == "" {
		info.Notes = append(info.Notes, "uni-app manifest.json found, but app-harmony.distribute.bundleName is not set yet")
	}
	return info, true, nil
}

func readProductsWithFallbackBundle(buildProfilePath, fallbackBundle string) (Products, error) {
	var build struct {
		App struct {
			Products []struct{ Name, BundleName string }
		}
	}
	if err := readConfig(buildProfilePath, &build); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	products := Products{}
	if len(build.App.Products) == 0 {
		if fallbackBundle != "" {
			products["default"] = fallbackBundle
		}
		return products, nil
	}
	for _, p := range build.App.Products {
		if _, exists := products[p.Name]; exists || p.Name == "" {
			return nil, fmt.Errorf("missing or duplicate HarmonyOS product name %q", p.Name)
		}
		bundle := p.BundleName
		if bundle == "" {
			bundle = fallbackBundle
		}
		products[p.Name] = bundle
	}
	return products, nil
}
