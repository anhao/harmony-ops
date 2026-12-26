// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package skill installs and synchronizes the embedded harmony-ops AI Skill files
// across supported AI agents using a shared local store with symlink-first linking
// (falling back to copying when symlinks are unavailable).
package skill

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"harmony-ops/internal/distribution"
	"harmony-ops/internal/fsutil"
	"harmony-ops/skills"
)

const (
	SkillName = "harmony-ops"
	stateName = "skills.json"
	embedRoot = "harmony-ops"
)

// symlinkFunc is overridden in tests to exercise copy fallback behavior.
var symlinkFunc = os.Symlink

type Manager struct {
	HomeDir  string
	StateDir string
	Files    fs.FS
	Version  string
}

func Default() (Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Manager{}, err
	}
	return Manager{
		HomeDir:  home,
		StateDir: filepath.Join(home, ".harmony-ops"),
		Files:    skills.HarmonyOps,
		Version:  distribution.Version,
	}, nil
}

func (m Manager) StoreDir() string {
	return filepath.Join(m.StateDir, "skill-store", SkillName)
}

type InstallOptions struct {
	Agents  []string
	Project string
	Path    string
	Force   bool
}

type UninstallOptions struct {
	Agents  []string
	Project string
	Path    string
	All     bool
}

type TargetResult struct {
	Path       string   `json:"path"`
	Agents     []string `json:"agents,omitempty"`
	Mode       string   `json:"mode,omitempty"`
	Status     string   `json:"status"`
	Registered bool     `json:"registered"`
	Note       string   `json:"note,omitempty"`
}

type Report struct {
	Version     string         `json:"version"`
	StorePath   string         `json:"store_path,omitempty"`
	StoreStatus string         `json:"store_status,omitempty"`
	Targets     []TargetResult `json:"targets"`
}

type AgentInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	GlobalPath  string `json:"global_path"`
	ProjectPath string `json:"project_path"`
	Detected    bool   `json:"detected"`
}

type AgentsReport struct {
	Scope  string      `json:"scope"`
	Count  int         `json:"count"`
	Agents []AgentInfo `json:"agents"`
}

type state struct {
	Paths []string `json:"paths"`
}

func (st state) registeredPaths() map[string]bool {
	registered := make(map[string]bool, len(st.Paths))
	for _, p := range st.Paths {
		registered[filepath.Clean(p)] = true
	}
	return registered
}

type resolvedTarget struct {
	path   string
	agents []string
}

func (m Manager) resolveTargets(agents []string, project, directPath string) ([]resolvedTarget, error) {
	if directPath != "" && (len(agents) > 0 || project != "") {
		return nil, errors.New("--path cannot be combined with --agent or --project")
	}
	if directPath != "" {
		abs, err := filepath.Abs(directPath)
		if err != nil {
			return nil, err
		}
		return []resolvedTarget{{path: filepath.Clean(abs)}}, nil
	}

	var projectRoot string
	if project != "" {
		abs, err := filepath.Abs(project)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("project path is not a directory: %s", abs)
		}
		projectRoot = filepath.Clean(abs)
	}

	order := []string{}
	byPath := map[string]*resolvedTarget{}
	add := func(path, agentName string) {
		p := filepath.Clean(path)
		rt, ok := byPath[p]
		if !ok {
			rt = &resolvedTarget{path: p}
			byPath[p] = rt
			order = append(order, p)
		}
		if agentName != "" && !slices.Contains(rt.agents, agentName) {
			rt.agents = append(rt.agents, agentName)
		}
	}

	targetFor := func(a AgentSpec) string {
		if projectRoot != "" {
			return a.projectTarget(projectRoot)
		}
		return a.globalTarget(m.HomeDir)
	}

	if len(agents) == 0 {
		agents = []string{"auto"}
	}

	for _, raw := range agents {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		switch name {
		case "auto":
			matched := false
			for _, a := range SupportedAgents {
				detected := false
				if projectRoot != "" {
					detected = a.detectedProject(projectRoot)
				} else {
					detected = a.detectedGlobal(m.HomeDir)
				}
				if detected {
					add(targetFor(a), a.Name)
					matched = true
				}
			}
			if !matched {
				if projectRoot != "" {
					add(filepath.Join(projectRoot, ".agents", "skills", SkillName), "codex")
				} else {
					add(filepath.Join(m.HomeDir, ".agents", "skills", SkillName), "codex")
				}
			}
		case "all":
			for _, a := range SupportedAgents {
				if projectRoot != "" && isGenericProjectDir(a.ProjectSkillsDir) {
					continue
				}
				add(targetFor(a), a.Name)
			}
		default:
			spec, ok := lookupAgent(name)
			if !ok {
				return nil, fmt.Errorf("unknown agent %q (run 'harmony-ops skill agents' to see supported agents)", raw)
			}
			add(targetFor(spec), spec.Name)
		}
	}

	out := make([]resolvedTarget, 0, len(order))
	for _, p := range order {
		out = append(out, *byPath[p])
	}
	return out, nil
}

