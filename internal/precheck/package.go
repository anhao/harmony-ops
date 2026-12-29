// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"harmony-ops/internal/upload"
)

const (
	zipEOCDMinSize       = 22
	zipMaxCommentSize    = 65535
	zip64LocatorSize     = 20
	zip64EOCDSize        = 56
	outerSignatureFooter = 20 // 16-byte magic followed by a 4-byte version
	zipCentralDirMarker  = 0xffffffff
	maxPackageCandidates = 5
	maxPackageCRCBytes   = 4 << 30 // local inspection budget, not a publishing limit
)

var (
	errPackageCRCBudget        = errors.New("package exceeds local CRC inspection budget")
	zipEOCDSignature           = []byte("PK\x05\x06")
	zip64EOCDLocationSignature = []byte("PK\x06\x07")
	zip64EOCDSignature         = []byte("PK\x06\x06")
	outerSignatureMagics       = [][]byte{
		[]byte("<hap sign block>"),
		[]byte("HAP Sig Block 42"),
	}
)

type zipLocations struct {
	centralDirectory uint64
}

func appendPackageChecks(report *Report, harmonyRoot, projectRoot, target string) {
	check := Check{ID: "package.app_outer_signature", Category: "package"}
	if target == "" {
		// Neither a filename nor mtime identifies the current product, build or
		// version. Show candidates without opening or approving any of them.
		check.Evidence = packageCandidates(harmonyRoot, projectRoot)
		check.Status = StatusSkip
		check.Title = "No .app target was specified or found in common output locations"
		if len(check.Evidence) > 0 {
			check.Status = StatusWarn
			check.Title = "Found .app candidates but the release target is unknown"
			check.Detail = "Showing up to five candidates. No package was inspected."
		}
		check.Recommendation = "Select the exact release artifact with --package <path.app>."
		report.AddCheck(check)
		return
	}

	check.Status = StatusFail
	check.Title = "The specified package must be a local .app file"
	check.Recommendation = "Point --package at the release .app file, relative to the project root or by absolute path."
	if !strings.EqualFold(filepath.Ext(target), ".app") || strings.Contains(target, "://") {
		report.AddCheck(check)
		return
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(projectRoot, target)
	}
	check.Evidence = []string{packageDisplayPath(projectRoot, target)}
	ok, err := inspectAppOuterSignature(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		check.Title = "The specified .app file does not exist"
	case errors.Is(err, errPackageCRCBudget):
		check.Status = StatusWarn
		check.Title = "The specified .app exceeds the 4 GiB uncompressed inspection budget"
		check.Detail = "The outer signing marker was found but not all ZIP checksums could be checked."
		check.Recommendation = "Verify this package with the HarmonyOS SDK before upload."
	case errors.Is(err, os.ErrPermission):
		check.Status = StatusWarn
		check.Title = "Access to the specified .app was denied"
		check.Recommendation = "Check read permissions and retry the inspection."
	case errors.Is(err, zip.ErrAlgorithm):
		check.Status = StatusWarn
		check.Title = "The specified .app uses an unsupported ZIP compression method"
		check.Recommendation = "Verify this package with the HarmonyOS SDK before upload."
	case err != nil:
		check.Title = "The specified .app is not a readable App Pack or is damaged"
		check.Recommendation = "Rebuild the release App Pack and check its ZIP structure, HAP entries and checksums."
	case !ok:
		check.Title = "The specified .app lacks a recognized outer signing marker"
		check.Recommendation = "Sign the release .app itself and verify it with the SDK. A signed inner HAP alone is insufficient."
	default:
		check.Status = StatusPass
		check.Title = "The specified .app has a recognized outer signing marker"
		check.Detail = "ZIP structure and entry checksums were checked. The signature and certificate chain were not verified."
		check.Recommendation = ""
	}
	report.AddCheck(check)
	if check.Status == StatusPass {
		appendPackageIdentity(report, target)
	}
}

func packageDisplayPath(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

func packageCandidates(harmonyRoot, projectRoot string) []string {
	var paths []string
	_ = filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == harmonyRoot {
			return nil
		}
		if d.IsDir() {
			// Look only in project-level output trees, including both
			// build/outputs/<product> and build/<product>/outputs layouts.
			if filepath.Dir(path) == harmonyRoot {
				switch d.Name() {
				case "build", "dist", "outputs", "release", "releases":
					return nil
				default:
					return filepath.SkipDir
				}
			}
			if strings.HasPrefix(d.Name(), ".") || skipDir(d.Name()) {
				return filepath.SkipDir
			}
			switch d.Name() {
			case "intermediates", "cache", "temp", "tmp":
				return filepath.SkipDir
			}
		} else if d.Type().IsRegular() && strings.EqualFold(filepath.Ext(path), ".app") {
			paths = append(paths, packageDisplayPath(projectRoot, path))
			if len(paths) == maxPackageCandidates {
				return filepath.SkipAll
			}
		}
		return nil
	})
	return paths
}

func appendPackageIdentity(report *Report, target string) {
	meta := upload.ReadPackageMeta(target)
	check := Check{ID: "package.identity", Category: "package", Status: StatusWarn}
	if meta != (upload.PackageMeta{}) {
		report.Package = &meta
	}
	project := report.Project
	var differing []string
	if project.BundleName != "" && meta.BundleName != "" && project.BundleName != meta.BundleName {
		differing = append(differing, "bundleName")
	}
	if (project.hasVersionCode || project.VersionCode > 0) && meta.VersionCode != "" && strconv.FormatInt(project.VersionCode, 10) != meta.VersionCode {
		differing = append(differing, "versionCode")
	}
	if project.VersionName != "" && meta.VersionName != "" && project.VersionName != meta.VersionName {
		differing = append(differing, "versionName")
	}
	switch {
	case len(differing) > 0:
		check.Title = "Package metadata differs from the project defaults"
		check.Detail = strings.Join(differing, ", ")
		check.Recommendation = "Check the selected product and version overrides before uploading."
	case meta.BundleName == "" || meta.VersionCode == "" || meta.VersionName == "":
		check.Title = "Complete package metadata could not be read"
		check.Recommendation = "Confirm the package identity and version in pack.info before upload."
	default:
		check.Status = StatusPass
		check.Title = "Package metadata is readable and agrees with available project defaults"
	}
	report.AddCheck(check)
}

