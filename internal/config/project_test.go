// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"path/filepath"
	"testing"
)

func TestProjectSettings(t *testing.T) {
	root := t.TempDir()
	store := Store{
		ProjectDir: filepath.Join(root, ".harmony-ops"),
		GlobalDir:  filepath.Join(root, "global"),
	}

	ps, err := store.LoadProjectSettings()
	if err != nil || ps.AppID != "" {
		t.Fatalf("expected empty settings, got %+v (%v)", ps, err)
	}

	ps, loc, err := store.SetProjectSetting("app-id", "6917560123456789012")
	if err != nil || ps.AppID != "6917560123456789012" || loc.Source != "project" {
		t.Fatalf("set app-id failed: %+v %+v (%v)", ps, loc, err)
	}
	ps, _, err = store.SetProjectSetting("harmony-dir", "ohos")
	if err != nil || ps.HarmonyDir != "ohos" || ps.AppID != "6917560123456789012" {
		t.Fatalf("set harmony-dir failed: %+v (%v)", ps, err)
	}

	loaded, err := store.LoadProjectSettings()
	if err != nil || loaded != ps {
		t.Fatalf("load mismatch: %+v vs %+v (%v)", loaded, ps, err)
	}

	ps, _, err = store.UnsetProjectSetting("app-id")
	if err != nil || ps.AppID != "" || ps.HarmonyDir != "ohos" {
		t.Fatalf("unset failed: %+v (%v)", ps, err)
	}
}
