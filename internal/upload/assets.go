// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"harmony-ops/internal/operations"
)

type AssetOptions struct {
	AppID, DeveloperID, ApplyID, ConfirmID, File, HotVersion string
	VersionID, PartSize                                      int64
}
type assetPart struct {
	PartNo string `json:"partNo"`
	Hash   string `json:"fileSHA256"`
	Size   int64  `json:"fileLength"`
}
type assetTarget struct {
	UploadMethod, UploadURL string
	UploadHeaders           []struct{ Key, Value string }
}
type assetReceipt struct {
	FileID           string `json:"fileId"`
	ApplyRequestID   string `json:"applyRequestId"`
	ConfirmRequestID string `json:"confirmRequestId"`
}

func (s Sender) Asset(ctx context.Context, o AssetOptions) (assetReceipt, error) {
	receipt := assetReceipt{ApplyRequestID: o.ApplyID, ConfirmRequestID: o.ConfirmID}
	if o.ApplyID == "" || o.ConfirmID == "" || o.ApplyID == o.ConfirmID || len(o.ApplyID) > 128 || len(o.ConfirmID) > 128 || o.VersionID <= 0 {
		return receipt, errors.New("provide a version and two distinct request IDs up to 128 characters")
	}
	f, err := os.Open(o.File)
	if err != nil {
		return receipt, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return receipt, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || strings.ContainsAny(info.Name(), `|:/\*?"<>`) || len([]rune(info.Name())) > 255 {
		return receipt, errors.New("invalid resource package file")
	}
	hash, err := digest(io.NewSectionReader(f, 0, info.Size()))
	if err != nil {
		return receipt, err
	}
	body := map[string]any{"appId": o.AppID, "versionId": o.VersionID, "fileName": info.Name(), "fileSHA256": hash, "fileLength": info.Size(), "fileType": 0}
	size := o.PartSize
	if size == 0 && info.Size() > 5<<30 {
		size = max(int64(64<<20), (info.Size()-1)/1000+1)
	}
	var parts []assetPart
	if size != 0 {
		if info.Size() < 5<<20 || size < 1 || (info.Size()-1)/size >= 1000 {
			return receipt, errors.New("multipart assets need at least 5 MiB and at most 1000 parts")
		}
		for offset := int64(0); offset < info.Size(); {
			n := min(info.Size()-offset, size)
			h, err := digest(io.NewSectionReader(f, offset, n))
			if err != nil {
				return receipt, err
			}
			parts = append(parts, assetPart{strconv.Itoa(len(parts) + 1), h, n})
			offset += n
		}
		body["filePartApplyInfo"] = parts
	}
	call := func(name, id string, b any) ([]byte, error) {
		op, _ := operations.Find("assets", name)
		payload, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		return op.Call(ctx, s.API, url.Values{"requestId": {id}, "devId": {o.DeveloperID}}, payload)
	}
	raw, err := call("upload-address", o.ApplyID, body)
	if err != nil {
		return receipt, err
	}
	var plan struct {
		Data struct {
			FileID              json.RawMessage
			FilePartUploadInfos []struct {
				PartNo, PartObjectID string
				UploadInfo           json.RawMessage
			}
		}
	}
	if json.Unmarshal(raw, &plan) != nil {
		return receipt, errors.New("invalid asset upload plan")
	}
	id, err := strconv.ParseInt(strings.Trim(string(plan.Data.FileID), "\""), 10, 64)
	if err != nil || id <= 0 {
		return receipt, errors.New("invalid asset fileId")
	}
	receipt.FileID = strconv.FormatInt(id, 10)
	if len(parts) == 0 && len(plan.Data.FilePartUploadInfos) == 1 {
		parts = []assetPart{{plan.Data.FilePartUploadInfos[0].PartNo, hash, info.Size()}}
	}
	if len(parts) == 0 || len(parts) != len(plan.Data.FilePartUploadInfos) {
		return receipt, errors.New("asset plan does not cover the file")
	}
	confirmations := make([]map[string]string, 0, len(parts))
	var offset int64
	for _, p := range parts {
		var target assetTarget
		var objectID string
		for _, entry := range plan.Data.FilePartUploadInfos {
			if entry.PartNo == p.PartNo {
				if target.UploadURL != "" {
					return receipt, errors.New("duplicate asset part")
				}
				objectID = entry.PartObjectID
				if json.Unmarshal(entry.UploadInfo, &target) != nil {
					var list []assetTarget
					if json.Unmarshal(entry.UploadInfo, &list) != nil || len(list) != 1 {
						return receipt, errors.New("ambiguous asset upload target")
					}
					target = list[0]
				}
			}
		}
		ticket := Ticket{URL: target.UploadURL, Method: target.UploadMethod, Headers: map[string]string{}}
		for _, h := range target.UploadHeaders {
			ticket.Headers[h.Key] = h.Value
		}
		headers, err := s.send(ctx, ticket, io.NewSectionReader(f, offset, p.Size), p.Size)
		if err != nil {
			return receipt, fmt.Errorf("asset file %s part upload: %w", receipt.FileID, err)
		}
		offset += p.Size
		tag := strings.Trim(headers.Get("ETag"), "\"")
		if tag == "" && len(parts) > 1 {
			return receipt, errors.New("missing multipart asset ETag")
		}
		confirmations = append(confirmations, map[string]string{"partNo": p.PartNo, "partObjectId": objectID, "etag": tag, "xGoogleGeneration": headers.Get("x-goog-generation")})
	}
	confirm := map[string]any{"appId": o.AppID, "versionId": o.VersionID, "fileId": id, "uploadResult": 0, "filePartConfirmInfos": confirmations}
	if o.HotVersion != "" {
		confirm["hotUpdateVersion"] = o.HotVersion
	}
	_, err = call("upload-confirm", o.ConfirmID, confirm)
	if err != nil {
		return receipt, fmt.Errorf("confirm asset file %s with requestId %s: %w", receipt.FileID, o.ConfirmID, err)
	}
	return receipt, nil
}
