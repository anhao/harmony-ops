// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package hmapp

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
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"harmony-ops/internal/config"
)

var (
	packageNamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.]{2,79}$`)
	versionPattern     = regexp.MustCompile(`^[0-9][0-9A-Za-z.+-]{0,19}$`)
)

func toScope(raw string) config.Scope {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "project":
		return config.Project
	default:
		return config.Global
	}
}

// LoginOptions controls the interactive OAuth 2.0 Device Flow login.
type LoginOptions struct {
	Scope      string // storage scope: global (default) or project
	OAuthScope string // space-separated OAuth scopes
	DeviceName string
	NoBrowser  bool
	OnPrompt   func(code DeviceCodeResponse, browserOpened bool, browserErr error)
}

// LoginResult is returned on successful device authorization (no raw secrets exposed).
type LoginResult struct {
	Channel          string    `json:"channel"`
	BaseURL          string    `json:"base_url"`
	StorageScope     string    `json:"storage_scope"`
	TokenPath        string    `json:"token_path"`
	OAuthScope       string    `json:"scope"`
	User             User      `json:"user"`
	ExpiresAt        time.Time `json:"expires_at"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

// RequestDeviceCode starts a Device Authorization session on hmapp.
func (c *Client) RequestDeviceCode(ctx context.Context, oauthScope, deviceName string) (DeviceCodeResponse, error) {
	if strings.TrimSpace(oauthScope) == "" {
		oauthScope = DefaultScope
	}
	if strings.TrimSpace(deviceName) == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "cli"
		}
		deviceName = fmt.Sprintf("%s (%s/%s)", host, runtime.GOOS, runtime.GOARCH)
	}
	if utf8.RuneCountInString(deviceName) > 100 {
		deviceName = string([]rune(deviceName)[:100])
	}
	var resp DeviceCodeResponse
	err := c.doPublicJSON(ctx, http.MethodPost, "/api/open/v1/auth/device/code", nil, map[string]string{
		"client_id":   ClientID,
		"device_name": deviceName,
		"scope":       oauthScope,
	}, &resp)
	return resp, err
}

// Login performs the complete OAuth 2.0 Device Flow and saves the resulting session.
func (c *Client) Login(ctx context.Context, opts LoginOptions) (LoginResult, error) {
	storageScope := toScope(opts.Scope)
	dc, err := c.RequestDeviceCode(ctx, opts.OAuthScope, opts.DeviceName)
	if err != nil {
		return LoginResult{}, err
	}

	var browserOpened bool
	var browserErr error
	if !opts.NoBrowser && c.OpenURL != nil {
		target := dc.VerificationURIComplete
		if target == "" {
			target = dc.VerificationURI
		}
		browserErr = c.OpenURL(target)
		browserOpened = browserErr == nil
	}
	if opts.OnPrompt != nil {
		opts.OnPrompt(dc, browserOpened, browserErr)
	}

	interval := dc.Interval
	if interval <= 0 {
		interval = 3
	}
	expiresIn := dc.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 600
	}
	deadline := c.now().Add(time.Duration(expiresIn) * time.Second)

	for {
		if c.now().After(deadline) {
			return LoginResult{}, errors.New("hmapp device authorization timed out; run 'harmony-ops hmapp login' again")
		}
		if err := c.sleep(ctx, time.Duration(interval)*time.Second); err != nil {
			return LoginResult{}, err
		}

		var tok TokenResponse
		err := c.doPublicJSON(ctx, http.MethodPost, "/api/open/v1/auth/device/token", nil, map[string]string{
			"client_id":   ClientID,
			"device_code": dc.DeviceCode,
			"grant_type":  GrantType,
		}, &tok)
		if err == nil {
			now := c.now()
			session := StoredSession{
				BaseURL:          c.baseURLFor(nil),
				TokenType:        tok.TokenType,
				AccessToken:      tok.AccessToken,
				RefreshToken:     tok.RefreshToken,
				Scope:            tok.Scope,
				User:             tok.User,
				ObtainedAt:       now,
				ExpiresAt:        now.Add(time.Duration(tok.ExpiresIn) * time.Second),
				RefreshExpiresAt: now.Add(time.Duration(tok.RefreshExpiresIn) * time.Second),
			}
			path, saveErr := c.Store.Save(storageScope, session)
			if saveErr != nil {
				return LoginResult{}, saveErr
			}
			return LoginResult{
				Channel:          "hmapp",
				BaseURL:          session.BaseURL,
				StorageScope:     string(storageScope),
				TokenPath:        path,
				OAuthScope:       session.Scope,
				User:             session.User,
				ExpiresAt:        session.ExpiresAt,
				RefreshExpiresAt: session.RefreshExpiresAt,
			}, nil
		}

		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			return LoginResult{}, err
		}
		switch apiErr.OAuthError {
		case "authorization_pending":
			continue
		case "slow_down":
			if apiErr.Interval > interval {
				interval = apiErr.Interval
			} else {
				interval += 2
			}
			continue
		case "access_denied":
			return LoginResult{}, errors.New("hmapp authorization was denied in the browser")
		case "expired_token":
			return LoginResult{}, errors.New("hmapp device code expired; run 'harmony-ops hmapp login' again")
		default:
			if apiErr.StatusCode == http.StatusTooManyRequests {
				if apiErr.RetryAfter > interval {
					interval = apiErr.RetryAfter
				} else {
					interval += 2
				}
				continue
			}
			return LoginResult{}, err
		}
	}
}

