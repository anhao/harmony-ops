// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package hmapp implements the third-party community channel client for
// HMPC Sideload (https://hmapp.atomgit.com/openapi), strictly isolated from
// Huawei AppGallery Connect (AGC) credentials and workflows.
package hmapp

import (
	"fmt"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://hmapp.atomgit.com"
	EnvBaseURL     = "HARMONY_OPS_HMAPP_BASE_URL"
	ClientID       = "harmony-ops"
	GrantType      = "urn:ietf:params:oauth:grant-type:device_code"
	DefaultScope   = "submission:read submission:write comments:write"

	MaxIconBytes       int64 = 2 * 1024 * 1024
	MaxScreenshotBytes int64 = 5 * 1024 * 1024
)

// ValidLicenses lists the official SPDX license identifiers accepted by hmapp OpenAPI v1.1.0.
var ValidLicenses = []string{
	"Apache-2.0",
	"MIT",
	"GPL-3.0-only",
	"GPL-2.0-only",
	"LGPL-3.0-only",
	"AGPL-3.0-only",
	"MPL-2.0",
	"BSD-3-Clause",
	"BSD-2-Clause",
	"ISC",
	"EPL-2.0",
	"Zlib",
	"MulanPSL-2.0",
	"Unlicense",
	"CC0-1.0",
	"Other",
}

type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

type DeviceCodeResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type TokenResponse struct {
	TokenType        string `json:"token_type"`
	AccessToken      string `json:"access_token"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int    `json:"refresh_expires_in"`
	Scope            string `json:"scope"`
	User             User   `json:"user"`
}

// StoredSession persists an authenticated hmapp device session on disk (0600).
type StoredSession struct {
	BaseURL          string    `json:"base_url"`
	TokenType        string    `json:"token_type"`
	AccessToken      string    `json:"access_token"`
	RefreshToken     string    `json:"refresh_token"`
	Scope            string    `json:"scope"`
	User             User      `json:"user"`
	ObtainedAt       time.Time `json:"obtained_at"`
	ExpiresAt        time.Time `json:"expires_at"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

type MeResponse struct {
	User   User     `json:"user"`
	Scopes []string `json:"scopes"`
}

type RevokeResponse struct {
	Revoked bool `json:"revoked"`
}

type AppPackage struct {
	Size        *int64 `json:"size"`
	DownloadURL string `json:"download_url"`
}

type App struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	PackageName string      `json:"package_name"`
	Developer   string      `json:"developer"`
	Version     string      `json:"version"`
	Description string      `json:"description"`
	RepoURL     string      `json:"repo_url"`
	License     string      `json:"license"`
	Homepage    string      `json:"homepage"`
	Icon        string      `json:"icon"`
	Screenshots []string    `json:"screenshots"`
	Downloads   int         `json:"downloads"`
	AppURL      string      `json:"app_url"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
	Package     *AppPackage `json:"package"`
}

type AppsResponse struct {
	Items          []App  `json:"items"`
	Total          int    `json:"total"`
	Page           int    `json:"page"`
	PageSize       int    `json:"pageSize"`
	SubmissionMode string `json:"submission_mode,omitempty"`
}

type LicenseItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	Hint string `json:"hint,omitempty"`
}

type LicensesResponse struct {
	Items []LicenseItem `json:"items"`
}

type PresignRequest struct {
	Purpose     string `json:"purpose"`
	PackageName string `json:"package_name"`
	FileName    string `json:"file_name"`
	FileSize    int64  `json:"file_size"`
	SHA256      string `json:"sha256"`
}

type PresignResponse struct {
	FileID       string            `json:"file_id"`
	UploadMethod string            `json:"upload_method"`
	UploadURL    string            `json:"upload_url"`
	Headers      map[string]string `json:"headers"`
	ExpiresIn    int               `json:"expires_in"`
}

type UploadResult struct {
	FileID    string `json:"file_id"`
	FileSize  int64  `json:"file_size"`
	SHA256    string `json:"sha256"`
	ExpiresIn int    `json:"expires_in"`
}

// SubmissionRequest matches both V1Create and V1Update (additionalProperties: false).
type SubmissionRequest struct {
	Mode              string   `json:"mode"`
	Name              string   `json:"name"`
	PackageName       string   `json:"package_name"`
	Developer         string   `json:"developer"`
	Version           string   `json:"version"`
	Description       string   `json:"description"`
	RepoURL           string   `json:"repo_url"`
	License           string   `json:"license"`
	Homepage          string   `json:"homepage,omitempty"`
	PackageFileID     string   `json:"package_file_id,omitempty"`
	IconFileID        string   `json:"icon_file_id,omitempty"`
	ScreenshotFileIDs []string `json:"screenshot_file_ids,omitempty"`
	Contact           string   `json:"contact,omitempty"`
	ConfirmRights     bool     `json:"confirm_rights"`
}

type Submission struct {
	SubmissionID string `json:"submission_id"`
	Mode         string `json:"mode"`
	Name         string `json:"name"`
	PackageName  string `json:"package_name"`
	Version      string `json:"version"`
	Status       string `json:"status"`
	SubmittedAt  string `json:"submitted_at"`
	ReviewedAt   string `json:"reviewed_at,omitempty"`
	RejectReason string `json:"reject_reason,omitempty"`
	AppID        string `json:"app_id,omitempty"`
	AppURL       string `json:"app_url,omitempty"`
}

type SubmissionsResponse struct {
	Items    []Submission `json:"items"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"pageSize"`
}

type Comment struct {
	ID        string  `json:"id"`
	AppID     string  `json:"app_id"`
	Author    string  `json:"author"`
	Content   string  `json:"content"`
	ReplyTo   *string `json:"reply_to"`
	CreatedAt string  `json:"created_at"`
}

type CommentsResponse struct {
	Items   []Comment `json:"items"`
	Total   int       `json:"total"`
	HasMore bool      `json:"has_more"`
}

type PostCommentRequest struct {
	Content string `json:"content"`
	ReplyTo string `json:"reply_to,omitempty"`
}

// APIError captures structured errors returned by hmapp /api/open/v1/*.
type APIError struct {
	StatusCode int               `json:"statusCode"`
	Code       string            `json:"code,omitempty"`
	Message    string            `json:"message,omitempty"`
	OAuthError string            `json:"error,omitempty"`
	RequestID  string            `json:"requestId,omitempty"`
	Interval   int               `json:"interval,omitempty"`
	Fields     map[string]string `json:"errors,omitempty"`
	RetryAfter int               `json:"retryAfter,omitempty"`
	RawSnippet string            `json:"rawSnippet,omitempty"`
}

func (e *APIError) Error() string {
	var parts []string
	parts = append(parts, fmt.Sprintf("hmapp HTTP %d", e.StatusCode))
	if e.OAuthError != "" {
		parts = append(parts, e.OAuthError)
	}
	if e.Code != "" && e.Code != e.OAuthError {
		parts = append(parts, e.Code)
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	if len(e.Fields) > 0 {
		var fs []string
		for k, v := range e.Fields {
			fs = append(fs, fmt.Sprintf("%s: %s", k, v))
		}
		parts = append(parts, "fields={" + strings.Join(fs, "; ") + "}")
	}
	if e.RetryAfter > 0 {
		parts = append(parts, fmt.Sprintf("retry-after=%ds", e.RetryAfter))
	}
	if e.RequestID != "" {
		parts = append(parts, "requestId="+e.RequestID)
	}
	if e.Code == "" && e.OAuthError == "" && e.Message == "" && e.RawSnippet != "" {
		parts = append(parts, e.RawSnippet)
	}
	return strings.Join(parts, ": ")
}
