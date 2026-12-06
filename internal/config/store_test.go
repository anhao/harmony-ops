// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestScopeResolution(t *testing.T) {
	s := Store{filepath.Join(t.TempDir(), ".harmony-ops"), filepath.Join(t.TempDir(), ".harmony-ops")}
	asset := func(scope Scope, kind, name string) Location {
		t.Helper()
		l, err := s.Import(scope, kind, name, []byte(string(scope)), false)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	check := func(kind, name string, want Location) {
		t.Helper()
		got, err := s.Resolve(kind, name)
		if err != nil || got != want {
			t.Fatalf("resolve %s %q: %v %v", kind, name, got, err)
		}
	}
	for _, a := range []struct{ kind, name string }{{"service-account", ""}, {"certificate", "release.cer"}, {"profile", "app.p7b"}, {"keystore", "release.p12"}} {
		global := asset(Global, a.kind, a.name)
		check(a.kind, a.name, global)
		project := asset(Project, a.kind, a.name)
		check(a.kind, a.name, project)
		if err := os.Remove(project.Path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(t.TempDir(), "absent"), project.Path); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Resolve(a.kind, a.name); err == nil {
			t.Fatal("broken override selected a fallback")
		}
	}
	if _, err := s.Import(Project, "certificate", "../outside", []byte("invalid"), true); err == nil {
		t.Fatal("accepted path traversal")
	}
}

func TestConcurrentImport(t *testing.T) {
	s := Store{ProjectDir: filepath.Join(t.TempDir(), ".harmony-ops")}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, content := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Import(Project, "certificate", "release.cer", []byte(content), false)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("expected one winning import, got %d", success)
	}
	loc, err := s.Import(Project, "certificate", "release.cer", []byte("new"), true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(loc.Path)
	if err != nil || string(b) != "new" {
		t.Fatalf("replace: %v", err)
	}
}
