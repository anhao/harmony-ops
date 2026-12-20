// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"harmony-ops/internal/connect"
	"harmony-ops/internal/fsutil"
)

const (
	// StagedUploadsFile is the filename inside .harmony-ops/ for staged package uploads.
	StagedUploadsFile = "staged-uploads.json"
	// DefaultReuseWindow is the default age limit for implicitly reusing a staged upload.
	DefaultReuseWindow = 24 * time.Hour
)

// StagedUpload records a package pre-uploaded to Huawei OBS before version association.
type StagedUpload struct {
	AppID       string     `json:"appId"`
	FileName    string     `json:"fileName"`
	FilePath    string     `json:"filePath,omitempty"`
	ObjectID    string     `json:"objectId"`
	Size        int64      `json:"size"`
	SHA256      string     `json:"sha256"`
	UploadedAt  time.Time  `json:"uploadedAt"`
	BundleName  string     `json:"bundleName,omitempty"`
	VersionName string     `json:"versionName,omitempty"`
	VersionCode string     `json:"versionCode,omitempty"`
	Test        bool       `json:"test,omitempty"`
	Bound       bool       `json:"bound,omitempty"`
	PackageID   string     `json:"packageId,omitempty"`
	BoundAt     *time.Time `json:"boundAt,omitempty"`
}

// StagedView enriches a StagedUpload with computed age fields for display.
type StagedView struct {
	StagedUpload
	Age        string `json:"age"`
	AgeSeconds int64  `json:"ageSeconds"`
}

// Result converts a StagedUpload into an upload.Result for BindAndWait.
func (u StagedUpload) Result() Result {
	return Result{
		ObjectID:   u.ObjectID,
		FileName:   u.FileName,
		Size:       u.Size,
		SHA256:     u.SHA256,
		UploadedAt: u.UploadedAt,
	}
}

// View returns a StagedView with age computed relative to now.
func (u StagedUpload) View(now time.Time) StagedView {
	age := max(now.Sub(u.UploadedAt), 0)
	return StagedView{
		StagedUpload: u,
		Age:          FormatAge(age),
		AgeSeconds:   int64(age.Seconds()),
	}
}

// FormatAge formats a duration into a compact human-readable age string.
func FormatAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int64(d.Seconds())
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	mins := secs / 60
	if mins < 60 {
		if rem := secs % 60; rem > 0 {
			return fmt.Sprintf("%dm%ds", mins, rem)
		}
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	if hours < 24 {
		if rem := mins % 60; rem > 0 {
			return fmt.Sprintf("%dh%dm", hours, rem)
		}
		return fmt.Sprintf("%dh", hours)
	}
	days := hours / 24
	if rem := hours % 24; rem > 0 {
		return fmt.Sprintf("%dd%dh", days, rem)
	}
	return fmt.Sprintf("%dd", days)
}

type stagedFile struct {
	Uploads []StagedUpload `json:"uploads"`
}

// StagedStore manages .harmony-ops/staged-uploads.json with 0600 permissions and file locking.
type StagedStore struct {
	Dir string
}

// NewStagedStore creates a StagedStore rooted at the project .harmony-ops directory.
func NewStagedStore(dir string) StagedStore {
	return StagedStore{Dir: dir}
}

// Path returns the full path to staged-uploads.json.
func (s StagedStore) Path() string {
	return filepath.Join(s.Dir, StagedUploadsFile)
}

func (s StagedStore) lock(ctx context.Context) (*flock.Flock, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lock := flock.New(s.Path()+".lock", flock.SetPermissions(0600))
	ok, err := lock.TryLockContext(ctx, 50*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("staged uploads store is busy")
	}
	return lock, nil
}

func (s StagedStore) readUnlocked() ([]StagedUpload, error) {
	path := s.Path()
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file at %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var doc stagedFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid staged uploads in %s: %w", path, err)
	}
	sortStaged(doc.Uploads)
	return doc.Uploads, nil
}

func (s StagedStore) writeUnlocked(uploads []StagedUpload) error {
	sortStaged(uploads)
	doc := stagedFile{Uploads: uploads}
	if doc.Uploads == nil {
		doc.Uploads = []StagedUpload{}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.Dir, ".staged-uploads-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := fsutil.Chmod(tmp.Name(), 0600); err != nil {
		_ = tmp.Close()
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path())
}

