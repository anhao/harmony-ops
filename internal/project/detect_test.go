// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDetectNative(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "AppScope/app.json5", `{app:{bundleName:'com.example.native'}}`)
	writeFile(t, dir, "build-profile.json5", `{app:{products:[{name:'default'},{name:'release',bundleName:'com.example.native.prod'}]}}`)

	info, err := Detect(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Framework != "native" || info.BundleName != "com.example.native" {
		t.Fatalf("unexpected native info: %+v", info)
	}
	if info.Products["release"] != "com.example.native.prod" {
		t.Fatalf("unexpected products: %+v", info.Products)
	}
}

func TestDetectFlutter(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "pubspec.yaml", "name: my_flutter_app\n")
	writeFile(t, dir, "ohos/AppScope/app.json5", `{app:{bundleName:'com.example.flutter'}}`)
	writeFile(t, dir, "ohos/build-profile.json5", `{app:{products:[{name:'default'},{name:'release'}]}}`)

	info, err := Detect(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Framework != "flutter" || info.BundleName != "com.example.flutter" {
		t.Fatalf("unexpected flutter info: %+v", info)
	}
	if filepath.Base(info.HarmonyRoot) != "ohos" {
		t.Fatalf("expected ohos harmony root, got %s", info.HarmonyRoot)
	}
	products, err := ReadProducts(dir)
	if err != nil || products["release"] != "com.example.flutter" {
		t.Fatalf("ReadProducts failed for flutter: %+v (%v)", products, err)
	}
}

func TestDetectReactNative(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"name":"rn-app","dependencies":{"react-native":"0.72.5"}}`)
	writeFile(t, dir, "harmony/MyApp/AppScope/app.json5", `{app:{bundleName:'com.example.rn'}}`)

	info, err := Detect(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Framework != "react-native" || info.BundleName != "com.example.rn" {
		t.Fatalf("unexpected rn info: %+v", info)
	}
}

func TestDetectUniApp(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "pages.json", `{"pages":[]}`)
	writeFile(t, dir, "manifest.json", `{
		/* uni-app manifest with comments */
		"name": "Demo",
		"appid": "__UNI__1234567",
		"app-harmony": {
			"distribute": {
				"bundleName": "com.example.uniapp"
			}
		}
	}`)

	info, err := Detect(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Framework != "uniapp" || info.BundleName != "com.example.uniapp" {
		t.Fatalf("unexpected uniapp info: %+v", info)
	}
	if info.Products["release"] != "com.example.uniapp" {
		t.Fatalf("expected release product for uniapp: %+v", info.Products)
	}
}

func TestDetectUniAppWithHarmonyConfigs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "src/manifest.json", `{"appid":"__UNI__ABC","app-harmony":{"distribute":{"bundleName":"com.example.old"}}}`)
	writeFile(t, dir, "harmony-configs/AppScope/app.json5", `{app:{bundleName:'com.example.override'}}`)
	writeFile(t, dir, "harmony-configs/build-profile.json5", `{app:{products:[{name:'default'},{name:'release'}]}}`)

	info, err := Detect(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Framework != "uniapp" || info.BundleName != "com.example.override" {
		t.Fatalf("unexpected uniapp override info: %+v", info)
	}
}

func TestDetectCustomOverride(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "apps/mobile-ohos/AppScope/app.json5", `{app:{bundleName:'com.example.mono'}}`)

	info, err := Detect(dir, "apps/mobile-ohos")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.BundleName != "com.example.mono" {
		t.Fatalf("unexpected override info: %+v", info)
	}
}
