// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	zipEOCDMinSize       = 22
	zipMaxCommentSize    = 65535
	zip64LocatorSize     = 20
	zip64EOCDSize        = 56
	outerSignatureWindow = 32
	zipCentralDirMarker  = 0xffffffff
)

var (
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

func appendPackageChecks(report *Report, harmonyRoot, projectRoot string) {
	var packages []string
	_ = filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".hvigor", ".harmony-ops", "node_modules", "oh_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".app") {
			packages = append(packages, path)
		}
		return nil
	})
	sort.Strings(packages)
	if len(packages) == 0 {
		report.AddCheck(Check{
			ID:       "package.app_outer_signature",
			Category: "package",
			Status:   StatusSkip,
			Title:    "No built .app package was found for outer-signature inspection",
		})
		return
	}

	signed := 0
	var unsigned []string
	var unreadable []string
	for _, path := range packages {
		rel, relErr := filepath.Rel(projectRoot, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		ok, inspectErr := inspectAppOuterSignature(path)
		if inspectErr != nil {
			unreadable = append(unreadable, rel)
			continue
		}
		if ok {
			signed++
			continue
		}
		unsigned = append(unsigned, rel)
	}

	if signed == 0 {
		var detailParts []string
		if len(unsigned) > 0 {
			detailParts = append(detailParts, "unsigned: "+strings.Join(unsigned, ", "))
		}
		if len(unreadable) > 0 {
			detailParts = append(detailParts, "unreadable: "+strings.Join(unreadable, ", "))
		}
		evidence := append(append([]string{}, unsigned...), unreadable...)
		report.AddCheck(Check{
			ID:             "package.app_outer_signature",
			Category:       "package",
			Status:         StatusFail,
			Title:          "No .app package contains the official outer signing block",
			Detail:         strings.Join(detailParts, "; "),
			Recommendation: "Sign the official .app with hap-sign-tool sign-app; signing only the inner HAP is not sufficient for AGC and can fail compilation with errorCode 991.",
			Evidence:       evidence,
		})
		return
	}

	detail := fmt.Sprintf("%d outer-signed, %d unsigned, %d unreadable .app package(s) inspected", signed, len(unsigned), len(unreadable))
	if len(unsigned)+len(unreadable) > 0 {
		detail += "; intermediate artifacts are allowed when a signed release package exists"
	}
	report.AddCheck(Check{
		ID:       "package.app_outer_signature",
		Category: "package",
		Status:   StatusPass,
		Title:    "An outer-signed .app package is available",
		Detail:   detail,
	})
}

func inspectAppOuterSignature(path string) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return false, err
	}
	locations, err := locateZIPCentralDirectory(file, stat.Size())
	if err != nil {
		return false, err
	}

	windowStart := uint64(0)
	if locations.centralDirectory > outerSignatureWindow {
		windowStart = locations.centralDirectory - outerSignatureWindow
	}
	windowLen := locations.centralDirectory - windowStart
	if windowLen == 0 {
		return false, nil
	}
	window := make([]byte, windowLen)
	if n, readErr := file.ReadAt(window, int64(windowStart)); readErr != nil && !(errors.Is(readErr, io.EOF) && n == len(window)) {
		return false, readErr
	}
	for _, magic := range outerSignatureMagics {
		if bytes.Contains(window, magic) {
			return true, nil
		}
	}
	return false, nil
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
