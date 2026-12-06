package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProductBundle(t *testing.T) {
	dir := t.TempDir()
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "AppScope"), 0700); err != nil {
		t.Fatal(err)
	}
	write("AppScope/app.json5", "{app:{/* project */ bundleName:'com.example.base',},}")
	check := func(product, want string) {
		t.Helper()
		got, err := Bundle(dir, product)
		if got != want || (err != nil) != (want == "") {
			t.Fatalf("product %q: %q %v", product, got, err)
		}
	}
	check("default", "com.example.base")
	write("build-profile.json5", "{app:{products:[{name:'default',},{name:'paid',bundleName:'com.example.paid'}]}}")
	check("default", "com.example.base")
	check("paid", "com.example.paid")
	check("unknown", "")
	write("build-profile.json5", "{app:{products:[{name:'paid'},{name:'paid'}]}}")
	check("paid", "")
	write("build-profile.json5", "{")
	check("default", "")
}
