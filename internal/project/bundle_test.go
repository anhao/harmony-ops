// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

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
		products, err := ReadProducts(dir)
		var got string
		if err == nil {
			_, err = products.Match(product, "debug", want)
			got = products[product]
		}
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

func TestAutomaticProduct(t *testing.T) {
	p := Products{"default": "com.example.test", "release": "com.example.prod", "custom": "com.example.alt"}
	for _, tc := range []struct{ requested, kind, bundle, want string }{
		{"", "release", "com.example.prod", "release"},
		{"", "debug", "com.example.test", "default"},
		{"", "release", "com.example.test", ""},
		{"", "debug", "com.example.prod", ""},
		{"custom", "release", "com.example.alt", "custom"},
		{"", "unknown", "com.example.test", ""},
	} {
		got, err := p.Match(tc.requested, tc.kind, tc.bundle)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("%+v: %s %v", tc, got, err)
		}
	}
	delete(p, "release")
	if _, err := p.Match("", "release", "com.example.test"); err == nil {
		t.Fatal("release silently fell back to default")
	}
}