func (m Manager) embeddedFiles() (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(m.Files, embedRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(path, embedRoot+"/")
		if rel == path || !strings.HasSuffix(rel, ".md") {
			return nil
		}
		data, err := fs.ReadFile(m.Files, path)
		if err != nil {
			return err
		}
		files[rel] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := files["SKILL.md"]; !ok {
		return nil, errors.New("embedded skill is missing SKILL.md")
	}
	return files, nil
}

func (m Manager) loadState() (state, error) {
	data, err := os.ReadFile(filepath.Join(m.StateDir, stateName))
	if errors.Is(err, fs.ErrNotExist) {
		return state{}, nil
	}
	if err != nil {
		return state{}, err
	}
	var st state
	if err := json.Unmarshal(data, &st); err != nil {
		return state{}, err
	}
	return st, nil
}

func (m Manager) saveState(st state) error {
	if err := os.MkdirAll(m.StateDir, 0700); err != nil {
		return err
	}
	slices.Sort(st.Paths)
	st.Paths = slices.Compact(st.Paths)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(m.StateDir, ".skills-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(m.StateDir, stateName))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skill-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := fsutil.ChmodFile(tmp, 0644); err != nil {
		tmp.Close()
		return err
	}
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

func syncDir(dir string, files map[string][]byte) (changed bool, err error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	for rel, want := range files {
		dest := filepath.Join(dir, filepath.FromSlash(rel))
		existing, readErr := os.ReadFile(dest)
		if readErr == nil && bytes.Equal(existing, want) {
			continue
		}
		if err := writeAtomic(dest, want); err != nil {
			return false, err
		}
		changed = true
	}

	refDir := filepath.Join(dir, "references")
	entries, readDirErr := os.ReadDir(refDir)
	if readDirErr == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			rel := "references/" + entry.Name()
			if _, keep := files[rel]; !keep {
				if err := os.Remove(filepath.Join(refDir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return false, err
				}
				changed = true
			}
		}
	}
	return changed, nil
}

func dirContentStatus(dir string, files map[string][]byte) (string, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "outdated", nil
	}
	for rel, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, want) {
			return "outdated", nil
		}
	}
	refDir := filepath.Join(dir, "references")
	if entries, err := os.ReadDir(refDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
				if _, keep := files["references/"+entry.Name()]; !keep {
					return "outdated", nil
				}
			}
		}
	}
	return "up_to_date", nil
}

func linkPointsTo(linkPath, wantTarget string) (bool, error) {
	dest, err := os.Readlink(linkPath)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(linkPath), dest)
	}
	return filepath.Clean(dest) == filepath.Clean(wantTarget), nil
}

func (m Manager) ensureStore(files map[string][]byte) (string, bool, error) {
	storeDir := m.StoreDir()
	changed, err := syncDir(storeDir, files)
	return storeDir, changed, err
}

func linkOrCopy(storeDir, targetDir string, files map[string][]byte) (mode, note string, err error) {
	if err := os.MkdirAll(filepath.Dir(targetDir), 0755); err != nil {
		return "", "", err
	}
	if err := symlinkFunc(storeDir, targetDir); err == nil {
		return "symlink", "", nil
	}
	if _, err := syncDir(targetDir, files); err != nil {
		return "", "", err
	}
	return "copy", "symlink unavailable; copied files", nil
}

