// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/titanous/json5"

	"harmony-ops/internal/project"
)

type moduleConfig struct {
	Module struct {
		Name               string   `json:"name"`
		Type               string   `json:"type"`
		DeviceTypes        []string `json:"deviceTypes"`
		RequestPermissions []struct {
			Name string `json:"name"`
		} `json:"requestPermissions"`
	} `json:"module"`
}

type appConfig struct {
	App struct {
		BundleName  string `json:"bundleName"`
		VersionName string `json:"versionName"`
		VersionCode *int64 `json:"versionCode"`
	} `json:"app"`
}

type projectState struct {
	info             project.Info
	permissions      []string
	modules          []moduleConfig
	app              appConfig
	uniAppConfigOnly bool
	hasMainSource    bool
	hasTestDir       bool
}

func inspectProject(opts Options) (projectState, error) {
	info, err := project.Detect(opts.Root, opts.HarmonyDir)
	if err != nil {
		return projectState{info: info}, err
	}
	if !info.Detected {
		return projectState{}, errors.New("no HarmonyOS project detected")
	}

	state := projectState{info: info}
	state.uniAppConfigOnly = info.Framework == "uniapp" && filepath.Base(info.ManifestPath) == "manifest.json"
	appPath := filepath.Join(info.HarmonyRoot, "AppScope", "app.json5")
	if state.uniAppConfigOnly && info.HarmonyRoot != "" {
		// Only a missing native manifest is expected. Do not hide an unreadable
		// file, a broken symlink or an app.json5 directory behind the fallback.
		if _, err := os.Lstat(appPath); !errors.Is(err, os.ErrNotExist) {
			return state, fmt.Errorf("cannot use uni-app configuration with inaccessible native manifest %s", appPath)
		}
	}
	if state.uniAppConfigOnly {
		var manifest struct {
			VersionName string       `json:"versionName"`
			VersionCode json5.Number `json:"versionCode"`
		}
		if err := readJSON5(info.ManifestPath, &manifest); err != nil {
			return state, fmt.Errorf("read uni-app manifest.json: %w", err)
		}
		state.app.App.BundleName = info.BundleName
		state.app.App.VersionName = strings.TrimSpace(manifest.VersionName)
		if manifest.VersionCode != "" {
			code, err := manifest.VersionCode.Int64()
			if err != nil || code < 0 || code > 2147483647 {
				return state, errors.New("uni-app manifest.json versionCode must be an integer in [0, 2147483647]")
			}
			state.app.App.VersionCode = &code
		}
	} else if info.HarmonyRoot == "" {
		return state, errors.New("missing native HarmonyOS project root")
	} else if err := readJSON5(appPath, &state.app); err != nil {
		return state, fmt.Errorf("read AppScope/app.json5: %w", err)
	}
	if info.HarmonyRoot == "" {
		return state, nil // uni-app before harmony-configs/ has been generated
	}
	if err := state.readModuleConfigs(); err != nil {
		return state, err
	}
	permissionSet := map[string]bool{}
	for _, m := range state.modules {
		for _, p := range m.Module.RequestPermissions {
			name := strings.TrimSpace(p.Name)
			if name == "" {
				return state, errors.New("module.requestPermissions entry is missing its name")
			}
			permissionSet[name] = true
		}
	}
	for name := range permissionSet {
		state.permissions = append(state.permissions, name)
	}
	sort.Strings(state.permissions)
	return state, nil
}

func (state *projectState) readModuleConfigs() error {
	harmonyRoot := state.info.HarmonyRoot
	err := walkProject(harmonyRoot, true, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "ohosTest" && filepath.Base(filepath.Dir(path)) == "src" {
				state.hasTestDir = true
			}
			if path != harmonyRoot && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if state.uniAppConfigOnly && !state.hasMainSource && releaseSource(path) && isMainSource(path, harmonyRoot) {
			state.hasMainSource = true
		}
		if d.Name() != "module.json5" || !isModuleManifest(path, harmonyRoot) {
			return nil
		}
		var cfg moduleConfig
		if readErr := readJSON5(path, &cfg); readErr != nil {
			return fmt.Errorf("read %s: %w", path, readErr)
		}
		if strings.TrimSpace(cfg.Module.Name) == "" {
			return fmt.Errorf("module manifest %s has no module.name", path)
		}
		state.modules = append(state.modules, cfg)
		return nil
	})
	sort.Slice(state.modules, func(i, j int) bool { return state.modules[i].Module.Name < state.modules[j].Module.Name })
	return err
}

func isModuleManifest(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && strings.HasSuffix("/"+filepath.ToSlash(rel), "/src/main/module.json5")
}

func readJSON5(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if json5.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), dest) != nil {
		return errors.New("invalid JSON5 or configuration field type")
	}
	return nil
}

func projectCheck(state projectState) Check {
	if state.uniAppConfigOnly {
		if state.app.App.BundleName == "" {
			return Check{ID: "project.identity", Category: "project", Status: StatusFail,
				Title: "uni-app manifest.json is missing the HarmonyOS bundleName"}
		}
		if state.app.App.VersionName == "" || state.app.App.VersionCode == nil {
			return Check{ID: "project.identity", Category: "project", Status: StatusSkip,
				Title: "uni-app manifest.json does not declare complete version metadata"}
		}
		return Check{ID: "project.identity", Category: "project", Status: StatusPass,
			Title: "uni-app manifest.json declares the HarmonyOS bundle name and version"}
	}
	if len(state.modules) == 0 {
		return Check{
			ID:             "project.modules",
			Category:       "project",
			Status:         StatusFail,
			Title:          "No main module manifest was found",
			Detail:         "Expected at least one */src/main/module.json5.",
			Recommendation: "Confirm the HarmonyOS project root and module layout before packaging.",
		}
	}
	code := state.app.App.VersionCode
	if strings.TrimSpace(state.app.App.BundleName) == "" || strings.TrimSpace(state.app.App.VersionName) == "" || code == nil || *code < 0 || *code > 2147483647 {
		return Check{
			ID:             "project.identity",
			Category:       "project",
			Status:         StatusFail,
			Title:          "Application identity or version metadata is missing or invalid",
			Recommendation: "Set bundleName, versionName and an integer versionCode in [0, 2147483647] in AppScope/app.json5.",
		}
	}
	return Check{
		ID:       "project.identity",
		Category: "project",
		Status:   StatusPass,
		Title:    "Project identity and module manifests are readable",
		Detail:   fmt.Sprintf("%s %s (%d), %d main module(s)", state.app.App.BundleName, state.app.App.VersionName, *code, len(state.modules)),
	}
}