func inspectAppOuterSignature(path string) (bool, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !stat.Mode().IsRegular() {
		return false, zip.ErrFormat
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()

	locations, err := locateZIPCentralDirectory(file, stat.Size())
	if err != nil {
		return false, err
	}
	archive, err := zip.NewReader(file, stat.Size())
	if err != nil {
		return false, err
	}
	var end uint64
	hasHAP := false
	for _, entry := range archive.File {
		offset, err := entry.DataOffset()
		if err != nil || uint64(offset) > locations.centralDirectory || entry.CompressedSize64 > locations.centralDirectory-uint64(offset) {
			return false, zip.ErrFormat
		}
		end = max(end, uint64(offset)+entry.CompressedSize64)
		if strings.EqualFold(filepath.Ext(entry.Name), ".hap") && entry.UncompressedSize64 > 0 {
			hasHAP = true
		}
	}
	if !hasHAP {
		return false, zip.ErrFormat
	}
	// Require the footer at its exact position outside all ZIP entry data.
	// Neither an inner HAP nor a ZIP comment can supply this marker.
	if locations.centralDirectory-end < outerSignatureFooter {
		return false, nil
	}
	var footer [outerSignatureFooter]byte
	if _, err := file.ReadAt(footer[:], int64(locations.centralDirectory)-outerSignatureFooter); err != nil {
		return false, err
	}
	for _, magic := range outerSignatureMagics {
		if bytes.HasPrefix(footer[:], magic) {
			if err := checkPackageCRCs(archive.File); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

func checkPackageCRCs(entries []*zip.File) error {
	remaining := uint64(maxPackageCRCBytes)
	for _, entry := range entries {
		if entry.UncompressedSize64 > remaining {
			return errPackageCRCBudget
		}
		remaining -= entry.UncompressedSize64
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		// archive/zip verifies the checksum on EOF. Never extract or retain
		// package contents on disk.
		_, err = io.Copy(io.Discard, reader)
		_ = reader.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func locateZIPCentralDirectory(reader io.ReaderAt, size int64) (zipLocations, error) {
	if size < zipEOCDMinSize {
		return zipLocations{}, errors.New("file is too small to be a ZIP archive")
	}
	tailSize := int64(zipEOCDMinSize + zipMaxCommentSize)
	if tailSize > size {
		tailSize = size
	}
	tail := make([]byte, tailSize)
	if n, err := reader.ReadAt(tail, size-tailSize); err != nil && !(errors.Is(err, io.EOF) && n == len(tail)) {
		return zipLocations{}, err
	}

	for i := len(tail) - zipEOCDMinSize; i >= 0; i-- {
		if !bytes.Equal(tail[i:i+4], zipEOCDSignature) {
			continue
		}
		commentLength := int(binary.LittleEndian.Uint16(tail[i+20 : i+22]))
		if i+zipEOCDMinSize+commentLength != len(tail) {
			continue
		}
		eocdOffset := uint64(size-tailSize) + uint64(i)
		cd32 := binary.LittleEndian.Uint32(tail[i+16 : i+20])
		if cd32 != zipCentralDirMarker {
			centralDirectory := uint64(cd32)
			if centralDirectory > eocdOffset {
				return zipLocations{}, errors.New("ZIP central directory offset is outside the archive")
			}
			return zipLocations{centralDirectory: centralDirectory}, nil
		}
		return locateZIP64CentralDirectory(reader, uint64(size), eocdOffset)
	}
	return zipLocations{}, errors.New("ZIP end-of-central-directory record was not found")
}

func locateZIP64CentralDirectory(reader io.ReaderAt, size, eocdOffset uint64) (zipLocations, error) {
	if eocdOffset < zip64LocatorSize {
		return zipLocations{}, errors.New("ZIP64 locator is missing before the end-of-central-directory record")
	}
	var locator [zip64LocatorSize]byte
	if n, err := reader.ReadAt(locator[:], int64(eocdOffset-zip64LocatorSize)); err != nil && !(errors.Is(err, io.EOF) && n == len(locator)) {
		return zipLocations{}, err
	}
	if !bytes.Equal(locator[:4], zip64EOCDLocationSignature) {
		return zipLocations{}, errors.New("ZIP64 locator signature is missing")
	}
	zip64Offset := binary.LittleEndian.Uint64(locator[8:16])
	if size < zip64EOCDSize || zip64Offset > size-zip64EOCDSize {
		return zipLocations{}, errors.New("ZIP64 end-of-central-directory record is outside the archive")
	}
	var record [zip64EOCDSize]byte
	if n, err := reader.ReadAt(record[:], int64(zip64Offset)); err != nil && !(errors.Is(err, io.EOF) && n == len(record)) {
		return zipLocations{}, err
	}
	if !bytes.Equal(record[:4], zip64EOCDSignature) {
		return zipLocations{}, errors.New("ZIP64 end-of-central-directory signature is missing")
	}
	centralDirectory := binary.LittleEndian.Uint64(record[48:56])
	if centralDirectory > zip64Offset {
		return zipLocations{}, errors.New("ZIP64 central directory offset is outside the archive")
	}
	return zipLocations{centralDirectory: centralDirectory}, nil
}
