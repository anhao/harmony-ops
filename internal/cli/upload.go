// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/upload"
)

func uploadFile() *cobra.Command {
	var o upload.Options
	var bind bool
	var timeout time.Duration
	cmd := &cobra.Command{Use: "file", Short: "Upload a local file, optionally bind a release package and wait for compilation", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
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
		c, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
		defer cancel()
		sender := upload.New(c)
		receipt, err := sender.Upload(ctx, o)
		if err != nil {
			return err
		}
		result := map[string]any{"file": receipt}
		if bind {
			pkg, err := sender.BindAndWait(ctx, o.AppID, receipt, 5*time.Second)
			if err != nil {
				// Upload already succeeded. Preserve the object ID, including when the
				// association timed out before the API returned a package ID.
				result["status"] = "uploaded"
				if pkg.PackageID != "" {
					result["packageId"] = pkg.PackageID
				}
				return errors.Join(err, json.NewEncoder(cmd.OutOrStdout()).Encode(result))
			}
			result["package"] = pkg
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	f := cmd.Flags()
	f.StringVar(&o.File, "file", "", "local package or asset")
	cmd.MarkFlagRequired("file")
	f.StringVar(&o.AppID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&o.Mainland, "mainland", "", "0 or 1 when required for distribution")
	f.Int64Var(&o.PartSize, "part-size", 0, "multipart chunk size in bytes, zero selects automatically")
	f.BoolVar(&o.Test, "test", false, "multipart test upload")
	f.BoolVar(&bind, "bind-package", false, "associate the package with the commercial version and verify compilation")
	f.DurationVar(&timeout, "timeout", 30*time.Minute, "total transfer and compilation timeout")
	return cmd
}
