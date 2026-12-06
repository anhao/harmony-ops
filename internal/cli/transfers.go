// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/config"
	"harmony-ops/internal/upload"
)

func additionalTransfers(groups map[string]*cobra.Command) {
	var symbols upload.Symbols
	var asset upload.AssetOptions
	var productApp, productFile, request string
	type transfer func(context.Context, upload.Sender, string) (any, error)
	add := func(group, name, short string, methods string, run transfer) *cobra.Command {
		var timeout time.Duration
		cmd := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := clientFor(cmd, methods)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			receipt, err := run(ctx, upload.New(c), c.AccountRef())
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(receipt)
		}}
		cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Minute, "total transfer timeout")
		cmd.GroupID = subGroupWorkflow
		groups[group].AddCommand(cmd)
		return cmd
	}
	field := func(c *cobra.Command, dst *string, name, help string) {
		c.Flags().StringVar(dst, name, "", help)
		c.MarkFlagRequired(name)
	}
	c := add("reports", "upload-symbols", "Upload symbols to APMS and return the mapping record ID", "api-client", func(ctx context.Context, s upload.Sender, account string) (any, error) {
		var err error
		symbols.AppID, err = resolveAppID(symbols.AppID)
		if err != nil {
			return nil, err
		}
		store, err := config.Current()
		if err != nil {
			return nil, err
		}
		symbols.StateDir, err = store.Init(config.Project)
		if err != nil {
			return nil, err
		}
		symbols.Account = account
		id, err := s.SymbolsUpload(ctx, symbols)
		return map[string]string{"recordId": id}, err
	})
	c.Flags().StringVar(&symbols.AppID, "app-id", "", "application ID (defaults to project config app-id)")
	field(c, &symbols.Package, "package-name", "bundle name")
	field(c, &symbols.Project, "project-id", "Huawei project ID")
	field(c, &symbols.Version, "app-version", "application version")
	field(c, &symbols.File, "file", "symbol file")
	field(c, &symbols.UploadDate, "upload-date", "APMS x-upload-date value")
	c.Flags().StringVar(&symbols.VersionCode, "version-code", "", "build identifier")
	var receiptPath string
	var confirmedAbsent bool
	c = add("reports", "resume-symbols", "Retry only the APMS notification from a private receipt", "api-client", func(ctx context.Context, s upload.Sender, account string) (any, error) {
		id, err := s.ResumeSymbols(ctx, receiptPath, account, confirmedAbsent)
		return map[string]string{"recordId": id}, err
	})
	field(c, &receiptPath, "receipt", "saved APMS notification receipt path")
	c.Flags().BoolVar(&confirmedAbsent, "confirmed-absent", false, "APMS was checked and has no record after an uncertain notification")
	c = add("products", "upload-image", "Upload a product image and return the resource ID", "api-client/oauth", func(ctx context.Context, s upload.Sender, _ string) (any, error) {
		appID, err := resolveAppID(productApp)
		if err != nil {
			return nil, err
		}
		id, err := s.ProductImage(ctx, appID, request, productFile)
		return map[string]string{"resourceId": id}, err
	})
	c.Flags().StringVar(&productApp, "app-id", "", "application ID (defaults to project config app-id)")
	field(c, &productFile, "file", "local image")
	field(c, &request, "request-id", "operation request ID")
	c = add("assets", "upload-file", "Apply for, transfer and confirm a background asset", "api-client", func(ctx context.Context, s upload.Sender, _ string) (any, error) {
		var err error
		asset.AppID, err = resolveAppID(asset.AppID)
		if err != nil {
			return nil, err
		}
		return s.Asset(ctx, asset)
	})
	c.Flags().StringVar(&asset.AppID, "app-id", "", "application ID (defaults to project config app-id)")
	field(c, &asset.DeveloperID, "dev-id", "developer ID")
	field(c, &asset.ApplyID, "apply-id", "request ID for upload application")
	field(c, &asset.ConfirmID, "confirm-id", "request ID for confirmation")
	field(c, &asset.File, "file", "asset file")
	c.Flags().Int64Var(&asset.VersionID, "version-id", 0, "resource package version ID")
	c.MarkFlagRequired("version-id")
	c.Flags().Int64Var(&asset.PartSize, "part-size", 0, "part size in bytes, zero selects automatically")
	c.Flags().StringVar(&asset.HotVersion, "hot-version", "", "resource package subversion")
}
