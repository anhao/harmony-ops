// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
)

// ProductImage streams the image, including the
// multipart framing, so the whole local file need not be held in memory.
func (s Sender) ProductImage(ctx context.Context, appID, requestID, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("product image must be a nonempty file")
	}
	if len(requestID) == 0 || len(requestID) > 64 {
		return "", errors.New("requestId must contain 1 to 64 characters")
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	name := filepath.Base(path)
	for _, v := range [][2]string{{"fileType", "1"}, {"zoneId", "1"}, {"fileName", name}, {"requestId", requestID}} {
		if err = w.WriteField(v[0], v[1]); err != nil {
			return "", err
		}
	}
	if _, err = w.CreateFormFile("file", name); err != nil {
		return "", err
	}
	start := buf.Len()
	if err = w.Close(); err != nil {
		return "", err
	}
	reader := io.MultiReader(bytes.NewReader(buf.Bytes()[:start]), f, bytes.NewReader(buf.Bytes()[start:]))
	h := http.Header{}
	h.Set("appId", appID)
	data, err := s.API.Request(ctx, "POST", "/api/pms/product-price-service/v2/manage/resource", nil, h, reader, w.FormDataContentType())
	if err != nil {
		return "", err
	}
	var r struct {
		Error      struct{ ErrorCode *int }
		ResourceID string
	}
	if json.Unmarshal(data, &r) != nil || r.Error.ErrorCode == nil || *r.Error.ErrorCode != 0 || r.ResourceID == "" {
		return "", errors.New("product image upload missing successful resource receipt")
	}
	return r.ResourceID, nil
}
