// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/config"
	"harmony-ops/internal/upload"
)

var bindPollInterval = 5 * time.Second

func uploadFile() *cobra.Command {
	var o upload.Options
	var bind, reuseStaged bool
	var releaseType, releasePhase string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "file",
		Short: "Upload a local file, optionally stage or bind a release package and wait for compilation",
		Long: "Upload a local package or asset to Huawei OBS.\n" +
			"When uploading a .app/.hap without --bind-package, the objectId and package metadata are recorded in .harmony-ops/staged-uploads.json for later 'harmony-ops upload bind'.\n" +
			"When --bind-package is set, matching recent staged uploads (same appId and sha256) are reused automatically before uploading again unless --reuse-staged=false is passed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if timeout <= 0 {
				return errors.New("timeout must be positive")
			}
			var err error
			o.AppID, err = resolveAppID(o.AppID)
			if err != nil {
				return err
			}
			if bind && o.Test {
				return errors.New("use testing add-package to associate a test build")
			}
			explicitReuse := cmd.Flags().Changed("reuse-staged")
			if !bind && explicitReuse && reuseStaged {
				return errors.New("--reuse-staged requires --bind-package")
			}
			c, err := clientFor(cmd, connectMethods)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			sender := upload.New(c)
			bindOpts := upload.BindOptions{
				ReleaseType:  strings.TrimSpace(releaseType),
				ReleasePhase: strings.TrimSpace(releasePhase),
				Interval:     bindPollInterval,
			}

			store, storeErr := config.Current()
			var stagedStore upload.StagedStore
			if storeErr == nil {
				stagedStore = upload.NewStagedStore(store.ProjectDir)
			}

			var expiredObjectID string
			if bind && reuseStaged && storeErr == nil && upload.IsPackageFile(o.File) {
				inspected, inspectErr := upload.InspectFile(o.File)
				if inspectErr != nil {
					return inspectErr
				}
				maxAge := upload.DefaultReuseWindow
				if explicitReuse {
					maxAge = 0
				}
				rec, found, findErr := stagedStore.FindReusable(o.AppID, inspected.SHA256, time.Now().UTC(), maxAge)
				if findErr != nil {
					emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("could not read staged uploads: %v", findErr))
				} else if found {
					receipt := rec.Result()
					if receipt.FileName == "" {
						receipt.FileName = inspected.FileName
					}
					pkg, bindErr := sender.BindAndWaitWithOptions(ctx, o.AppID, receipt, bindOpts)
					if bindErr == nil {
						if _, markErr := stagedStore.MarkBound(ctx, o.AppID, receipt.ObjectID, receipt.SHA256, pkg.PackageID, time.Now().UTC()); markErr != nil {
							emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("package bound, but updating staged uploads failed: %v", markErr))
						}
						return encodeBoundResult(cmd.OutOrStdout(), receipt, pkg, true, false, "")
					}
					if upload.IsObjectUnavailable(bindErr) {
						expiredObjectID = receipt.ObjectID
						emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("staged object %s is no longer available on Huawei storage; falling back to uploading %s", receipt.ObjectID, o.File))
						_, _, _ = stagedStore.Prune(ctx, upload.PruneOptions{AppID: o.AppID, ObjectID: receipt.ObjectID})
					} else {
						result := map[string]any{"file": receipt, "status": "uploaded", "reusedStaged": true}
						if !receipt.UploadedAt.IsZero() {
							result["uploadedAt"] = receipt.UploadedAt
						}
						if pkg.PackageID != "" {
							result["packageId"] = pkg.PackageID
							_, _ = stagedStore.MarkBound(ctx, o.AppID, receipt.ObjectID, receipt.SHA256, pkg.PackageID, time.Now().UTC())
						}
						return errors.Join(bindErr, json.NewEncoder(cmd.OutOrStdout()).Encode(result))
					}
				}
			}

			receipt, err := sender.Upload(ctx, o)
			if err != nil {
				return err
			}
			result := map[string]any{"file": receipt}
			if !receipt.UploadedAt.IsZero() {
				result["uploadedAt"] = receipt.UploadedAt
			}
			if !bind {
				if upload.IsPackageFile(o.File) {
					if rec, stageErr := stagePackageUpload(ctx, store, storeErr, o, receipt); stageErr != nil {
						emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("upload succeeded, but could not record staged upload: %v", stageErr))
					} else {
						result["staged"] = rec
					}
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
			}

			pkg, err := sender.BindAndWaitWithOptions(ctx, o.AppID, receipt, bindOpts)
			if err != nil {
				// Upload already succeeded. Preserve the object ID, including when the
				// association timed out before the API returned a package ID.
				result["status"] = "uploaded"
				if pkg.PackageID != "" {
					result["packageId"] = pkg.PackageID
					if storeErr == nil {
						_, _ = stagedStore.MarkBound(ctx, o.AppID, receipt.ObjectID, receipt.SHA256, pkg.PackageID, time.Now().UTC())
					}
				} else if upload.IsPackageFile(o.File) && !upload.IsObjectUnavailable(err) {
					if rec, stageErr := stagePackageUpload(ctx, store, storeErr, o, receipt); stageErr != nil {
						emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("upload succeeded, but could not record staged upload: %v", stageErr))
					} else {
						result["staged"] = rec
					}
				}
				return errors.Join(err, json.NewEncoder(cmd.OutOrStdout()).Encode(result))
			}
			if storeErr == nil {
				if _, markErr := stagedStore.MarkBound(ctx, o.AppID, receipt.ObjectID, receipt.SHA256, pkg.PackageID, time.Now().UTC()); markErr != nil {
					emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("package bound, but updating staged uploads failed: %v", markErr))
				}
			}
			return encodeBoundResult(cmd.OutOrStdout(), receipt, pkg, false, expiredObjectID != "", expiredObjectID)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.File, "file", "", "local package or asset")
	cmd.MarkFlagRequired("file")
	f.StringVar(&o.AppID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&o.Mainland, "mainland", "", "0 or 1 when required for distribution")
	f.Int64Var(&o.PartSize, "part-size", 0, "multipart chunk size in bytes, zero selects automatically")
	f.BoolVar(&o.Test, "test", false, "multipart test upload")
	f.BoolVar(&bind, "bind-package", false, "associate the package with the commercial version and verify compilation")
	f.BoolVar(&reuseStaged, "reuse-staged", true, "when --bind-package is set, try reusing a matching local staged upload before uploading again")
	f.StringVar(&releaseType, "release-type", "", "optional releaseType query parameter when binding (e.g. 1 public, 7 enterprise)")
	f.StringVar(&releasePhase, "release-phase", "", "optional releasePhase query parameter when binding (e.g. 0 full, 3 phased)")
	f.DurationVar(&timeout, "timeout", 30*time.Minute, "total transfer and compilation timeout")
	return cmd
}

