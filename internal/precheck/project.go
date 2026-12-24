// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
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
		VersionCode int64  `json:"versionCode"`
	} `json:"app"`
}

type projectState struct {
	info        project.Info
	permissions []string
	modules     []moduleConfig
	app         appConfig
}

func inspectProject(opts Options) (projectState, error) {
	info, err := project.Detect(opts.Root, opts.HarmonyDir)
	if err != nil {
		return projectState{}, err
	}
	if !info.Detected || info.HarmonyRoot == "" {
		return projectState{}, errors.New("no HarmonyOS project detected")
	}

	state := projectState{info: info}
	if err := readJSON5(filepath.Join(info.HarmonyRoot, "AppScope", "app.json5"), &state.app); err != nil {
		return projectState{}, fmt.Errorf("read AppScope/app.json5: %w", err)
	}
	modules, err := readModuleConfigs(info.HarmonyRoot)
	if err != nil {
		return projectState{}, err
	}
	state.modules = modules
	permissionSet := map[string]bool{}
	for _, m := range modules {
		for _, p := range m.Module.RequestPermissions {
			name := strings.TrimSpace(p.Name)
			if name != "" {
				permissionSet[name] = true
			}
		}
	}
	for name := range permissionSet {
		state.permissions = append(state.permissions, name)
	}
	sort.Strings(state.permissions)
	return state, nil
}

func readModuleConfigs(harmonyRoot string) ([]moduleConfig, error) {
	var modules []moduleConfig
	err := filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != harmonyRoot && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "module.json5" {
			return nil
		}
		slash := filepath.ToSlash(path)
		if !strings.Contains(slash, "/src/main/") && !strings.HasPrefix(slash, "src/main/") {
			return nil
		}
		var cfg moduleConfig
		if err := readJSON5(path, &cfg); err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if cfg.Module.Name == "" {
			return fmt.Errorf("module manifest %s has no module.name", path)
		}
		modules = append(modules, cfg)
		return nil
	})
	sort.Slice(modules, func(i, j int) bool { return modules[i].Module.Name < modules[j].Module.Name })
	return modules, err
}

func readJSON5(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json5.Unmarshal(data, dest)
}

func projectCheck(state projectState) Check {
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
	if state.app.App.BundleName == "" || state.app.App.VersionName == "" || state.app.App.VersionCode <= 0 {
		return Check{
			ID:             "project.identity",
			Category:       "project",
			Status:         StatusFail,
			Title:          "Application identity or version metadata is incomplete",
			Recommendation: "Set bundleName, versionName and a positive versionCode in AppScope/app.json5.",
		}
	}
	return Check{
		ID:       "project.identity",
		Category: "project",
		Status:   StatusPass,
		Title:    "Project identity and module manifests are readable",
		Detail:   fmt.Sprintf("%s %s (%d), %d main module(s)", state.app.App.BundleName, state.app.App.VersionName, state.app.App.VersionCode, len(state.modules)),
	}
}