// Me verifies the current access token and returns account info & granted scopes.
func (c *Client) Me(ctx context.Context) (MeResponse, error) {
	var resp MeResponse
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/me", nil, nil, &resp)
	return resp, err
}

// Logout revokes the remote device authorization (best-effort if already expired) and removes the local token.
func (c *Client) Logout(ctx context.Context, explicitScope string) (map[string]any, error) {
	var loc SessionLocation
	var err error
	if explicitScope != "" {
		loc, err = c.Store.Load(toScope(explicitScope))
	} else {
		loc, err = c.Store.Resolve()
	}
	if err != nil {
		return nil, err
	}

	remoteRevoked := false
	var revokeWarn string
	var revokeResp RevokeResponse
	if revErr := c.doJSONWithBearer(ctx, c.baseURLFor(&loc.Session), loc.Session.AccessToken, http.MethodPost, "/api/open/v1/auth/revoke", nil, nil, &revokeResp); revErr != nil {
		revokeWarn = revErr.Error()
	} else {
		remoteRevoked = revokeResp.Revoked
	}

	deletedPath, delErr := c.Store.Delete(loc.Scope)
	if delErr != nil {
		return nil, delErr
	}
	out := map[string]any{
		"channel":        "hmapp",
		"storage_scope":  string(loc.Scope),
		"token_path":     deletedPath,
		"local_removed":  true,
		"remote_revoked": remoteRevoked,
	}
	if revokeWarn != "" {
		out["remote_warning"] = revokeWarn
	}
	return out, nil
}

// ListApps queries listed hmapp applications and optionally checks submission_mode by package_name.
func (c *Client) ListApps(ctx context.Context, packageName, query string, page, pageSize int) (AppsResponse, error) {
	q := url.Values{}
	if strings.TrimSpace(packageName) != "" {
		q.Set("package_name", strings.TrimSpace(packageName))
	}
	if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		q.Set("pageSize", strconv.Itoa(pageSize))
	}
	var resp AppsResponse
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/apps", q, nil, &resp)
	return resp, err
}

// GetApp returns details for a single listed application.
func (c *Client) GetApp(ctx context.Context, appID string) (App, error) {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return App{}, errors.New("appId is required")
	}
	var resp App
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/apps/"+url.PathEscape(appID), nil, nil, &resp)
	return resp, err
}

// ListLicenses fetches the official license catalog from hmapp.
func (c *Client) ListLicenses(ctx context.Context) (LicensesResponse, error) {
	var resp LicensesResponse
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/licenses", nil, nil, &resp)
	return resp, err
}

// UploadFile validates a local file, computes SHA-256, calls uploads/presign, and streams PUT binary upload.
func (c *Client) UploadFile(ctx context.Context, purpose, packageName, filePath string) (UploadResult, error) {
	return c.UploadFileWithSHA256(ctx, purpose, packageName, filePath, "")
}

