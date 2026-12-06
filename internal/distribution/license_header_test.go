// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package distribution_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	goHeader   = "// Copyright 2026 anhao <im@alone88.cn>\n// SPDX-License-Identifier: Apache-2.0\n"
	hashHeader = "# Copyright 2026 anhao <im@alone88.cn>\n# SPDX-License-Identifier: Apache-2.0\n"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repository root containing go.mod")
		}
		dir = parent
	}
}

func TestLicenseHeaders(t *testing.T) {
	root := repoRoot(t)
	checked := 0

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "dist" || name == "bin" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}

		ext := filepath.Ext(name)
		var want string
		allowShebang := false
		switch ext {
		case ".go":
			want = goHeader
		case ".py", ".ps1":
			want = hashHeader
		case ".sh":
			want = hashHeader
			allowShebang = true
		default:
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := strings.ReplaceAll(string(data), "\r\n", "\n")
		if allowShebang && strings.HasPrefix(content, "#!") {
			if _, rest, ok := strings.Cut(content, "\n"); ok {
				content = rest
			}
		}
		rel, _ := filepath.Rel(root, path)
		if !strings.HasPrefix(content, want) {
			t.Errorf("%s is missing required copyright header:\n%s", rel, want)
		}
		checked++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no source files checked")
	}
}
