// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"harmony-ops/internal/apps"
	"harmony-ops/internal/config"
)

func TestDoctorUniAppPACWithoutNativeManifest(t *testing.T) {
	root := t.TempDir()
	opts := Options{Root: root, Store: config.Store{ProjectDir: filepath.Join(root, ".harmony-ops"), GlobalDir: t.TempDir()}}
	manifest := `{"app-harmony":{"distribute":{"bundleName":"com.example.notes"}}}`
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "harmony-configs", "AppScope")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	_, raw, err := apps.BuildPACManifest(apps.PACInitOptions{SpecialAPISpecs: []string{"preferences=Access preferences data in-app"}})
	if err != nil {
		t.Fatal(err)
	}
	pacPath := filepath.Join(dir, "pac.json5")
	for _, tc := range []struct {
		data []byte
		want string
	}{{raw, "valid"}, {[]byte("{}"), "invalid"}} {
		if err := os.WriteFile(pacPath, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		p := Run(opts).Project
		if !p.Detected || p.Framework != "uniapp" || p.PACManifestPath != pacPath || p.PACStatus != tc.want {
			t.Fatalf("expected PAC %s, got %+v", tc.want, p)
		}
	}
}
