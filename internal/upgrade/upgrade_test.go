package upgrade

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"harmony-ops/internal/distribution"
)

func testArchive(t *testing.T, tag string, extra ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := append([]string{distribution.Binary(), "GUIDE.md", "references/operations.md", "references/credentials.md"}, extra...)
	for _, name := range files {
		f, err := zw.Create("harmony-ops/versions/" + tag + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("fixture")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "versions"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CURRENT"), []byte("v0.9.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReleaseSources(t *testing.T) {
	for _, source := range []string{"github", "atomgit"} {
		t.Run(source, func(t *testing.T) {
			root := testRoot(t)
			tag := "v0.10.0"
			name := filename(tag)
			data := testArchive(t, tag)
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
			check, err := runAt(ctx, root, source, true, "")
			if err != nil || check.Status != "available" || downloads.Load() != 0 {
				t.Fatalf("check: %+v, %v", check, err)
			}
			for _, want := range []string{"updated", "up_to_date"} {
				result, err := runAt(ctx, root, source, false, "")
				if err != nil || result.Status != want || result.Current != tag {
					t.Fatalf("install: %+v, %v", result, err)
				}
			}
			if downloads.Load() != 1 {
				t.Fatal("unexpected download count")
			}
		})
	}
}

func TestInvalidUpdatePreservesCurrent(t *testing.T) {
	tag := "v1.0.0"
	for _, scenario := range []string{"bad checksum", "unexpected path", "duplicate binary"} {
		t.Run(scenario, func(t *testing.T) {
			root := testRoot(t)
			var extra []string
			if scenario == "unexpected path" {
				extra = []string{"references/../../outside.md"}
			}
			if scenario == "duplicate binary" {
				extra = []string{distribution.Binary()}
			}
			data := testArchive(t, tag, extra...)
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
			if _, err := runAt(context.Background(), root, "", false, archive); err == nil {
				t.Fatal("invalid update accepted")
			}
			active, err := distribution.Active(root)
			if err != nil || active != "v0.9.0" {
				t.Fatalf("current: %s, %v", active, err)
			}
			entries, err := os.ReadDir(filepath.Join(root, "versions"))
			if err != nil || len(entries) != 0 {
				t.Fatalf("partial install: %v %v", entries, err)
			}
		})
	}
}
