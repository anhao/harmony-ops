// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/channels/hmapp"
	"harmony-ops/internal/config"
	"harmony-ops/internal/project"
	"harmony-ops/internal/sideload"
)

func hmappGroup() *cobra.Command {
	var baseURL, tokenScope string

	group := &cobra.Command{
		Use:   "hmapp",
		Short: "[Community] HMPC Sideload (hmapp.atomgit.com) HarmonyOS PC open-source index",
		Long: "Third-party community channel for HMPC Sideload (https://hmapp.atomgit.com), an open-source HarmonyOS PC sideload index.\n" +
			"Strictly separate from Huawei official AppGallery Connect (AGC): uses its own browser device-code login (AtomGit account)\n" +
			"and stores tokens under .harmony-ops/channels/hmapp/token.json (never touches Huawei AGC credentials).\n\n" +
			"Typical workflow:\n" +
			"  harmony-ops hmapp login\n" +
			"  harmony-ops hmapp apps --package com.example.app\n" +
			"  harmony-ops hmapp submit --file build/release.app --icon icon.png --screenshot shot1.png --confirm-rights ...\n" +
			"  harmony-ops hmapp status <submissionId>",
		GroupID: groupCommunity,
	}
	group.PersistentFlags().StringVar(&baseURL, "base-url", "", "override hmapp API base URL (env "+hmapp.EnvBaseURL+", default "+hmapp.DefaultBaseURL+")")
	group.PersistentFlags().StringVar(&tokenScope, "token-scope", "", "force token storage scope to read: global or project (defaults to project then global)")

	newClient := func() (*hmapp.Client, error) {
		store, err := hmapp.CurrentStore()
		if err != nil {
			return nil, err
		}
		client := hmapp.NewClient(baseURL, store)
		if strings.TrimSpace(tokenScope) != "" {
			s := strings.ToLower(strings.TrimSpace(tokenScope))
			if s != "global" && s != "project" {
				return nil, fmt.Errorf("invalid --token-scope %q (use global or project)", tokenScope)
			}
			client.ScopeForce = s
		}
		return client, nil
	}

	group.AddCommand(
		hmappLoginCommand(newClient),
		hmappLogoutCommand(newClient),
		hmappWhoamiCommand(newClient),
		hmappAppsCommand(newClient),
		hmappAppCommand(newClient),
		hmappLicensesCommand(newClient),
		hmappUploadCommand(newClient),
		hmappSubmitCommand(newClient),
		hmappSubmissionsCommand(newClient),
		hmappStatusCommand(newClient),
		hmappWithdrawCommand(newClient),
		hmappCommentsGroup(newClient),
	)
	return group
}

func hmappLoginCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var scope, oauthScope, deviceName string
	var noBrowser bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authorize hmapp via browser device-code login (reuses AtomGit account)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s := strings.ToLower(strings.TrimSpace(scope))
			if s != "global" && s != "project" {
				return fmt.Errorf("invalid --scope %q (use global or project)", scope)
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.Login(cmd.Context(), hmapp.LoginOptions{
				Scope:      s,
				OAuthScope: oauthScope,
				DeviceName: deviceName,
				NoBrowser:  noBrowser,
				OnPrompt: func(dc hmapp.DeviceCodeResponse, opened bool, openErr error) {
					errOut := cmd.ErrOrStderr()
					if opened {
						fmt.Fprintf(errOut, "Opened browser for hmapp authorization: %s\n", dc.VerificationURIComplete)
					} else {
						if openErr != nil {
							fmt.Fprintf(errOut, "Could not open browser automatically (%v).\n", openErr)
						}
						fmt.Fprintf(errOut, "Open this URL in your browser to authorize hmapp:\n  %s\n", dc.VerificationURIComplete)
					}
					fmt.Fprintf(errOut, "User code: %s (expires in %ds; waiting for confirmation...)\n", dc.UserCode, dc.ExpiresIn)
				},
			})
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&scope, "scope", "global", "token storage scope: global (~/.harmony-ops) or project (./.harmony-ops)")
	f.StringVar(&oauthScope, "oauth-scope", hmapp.DefaultScope, "space-separated OAuth scopes (submission:read, submission:write, comments:write)")
	f.StringVar(&deviceName, "device-name", "", "optional device label shown on the hmapp authorization page")
	f.BoolVar(&noBrowser, "no-browser", false, "do not launch a browser; print the authorization URL and user code on stderr")
	return cmd
}

func hmappLogoutCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var scope string
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Revoke the current hmapp device authorization and remove local token",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if scope != "" && scope != "global" && scope != "project" {
				return fmt.Errorf("invalid --scope %q (use global or project)", scope)
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.Logout(cmd.Context(), scope)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	cmd.Flags().StringVar(&scope, "scope", "", "specific token storage scope to log out (global or project; defaults to active scope)")
	return cmd
}

func hmappWhoamiCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Verify current hmapp login session and granted scopes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			me, err := client.Me(cmd.Context())
			if err != nil {
				return err
			}
			loc, _ := client.Store.Resolve()
			return encodeNoEscape(cmd, map[string]any{
				"channel":            "hmapp",
				"base_url":           client.BaseURL,
				"storage_scope":      string(loc.Scope),
				"token_path":         loc.Path,
				"user":               me.User,
				"scopes":             me.Scopes,
				"expires_at":         loc.Session.ExpiresAt,
				"refresh_expires_at": loc.Session.RefreshExpiresAt,
			})
		},
	}
}

func hmappAppsCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var pkgName, query string
	var page, pageSize int
	var fromProject bool
	cmd := &cobra.Command{
		Use:   "apps",
		Short: "Query listed hmapp apps or check submission_mode for a package_name",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if fromProject && strings.TrimSpace(pkgName) == "" {
				detected, err := detectProjectBundleName()
				if err != nil {
					return err
				}
				pkgName = detected
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.ListApps(cmd.Context(), pkgName, query, page, pageSize)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&pkgName, "package", "", "exact package_name lookup (returns submission_mode: create or update)")
	f.BoolVar(&fromProject, "from-project", false, "auto-detect --package from current HarmonyOS project AppScope/app.json5")
	f.StringVarP(&query, "query", "q", "", "search by app name, package name, developer, or description")
	f.IntVar(&page, "page", 1, "page number (default 1)")
	f.IntVar(&pageSize, "page-size", 20, "page size (1-48)")
	return cmd
}

func hmappAppCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "app <appId>",
		Short: "Show details of a listed hmapp application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.GetApp(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
}

func hmappLicensesCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "licenses",
		Short: "List supported SPDX open-source licenses for hmapp submissions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if offline {
				items := make([]hmapp.LicenseItem, 0, len(hmapp.ValidLicenses))
				for _, id := range hmapp.ValidLicenses {
					items = append(items, hmapp.LicenseItem{ID: id, Name: id})
				}
				return encodeNoEscape(cmd, hmapp.LicensesResponse{Items: items})
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.ListLicenses(cmd.Context())
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "print the built-in 16 SPDX license IDs without calling hmapp")
	return cmd
}

func hmappUploadCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var purpose, pkgName, filePath string
	cmd := &cobra.Command{
		Use:   "upload",
		Short: "Upload a .app package, icon, or screenshot to hmapp and return file_id",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(pkgName) == "" {
				if detected, err := detectProjectBundleName(); err == nil {
					pkgName = detected
				}
			}
			if strings.TrimSpace(pkgName) == "" {
				return errors.New("missing --package (could not auto-detect bundleName from current project)")
			}
			if strings.TrimSpace(filePath) == "" {
				return errors.New("--file is required")
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.UploadFile(cmd.Context(), purpose, pkgName, filePath)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&purpose, "purpose", "package", "file purpose: package (.app), icon (<=2MB), or screenshot (<=5MB)")
	f.StringVar(&pkgName, "package", "", "application package_name (auto-detected from current project if omitted)")
	f.StringVar(&filePath, "file", "", "local file path to upload")
	return cmd
}

func hmappSubmitCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var mode, name, pkgName, developer, version, description, repoURL, license, homepage, contact string
	var pkgFile, pkgFileID, iconFile, iconFileID string
	var screenshotFiles, screenshotFileIDs []string
	var confirmRights, dryRun, localInstaller bool
	var jar string

	cmd := &cobra.Command{
		Use:   "submit",
		Short: "Upload files (if provided) and submit a new HarmonyOS PC open-source app or update to hmapp",
		Long: "End-to-end submission workflow for HMPC Sideload (hmapp.atomgit.com):\n" +
			"  1. Resolves package_name (auto-detects from current HarmonyOS project if --package is omitted).\n" +
			"  2. When --mode auto (default), queries GET /api/open/v1/apps?package_name=... to pick create or update.\n" +
			"  3. Uploads any local --file (.app), --icon, and --screenshot files via presign + PUT.\n" +
			"  4. Submits POST /api/open/v1/submissions (requires explicit --confirm-rights).\n\n" +
			"Use --dry-run to validate all parameters and preview the request payload without uploading or submitting.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if pkgFile != "" && pkgFileID != "" {
				return errors.New("cannot combine --file with --package-file-id")
			}
			if iconFile != "" && iconFileID != "" {
				return errors.New("cannot combine --icon with --icon-file-id")
			}
			if len(screenshotFiles) > 0 && len(screenshotFileIDs) > 0 {
				return errors.New("cannot combine --screenshot with --screenshot-file-id")
			}
			if len(screenshotFiles)+len(screenshotFileIDs) > 5 {
				return errors.New("at most 5 screenshots are allowed")
			}

			if cmd.Flags().Changed("sign-tool") && !localInstaller {
				return errors.New("--sign-tool requires --sideload")
			}
			var verifiedSHA256 string
			if localInstaller {
				pkg, err := sideload.Verify(cmd.Context(), pkgFile, jar)
				if err != nil {
					return err
				}
				if (pkgName != "" && pkgName != pkg.BundleName) || (version != "" && version != pkg.VersionName) {
					return errors.New("--package or --version differs from the verified local installer")
				}
				pkgName, version = pkg.BundleName, pkg.VersionName
				verifiedSHA256 = pkg.SHA256
			}

			if strings.TrimSpace(pkgName) == "" {
				if detected, err := detectProjectBundleName(); err == nil {
					pkgName = detected
				}
			}
			if strings.TrimSpace(pkgName) == "" {
				return errors.New("missing --package (could not auto-detect bundleName from current project)")
			}

			resolvedMode := strings.ToLower(strings.TrimSpace(mode))
			if resolvedMode == "" {
				resolvedMode = "auto"
			}
			if resolvedMode != "auto" && resolvedMode != "create" && resolvedMode != "update" {
				return fmt.Errorf("invalid --mode %q (use auto, create, or update)", mode)
			}

			var client *hmapp.Client
			var err error
			if !dryRun || resolvedMode == "auto" {
				client, err = newClient()
				if err != nil {
					if !dryRun {
						return err
					}
					client = nil
				}
			}

			if resolvedMode == "auto" {
				if client != nil {
					if appsResp, qErr := client.ListApps(cmd.Context(), pkgName, "", 1, 1); qErr == nil && (appsResp.SubmissionMode == "create" || appsResp.SubmissionMode == "update") {
						resolvedMode = appsResp.SubmissionMode
					} else if !dryRun {
						return fmt.Errorf("could not auto-detect submission_mode for %s (pass --mode create or --mode update): %w", pkgName, qErr)
					}
				}
				if resolvedMode == "auto" {
					// Offline --dry-run fallback when not logged in.
					if (pkgFile != "" || pkgFileID != "") && (iconFile != "" || iconFileID != "") && (len(screenshotFiles) > 0 || len(screenshotFileIDs) > 0) {
						resolvedMode = "create"
					} else {
						resolvedMode = "update"
					}
				}
			}

			req := hmapp.SubmissionRequest{
				Mode:              resolvedMode,
				Name:              strings.TrimSpace(name),
				PackageName:       strings.TrimSpace(pkgName),
				Developer:         strings.TrimSpace(developer),
				Version:           strings.TrimSpace(version),
				Description:       strings.TrimSpace(description),
				RepoURL:           strings.TrimSpace(repoURL),
				License:           strings.TrimSpace(license),
				Homepage:          strings.TrimSpace(homepage),
				PackageFileID:     strings.TrimSpace(pkgFileID),
				IconFileID:        strings.TrimSpace(iconFileID),
				ScreenshotFileIDs: screenshotFileIDs,
				Contact:           strings.TrimSpace(contact),
				ConfirmRights:     confirmRights,
			}

			// Validate core fields before uploading any large .app files.
			if err := hmapp.ValidateSubmission(req, false); err != nil {
				return err
			}
			if resolvedMode == "create" {
				if pkgFile == "" && req.PackageFileID == "" {
					return errors.New("mode=create requires --file (.app) or --package-file-id")
				}
				if iconFile == "" && req.IconFileID == "" {
					return errors.New("mode=create requires --icon or --icon-file-id")
				}
				if len(screenshotFiles) == 0 && len(req.ScreenshotFileIDs) == 0 {
					return errors.New("mode=create requires 1 to 5 screenshots via --screenshot or --screenshot-file-id")
				}
			}

			if dryRun {
				preview := req
				if pkgFile != "" {
					preview.PackageFileID = "<upload:" + pkgFile + ">"
				}
				if iconFile != "" {
					preview.IconFileID = "<upload:" + iconFile + ">"
				}
				if len(screenshotFiles) > 0 {
					preview.ScreenshotFileIDs = make([]string, 0, len(screenshotFiles))
					for _, s := range screenshotFiles {
						preview.ScreenshotFileIDs = append(preview.ScreenshotFileIDs, "<upload:"+s+">")
					}
				}
				return encodeNoEscape(cmd, map[string]any{
					"dryRun":  true,
					"channel": "hmapp",
					"request": preview,
				})
			}

			if pkgFile != "" {
				up, upErr := client.UploadFileWithSHA256(cmd.Context(), "package", req.PackageName, pkgFile, verifiedSHA256)
				if upErr != nil {
					return fmt.Errorf("upload package failed: %w", upErr)
				}
				req.PackageFileID = up.FileID
			}
			if iconFile != "" {
				up, upErr := client.UploadFile(cmd.Context(), "icon", req.PackageName, iconFile)
				if upErr != nil {
					return fmt.Errorf("upload icon failed: %w", upErr)
				}
				req.IconFileID = up.FileID
			}
			if len(screenshotFiles) > 0 {
				ids := make([]string, 0, len(screenshotFiles))
				for _, sf := range screenshotFiles {
					up, upErr := client.UploadFile(cmd.Context(), "screenshot", req.PackageName, sf)
					if upErr != nil {
						return fmt.Errorf("upload screenshot %s failed: %w", sf, upErr)
					}
					ids = append(ids, up.FileID)
				}
				req.ScreenshotFileIDs = ids
			}

			sub, err := client.Submit(cmd.Context(), req)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, sub)
		},
	}

	f := cmd.Flags()
	f.StringVar(&mode, "mode", "auto", "submission mode: auto (detect via package_name), create, or update")
	f.StringVar(&name, "name", "", "application display name (1-40 chars)")
	f.StringVar(&pkgName, "package", "", "application package_name (auto-detected from current HarmonyOS project if omitted)")
	f.StringVar(&developer, "developer", "", "developer or team display name (1-40 chars)")
	f.StringVar(&version, "version", "", "version number starting with a digit, without leading 'v' (e.g. 1.0.0)")
	f.StringVar(&description, "description", "", "application description (10-2000 chars)")
	f.StringVar(&repoURL, "repo-url", "", "public open-source repository URL (e.g. https://atomgit.com/owner/repo)")
	f.StringVar(&license, "license", "", "SPDX license ID (run 'harmony-ops hmapp licenses --offline' to list all 16 values)")
	f.StringVar(&homepage, "homepage", "", "optional project homepage URL (<=500 chars)")
	f.StringVar(&contact, "contact", "", "optional private contact info for correction notices (<=120 chars)")
	f.StringVar(&pkgFile, "file", "", "local .app package file to upload")
	f.BoolVar(&localInstaller, "sideload", false, "verify Developer ID --file and use its bundleName and versionName before submission")
	signToolFlag(cmd, &jar)
	f.StringVar(&pkgFileID, "package-file-id", "", "pre-uploaded package file_id (alternative to --file)")
	f.StringVar(&iconFile, "icon", "", "local icon image file to upload (png/jpg/jpeg/webp, <=2MB)")
	f.StringVar(&iconFileID, "icon-file-id", "", "pre-uploaded icon file_id (alternative to --icon)")
	f.StringArrayVar(&screenshotFiles, "screenshot", nil, "local HarmonyOS PC screenshot file(s) to upload (repeatable, 1-5 images, <=5MB each)")
	f.StringArrayVar(&screenshotFileIDs, "screenshot-file-id", nil, "pre-uploaded screenshot file_id(s) (repeatable, alternative to --screenshot)")
	f.BoolVar(&confirmRights, "confirm-rights", false, "confirm the app is open-source with valid license and distribution rights (required)")
	f.BoolVar(&dryRun, "dry-run", false, "validate parameters and preview payload without uploading or submitting")
	return cmd
}

func hmappSubmissionsCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	var pkgName, status string
	var page, pageSize int
	cmd := &cobra.Command{
		Use:   "submissions",
		Short: "List your own hmapp submissions and review statuses",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.ListSubmissions(cmd.Context(), pkgName, status, page, pageSize)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&pkgName, "package", "", "filter by package_name")
	f.StringVar(&status, "status", "", "filter by status: pending_review, approved, rejected, withdrawn, unpublished, superseded")
	f.IntVar(&page, "page", 1, "page number (default 1)")
	f.IntVar(&pageSize, "page-size", 20, "page size (1-48)")
	return cmd
}

func hmappStatusCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "status <submissionId>",
		Short: "Check review status, app_url, or reject_reason of a submission",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.GetSubmission(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
}

func hmappWithdrawCommand(newClient func() (*hmapp.Client, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "withdraw <submissionId>",
		Short: "Withdraw one of your own pending_review submissions",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.WithdrawSubmission(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
}

func hmappCommentsGroup(newClient func() (*hmapp.Client, error)) *cobra.Command {
	group := &cobra.Command{
		Use:   "comments",
		Short: "Read or reply to public comments on an hmapp application",
	}

	var before string
	var limit int
	listCmd := &cobra.Command{
		Use:   "list <appId>",
		Short: "List comments on an hmapp application (reverse chronological)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.ListComments(cmd.Context(), args[0], before, limit)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, res)
		},
	}
	listCmd.Flags().IntVar(&limit, "limit", 20, "comments per page (1-50)")
	listCmd.Flags().StringVar(&before, "before", "", "cursor comment ID from the previous page")

	var content, replyTo string
	replyCmd := &cobra.Command{
		Use:   "reply <appId>",
		Short: "Post a public comment or reply to an existing comment (requires comments:write scope)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			res, err := client.PostComment(cmd.Context(), args[0], content, replyTo)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(res)
		},
	}
	replyCmd.Flags().StringVar(&content, "content", "", "comment text (1-500 chars, publicly visible)")
	replyCmd.Flags().StringVar(&replyTo, "reply-to", "", "optional comment ID under the same app to reply to")

	group.AddCommand(listCmd, replyCmd)
	return group
}

func detectProjectBundleName() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	var customDir string
	if store, storeErr := config.Current(); storeErr == nil {
		if ps, loadErr := store.LoadProjectSettings(); loadErr == nil {
			customDir = ps.HarmonyDir
		}
	}
	info, err := project.Detect(cwd, customDir)
	if err != nil {
		return "", err
	}
	if !info.Detected || info.BundleName == "" {
		return "", errors.New("could not detect HarmonyOS bundleName from current directory")
	}
	return info.BundleName, nil
}
