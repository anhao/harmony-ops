// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package skill

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func testManager(t *testing.T, files fstest.MapFS) Manager {
	t.Helper()
	home := t.TempDir()
	return Manager{
		HomeDir:  home,
		StateDir: filepath.Join(home, ".harmony-ops"),
		Files:    files,
		Version:  "v0.2.0",
	}
}

func sampleFiles(desc string) fstest.MapFS {
	return fstest.MapFS{
		"harmony-ops/SKILL.md":                  {Data: []byte("---\nname: harmony-ops\ndescription: " + desc + "\n---\nbody\n")},
		"harmony-ops/references/credentials.md": {Data: []byte("# creds\n")},
		"harmony-ops/references/operations.md":  {Data: []byte("# ops\n")},
	}
}

func TestInstallSymlinkSyncAndStatus(t *testing.T) {
	mgr := testManager(t, sampleFiles("v1 desc"))
	for _, d := range []string{".claude", ".trae-cn", ".codebuddy"} {
		if err := os.MkdirAll(filepath.Join(mgr.HomeDir, d), 0755); err != nil {
			t.Fatal(err)
		}
	}

	// Auto discovers claude-code, trae-cn, codebuddy and links all to central store.
	rep, err := mgr.Install(InstallOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Targets) != 3 {
		t.Fatalf("expected 3 detected targets, got %+v", rep.Targets)
	}
	for _, tgt := range rep.Targets {
		if tgt.Mode != "symlink" || tgt.Status != "installed" {
			t.Fatalf("expected symlink installed, got %+v", tgt)
		}
		info, err := os.Lstat(tgt.Path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected symlink at %s: %v", tgt.Path, err)
		}
	}

	// Second install is idempotent.
	rep2, err := mgr.Install(InstallOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tgt := range rep2.Targets {
		if tgt.Status != "up_to_date" {
			t.Fatalf("expected up_to_date, got %+v", tgt)
		}
	}

	// Add stale reference to store and bump embedded SKILL.md description.
	stale := filepath.Join(mgr.StoreDir(), "references", "obsolete.md")
	if err := os.WriteFile(stale, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	mgr.Files = sampleFiles("v2 desc")
	mgr.Version = "v0.3.0"

	status, err := mgr.Status()
	if err != nil || status.StoreStatus != "outdated" {
		t.Fatalf("expected outdated status, got %+v (%v)", status, err)
	}

	// Sync updates central store once and all symlinked targets immediately read v2!
	synced, err := mgr.Sync()
	if err != nil || synced.StoreStatus != "updated" {
		t.Fatalf("expected updated sync, got %+v (%v)", synced, err)
	}
	for _, tgt := range synced.Targets {
		if tgt.Status != "updated" {
			t.Fatalf("expected updated target, got %+v", tgt)
		}
		gotSkill, err := os.ReadFile(filepath.Join(tgt.Path, "SKILL.md"))
		if err != nil || string(gotSkill) != string(mgr.Files.(fstest.MapFS)["harmony-ops/SKILL.md"].Data) {
			t.Fatalf("SKILL.md via symlink not updated at %s: %q (%v)", tgt.Path, string(gotSkill), err)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale reference was not pruned: %v", err)
	}
}

func TestCopyFallbackWhenSymlinkFails(t *testing.T) {
	oldSymlink := symlinkFunc
	symlinkFunc = func(oldname, newname string) error { return errors.New("symlinks disabled") }
	t.Cleanup(func() { symlinkFunc = oldSymlink })

	mgr := testManager(t, sampleFiles("v1"))
	rep, err := mgr.Install(InstallOptions{Agents: []string{"claude-code"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Targets) != 1 || rep.Targets[0].Mode != "copy" || rep.Targets[0].Status != "installed" {
		t.Fatalf("expected copy fallback, got %+v", rep)
	}

	// Sync updates copy targets too.
	mgr.Files = sampleFiles("v2")
	synced, err := mgr.Sync()
	if err != nil || len(synced.Targets) != 1 || synced.Targets[0].Status != "updated" || synced.Targets[0].Mode != "copy" {
		t.Fatalf("expected copy sync update, got %+v (%v)", synced, err)
	}
	got, err := os.ReadFile(filepath.Join(rep.Targets[0].Path, "SKILL.md"))
	if err != nil || string(got) != string(mgr.Files.(fstest.MapFS)["harmony-ops/SKILL.md"].Data) {
		t.Fatalf("copy target not updated: %q (%v)", string(got), err)
	}

	// When symlink works again, --force converts copied directory to symlink.
	symlinkFunc = oldSymlink
	converted, err := mgr.Install(InstallOptions{Agents: []string{"claude-code"}, Force: true})
	if err != nil || len(converted.Targets) != 1 || converted.Targets[0].Mode != "symlink" {
		t.Fatalf("expected conversion to symlink with --force, got %+v (%v)", converted, err)
	}
}

func TestProjectScopeAndDeduplication(t *testing.T) {
	mgr := testManager(t, sampleFiles("desc"))
	proj := t.TempDir()

	// Both codex and cursor map to .agents/skills/harmony-ops in project scope;
	// claude-code maps to .claude/skills/harmony-ops.
	rep, err := mgr.Install(InstallOptions{
		Agents:  []string{"codex", "cursor", "claude-code"},
		Project: proj,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Targets) != 2 {
		t.Fatalf("expected 2 deduplicated project targets, got %+v", rep.Targets)
	}
	wantAgents := filepath.Join(proj, ".agents", "skills", SkillName)
	wantClaude := filepath.Join(proj, ".claude", "skills", SkillName)
	if rep.Targets[0].Path != wantAgents || rep.Targets[1].Path != wantClaude {
		t.Fatalf("unexpected project paths: %+v", rep.Targets)
	}
	if len(rep.Targets[0].Agents) != 2 {
		t.Fatalf("expected both codex and cursor recorded on shared path: %+v", rep.Targets[0])
	}
}

func TestExistingDirAndExternalSymlinkProtectedWithoutForce(t *testing.T) {
	mgr := testManager(t, sampleFiles("new"))

	// Unmanaged existing directory is skipped unless --force.
	existing := filepath.Join(mgr.HomeDir, ".claude", "skills", SkillName)
	if err := os.MkdirAll(existing, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "SKILL.md"), []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	rep, err := mgr.Install(InstallOptions{Agents: []string{"claude-code"}})
	if err != nil || len(rep.Targets) != 1 || rep.Targets[0].Status != "skipped_existing" {
		t.Fatalf("expected skipped_existing, got %+v (%v)", rep, err)
	}

	// External symlink (e.g. dev repo symlink) is skipped unless --force.
	realDir := filepath.Join(t.TempDir(), "repo-skill")
	if err := os.MkdirAll(realDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "SKILL.md"), []byte("dev"), 0644); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(mgr.HomeDir, ".agents", "skills", SkillName)
	if err := os.MkdirAll(filepath.Dir(linkDir), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	rep2, err := mgr.Install(InstallOptions{Agents: []string{"codex"}})
	if err != nil || len(rep2.Targets) != 1 || rep2.Targets[0].Status != "skipped_symlink" {
		t.Fatalf("expected skipped_symlink, got %+v (%v)", rep2, err)
	}
	got, _ := os.ReadFile(filepath.Join(realDir, "SKILL.md"))
	if string(got) != "dev" {
		t.Fatalf("external symlink target modified: %q", string(got))
	}
}

func TestPathMutuallyExclusiveWithAgentAndProject(t *testing.T) {
	mgr := testManager(t, sampleFiles("desc"))
	if _, err := mgr.Install(InstallOptions{Agents: []string{"cursor"}, Path: t.TempDir()}); err == nil {
		t.Fatal("expected error combining --path and --agent")
	}
	if _, err := mgr.Install(InstallOptions{Project: t.TempDir(), Path: t.TempDir()}); err == nil {
		t.Fatal("expected error combining --path and --project")
	}
}

func TestUninstallRemovesSymlinkWithoutTouchingStore(t *testing.T) {
	mgr := testManager(t, sampleFiles("desc"))
	custom := filepath.Join(t.TempDir(), "custom-skill")
	if _, err := mgr.Install(InstallOptions{Path: custom}); err != nil {
		t.Fatal(err)
	}
	rep, err := mgr.Uninstall(UninstallOptions{All: true})
	if err != nil || len(rep.Targets) != 1 || rep.Targets[0].Status != "uninstalled" {
		t.Fatalf("unexpected uninstall report: %+v (%v)", rep, err)
	}
	if _, err := os.Lstat(custom); !os.IsNotExist(err) {
		t.Fatalf("symlink should have been removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mgr.StoreDir(), "SKILL.md")); err != nil {
		t.Fatalf("store should remain intact: %v", err)
	}
}

func TestUninstallMixedProjectPreservesManualSkill(t *testing.T) {
	mgr := testManager(t, sampleFiles("current"))
	project := t.TempDir()
	manual := filepath.Join(project, ".agents", "skills", SkillName)
	managed := filepath.Join(project, ".claude", "skills", SkillName)
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"SKILL.md", "references/operations.md"} {
		if err := writeAtomic(filepath.Join(manual, rel), []byte("custom")); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := mgr.Install(InstallOptions{Project: project})
	if err != nil || len(rep.Targets) != 2 {
		t.Fatalf("install: %+v (%v)", rep, err)
	}
	rep, err = mgr.Sync()
	if err != nil || len(rep.Targets) != 1 || rep.Targets[0].Path != managed {
		t.Fatalf("only the Claude Skill should be managed: %+v (%v)", rep, err)
	}
	rep, err = mgr.Uninstall(UninstallOptions{Project: project})
	if err != nil || len(rep.Targets) != 2 {
		t.Fatalf("uninstall: %+v (%v)", rep, err)
	}
	for _, target := range rep.Targets {
		if target.Registered || (target.Path == manual && target.Status != "skipped_unmanaged") ||
			(target.Path == managed && target.Status != "uninstalled") {
			t.Fatalf("unexpected uninstall result: %+v", target)
		}
	}
	for _, rel := range []string{"SKILL.md", "references/operations.md"} {
		got, err := os.ReadFile(filepath.Join(manual, rel))
		if err != nil || string(got) != "custom" {
			t.Fatalf("manual %s changed: %q (%v)", rel, got, err)
		}
	}
	if _, err := os.Lstat(managed); !os.IsNotExist(err) {
		t.Fatalf("managed Skill was not removed: %v", err)
	}
	if st, err := mgr.loadState(); err != nil || len(st.Paths) != 0 {
		t.Fatalf("stale registrations: %+v (%v)", st, err)
	}
}

func TestUninstallChecksTargetTypeAndOwnership(t *testing.T) {
	mgr := testManager(t, sampleFiles("current"))
	dir := t.TempDir()
	copyDir := filepath.Join(dir, "registered-copy")
	regular := filepath.Join(dir, "regular-file")
	external := filepath.Join(dir, "external-link")
	ours := filepath.Join(dir, "store-link")
	if err := writeAtomic(filepath.Join(copyDir, "SKILL.md"), []byte("previous version")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(regular, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, external); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mgr.StoreDir(), ours); err != nil {
		t.Fatal(err)
	}
	// A stale registration must not authorize deleting a replacement file or link.
	if err := mgr.saveState(state{Paths: []string{copyDir, regular, external}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, status string }{
		{copyDir, "uninstalled"}, {regular, "skipped_unmanaged"},
		{external, "skipped_symlink"}, {ours, "uninstalled"},
	} {
		rep, err := mgr.Uninstall(UninstallOptions{Path: tc.path})
		if err != nil || len(rep.Targets) != 1 || rep.Targets[0].Status != tc.status {
			t.Fatalf("uninstall %s: %+v (%v)", tc.path, rep, err)
		}
	}
	for _, path := range []string{copyDir, ours} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s was not removed: %v", path, err)
		}
	}
	if got, err := os.ReadFile(regular); err != nil || string(got) != "custom" {
		t.Fatalf("regular file changed: %q (%v)", got, err)
	}
	if got, err := os.Readlink(external); err != nil || got != dir {
		t.Fatalf("external symlink changed: %q (%v)", got, err)
	}
}

func TestAgentsListing(t *testing.T) {
	mgr := testManager(t, sampleFiles("desc"))
	for _, d := range []string{".codeartsdoer", ".workbuddy"} {
		if err := os.MkdirAll(filepath.Join(mgr.HomeDir, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := mgr.Agents("")
	if err != nil || rep.Count < 53 {
		t.Fatalf("expected 53+ supported agents, got %+v (%v)", rep.Count, err)
	}
	found := map[string]bool{}
	for _, a := range rep.Agents {
		if a.Name == "codearts-agent" || a.Name == "workbuddy" {
			found[a.Name] = true
			if !a.Detected {
				t.Fatalf("expected %s to be detected", a.Name)
			}
		}
	}
	for _, name := range []string{"codearts-agent", "workbuddy"} {
		if !found[name] {
			t.Fatalf("%s missing from registry", name)
		}
	}
}