func sortStaged(uploads []StagedUpload) {
	sort.SliceStable(uploads, func(i, j int) bool {
		if !uploads[i].UploadedAt.Equal(uploads[j].UploadedAt) {
			return uploads[i].UploadedAt.After(uploads[j].UploadedAt)
		}
		return uploads[i].ObjectID > uploads[j].ObjectID
	})
}

// List returns staged uploads filtered by optional appID and bound status.
func (s StagedStore) List(appID string, includeBound bool) ([]StagedUpload, error) {
	uploads, err := s.readUnlocked()
	if err != nil {
		return nil, err
	}
	out := make([]StagedUpload, 0, len(uploads))
	for _, u := range uploads {
		if appID != "" && u.AppID != appID {
			continue
		}
		if !includeBound && u.Bound {
			continue
		}
		out = append(out, u)
	}
	return out, nil
}

// FindByObjectID locates a staged record by objectId (optionally matching appID if non-empty).
func (s StagedStore) FindByObjectID(appID, objectID string) (StagedUpload, bool, error) {
	uploads, err := s.readUnlocked()
	if err != nil {
		return StagedUpload{}, false, err
	}
	for _, u := range uploads {
		if u.ObjectID != objectID {
			continue
		}
		if appID != "" && u.AppID != appID {
			continue
		}
		return u, true, nil
	}
	return StagedUpload{}, false, nil
}

// FindReusable finds the newest unbound commercial staged record matching appID and sha256.
// When maxAge > 0, records older than maxAge relative to now are skipped.
func (s StagedStore) FindReusable(appID, sha256Hex string, now time.Time, maxAge time.Duration) (StagedUpload, bool, error) {
	uploads, err := s.readUnlocked()
	if err != nil {
		return StagedUpload{}, false, err
	}
	target := strings.ToLower(strings.TrimSpace(sha256Hex))
	if appID == "" || target == "" {
		return StagedUpload{}, false, nil
	}
	for _, u := range uploads {
		if u.Bound || u.Test || u.AppID != appID {
			continue
		}
		if !strings.EqualFold(u.SHA256, target) {
			continue
		}
		if maxAge > 0 && now.Sub(u.UploadedAt) > maxAge {
			continue
		}
		return u, true, nil
	}
	return StagedUpload{}, false, nil
}

// Upsert inserts or updates a staged upload record, deduplicating unbound records
// with the same ObjectID or the same (AppID, SHA256, Test) tuple.
func (s StagedStore) Upsert(ctx context.Context, record StagedUpload) error {
	lock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()

	uploads, err := s.readUnlocked()
	if err != nil {
		return err
	}
	next := make([]StagedUpload, 0, len(uploads)+1)
	for _, u := range uploads {
		if u.ObjectID == record.ObjectID {
			continue
		}
		if !u.Bound && !record.Bound && u.AppID == record.AppID && u.Test == record.Test && u.SHA256 != "" && strings.EqualFold(u.SHA256, record.SHA256) {
			continue
		}
		next = append(next, u)
	}
	next = append(next, record)
	return s.writeUnlocked(next)
}

