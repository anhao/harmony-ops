// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package upload transfers local assets through Huawei's signed storage URLs.
package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"harmony-ops/internal/operations"
)

type Ticket struct {
	URL, Method, ObjectID, PartObjectID string
	Headers                             map[string]string
}
type Result struct {
	ObjectID   string    `json:"objectId"`
	FileName   string    `json:"fileName"`
	Size       int64     `json:"size,omitempty"`
	SHA256     string    `json:"sha256,omitempty"`
	UploadedAt time.Time `json:"uploadedAt,omitzero"`
}
type Options struct {
	AppID, File, Mainland string
	PartSize              int64
	Test                  bool
}
type Sender struct {
	API     operations.Caller
	Storage *http.Client
}

func New(api operations.Caller) Sender {
	return Sender{api, &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func digest(r io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), err
}
func (s Sender) call(ctx context.Context, name string, q url.Values, body, out any) error {
	op, ok := operations.Find("upload", name)
	if !ok {
		return errors.New("missing upload operation")
	}
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	data, err := op.Call(ctx, s.API, q, payload)
	if err != nil {
		return err
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (s Sender) send(ctx context.Context, t Ticket, r io.Reader, length int64) (http.Header, error) {
	u, err := url.Parse(t.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid storage URL")
	}
	if t.Method != "PUT" && t.Method != "POST" {
		return nil, errors.New("unsupported signed upload method")
	}
	req, err := http.NewRequestWithContext(ctx, t.Method, t.URL, r)
	if err != nil {
		return nil, errors.New("invalid storage request")
	}
	req.ContentLength = length
	for k, v := range t.Headers {
		switch strings.ToLower(k) {
		case "host":
			if !strings.EqualFold(v, u.Host) {
				return nil, errors.New("signed host does not match storage URL")
			}
			req.Host = v
		case "content-length":
			if v != strconv.FormatInt(length, 10) {
				return nil, errors.New("signed length does not match source")
			}
		default:
			req.Header.Set(k, v)
		}
	}
	res, err := s.Storage.Do(req)
	if err != nil {
		return nil, errors.New("storage upload transport failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("storage returned HTTP %d", res.StatusCode)
	}
	return res.Header, nil
}

func (s Sender) Upload(ctx context.Context, o Options) (Result, error) {
	var result Result
	f, err := os.Open(o.File)
	if err != nil {
		return result, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || o.PartSize < 0 {
		return result, errors.New("upload requires a nonempty regular file and nonnegative part size")
	}
	result.FileName = filepath.Base(o.File)
	result.Size = info.Size()
	result.SHA256, err = digest(io.NewSectionReader(f, 0, result.Size))
	if err != nil {
		return result, err
	}
	q := url.Values{"appId": {o.AppID}, "fileName": {result.FileName}}
	if o.Mainland != "" {
		if o.Mainland != "0" && o.Mainland != "1" {
			return result, errors.New("mainland must be 0 or 1")
		}
		q.Set("chineseMainlandFlag", o.Mainland)
	}
	if o.PartSize == 0 && result.Size <= 4<<30 {
		q.Set("sha256", result.SHA256)
		q.Set("contentLength", strconv.FormatInt(result.Size, 10))
		var addr struct {
			Info Ticket `json:"urlInfo"`
		}
		if err := s.call(ctx, "address", q, nil, &addr); err != nil {
			return result, err
		}
		if addr.Info.ObjectID == "" {
			return result, errors.New("upload address missing object ID")
		}
		if _, err := s.send(ctx, addr.Info, io.NewSectionReader(f, 0, result.Size), result.Size); err != nil {
			return result, err
		}
		result.UploadedAt = time.Now().UTC()
		result.ObjectID = addr.Info.ObjectID
		return result, nil
	}
	if o.Test {
		q.Set("releaseType", "6")
	}
	var init struct {
		ObjectID, NspUploadId          string
		NspPartMinSize, NspPartMaxSize int64
	}
	if err := s.call(ctx, "multipart-init", q, nil, &init); err != nil {
		return result, err
	}
	if init.ObjectID == "" || init.NspUploadId == "" || init.NspPartMinSize <= 0 || init.NspPartMaxSize < init.NspPartMinSize {
		return result, errors.New("incomplete multipart initialization")
	}
	size := o.PartSize
	if size == 0 {
		size = max(init.NspPartMinSize, min(int64(64<<20), init.NspPartMaxSize))
	}
	if size < init.NspPartMinSize || size > init.NspPartMaxSize {
		return result, fmt.Errorf("part size must be between %d and %d", init.NspPartMinSize, init.NspPartMaxSize)
	}
	q = url.Values{"objectId": {init.ObjectID}, "nspUploadId": {init.NspUploadId}}
	manifest := map[string]any{}
	for offset, index := int64(0), 1; offset < result.Size; index++ {
		length := min(size, result.Size-offset)
		part := "additionalProp" + strconv.Itoa(index)
		reader := io.NewSectionReader(f, offset, length)
		hash, err := digest(reader)
		if err != nil {
			return result, err
		}
		if _, err = reader.Seek(0, io.SeekStart); err != nil {
			return result, err
		}
		var reply struct{ UploadInfoMap map[string]Ticket }
		if err = s.call(ctx, "multipart-address", q, map[string]any{part: map[string]any{"sha256": hash, "length": length}}, &reply); err != nil {
			return result, err
		}
		ticket, ok := reply.UploadInfoMap[part]
		if !ok {
			return result, errors.New("missing signed address for part")
		}
		headers, err := s.send(ctx, ticket, reader, length)
		if err != nil {
			return result, err
		}
		tag := strings.Trim(headers.Get("ETag"), "\"")
		if tag == "" {
			return result, errors.New("missing part ETag")
		}
		manifest[part] = map[string]string{"partObjectId": ticket.PartObjectID, "etag": tag}
		offset += length
	}
	after, err := f.Stat()
	if err != nil {
		return result, err
	}
	if info.ModTime() != after.ModTime() || info.Size() != after.Size() {
		return result, errors.New("source changed during upload")
	}
	if err = s.call(ctx, "multipart-complete", q, manifest, nil); err != nil {
		return result, err
	}
	result.UploadedAt = time.Now().UTC()
	result.ObjectID = init.ObjectID
	return result, nil
}

type BoundPackage struct {
	PackageID    string `json:"packageId"`
	CompileState int    `json:"compileState"`
}

// BindOptions configures package association and compilation polling.
type BindOptions struct {
	ReleaseType  string
	ReleasePhase string
	Interval     time.Duration
}

func (s Sender) BindAndWait(ctx context.Context, appID string, file Result, interval time.Duration) (BoundPackage, error) {
	return s.BindAndWaitWithOptions(ctx, appID, file, BindOptions{Interval: interval})
}

func (s Sender) BindAndWaitWithOptions(ctx context.Context, appID string, file Result, opts BindOptions) (BoundPackage, error) {
	var result BoundPackage
	if file.ObjectID == "" || file.FileName == "" {
		return result, errors.New("binding requires non-empty objectId and fileName")
	}
	body, _ := json.Marshal(map[string]string{"fileName": file.FileName, "objectId": file.ObjectID})
	bind, _ := operations.Find("app", "package-bind")
	bindQuery := url.Values{"appId": {appID}}
	if opts.ReleaseType != "" {
		bindQuery.Set("releaseType", opts.ReleaseType)
	}
	if opts.ReleasePhase != "" {
		bindQuery.Set("releasePhase", opts.ReleasePhase)
	}
	raw, err := bind.Call(ctx, s.API, bindQuery, body)
	if err != nil {
		return result, classifyBindError(file.ObjectID, file.FileName, raw, err)
	}
	if json.Unmarshal(raw, &result) != nil || result.PackageID == "" {
		return result, errors.New("package association missing package ID")
	}
	check, _ := operations.Find("app", "compile-status")
	q := url.Values{"appId": {appID}, "pkgIds": {result.PackageID}}
	for {
		raw, err = check.Call(ctx, s.API, q, nil)
		if err != nil {
			return result, fmt.Errorf("package %s compilation query: %w", result.PackageID, err)
		}
		var reply struct {
			PkgStateList []struct {
				PkgID         string
				SuccessStatus *int
			}
		}
		if err = json.Unmarshal(raw, &reply); err != nil {
			return result, err
		}
		found := false
		for _, p := range reply.PkgStateList {
			if p.PkgID == result.PackageID && p.SuccessStatus != nil {
				result.CompileState = *p.SuccessStatus
				found = true
				break
			}
		}
		if !found {
			return result, fmt.Errorf("missing compile status for package %s", result.PackageID)
		}
		switch result.CompileState {
		case 0:
			return result, nil
		case 1:
		default:
			return result, fmt.Errorf("package %s compile status %d", result.PackageID, result.CompileState)
		}
		select {
		case <-ctx.Done():
			return result, fmt.Errorf("package %s: %w", result.PackageID, ctx.Err())
		case <-time.After(opts.Interval):
		}
	}
}
