// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Symbols struct{ AppID, Package, Project, Version, VersionCode, File, UploadDate, StateDir, Account string }

// SymbolsUpload uploads each server-sized section in order and notifies APMS
// only when the receipts cover the entire local file.
func (s Sender) SymbolsUpload(ctx context.Context, o Symbols) (string, error) {
	f, err := os.Open(o.File)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 5<<30 {
		return "", errors.New("invalid symbol file size")
	}
	switch strings.ToLower(filepath.Ext(info.Name())) {
	case ".so", ".map", ".json", ".zip":
	default:
		return "", errors.New("unsupported symbol file type")
	}
	sum, err := digest(io.NewSectionReader(f, 0, info.Size()))
	if err != nil {
		return "", err
	}
	if o.StateDir == "" || o.Account == "" {
		return "", errors.New("symbol receipt directory and account are required")
	}
	path := symbolPath(o.StateDir, o.Account, o, sum)
	lock, err := lockSymbols(ctx, path)
	if err != nil {
		return "", err
	}
	defer lock.Unlock()
	if r, err := readSymbols(path, o.Account); err == nil {
		return s.finishSymbols(ctx, path, r, false)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	head := http.Header{}
	head.Set("x-app-id", o.AppID)
	head.Set("x-package-name", o.Package)
	head.Set("productId", o.Project)
	body := map[string]any{"appVersion": o.Version, "fileName": info.Name(), "fileSize": info.Size(), "fileSha256": sum}
	if o.VersionCode != "" {
		body["versionCode"] = o.VersionCode
	}
	raw, err := s.symbolRequest(ctx, "upload-url", head, body)
	if err != nil {
		return "", err
	}
	var plan struct {
		Reason, ObjectID, UploadID, UploadPartsHeaders string
		Data                                           map[string]struct {
			Ticket
			PartSize          int64
			PartObjectIDSnake string `json:"part_object_id"`
		}
	}
	if json.Unmarshal(raw, &plan) != nil || plan.Reason != "success" || plan.ObjectID == "" || plan.UploadID == "" || len(plan.Data) == 0 {
		return "", errors.New("invalid symbol upload plan")
	}
	parts := map[string]map[string]string{}
	var offset int64
	for i := 1; i <= len(plan.Data); i++ {
		k := strconv.Itoa(i)
		t, ok := plan.Data[k]
		sz := t.PartSize
		if sz == 0 && len(plan.Data) == 1 {
			sz = info.Size()
		}
		if !ok || sz <= 0 || sz > info.Size()-offset || t.Method != "PUT" {
			return "", errors.New("invalid symbol part sizes or sequence")
		}
		h, err := s.send(ctx, t.Ticket, io.NewSectionReader(f, offset, sz), sz)
		if err != nil {
			return "", fmt.Errorf("OBS part %d: %w", i, err)
		}
		etag := strings.Trim(h.Get("ETag"), "\"")
		if etag == "" {
			return "", errors.New("symbol upload missing ETag")
		}
		partID := t.PartObjectID
		if partID == "" {
			partID = t.PartObjectIDSnake
		}
		parts[k] = map[string]string{"part_object_id": partID, "etag": etag, "x-google-generation": h.Get("x-goog-generation")}
		offset += sz
	}
	if offset != info.Size() {
		return "", errors.New("incomplete symbol file coverage")
	}
	head.Set("x-object-id", plan.ObjectID)
	head.Set("x-app-version", o.Version)
	head.Set("x-file-name", info.Name())
	head.Set("x-file-sha256", sum)
	head.Set("x-file-size", strconv.FormatInt(info.Size(), 10))
	head.Set("x-upload-date", o.UploadDate)
	head.Set("x-upload-request-sha256", sum)
	head.Set("x-upload-id", plan.UploadID)
	head.Set("x-upload-parts-headers", plan.UploadPartsHeaders)
	if o.VersionCode != "" {
		head.Set("x-version-code", o.VersionCode)
	}
	r := &symbolReceipt{Account: o.Account, Headers: head, Parts: parts}
	if err := r.save(path); err != nil {
		return "", fmt.Errorf("OBS uploaded but could not persist notification receipt %q: %w", path, err)
	}
	return s.finishSymbols(ctx, path, r, false)
}

func (s Sender) symbolRequest(ctx context.Context, action string, headers http.Header, body any) ([]byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return s.API.Request(ctx, http.MethodPost, "/api/apm/apm/openapi/v2/mapping/"+action+"/", nil, headers, bytes.NewReader(data), "application/json")
}
