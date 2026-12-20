// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upgrade

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"harmony-ops/internal/distribution"
	"harmony-ops/internal/skill"
)

func testArchive(t *testing.T, payload []byte, extra ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if runtime.GOOS == "windows" {
		zw := zip.NewWriter(&buf)
		files := append([]string{distribution.Binary()}, extra...)
		for _, name := range files {
			f, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(payload); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	files := append([]string{distribution.Binary()}, extra...)
	for _, name := range files {
		hdr := &tar.Header{Name: name, Mode: 0755, Size: int64(len(payload)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testExe(t *testing.T) (exe, lockPath string) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, distribution.Binary())
	if err := os.WriteFile(exe, []byte("old-binary"), 0755); err != nil {
		t.Fatal(err)
	}
	return exe, filepath.Join(dir, ".upgrade.lock")
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubSkillSync(t *testing.T) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	old := syncSkillsFunc
	syncSkillsFunc = func(ctx context.Context, exe string) (skill.Report, error) {
		calls.Add(1)
		return skill.Report{
			Version: "v0.10.0",
			Targets: []skill.TargetResult{{Path: "/tmp/skill", Status: "updated", Registered: true}},
		}, nil
	}
	t.Cleanup(func() { syncSkillsFunc = old })
	return &calls
}

func TestReleaseSourcesAndSkillSync(t *testing.T) {
	for _, source := range []string{"github", "atomgit"} {
		t.Run(source, func(t *testing.T) {
			exe, lockPath := testExe(t)
			syncCalls := stubSkillSync(t)
			tag := "v0.10.0"
			name := filename(tag)
			data := testArchive(t, []byte("new-binary-"+source))
			var downloads atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/SHA256SUMS":
					fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(data), name)
				case "/" + name:
					downloads.Add(1)
					w.Write(data)
				default:
					e, _ := endpoint(source)
					if "https://"+r.Host+r.URL.RequestURI() != e {
						http.Error(w, "incorrect release endpoint", 404)
						return
					}
					assets := []map[string]string{}
					for _, n := range []string{"SHA256SUMS", name} {
						assets = append(assets, map[string]string{"name": n, "browser_download_url": "https://assets.example/" + n})
					}
					json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
				}
			}))
			defer server.Close()
			old := client
			client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				r = r.Clone(r.Context())
				r.Host = r.URL.Host
				r.URL.Host = server.Listener.Addr().String()
				return server.Client().Transport.RoundTrip(r)
			})}
			defer func() { client = old }()

			ctx := context.Background()
			check, err := runFor(ctx, exe, "v0.9.0", lockPath, source, true, "")
			if err != nil || check.Status != "available" || downloads.Load() != 0 {
				t.Fatalf("check: %+v, %v", check, err)
			}
			result, err := runFor(ctx, exe, "v0.9.0", lockPath, source, false, "")
			if err != nil || result.Status != "updated" || result.Current != tag || len(result.Skills) != 1 {
				t.Fatalf("install: %+v, %v", result, err)
			}
			if syncCalls.Load() != 1 || downloads.Load() != 1 {
				t.Fatalf("unexpected counts: sync=%d downloads=%d", syncCalls.Load(), downloads.Load())
			}
			gotBin, err := os.ReadFile(exe)
			if err != nil || string(gotBin) != "new-binary-"+source {
				t.Fatalf("binary not replaced: %q (%v)", string(gotBin), err)
			}
			upToDate, err := runFor(ctx, exe, tag, lockPath, source, false, "")
			if err != nil || upToDate.Status != "up_to_date" {
				t.Fatalf("expected up_to_date: %+v, %v", upToDate, err)
			}
		})
	}
}

func TestAutoFallsBackFromAtomGitToGitHub(t *testing.T) {
	exe, lockPath := testExe(t)
	stubSkillSync(t)
	tag := "v0.10.0"
	name := filename(tag)
	data := testArchive(t, []byte("github-fallback-bin"))
	var atomgitHits, githubHits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "api.atomgit.com":
			atomgitHits.Add(1)
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
		case r.Host == "api.github.com":
			githubHits.Add(1)
			assets := []map[string]string{
				{"name": "SHA256SUMS", "browser_download_url": "https://assets.example/SHA256SUMS"},
				{"name": name, "browser_download_url": "https://assets.example/" + name},
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
		case r.URL.Path == "/SHA256SUMS":
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(data), name)
		case r.URL.Path == "/"+name:
			w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	old := client
	client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Host = r.URL.Host
		r.URL.Host = server.Listener.Addr().String()
		return server.Client().Transport.RoundTrip(r)
	})}
	defer func() { client = old }()

	res, err := runFor(context.Background(), exe, "v0.9.0", lockPath, "auto", false, "")
	if err != nil || res.Source != "github" || res.Status != "updated" {
		t.Fatalf("expected fallback to github, got %+v (%v)", res, err)
	}
	if atomgitHits.Load() != 1 || githubHits.Load() != 1 {
		t.Fatalf("expected atomgit then github, got atomgit=%d github=%d", atomgitHits.Load(), githubHits.Load())
	}
}

