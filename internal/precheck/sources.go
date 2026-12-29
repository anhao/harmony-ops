// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Prefer the module roots selected by Hvigor. Without this list (e.g. a
// partially generated native project), fall back to the conventional layout.
func moduleRoots(root string) []string {
	var profile struct {
		Modules []struct{ SrcPath string } `json:"modules"`
	}
	if readJSON5(filepath.Join(root, "build-profile.json5"), &profile) != nil {
		return []string{root}
	}
	var dirs []string
	for _, module := range profile.Modules {
		if module.SrcPath == "" || !filepath.IsLocal(module.SrcPath) {
			return []string{root}
		}
		dir := filepath.Join(root, module.SrcPath)
		if dir == root {
			return []string{root}
		}
		dirs = append(dirs, dir)
	}
	if len(dirs) == 0 {
		return []string{root}
	}
	return dedupe(dirs)
}

// Walk the same main/test trees for module discovery, sources and device tests.
// Keep legitimate business subdirectories (e.g. src/main/ets/cache) visible.
func walkProject(root string, tests bool, visit fs.WalkDirFunc) error {
	for _, dir := range moduleRoots(root) {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() && path != dir {
				if skipBuildOrDependencyDir(d.Name()) || (!tests && skipDir(d.Name())) {
					return filepath.SkipDir
				}
				if incidentalDir(d.Name()) && !isMainSource(path, dir) && !strings.Contains(filepath.ToSlash(path), "/src/ohosTest/") {
					return filepath.SkipDir
				}
			}
			return visit(path, d, err)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func incidentalDir(name string) bool {
	switch name {
	case "tmp", "temp", "cache", "out", "outputs", "intermediates", "generated", "test", "tests", "mock":
		return true
	}
	return false
}

func releaseSource(path string) bool {
	if !isSourceFile(path) {
		return false
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return !strings.HasSuffix(base, ".d") && !strings.HasSuffix(base, ".test") && !strings.HasSuffix(base, ".spec")
}

// Only inspect installed OHPM production dependencies of the project or its
// modules. Do not walk an entire package manager cache or follow links outside
// the project. Scanning their source is a hint, not proof of inclusion.
func walkReleaseSources(root string, visit func(string, []byte, bool)) []string {
	var unreadable []string
	unavailable := func(path string) {
		rel, _ := filepath.Rel(root, path)
		unreadable = append(unreadable, filepath.ToSlash(rel))
	}
	read := func(path string, d fs.DirEntry, dependency bool) {
		if !d.Type().IsRegular() {
			unavailable(path)
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			unavailable(path)
			return
		}
		visit(path, data, dependency)
	}

	packages := []string{root}
	_ = walkProject(root, false, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			unavailable(path)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == "module.json5" && isModuleManifest(path, root) {
			packages = append(packages, filepath.Dir(filepath.Dir(filepath.Dir(path))))
		}
		if releaseSource(path) && isMainSource(path, root) {
			read(path, d, false)
		}
		return nil
	})

	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		unavailable(root)
		return dedupe(unreadable)
	}
	seen := map[string]bool{}
	for _, dir := range packages {
		seen[dir] = true
	}
	for _, dir := range dedupe(packages) {
		names, err := releaseDependencies(dir)
		if err != nil && !os.IsNotExist(err) {
			unavailable(filepath.Join(dir, "oh-package.json5"))
		}
		for _, name := range names {
			dep, err := installedDependency(root, canonicalRoot, dir, name)
			if err != nil {
				unavailable(filepath.Join(dir, "oh_modules", name))
				continue
			}
			if dep == "" || seen[dep] {
				continue
			}
			seen[dep] = true
			_ = filepath.WalkDir(dep, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					unavailable(path)
					return nil
				}
				if d.IsDir() {
					if path != dep && (skipDir(d.Name()) || (filepath.Dir(path) == dep && d.Name() != "src")) {
						return filepath.SkipDir
					}
					return nil
				}
				index := filepath.Dir(path) == dep && strings.EqualFold(strings.TrimSuffix(d.Name(), filepath.Ext(path)), "index")
				if releaseSource(path) && (isMainSource(path, dep) || index) {
					read(path, d, true)
				}
				return nil
			})
		}
	}
	return dedupe(unreadable)
}

func releaseDependencies(dir string) ([]string, error) {
	var deps struct{ Dependencies, DynamicDependencies map[string]any }
	if err := readJSON5(filepath.Join(dir, "oh-package.json5"), &deps); err != nil {
		return nil, err
	}
	var names []string
	for _, set := range []map[string]any{deps.Dependencies, deps.DynamicDependencies} {
		for name := range set {
			if fs.ValidPath(name) && name != "." && filepath.IsLocal(name) && !strings.Contains(name, "\\") {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return dedupe(names), nil
}

// OHPM commonly installs a symlink to oh_modules/.ohpm/.../oh_modules/name.
func installedDependency(root, canonicalRoot, dir, name string) (string, error) {
	for _, parent := range dedupe([]string{dir, root}) {
		dep, err := filepath.EvalSymlinks(filepath.Join(parent, "oh_modules", name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(canonicalRoot, dep)
		if err != nil || !filepath.IsLocal(rel) {
			return "", fs.ErrPermission
		}
		// A local file: dependency may resolve beside the active module,
		// outside oh_modules but still inside the project.
		return filepath.Join(root, rel), nil
	}
	return "", nil
}