// UploadFileWithSHA256 pins a previously verified package to its digest. Hash
// and upload from the same descriptor, even if a concurrent build replaces it.
func (c *Client) UploadFileWithSHA256(ctx context.Context, purpose, packageName, filePath, expectedSHA256 string) (UploadResult, error) {
	purpose = strings.TrimSpace(purpose)
	packageName = strings.TrimSpace(packageName)
	if !packageNamePattern.MatchString(packageName) {
		return UploadResult{}, fmt.Errorf("invalid package_name %q (must match ^[a-zA-Z][a-zA-Z0-9_.]{2,79}$)", packageName)
	}
	info, err := os.Stat(filePath)
	if err != nil {
		return UploadResult{}, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return UploadResult{}, fmt.Errorf("upload file %s must be a non-empty regular file", filePath)
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	switch purpose {
	case "package":
		if ext != ".app" {
			return UploadResult{}, fmt.Errorf("hmapp package must be a .app file (got %q)", ext)
		}
	case "icon":
		if !slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, ext) {
			return UploadResult{}, fmt.Errorf("hmapp icon must be png/jpg/jpeg/webp (got %q)", ext)
		}
		if info.Size() > MaxIconBytes {
			return UploadResult{}, fmt.Errorf("hmapp icon %s exceeds 2 MB limit (%d bytes)", filePath, info.Size())
		}
	case "screenshot":
		if !slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, ext) {
			return UploadResult{}, fmt.Errorf("hmapp screenshot must be png/jpg/jpeg/webp (got %q)", ext)
		}
		if info.Size() > MaxScreenshotBytes {
			return UploadResult{}, fmt.Errorf("hmapp screenshot %s exceeds 5 MB limit (%d bytes)", filePath, info.Size())
		}
	default:
		return UploadResult{}, fmt.Errorf("invalid upload purpose %q (use package, icon, or screenshot)", purpose)
	}

	f, err := os.Open(filePath)
	if err != nil {
		return UploadResult{}, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return UploadResult{}, err
	}
	sumHex := hex.EncodeToString(h.Sum(nil))
	if expectedSHA256 != "" && expectedSHA256 != sumHex {
		return UploadResult{}, errors.New("installer changed after verification")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return UploadResult{}, err
	}

	var presign PresignResponse
	err = c.doAuthJSON(ctx, http.MethodPost, "/api/open/v1/uploads/presign", nil, PresignRequest{
		Purpose:     purpose,
		PackageName: packageName,
		FileName:    filepath.Base(filePath),
		FileSize:    info.Size(),
		SHA256:      sumHex,
	}, &presign)
	if err != nil {
		return UploadResult{}, err
	}

	method := presign.UploadMethod
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, presign.UploadURL, f)
	if err != nil {
		return UploadResult{}, err
	}
	req.ContentLength = info.Size()
	for k, v := range presign.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "harmony-ops-hmapp")

	// Large .app uploads may take longer than the default 60s JSON client timeout.
	uploadHTTP := *c.httpClient()
	uploadHTTP.Timeout = 10 * time.Minute
	resp, err := uploadHTTP.Do(req)
	if err != nil {
		return UploadResult{}, err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return UploadResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return UploadResult{}, parseAPIError(resp.StatusCode, resp.Header.Get("Retry-After"), rawResp)
	}
	var out UploadResult
	if err := json.Unmarshal(rawResp, &out); err != nil {
		return UploadResult{}, fmt.Errorf("parse hmapp upload response: %w", err)
	}
	if out.FileID == "" {
		out.FileID = presign.FileID
	}
	return out, nil
}

// ValidateSubmission checks client-side constraints matching hmapp OpenAPI v1.1.0 before any network call.
func ValidateSubmission(req SubmissionRequest, requireFileIDs bool) error {
	if req.Mode != "create" && req.Mode != "update" {
		return fmt.Errorf("invalid mode %q (use create or update)", req.Mode)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(req.Name)); n < 1 || n > 40 {
		return errors.New("--name must be 1 to 40 characters")
	}
	if !packageNamePattern.MatchString(strings.TrimSpace(req.PackageName)) {
		return fmt.Errorf("invalid --package %q (must start with a letter, 3-80 chars, only letters/digits/underscore/dot)", req.PackageName)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(req.Developer)); n < 1 || n > 40 {
		return errors.New("--developer must be 1 to 40 characters")
	}
	if !versionPattern.MatchString(strings.TrimSpace(req.Version)) {
		return fmt.Errorf("invalid --version %q (must start with a digit without leading 'v', e.g. 1.0.0)", req.Version)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(req.Description)); n < 10 || n > 2000 {
		return errors.New("--description must be 10 to 2000 characters")
	}
	u, err := url.Parse(strings.TrimSpace(req.RepoURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("invalid --repo-url %q (must be a valid http/https repository URL)", req.RepoURL)
	}
	if !slices.Contains(ValidLicenses, strings.TrimSpace(req.License)) {
		return fmt.Errorf("invalid --license %q (allowed: %s)", req.License, strings.Join(ValidLicenses, ", "))
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Homepage)) > 500 {
		return errors.New("--homepage cannot exceed 500 characters")
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Contact)) > 120 {
		return errors.New("--contact cannot exceed 120 characters")
	}
	if !req.ConfirmRights {
		return errors.New("--confirm-rights is required to confirm the app is open-source with valid license and distribution rights")
	}
	if len(req.ScreenshotFileIDs) > 5 {
		return errors.New("at most 5 screenshots are allowed")
	}
	if requireFileIDs && req.Mode == "create" {
		if strings.TrimSpace(req.PackageFileID) == "" {
			return errors.New("mode=create requires a .app package (--file or --package-file-id)")
		}
		if strings.TrimSpace(req.IconFileID) == "" {
			return errors.New("mode=create requires an app icon (--icon or --icon-file-id)")
		}
		if len(req.ScreenshotFileIDs) == 0 {
			return errors.New("mode=create requires 1 to 5 HarmonyOS PC screenshots (--screenshot or --screenshot-file-id)")
		}
	}
	return nil
}