func uploadList() *cobra.Command {
	var appID string
	var includeAll bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List locally staged pre-uploaded packages awaiting version binding",
		Long:  "List packages recorded in .harmony-ops/staged-uploads.json from previous 'harmony-ops upload file' runs (pending unbound packages by default; pass --all to include bound history).",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := config.Current()
			if err != nil {
				return err
			}
			stagedStore := upload.NewStagedStore(store.ProjectDir)
			records, err := stagedStore.List(strings.TrimSpace(appID), includeAll)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			views := make([]upload.StagedView, 0, len(records))
			for _, rec := range records {
				views = append(views, rec.View(now))
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"path":    stagedStore.Path(),
				"count":   len(views),
				"uploads": views,
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "optional application ID filter")
	f.BoolVar(&includeAll, "all", false, "include already-bound staged records")
	return cmd
}

func uploadPrune() *cobra.Command {
	var appID, objectID string
	var clearAll bool
	var olderThan time.Duration
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Clean up locally staged upload records",
		Long:  "Remove records from .harmony-ops/staged-uploads.json. By default removes already-bound records; use --clear to remove all records, --object-id to remove one, or --older-than to prune by age.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if olderThan < 0 {
				return errors.New("--older-than cannot be negative")
			}
			store, err := config.Current()
			if err != nil {
				return err
			}
			stagedStore := upload.NewStagedStore(store.ProjectDir)
			removed, remaining, err := stagedStore.Prune(cmd.Context(), upload.PruneOptions{
				AppID:     strings.TrimSpace(appID),
				ObjectID:  strings.TrimSpace(objectID),
				ClearAll:  clearAll,
				OlderThan: olderThan,
				Now:       time.Now().UTC(),
			})
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"path":      stagedStore.Path(),
				"removed":   removed,
				"remaining": remaining,
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "limit pruning to a specific application ID")
	f.StringVar(&objectID, "object-id", "", "remove a specific staged record by objectId")
	f.BoolVar(&clearAll, "clear", false, "remove all staged records, including unbound ones")
	f.DurationVar(&olderThan, "older-than", 0, "remove staged records older than this duration (e.g. 24h)")
	return cmd
}

