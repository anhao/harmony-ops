// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"path/filepath"

	"github.com/spf13/cobra"

	"harmony-ops/internal/config"
	"harmony-ops/internal/project"
	"harmony-ops/internal/provisioning"
)

func profileFetch() *cobra.Command {
	var app, id, certificate, scope, product string
	cmd := &cobra.Command{Use: "profile-fetch", Short: "Verify a signed Profile against the project bundle and save the build files", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		appID, err := resolveAppID(app)
		if err != nil {
			return err
		}
		s, err := config.Current()
		if err != nil {
			return err
		}
		ps, _ := s.LoadProjectSettings()
		info, err := project.Detect(filepath.Dir(s.ProjectDir), ps.HarmonyDir)
		if err != nil {
			return err
		}
		var products project.Products
		if info.Detected && len(info.Products) > 0 {
			products = info.Products
		} else {
			products, err = project.ReadProducts(filepath.Dir(s.ProjectDir))
			if err != nil {
				return err
			}
		}
		c, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		result, err := provisioning.FetchProfile(cmd.Context(), c, appID, id, products, product)
		if err != nil {
			return err
		}
		files, err := provisioning.SaveProfileFiles(s, config.Scope(scope), result, certificate)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			provisioning.ProfileArtifact
			provisioning.ProfileFiles
		}{result, files})
	}}
	cmd.Flags().StringVar(&app, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().StringVar(&id, "profile-id", "", "exact Profile ID")
	cmd.MarkFlagRequired("profile-id")
	cmd.Flags().StringVar(&scope, "scope", "project", "project or global")
	cmd.Flags().StringVar(&product, "product", "", "HarmonyOS product (automatic: release for release Profiles, default for debug Profiles)")
	cmd.Flags().StringVar(&certificate, "certificate", "", "configured certificate to pin for builds (release uses the production default when configured)")
	return cmd
}
