// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const projectSettingsFile = "project.json"

type ProjectSettings struct {
	AppID      string `json:"app_id,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
	HarmonyDir string `json:"harmony_dir,omitempty"`
}

func (s Store) ProjectSettingsPath() string {
	return filepath.Join(s.ProjectDir, projectSettingsFile)
}

func (s Store) LoadProjectSettings() (ProjectSettings, error) {
	path := s.ProjectSettingsPath()
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ProjectSettings{}, nil
	}
	if err != nil {
		return ProjectSettings{}, err
	}
	if !info.Mode().IsRegular() {
		return ProjectSettings{}, fmt.Errorf("expected regular file at %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ProjectSettings{}, err
	}
	var ps ProjectSettings
	if err := json.Unmarshal(data, &ps); err != nil {
		return ProjectSettings{}, fmt.Errorf("invalid project settings in %s: %w", path, err)
	}
	return ps, nil
}

func (s Store) SaveProjectSettings(ps ProjectSettings) (Location, error) {
	dir, err := s.Init(Project)
	if err != nil {
		return Location{}, err
	}
	data, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return Location{}, err
	}
	data = append(data, '\n')
	path := filepath.Join(dir, projectSettingsFile)
	if err := writePrivate(path, data, true); err != nil {
		return Location{}, err
	}
	return Location{Source: string(Project), Path: path}, nil
}

func (s Store) SetProjectSetting(key, value string) (ProjectSettings, Location, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return ProjectSettings{}, Location{}, fmt.Errorf("value for %s cannot be empty", key)
	}
	ps, err := s.LoadProjectSettings()
	if err != nil {
		return ProjectSettings{}, Location{}, err
	}
	switch key {
	case "app-id":
		ps.AppID = value
	case "project-id":
		ps.ProjectID = value
	case "harmony-dir":
		ps.HarmonyDir = value
	default:
		return ProjectSettings{}, Location{}, fmt.Errorf("unknown setting %q (use app-id, project-id or harmony-dir)", key)
	}
	loc, err := s.SaveProjectSettings(ps)
	return ps, loc, err
}

func (s Store) UnsetProjectSetting(key string) (ProjectSettings, Location, error) {
	ps, err := s.LoadProjectSettings()
	if err != nil {
		return ProjectSettings{}, Location{}, err
	}
	switch key {
	case "app-id":
		ps.AppID = ""
	case "project-id":
		ps.ProjectID = ""
	case "harmony-dir":
		ps.HarmonyDir = ""
	default:
		return ProjectSettings{}, Location{}, fmt.Errorf("unknown setting %q (use app-id, project-id or harmony-dir)", key)
	}
	loc, err := s.SaveProjectSettings(ps)
	return ps, loc, err
}
