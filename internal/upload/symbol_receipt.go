// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"harmony-ops/internal/connect"
)

type symbolReceipt struct {
	Account   string
	Headers   http.Header
	Parts     map[string]map[string]string
	Uncertain bool
	RecordID  string
}

func symbolPath(dir, account string, o Symbols, sum string) string {
	identity, _ := json.Marshal([]string{account, o.Project, o.AppID, o.Package, o.Version, o.VersionCode, filepath.Base(o.File), sum})
	return filepath.Join(dir, fmt.Sprintf("apms-%x.json", sha256.Sum256(identity)))
}

func lockSymbols(ctx context.Context, path string) (*flock.Flock, error) {
	lock := flock.New(path+".lock", flock.SetPermissions(0600))
	ok, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("symbol receipt is busy")
	}
	return lock, nil
}

func readSymbols(path, account string) (*symbolReceipt, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r symbolReceipt
	if json.Unmarshal(b, &r) != nil || r.Account != account || r.Headers.Get("x-object-id") == "" || len(r.Parts) == 0 {
		return nil, errors.New("invalid symbol receipt or API Client mismatch")
	}
	for key := range r.Headers {
		switch strings.ToLower(key) {
		case "x-app-id", "x-package-name", "productid", "x-object-id", "x-app-version", "x-file-name", "x-file-sha256", "x-file-size", "x-upload-date", "x-upload-request-sha256", "x-upload-id", "x-upload-parts-headers", "x-version-code":
		default:
			return nil, errors.New("unexpected header in symbol receipt")
		}
	}
	return &r, nil
}

// Persist via rename so a retry or another process sees a complete checkpoint.
func (r *symbolReceipt) save(path string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".apms-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(r)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s Sender) ResumeSymbols(ctx context.Context, path, account string, confirmedAbsent bool) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("expected a regular APMS receipt file")
	}
	lock, err := lockSymbols(ctx, path)
	if err != nil {
		return "", err
	}
	defer lock.Unlock()
	r, err := readSymbols(path, account)
	if err != nil {
		return "", err
	}
	return s.finishSymbols(ctx, path, r, confirmedAbsent)
}

func (s Sender) finishSymbols(ctx context.Context, path string, r *symbolReceipt, confirmedAbsent bool) (string, error) {
	if r.RecordID != "" {
		return r.RecordID, nil
	}
	if r.Uncertain && !confirmedAbsent {
		return "", fmt.Errorf("notification outcome unknown; check APMS for %s %s (%s), then use reports resume-symbols --receipt %q --confirmed-absent only if missing", r.Headers.Get("x-file-name"), r.Headers.Get("x-app-version"), r.Headers.Get("x-version-code"), path)
	}
	r.Uncertain = true
	if err := r.save(path); err != nil {
		return "", err
	}
	raw, err := s.symbolRequest(ctx, "upload-notify", r.Headers, map[string]any{"parts": r.Parts})
	if err != nil {
		var status *connect.HTTPError
		if errors.As(err, &status) {
			switch status.Status {
			case 400, 401, 403, 404, 405, 413, 415, 422, 429:
				r.Uncertain = false
				err = errors.Join(err, r.save(path))
			}
		}
		return "", fmt.Errorf("APMS notification: %w; resume with reports resume-symbols --receipt %q", err, path)
	}
	var reply struct {
		Reason string
		Data   struct{ RecordID string }
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Reason != "success" || reply.Data.RecordID == "" {
		return "", fmt.Errorf("APMS notification missing record ID; check APMS before resuming receipt %q", path)
	}
	r.RecordID = reply.Data.RecordID
	r.Uncertain = false
	if err := r.save(path); err != nil {
		return "", fmt.Errorf("APMS accepted record %s; saving receipt %q: %w", r.RecordID, path, err)
	}
	return r.RecordID, nil
}
