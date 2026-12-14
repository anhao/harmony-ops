// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// PackageMeta holds optional metadata extracted from a HarmonyOS .app or .hap archive.
type PackageMeta struct {
	BundleName  string `json:"bundleName,omitempty"`
	VersionName string `json:"versionName,omitempty"`
	VersionCode string `json:"versionCode,omitempty"`
}

// IsPackageFile reports whether path has a HarmonyOS installable package extension (.app or .hap).
func IsPackageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".app", ".hap":
		return true
	default:
		return false
	}
}

// InspectFile validates a local file and returns its filename, byte size, and SHA-256 hex digest.
func InspectFile(path string) (Result, error) {
	var result Result
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return result, errors.New("upload requires a nonempty regular file")
	}
	sum, err := digest(io.NewSectionReader(f, 0, info.Size()))
	if err != nil {
		return result, err
	}
	result.FileName = filepath.Base(path)
	result.Size = info.Size()
	result.SHA256 = sum
	return result, nil
}

// ReadPackageMeta best-effort extracts bundleName, versionName, and versionCode
// from pack.info inside a .app/.hap ZIP archive (falling back to module.json for .hap).
// Parsing errors never block upload and simply yield an empty PackageMeta.
func ReadPackageMeta(path string) PackageMeta {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return PackageMeta{}
	}
	defer zr.Close()

	if data, ok := readZipEntry(zr.File, "pack.info"); ok {
		if meta := parsePackInfo(data); meta != (PackageMeta{}) {
			return meta
		}
	}
	if data, ok := readZipEntry(zr.File, "module.json"); ok {
		if meta := parseModuleJSON(data); meta != (PackageMeta{}) {
			return meta
		}
	}
	return PackageMeta{}
}

func readZipEntry(files []*zip.File, target string) ([]byte, bool) {
	const maxEntrySize = 4 << 20
	for _, f := range files {
		clean := strings.TrimPrefix(filepath.ToSlash(f.Name), "./")
		if clean != target {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxEntrySize+1))
		_ = rc.Close()
		if err != nil || len(data) == 0 || len(data) > maxEntrySize {
			return nil, false
		}
		return data, true
	}
	return nil, false
}

func parsePackInfo(data []byte) PackageMeta {
	var doc struct {
		Summary struct {
			App struct {
				BundleName string `json:"bundleName"`
				Version    struct {
					Code json.RawMessage `json:"code"`
					Name string          `json:"name"`
				} `json:"version"`
			} `json:"app"`
		} `json:"summary"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return PackageMeta{}
	}
	return PackageMeta{
		BundleName:  strings.TrimSpace(doc.Summary.App.BundleName),
		VersionName: strings.TrimSpace(doc.Summary.App.Version.Name),
		VersionCode: rawScalarString(doc.Summary.App.Version.Code),
	}
}

func parseModuleJSON(data []byte) PackageMeta {
	var doc struct {
		App struct {
			BundleName  string          `json:"bundleName"`
			VersionName string          `json:"versionName"`
			VersionCode json.RawMessage `json:"versionCode"`
		} `json:"app"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return PackageMeta{}
	}
	return PackageMeta{
		BundleName:  strings.TrimSpace(doc.App.BundleName),
		VersionName: strings.TrimSpace(doc.App.VersionName),
		VersionCode: rawScalarString(doc.App.VersionCode),
	}
}

func rawScalarString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&num) == nil {
		return strings.TrimSpace(num.String())
	}
	return ""
}