func uploadBind() *cobra.Command {
	var appID, objectID, fileName, version, sha256Prefix string
	var releaseType, releasePhase string
	var fallbackFile, mainland string
	var partSize int64
	var latest, fallbackReupload bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "bind",
		Short: "Bind a previously uploaded package objectId to the commercial version and wait for compilation",
		Long: "Associate a previously uploaded package objectId with the commercial version (PUT /api/publish/v3/app-package-info) and poll compile-status until compilation finishes.\n" +
			"Specify --object-id and --file-name explicitly, or omit --object-id to select from .harmony-ops/staged-uploads.json (unique match, --latest, --version, or --sha256).\n" +
			"If Huawei reports the objectId has expired or does not exist, pass --fallback-file <path> or --fallback-reupload (verifies original filePath SHA-256) to re-upload and bind.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if timeout <= 0 {
				return errors.New("timeout must be positive")
			}
			objectID = strings.TrimSpace(objectID)
			fileName = strings.TrimSpace(fileName)
			version = strings.TrimSpace(version)
			sha256Prefix = strings.TrimSpace(sha256Prefix)
			fallbackFile = strings.TrimSpace(fallbackFile)
			if objectID != "" && (latest || version != "" || sha256Prefix != "") {
				return errors.New("--object-id cannot be combined with --latest, --version, or --sha256")
			}
			var err error
			appID, err = resolveAppID(appID)
			if err != nil {
				return err
			}
			store, err := config.Current()
			if err != nil {
				return err
			}
			stagedStore := upload.NewStagedStore(store.ProjectDir)

			var receipt upload.Result
			var stagedRec upload.StagedUpload
			var hasStaged bool

			if objectID != "" {
				rec, found, findErr := stagedStore.FindByObjectID(appID, objectID)
				if findErr != nil {
					return findErr
				}
				if found {
					if rec.Test {
						return fmt.Errorf("object %s was uploaded with --test; use 'harmony-ops testing add-package' to associate a test build", objectID)
					}
					stagedRec = rec
					hasStaged = true
					receipt = rec.Result()
					if fileName != "" {
						receipt.FileName = fileName
					}
				} else {
					if fileName == "" {
						return errors.New("--file-name is required when --object-id is not found in staged uploads")
					}
					receipt = upload.Result{ObjectID: objectID, FileName: fileName}
				}
			} else {
				rec, selectErr := stagedStore.SelectStaged(upload.SelectStagedOptions{
					AppID:   appID,
					Latest:  latest,
					Version: version,
					SHA256:  sha256Prefix,
				})
				if selectErr != nil {
					return selectErr
				}
				stagedRec = rec
				hasStaged = true
				receipt = rec.Result()
				if fileName != "" {
					receipt.FileName = fileName
				}
			}

			c, err := clientFor(cmd, connectMethods)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			sender := upload.New(c)
			bindOpts := upload.BindOptions{
				ReleaseType:  strings.TrimSpace(releaseType),
				ReleasePhase: strings.TrimSpace(releasePhase),
				Interval:     bindPollInterval,
			}

			pkg, bindErr := sender.BindAndWaitWithOptions(ctx, appID, receipt, bindOpts)
			if bindErr == nil {
				if _, markErr := stagedStore.MarkBound(ctx, appID, receipt.ObjectID, receipt.SHA256, pkg.PackageID, time.Now().UTC()); markErr != nil {
					emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("package bound, but updating staged uploads failed: %v", markErr))
				}
				return encodeBoundResult(cmd.OutOrStdout(), receipt, pkg, true, false, "")
			}

			var unavail *upload.ObjectUnavailableError
			if errors.As(bindErr, &unavail) {
				if hasStaged && stagedRec.FilePath != "" && unavail.FilePath == "" {
					unavail.FilePath = stagedRec.FilePath
				}
				reuploadPath := fallbackFile
				if reuploadPath == "" && fallbackReupload {
					if !hasStaged || stagedRec.FilePath == "" || stagedRec.SHA256 == "" {
						return fmt.Errorf("%w (cannot --fallback-reupload without a staged local filePath and sha256; specify --fallback-file <path>)", bindErr)
					}
					inspected, inspectErr := upload.InspectFile(stagedRec.FilePath)
					if inspectErr != nil {
						return fmt.Errorf("%w (cannot --fallback-reupload original file %q: %v; specify --fallback-file <path>)", bindErr, stagedRec.FilePath, inspectErr)
					}
					if !strings.EqualFold(inspected.SHA256, stagedRec.SHA256) {
						return fmt.Errorf("%w (refusing --fallback-reupload: local file %q sha256 changed since staging; pass --fallback-file %q explicitly to upload the modified file)", bindErr, stagedRec.FilePath, stagedRec.FilePath)
					}
					reuploadPath = stagedRec.FilePath
				}
				if reuploadPath != "" {
					oldObjectID := receipt.ObjectID
					emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("staged object %s is no longer available on Huawei storage; re-uploading %s", oldObjectID, reuploadPath))
					newReceipt, upErr := sender.Upload(ctx, upload.Options{
						AppID:    appID,
						File:     reuploadPath,
						Mainland: mainland,
						PartSize: partSize,
					})
					if upErr != nil {
						return upErr
					}
					newPkg, newBindErr := sender.BindAndWaitWithOptions(ctx, appID, newReceipt, bindOpts)
					if newBindErr != nil {
						result := map[string]any{
							"file":               newReceipt,
							"uploadedAt":         newReceipt.UploadedAt,
							"status":             "uploaded",
							"fallbackReuploaded": true,
							"previousObjectId":   oldObjectID,
						}
						if newPkg.PackageID != "" {
							result["packageId"] = newPkg.PackageID
							_, _ = stagedStore.MarkBound(ctx, appID, newReceipt.ObjectID, newReceipt.SHA256, newPkg.PackageID, time.Now().UTC())
						} else if upload.IsPackageFile(reuploadPath) && !upload.IsObjectUnavailable(newBindErr) {
							if rec, stageErr := stagePackageUpload(ctx, store, nil, upload.Options{AppID: appID, File: reuploadPath}, newReceipt); stageErr == nil {
								result["staged"] = rec
							}
						}
						return errors.Join(newBindErr, json.NewEncoder(cmd.OutOrStdout()).Encode(result))
					}
					_, _, _ = stagedStore.Prune(ctx, upload.PruneOptions{AppID: appID, ObjectID: oldObjectID})
					_, _ = stagedStore.MarkBound(ctx, appID, newReceipt.ObjectID, newReceipt.SHA256, newPkg.PackageID, time.Now().UTC())
					return encodeBoundResult(cmd.OutOrStdout(), newReceipt, newPkg, false, true, oldObjectID)
				}
				return bindErr
			}

			if pkg.PackageID != "" {
				_, _ = stagedStore.MarkBound(ctx, appID, receipt.ObjectID, receipt.SHA256, pkg.PackageID, time.Now().UTC())
				result := map[string]any{"file": receipt, "status": "bound", "packageId": pkg.PackageID}
				if !receipt.UploadedAt.IsZero() {
					result["uploadedAt"] = receipt.UploadedAt
				}
				return errors.Join(bindErr, json.NewEncoder(cmd.OutOrStdout()).Encode(result))
			}
			return bindErr
		},
	}
	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&objectID, "object-id", "", "previously uploaded Huawei OBS objectId")
	f.StringVar(&fileName, "file-name", "", "package filename (required when --object-id is not in staged uploads)")
	f.BoolVar(&latest, "latest", false, "select the newest unbound commercial staged upload when multiple exist")
	f.StringVar(&version, "version", "", "match a staged upload by versionName or versionCode")
	f.StringVar(&sha256Prefix, "sha256", "", "match a staged upload by exact SHA-256 or unique prefix")
	f.StringVar(&releaseType, "release-type", "", "optional releaseType query parameter (e.g. 1 public, 7 enterprise)")
	f.StringVar(&releasePhase, "release-phase", "", "optional releasePhase query parameter (e.g. 0 full, 3 phased)")
	f.StringVar(&fallbackFile, "fallback-file", "", "local package to re-upload and bind if Huawei reports the objectId expired or missing")
	f.BoolVar(&fallbackReupload, "fallback-reupload", false, "re-upload the staged record's original filePath if objectId expired and local SHA-256 still matches")
	f.StringVar(&mainland, "mainland", "", "0 or 1 when required for fallback upload")
	f.Int64Var(&partSize, "part-size", 0, "multipart chunk size in bytes for fallback upload")
	f.DurationVar(&timeout, "timeout", 30*time.Minute, "total bind, compilation, and fallback upload timeout")
	cmd.MarkFlagsMutuallyExclusive("fallback-file", "fallback-reupload")
	return cmd
}