func (m Manager) Install(opts InstallOptions) (Report, error) {
	files, err := m.embeddedFiles()
	if err != nil {
		return Report{}, err
	}
	targets, err := m.resolveTargets(opts.Agents, opts.Project, opts.Path)
	if err != nil {
		return Report{}, err
	}
	storeDir, storeChanged, err := m.ensureStore(files)
	if err != nil {
		return Report{}, err
	}
	st, err := m.loadState()
	if err != nil {
		return Report{}, err
	}
	registered := st.registeredPaths()

	storeStatus := "up_to_date"
	if storeChanged {
		storeStatus = "updated"
	}
	report := Report{
		Version:     m.Version,
		StorePath:   storeDir,
		StoreStatus: storeStatus,
		Targets:     []TargetResult{},
	}
	stateChanged := false

	for _, t := range targets {
		dir := t.path
		info, statErr := os.Lstat(dir)
		if errors.Is(statErr, fs.ErrNotExist) {
			mode, note, err := linkOrCopy(storeDir, dir, files)
			if err != nil {
				return Report{}, err
			}
			if !registered[dir] {
				st.Paths = append(st.Paths, dir)
				registered[dir] = true
				stateChanged = true
			}
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Agents:     t.agents,
				Mode:       mode,
				Status:     "installed",
				Registered: true,
				Note:       note,
			})
			continue
		}
		if statErr != nil {
			return Report{}, statErr
		}

		if info.Mode()&os.ModeSymlink != 0 {
			ours, err := linkPointsTo(dir, storeDir)
			if err != nil {
				return Report{}, err
			}
			if ours {
				if !registered[dir] {
					st.Paths = append(st.Paths, dir)
					registered[dir] = true
					stateChanged = true
				}
				status := "up_to_date"
				if storeChanged {
					status = "updated"
				}
				report.Targets = append(report.Targets, TargetResult{
					Path:       dir,
					Agents:     t.agents,
					Mode:       "symlink",
					Status:     status,
					Registered: true,
				})
				continue
			}
			if !opts.Force {
				report.Targets = append(report.Targets, TargetResult{
					Path:       dir,
					Agents:     t.agents,
					Mode:       "symlink",
					Status:     "skipped_symlink",
					Registered: registered[dir],
					Note:       "target is a symlink to another location; pass --force to replace",
				})
				continue
			}
			if err := os.Remove(dir); err != nil {
				return Report{}, err
			}
			mode, note, err := linkOrCopy(storeDir, dir, files)
			if err != nil {
				return Report{}, err
			}
			if !registered[dir] {
				st.Paths = append(st.Paths, dir)
				registered[dir] = true
				stateChanged = true
			}
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Agents:     t.agents,
				Mode:       mode,
				Status:     "installed",
				Registered: true,
				Note:       note,
			})
			continue
		}

		// Existing regular directory or file.
		if !registered[dir] && !opts.Force {
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Agents:     t.agents,
				Mode:       "copy",
				Status:     "skipped_existing",
				Registered: false,
				Note:       "target already exists; pass --force to replace",
			})
			continue
		}

		if opts.Force {
			if err := os.RemoveAll(dir); err != nil {
				return Report{}, err
			}
			mode, note, err := linkOrCopy(storeDir, dir, files)
			if err != nil {
				return Report{}, err
			}
			if !registered[dir] {
				st.Paths = append(st.Paths, dir)
				registered[dir] = true
				stateChanged = true
			}
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Agents:     t.agents,
				Mode:       mode,
				Status:     "installed",
				Registered: true,
				Note:       note,
			})
			continue
		}

		// Previously registered copy directory without --force: keep copy mode and sync.
		changed, err := syncDir(dir, files)
		if err != nil {
			return Report{}, err
		}
		status := "up_to_date"
		if changed {
			status = "updated"
		}
		report.Targets = append(report.Targets, TargetResult{
			Path:       dir,
			Agents:     t.agents,
			Mode:       "copy",
			Status:     status,
			Registered: true,
		})
	}

	if stateChanged {
		if err := m.saveState(st); err != nil {
			return Report{}, err
		}
	}
	return report, nil
}