func TestHarmonyOSSignedInstallationRejectsUnsignedRelease(t *testing.T) {
	origOS := currentOS
	currentOS = func() string { return "ohos" }
	t.Cleanup(func() { currentOS = origOS })
	if runtime.GOOS == "windows" {
		t.Skip("ELF tar.gz upgrade guard applies to Unix/HarmonyOS archives")
	}
	exe, lockPath := testExe(t)
	signed := signedTestELF()
	if err := os.WriteFile(exe, signed, 0755); err != nil {
		t.Fatal(err)
	}
	stubSkillSync(t)
	tag := "v0.10.0"
	name := filename(tag)
	data := testArchive(t, []byte("unsigned-release-binary"))
	dir := t.TempDir()
	archive := filepath.Join(dir, name)
	if err := os.WriteFile(archive, data, 0600); err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name)
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := runFor(context.Background(), exe, "v0.9.0", lockPath, "", false, archive)
	if err == nil || !strings.Contains(err.Error(), "code signature") {
		t.Fatalf("expected code signature refusal, got %v", err)
	}
	got, readErr := os.ReadFile(exe)
	if readErr != nil || !bytes.Equal(got, signed) {
		t.Fatalf("signed installation was modified: %v", readErr)
	}
}

func TestHomebrewInstallPromptsBrewUpgrade(t *testing.T) {
	brewPath := "/opt/homebrew/Cellar/harmony-ops/0.2.0/bin/harmony-ops"
	_, err := runFor(context.Background(), brewPath, "v0.2.0", filepath.Join(t.TempDir(), "lock"), "auto", false, "")
	if err == nil || !strings.Contains(err.Error(), "brew upgrade harmony-ops") {
		t.Fatalf("expected brew upgrade guidance, got: %v", err)
	}
}

// signedTestELF returns a minimal ELF64 carrying a .codesign section so
// upgrade signature guards can be exercised without a real signed build.
func signedTestELF() []byte {
	strtab := []byte("\x00.text\x00.codesign\x00")
	shnum := 4
	shoff := 64
	strtabOff := shoff + shnum*64
	out := make([]byte, strtabOff+len(strtab))
	copy(out, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(out[16:], 2)
	binary.LittleEndian.PutUint16(out[18:], 183)
	binary.LittleEndian.PutUint32(out[20:], 1)
	binary.LittleEndian.PutUint64(out[40:], uint64(shoff))
	binary.LittleEndian.PutUint16(out[52:], 64)
	binary.LittleEndian.PutUint16(out[58:], 64)
	binary.LittleEndian.PutUint16(out[60:], uint16(shnum))
	binary.LittleEndian.PutUint16(out[62:], uint16(shnum-1))
	for i, nameOff := range []uint32{1, 7} {
		sh := uint64(shoff + (i+1)*64)
		binary.LittleEndian.PutUint32(out[sh:], nameOff)
		binary.LittleEndian.PutUint32(out[sh+4:], 1)
		binary.LittleEndian.PutUint64(out[sh+48:], 1)
	}
	shstr := uint64(shoff + (shnum-1)*64)
	binary.LittleEndian.PutUint32(out[shstr+4:], 3)
	binary.LittleEndian.PutUint64(out[shstr+24:], uint64(strtabOff))
	binary.LittleEndian.PutUint64(out[shstr+32:], uint64(len(strtab)))
	binary.LittleEndian.PutUint64(out[shstr+48:], 1)
	copy(out[strtabOff:], strtab)
	return out
}

func TestInvalidUpdatePreservesBinary(t *testing.T) {
	tag := "v1.0.0"
	for _, scenario := range []string{"bad checksum", "unexpected path", "duplicate binary"} {
		t.Run(scenario, func(t *testing.T) {
			exe, lockPath := testExe(t)
			stubSkillSync(t)
			var extra []string
			if scenario == "unexpected path" {
				extra = []string{"../outside"}
			}
			if scenario == "duplicate binary" {
				extra = []string{distribution.Binary()}
			}
			data := testArchive(t, []byte("new-binary"), extra...)
			name := filename(tag)
			archive := filepath.Join(t.TempDir(), name)
			digest := fmt.Sprintf("%x", sha256.Sum256(data))
			if scenario == "bad checksum" {
				digest = strings.Repeat("0", 64)
			}
			if err := os.WriteFile(archive, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(archive), "SHA256SUMS"), []byte(digest+"  "+name), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := runFor(context.Background(), exe, "v0.9.0", lockPath, "", false, archive); err == nil {
				t.Fatal("invalid update accepted")
			}
			got, err := os.ReadFile(exe)
			if err != nil || string(got) != "old-binary" {
				t.Fatalf("existing binary modified: %q (%v)", string(got), err)
			}
		})
	}
}