// Submit posts a validated create/update submission to hmapp.
func (c *Client) Submit(ctx context.Context, req SubmissionRequest) (Submission, error) {
	if err := ValidateSubmission(req, true); err != nil {
		return Submission{}, err
	}
	var resp Submission
	err := c.doAuthJSON(ctx, http.MethodPost, "/api/open/v1/submissions", nil, req, &resp)
	return resp, err
}

// ListSubmissions lists the current user's submissions.
func (c *Client) ListSubmissions(ctx context.Context, packageName, status string, page, pageSize int) (SubmissionsResponse, error) {
	q := url.Values{}
	if strings.TrimSpace(packageName) != "" {
		q.Set("package_name", strings.TrimSpace(packageName))
	}
	if strings.TrimSpace(status) != "" {
		q.Set("status", strings.TrimSpace(status))
	}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		q.Set("pageSize", strconv.Itoa(pageSize))
	}
	var resp SubmissionsResponse
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/submissions", q, nil, &resp)
	return resp, err
}

// GetSubmission queries a single submission's review status.
func (c *Client) GetSubmission(ctx context.Context, submissionID string) (Submission, error) {
	submissionID = strings.TrimSpace(submissionID)
	if submissionID == "" {
		return Submission{}, errors.New("submissionId is required")
	}
	var resp Submission
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/submissions/"+url.PathEscape(submissionID), nil, nil, &resp)
	return resp, err
}

// WithdrawSubmission withdraws a pending_review submission owned by the current user.
func (c *Client) WithdrawSubmission(ctx context.Context, submissionID string) (Submission, error) {
	submissionID = strings.TrimSpace(submissionID)
	if submissionID == "" {
		return Submission{}, errors.New("submissionId is required")
	}
	var resp Submission
	err := c.doAuthJSON(ctx, http.MethodPost, "/api/open/v1/submissions/"+url.PathEscape(submissionID)+"/withdraw", nil, nil, &resp)
	return resp, err
}

// ListComments lists comments on an application.
func (c *Client) ListComments(ctx context.Context, appID, before string, limit int) (CommentsResponse, error) {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return CommentsResponse{}, errors.New("appId is required")
	}
	q := url.Values{}
	if strings.TrimSpace(before) != "" {
		q.Set("before", strings.TrimSpace(before))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var resp CommentsResponse
	err := c.doAuthJSON(ctx, http.MethodGet, "/api/open/v1/apps/"+url.PathEscape(appID)+"/comments", q, nil, &resp)
	return resp, err
}

// PostComment posts a public comment or replies to an existing comment.
func (c *Client) PostComment(ctx context.Context, appID, content, replyTo string) (Comment, error) {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return Comment{}, errors.New("appId is required")
	}
	content = strings.TrimSpace(content)
	if n := utf8.RuneCountInString(content); n < 1 || n > 500 {
		return Comment{}, errors.New("--content must be 1 to 500 characters")
	}
	var resp Comment
	err := c.doAuthJSON(ctx, http.MethodPost, "/api/open/v1/apps/"+url.PathEscape(appID)+"/comments", nil, PostCommentRequest{
		Content: content,
		ReplyTo: strings.TrimSpace(replyTo),
	}, &resp)
	return resp, err
}