func (m Manager) Sync() (Report, error) {
	files, err := m.embeddedFiles()
	if err != nil {
		return Report{}, err
	}
	st, err := m.loadState()
	if err != nil {
		return Report{}, err
	}
	storeDir := m.StoreDir()
	_, storeStatErr := os.Lstat(storeDir)
	if len(st.Paths) == 0 && errors.Is(storeStatErr, fs.ErrNotExist) {
		return Report{Version: m.Version, StorePath: storeDir, StoreStatus: "missing", Targets: []TargetResult{}}, nil
	}

	storeDir, storeChanged, err := m.ensureStore(files)
	if err != nil {
		return Report{}, err
	}
	storeStatus := "up_to_date"
	if storeChanged {
		storeStatus = "updated"
	}
	report := Report{
		Version:     m.Version,
		StorePath:   storeDir,
		StoreStatus: storeStatus,
		Targets:     []TargetResult{},
	}

	for _, dir := range st.Paths {
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Status:     "missing",
				Registered: true,
				Note:       "directory removed; run 'harmony-ops skill install' to recreate",
			})
			continue
		}
		if err != nil {
			return Report{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			ours, err := linkPointsTo(dir, storeDir)
			if err != nil {
				return Report{}, err
			}
			if !ours {
				report.Targets = append(report.Targets, TargetResult{
					Path:       dir,
					Mode:       "symlink",
					Status:     "skipped_symlink",
					Registered: true,
					Note:       "target is a symlink to another location; left untouched",
				})
				continue
			}
			status := "up_to_date"
			if storeChanged {
				status = "updated"
			}
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Mode:       "symlink",
				Status:     status,
				Registered: true,
			})
			continue
		}
		changed, err := syncDir(dir, files)
		if err != nil {
			return Report{}, err
		}
		status := "up_to_date"
		if changed {
			status = "updated"
		}
		report.Targets = append(report.Targets, TargetResult{
			Path:       dir,
			Mode:       "copy",
			Status:     status,
			Registered: true,
		})
	}
	return report, nil
}

func (m Manager) Status() (Report, error) {
	files, err := m.embeddedFiles()
	if err != nil {
		return Report{}, err
	}
	st, err := m.loadState()
	if err != nil {
		return Report{}, err
	}
	storeDir := m.StoreDir()
	storeStatus, err := dirContentStatus(storeDir, files)
	if err != nil {
		return Report{}, err
	}

	registered := map[string]bool{}
	seen := map[string]bool{}
	var dirs []string
	for _, p := range st.Paths {
		p = filepath.Clean(p)
		registered[p] = true
		if !seen[p] {
			seen[p] = true
			dirs = append(dirs, p)
		}
	}
	for _, a := range SupportedAgents {
		d := filepath.Clean(a.globalTarget(m.HomeDir))
		if seen[d] {
			continue
		}
		if _, err := os.Lstat(d); err == nil {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}

	report := Report{
		Version:     m.Version,
		StorePath:   storeDir,
		StoreStatus: storeStatus,
		Targets:     []TargetResult{},
	}
	for _, dir := range dirs {
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Status:     "missing",
				Registered: registered[dir],
			})
			continue
		}
		if err != nil {
			return Report{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			ours, err := linkPointsTo(dir, storeDir)
			if err != nil {
				return Report{}, err
			}
			if ours {
				status := "up_to_date"
				if storeStatus != "up_to_date" {
					status = "outdated"
				}
				report.Targets = append(report.Targets, TargetResult{
					Path:       dir,
					Mode:       "symlink",
					Status:     status,
					Registered: registered[dir],
				})
			} else {
				report.Targets = append(report.Targets, TargetResult{
					Path:       dir,
					Mode:       "symlink",
					Status:     "external_symlink",
					Registered: registered[dir],
				})
			}
			continue
		}
		status, err := dirContentStatus(dir, files)
		if err != nil {
			return Report{}, err
		}
		report.Targets = append(report.Targets, TargetResult{
			Path:       dir,
			Mode:       "copy",
			Status:     status,
			Registered: registered[dir],
		})
	}
	return report, nil
}