// MarkBound marks any staged record matching objectID (or unbound records matching appID+sha256)
// as bound with packageID and boundAt. Returns true if the store file was updated.
func (s StagedStore) MarkBound(ctx context.Context, appID, objectID, sha256Hex, packageID string, boundAt time.Time) (bool, error) {
	if _, err := os.Lstat(s.Path()); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	lock, err := s.lock(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = lock.Unlock() }()

	uploads, err := s.readUnlocked()
	if err != nil {
		return false, err
	}
	changed := false
	ts := boundAt.UTC()
	for i := range uploads {
		u := &uploads[i]
		matchObject := objectID != "" && u.ObjectID == objectID && (appID == "" || u.AppID == appID)
		matchSHA := !u.Bound && !u.Test && appID != "" && sha256Hex != "" && u.AppID == appID && strings.EqualFold(u.SHA256, sha256Hex)
		if matchObject || matchSHA {
			u.Bound = true
			if packageID != "" {
				u.PackageID = packageID
			}
			u.BoundAt = &ts
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	return true, s.writeUnlocked(uploads)
}

// PruneOptions configures which staged upload entries to delete.
type PruneOptions struct {
	AppID     string
	ObjectID  string
	ClearAll  bool
	OlderThan time.Duration
	Now       time.Time
}

// Prune removes matching records from staged-uploads.json.
// By default (when ClearAll, ObjectID, and OlderThan are unset), only already-bound records are removed.
func (s StagedStore) Prune(ctx context.Context, opts PruneOptions) (removed int, remaining int, err error) {
	if _, statErr := os.Lstat(s.Path()); errors.Is(statErr, fs.ErrNotExist) {
		return 0, 0, nil
	}
	lock, err := s.lock(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = lock.Unlock() }()

	uploads, err := s.readUnlocked()
	if err != nil {
		return 0, 0, err
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	defaultBoundOnly := !opts.ClearAll && opts.ObjectID == "" && opts.OlderThan <= 0
	kept := make([]StagedUpload, 0, len(uploads))
	for _, u := range uploads {
		if opts.AppID != "" && u.AppID != opts.AppID {
			kept = append(kept, u)
			continue
		}
		drop := false
		switch {
		case opts.ClearAll:
			drop = true
		case opts.ObjectID != "":
			drop = u.ObjectID == opts.ObjectID
		case opts.OlderThan > 0:
			drop = now.Sub(u.UploadedAt) > opts.OlderThan
		case defaultBoundOnly:
			drop = u.Bound
		}
		if drop {
			removed++
		} else {
			kept = append(kept, u)
		}
	}
	if removed == 0 {
		return 0, len(kept), nil
	}
	if err := s.writeUnlocked(kept); err != nil {
		return 0, 0, err
	}
	return removed, len(kept), nil
}

// SelectStagedOptions specifies how to pick a single unbound commercial staged upload.
type SelectStagedOptions struct {
	AppID   string
	Latest  bool
	Version string
	SHA256  string
}

// AmbiguousStagedError is returned when multiple staged uploads match and --latest was not requested.
type AmbiguousStagedError struct {
	Candidates []StagedUpload
}

func (e *AmbiguousStagedError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "multiple staged uploads match (%d candidates); specify --object-id, --version, --sha256, or --latest:", len(e.Candidates))
	for _, c := range e.Candidates {
		ver := c.VersionName
		if c.VersionCode != "" {
			if ver != "" {
				ver += " (" + c.VersionCode + ")"
			} else {
				ver = c.VersionCode
			}
		}
		if ver == "" {
			ver = "unknown-version"
		}
		shortSHA := c.SHA256
		if len(shortSHA) > 12 {
			shortSHA = shortSHA[:12]
		}
		fmt.Fprintf(&b, "\n  - objectId=%s file=%s version=%s sha256=%s uploadedAt=%s", c.ObjectID, c.FileName, ver, shortSHA, c.UploadedAt.UTC().Format(time.RFC3339))
	}
	return b.String()
}

// SelectStaged resolves an unbound commercial staged package according to opts.
// It never guesses when multiple candidates match unless opts.Latest is true.
func (s StagedStore) SelectStaged(opts SelectStagedOptions) (StagedUpload, error) {
	uploads, err := s.List(opts.AppID, false)
	if err != nil {
		return StagedUpload{}, err
	}
	version := strings.TrimSpace(opts.Version)
	shaPrefix := strings.ToLower(strings.TrimSpace(opts.SHA256))
	candidates := make([]StagedUpload, 0, len(uploads))
	for _, u := range uploads {
		if u.Test {
			continue
		}
		if version != "" && u.VersionName != version && u.VersionCode != version {
			continue
		}
		if shaPrefix != "" && !strings.HasPrefix(strings.ToLower(u.SHA256), shaPrefix) {
			continue
		}
		candidates = append(candidates, u)
	}
	if len(candidates) == 0 {
		return StagedUpload{}, fmt.Errorf("no matching unbound staged commercial package for app %s; run 'harmony-ops upload list' to inspect staged records or 'harmony-ops upload file --file <path>' to upload", opts.AppID)
	}
	if len(candidates) == 1 || opts.Latest {
		return candidates[0], nil
	}
	return StagedUpload{}, &AmbiguousStagedError{Candidates: candidates}
}

// ObjectUnavailableError indicates Huawei rejected an objectId because the uploaded object expired or does not exist.
type ObjectUnavailableError struct {
	ObjectID string
	FileName string
	FilePath string
	Cause    error
}

func (e *ObjectUnavailableError) Error() string {
	hint := "re-upload with 'harmony-ops upload file --file <path> --bind-package' or retry with 'harmony-ops upload bind --fallback-file <path>'"
	if e.FilePath != "" {
		hint = fmt.Sprintf("re-upload with 'harmony-ops upload file --file %q --bind-package' or retry with '--fallback-reupload' / '--fallback-file %q'", e.FilePath, e.FilePath)
	}
	return fmt.Sprintf("staged object %s (%s) is expired or not found on Huawei storage (%v); %s", e.ObjectID, e.FileName, e.Cause, hint)
}

func (e *ObjectUnavailableError) Unwrap() error {
	return e.Cause
}

// IsObjectUnavailable reports whether err indicates an expired or missing Huawei OBS objectId.
func IsObjectUnavailable(err error) bool {
	var target *ObjectUnavailableError
	return errors.As(err, &target)
}

var objectUnavailableSignals = []string{
	"file_not_found",
	"file does not exist",
	"file not exist",
	"file not found",
	"file has expired",
	"file expired",
	"object does not exist",
	"object not exist",
	"object not found",
	"object has expired",
	"object expired",
	"invalid objectid",
	"objectid is invalid",
	"objectid expired",
	"objectid not found",
	"objectid does not exist",
	"objectid not exist",
	"文件不存在",
	"文件已过期",
	"对象不存在",
	"对象已过期",
	"无效的objectid",
	"objectid不存在",
	"objectid已过期",
}

// Known Huawei AGC Publish API error codes for missing/expired uploaded file objects.
var objectUnavailableCodes = map[string]bool{
	"204144647": true,
	"204144648": true,
	"204144727": true,
}

func classifyBindError(objectID, fileName string, raw []byte, err error) error {
	if err == nil {
		return nil
	}
	if isUnavailableFromError(err) || isUnavailableFromRaw(raw) {
		return &ObjectUnavailableError{
			ObjectID: objectID,
			FileName: fileName,
			Cause:    err,
		}
	}
	return err
}

func isUnavailableFromError(err error) bool {
	var httpErr *connect.HTTPError
	if errors.As(err, &httpErr) {
		if httpErr.Status == 404 {
			return true
		}
		if matchesUnavailableText(httpErr.Detail) {
			return true
		}
		for code := range objectUnavailableCodes {
			if strings.Contains(httpErr.Detail, "Huawei code "+code) {
				return true
			}
		}
	}
	msg := err.Error()
	for code := range objectUnavailableCodes {
		if strings.Contains(msg, "ret.code="+code) || strings.Contains(msg, `ret.code="`+code+`"`) {
			return true
		}
	}
	return matchesUnavailableText(msg)
}

func isUnavailableFromRaw(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var reply struct {
		Message string `json:"message"`
		Msg     string `json:"msg"`
		Reason  string `json:"reason"`
		Code    json.RawMessage `json:"code"`
		Ret     struct {
			Code json.RawMessage `json:"code"`
			Msg  string          `json:"msg"`
		} `json:"ret"`
	}
	if json.Unmarshal(raw, &reply) != nil {
		return false
	}
	for _, c := range []json.RawMessage{reply.Ret.Code, reply.Code} {
		if objectUnavailableCodes[strings.Trim(string(c), `"`)] {
			return true
		}
	}
	for _, text := range []string{reply.Ret.Msg, reply.Message, reply.Msg, reply.Reason} {
		if matchesUnavailableText(text) {
			return true
		}
	}
	return false
}

func matchesUnavailableText(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, sig := range objectUnavailableSignals {
		if strings.Contains(lower, sig) {
			return true
		}
	}
	return false
}