func stagePackageUpload(ctx context.Context, store config.Store, storeErr error, o upload.Options, receipt upload.Result) (upload.StagedUpload, error) {
	if storeErr != nil {
		return upload.StagedUpload{}, storeErr
	}
	dir, err := store.Init(config.Project)
	if err != nil {
		return upload.StagedUpload{}, err
	}
	absPath, absErr := filepath.Abs(o.File)
	if absErr != nil {
		absPath = filepath.Clean(o.File)
	}
	meta := upload.ReadPackageMeta(o.File)
	rec := upload.StagedUpload{
		AppID:       o.AppID,
		FileName:    receipt.FileName,
		FilePath:    absPath,
		ObjectID:    receipt.ObjectID,
		Size:        receipt.Size,
		SHA256:      receipt.SHA256,
		UploadedAt:  receipt.UploadedAt,
		BundleName:  meta.BundleName,
		VersionName: meta.VersionName,
		VersionCode: meta.VersionCode,
		Test:        o.Test,
	}
	if err := upload.NewStagedStore(dir).Upsert(ctx, rec); err != nil {
		return upload.StagedUpload{}, err
	}
	return rec, nil
}

func encodeBoundResult(w io.Writer, receipt upload.Result, pkg upload.BoundPackage, reusedStaged, fallbackReuploaded bool, previousObjectID string) error {
	result := map[string]any{
		"file":    receipt,
		"package": pkg,
	}
	if !receipt.UploadedAt.IsZero() {
		result["uploadedAt"] = receipt.UploadedAt
	}
	if reusedStaged {
		result["reusedStaged"] = true
	}
	if fallbackReuploaded {
		result["fallbackReuploaded"] = true
		if previousObjectID != "" {
			result["previousObjectId"] = previousObjectID
		}
	}
	return json.NewEncoder(w).Encode(result)
}

func emitWarning(w io.Writer, msg string) {
	_ = json.NewEncoder(w).Encode(map[string]string{"warning": msg})
}