func (m Manager) Uninstall(opts UninstallOptions) (Report, error) {
	files, err := m.embeddedFiles()
	if err != nil {
		return Report{}, err
	}
	st, err := m.loadState()
	if err != nil {
		return Report{}, err
	}
	var targetPaths []string
	if opts.All {
		targetPaths = append(targetPaths, st.Paths...)
	} else if len(opts.Agents) > 0 || opts.Project != "" || opts.Path != "" {
		resolved, err := m.resolveTargets(opts.Agents, opts.Project, opts.Path)
		if err != nil {
			return Report{}, err
		}
		for _, r := range resolved {
			targetPaths = append(targetPaths, r.path)
		}
	}
	if len(targetPaths) == 0 {
		return Report{}, errors.New("specify --agent, --path, --project, or --all to uninstall skills")
	}

	storeDir := m.StoreDir()
	registered := st.registeredPaths()
	removeSet := map[string]bool{}
	report := Report{Version: m.Version, StorePath: storeDir, Targets: []TargetResult{}}
	for _, dir := range targetPaths {
		dir = filepath.Clean(dir)
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			removeSet[dir] = true
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Status:     "missing",
				Registered: false,
			})
			continue
		}
		if err != nil {
			return Report{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			ours, err := linkPointsTo(dir, storeDir)
			if err != nil {
				return Report{}, err
			}
			if !ours {
				removeSet[dir] = true
				report.Targets = append(report.Targets, TargetResult{
					Path:       dir,
					Mode:       "symlink",
					Status:     "skipped_symlink",
					Registered: false,
					Note:       "target is a symlink to another location; left untouched",
				})
				continue
			}
			if err := os.Remove(dir); err != nil {
				return Report{}, err
			}
			removeSet[dir] = true
			report.Targets = append(report.Targets, TargetResult{
				Path:       dir,
				Mode:       "symlink",
				Status:     "uninstalled",
				Registered: false,
			})
			continue
		}
		// Discovery also finds manual installations. Unlike a link to our store,
		// a matching directory name alone does not identify a managed copy.
		if !registered[dir] || !info.IsDir() {
			removeSet[dir] = true
			report.Targets = append(report.Targets, TargetResult{
				Path:   dir,
				Status: "skipped_unmanaged",
				Note:   "target is not a registered Skill directory; left untouched",
			})
			continue
		}
		for rel := range files {
			_ = os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
		}
		_ = os.Remove(filepath.Join(dir, "references"))
		_ = os.Remove(dir)
		removeSet[dir] = true
		report.Targets = append(report.Targets, TargetResult{
			Path:       dir,
			Mode:       "copy",
			Status:     "uninstalled",
			Registered: false,
		})
	}

	var kept []string
	for _, p := range st.Paths {
		if !removeSet[filepath.Clean(p)] {
			kept = append(kept, p)
		}
	}
	if len(kept) != len(st.Paths) {
		st.Paths = kept
		if err := m.saveState(st); err != nil {
			return Report{}, err
		}
	}
	return report, nil
}

func (m Manager) Agents(project string) (AgentsReport, error) {
	scope := "global"
	var projectRoot string
	if project != "" {
		abs, err := filepath.Abs(project)
		if err != nil {
			return AgentsReport{}, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return AgentsReport{}, err
		}
		if !info.IsDir() {
			return AgentsReport{}, fmt.Errorf("project path is not a directory: %s", abs)
		}
		projectRoot = filepath.Clean(abs)
		scope = "project"
	}

	list := make([]AgentInfo, 0, len(SupportedAgents))
	for _, a := range SupportedAgents {
		detected := a.detectedGlobal(m.HomeDir)
		projPath := filepath.Join(filepath.FromSlash(a.ProjectSkillsDir), SkillName)
		if projectRoot != "" {
			detected = a.detectedProject(projectRoot)
			projPath = a.projectTarget(projectRoot)
		}
		list = append(list, AgentInfo{
			Name:        a.Name,
			DisplayName: a.DisplayName,
			GlobalPath:  a.globalTarget(m.HomeDir),
			ProjectPath: projPath,
			Detected:    detected,
		})
	}
	return AgentsReport{Scope: scope, Count: len(list), Agents: list}, nil
}
