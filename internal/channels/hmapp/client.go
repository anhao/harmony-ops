// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package hmapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

var secretTokenPattern = regexp.MustCompile(`hmapp_(at|rt|up)_[A-Za-z0-9._-]+`)

// RedactSecrets masks hmapp access/refresh/upload tokens in diagnostic strings.
func RedactSecrets(s string) string {
	return secretTokenPattern.ReplaceAllString(s, "hmapp_$1_[redacted]")
}

// Client talks to hmapp.atomgit.com OpenAPI v1 with lock-protected refresh token rotation.
type Client struct {
	BaseURL    string
	Store      TokenStore
	HTTP       *http.Client
	Now        func() time.Time
	OpenURL    func(string) error
	Sleep      func(context.Context, time.Duration) error
	ScopeForce string // optional explicit scope ("global" or "project")
}

// NewClient constructs a Client using baseURL (falling back to env and DefaultBaseURL).
func NewClient(baseURL string, store TokenStore) *Client {
	effective := strings.TrimSpace(baseURL)
	if effective == "" {
		effective = strings.TrimSpace(os.Getenv(EnvBaseURL))
	}
	if effective == "" {
		effective = DefaultBaseURL
	}
	effective = strings.TrimRight(effective, "/")
	return &Client{
		BaseURL: effective,
		Store:   store,
		HTTP:    &http.Client{Timeout: 60 * time.Second},
		Now:     func() time.Time { return time.Now().UTC() },
		OpenURL: openSystemBrowser,
		Sleep:   sleepContext,
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now().UTC()
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	return sleepContext(ctx, d)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func openSystemBrowser(target string) error {
	parsed, err := url.Parse(target)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return fmt.Errorf("refusing to open non-http(s) URL %q", target)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

func (c *Client) baseURLFor(session *StoredSession) string {
	if strings.TrimSpace(c.BaseURL) != "" && c.BaseURL != DefaultBaseURL {
		return strings.TrimRight(c.BaseURL, "/")
	}
	if session != nil && strings.TrimSpace(session.BaseURL) != "" {
		return strings.TrimRight(session.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (c *Client) doPublicJSON(ctx context.Context, method, path string, query url.Values, body any, dest any) error {
	return c.doJSONWithBearer(ctx, c.baseURLFor(nil), "", method, path, query, body, dest)
}

// doAuthJSON executes an authenticated /api/open/v1 call, proactively refreshing an
// expiring access token and retrying once on HTTP 401 under a cross-process file lock.
func (c *Client) doAuthJSON(ctx context.Context, method, path string, query url.Values, body any, dest any) error {
	loc, err := c.resolveSession()
	if err != nil {
		return err
	}
	baseURL := c.baseURLFor(&loc.Session)

	// Proactive refresh when access token expires within 60 seconds.
	if !loc.Session.ExpiresAt.IsZero() && c.now().Add(60*time.Second).After(loc.Session.ExpiresAt) && loc.Session.RefreshToken != "" {
		if refreshed, rErr := c.refreshLocked(ctx, loc); rErr == nil {
			loc = refreshed
		}
	}

	err = c.doJSONWithBearer(ctx, baseURL, loc.Session.AccessToken, method, path, query, body, dest)
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized && loc.Session.RefreshToken != "" {
		refreshed, rErr := c.refreshLocked(ctx, loc)
		if rErr != nil {
			return fmt.Errorf("hmapp token expired and automatic refresh failed (re-login with 'harmony-ops hmapp login'): %w", rErr)
		}
		return c.doJSONWithBearer(ctx, baseURL, refreshed.Session.AccessToken, method, path, query, body, dest)
	}
	return err
}

func (c *Client) resolveSession() (SessionLocation, error) {
	if c.ScopeForce != "" {
		return c.Store.Load(toScope(c.ScopeForce))
	}
	return c.Store.Resolve()
}

// refreshLocked uses a cross-process file lock so concurrent CLI calls never replay
// the same rotated refresh_token (which hmapp treats as token theft and revokes).
func (c *Client) refreshLocked(ctx context.Context, current SessionLocation) (SessionLocation, error) {
	lock := flock.New(current.Path + ".lock")
	lockCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	held, err := lock.TryLockContext(lockCtx, 100*time.Millisecond)
	if err != nil || !held {
		return SessionLocation{}, fmt.Errorf("could not acquire hmapp token refresh lock: %w", err)
	}
	defer func() { _ = lock.Unlock() }()

	// Double-check on disk: another process may have already rotated the token while we waited.
	latest, loadErr := c.Store.Load(current.Scope)
	if loadErr == nil && latest.Session.AccessToken != current.Session.AccessToken {
		if latest.Session.ExpiresAt.IsZero() || c.now().Add(30*time.Second).Before(latest.Session.ExpiresAt) {
			return latest, nil
		}
		current = latest
	}

	if strings.TrimSpace(current.Session.RefreshToken) == "" {
		return SessionLocation{}, errors.New("no refresh_token available")
	}

	var resp TokenResponse
	err = c.doJSONWithBearer(ctx, c.baseURLFor(&current.Session), "", http.MethodPost, "/api/open/v1/auth/token/refresh", nil, map[string]string{
		"client_id":     ClientID,
		"refresh_token": current.Session.RefreshToken,
	}, &resp)
	if err != nil {
		return SessionLocation{}, err
	}

	now := c.now()
	updated := StoredSession{
		BaseURL:          c.baseURLFor(&current.Session),
		TokenType:        resp.TokenType,
		AccessToken:      resp.AccessToken,
		RefreshToken:     resp.RefreshToken,
		Scope:            resp.Scope,
		User:             resp.User,
		ObtainedAt:       now,
		ExpiresAt:        now.Add(time.Duration(resp.ExpiresIn) * time.Second),
		RefreshExpiresAt: now.Add(time.Duration(resp.RefreshExpiresIn) * time.Second),
	}
	path, saveErr := c.Store.Save(current.Scope, updated)
	if saveErr != nil {
		return SessionLocation{}, saveErr
	}
	return SessionLocation{Scope: current.Scope, Path: path, Session: updated}, nil
}

func (c *Client) doJSONWithBearer(ctx context.Context, baseURL, bearer, method, path string, query url.Values, body any, dest any) error {
	fullURL := baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "harmony-ops-hmapp")
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, resp.Header.Get("Retry-After"), rawResp)
	}
	if dest == nil || len(bytes.TrimSpace(rawResp)) == 0 {
		return nil
	}
	if err := json.Unmarshal(rawResp, dest); err != nil {
		return fmt.Errorf("parse hmapp response from %s %s: %w", method, path, err)
	}
	return nil
}

func parseAPIError(status int, retryAfterHeader string, raw []byte) *APIError {
	apiErr := &APIError{StatusCode: status}
	if retryAfterHeader != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(retryAfterHeader)); err == nil && secs > 0 {
			apiErr.RetryAfter = secs
		}
	}
	var parsed struct {
		Code       string            `json:"code"`
		Message    string            `json:"message"`
		RequestID  string            `json:"requestId"`
		Error      string            `json:"error"`
		Interval   int               `json:"interval"`
		Errors     map[string]string `json:"errors"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		apiErr.Code = strings.TrimSpace(parsed.Code)
		apiErr.Message = RedactSecrets(strings.TrimSpace(parsed.Message))
		apiErr.RequestID = strings.TrimSpace(parsed.RequestID)
		apiErr.OAuthError = strings.TrimSpace(parsed.Error)
		apiErr.Interval = parsed.Interval
		apiErr.Fields = parsed.Errors
	}
	if apiErr.Code == "" && apiErr.OAuthError == "" && apiErr.Message == "" {
		snippet := RedactSecrets(strings.TrimSpace(string(raw)))
		if len(snippet) > 240 {
			snippet = snippet[:240] + "..."
		}
		apiErr.RawSnippet = snippet
	}
	return apiErr
}
