// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/release"
)

func releaseGroup() *cobra.Command {
	var id string
	group := &cobra.Command{Use: "release", Short: "Version status and verified commercial release submission"}
	group.PersistentFlags().StringVar(&id, "app-id", "", "application ID (defaults to project config app-id)")
	status := &cobra.Command{Use: "status", Short: "Read the listed version and each commercial or testing version state", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		appID, err := resolveAppID(id)
		if err != nil {
			return err
		}
		client, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		s, err := release.Read(cmd.Context(), client, appID)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(s)
	}}
	group.AddCommand(status, releaseAction("check", &id), releaseAction("submit", &id))
	return group
}

// Both submission entry points share the same required flags and verified workflow.
func releaseAction(name string, appID *string) *cobra.Command {
	var uploaded string
	var o release.Submission
	short := "Verify the target version and package, submit once and read the resulting state"
	if name == "check" {
		short = "Check the target version, package and compilation using read-only queries"
	}
	action := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		resolvedID, err := resolveAppID(*appID)
		if err != nil {
			return err
		}
		client, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		if uploaded != "" {
			o.UploadedAt, err = time.Parse(time.RFC3339, uploaded)
			if err != nil {
				return err
			}
		}
		if name == "check" {
			if err := release.Check(cmd.Context(), client, resolvedID, o); err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"ready": true, "appId": resolvedID, "versionId": o.VersionID, "packageId": o.PackageID})
		}
		result, err := release.Submit(cmd.Context(), client, resolvedID, o)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	if name == "submit" {
		action.Long = short + ". Provide --app-id, --version-id and --package-id. For a read-only check use release check.\nhttps://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-app-submit-0000002271160585"
	}
	f := action.Flags()
	f.StringVar(&o.VersionID, "version-id", "", "target version ID")
	action.MarkFlagRequired("version-id")
	f.StringVar(&o.PackageID, "package-id", "", "associated compiled package ID")
	action.MarkFlagRequired("package-id")
	f.IntVar(&o.Type, "release-type", 1, "1 public or 7 enterprise")
	f.IntVar(&o.Phase, "phase", 0, "0 full or 3 phased")
	f.StringVar(&o.PhasedDescription, "phase-description", "", "required when phased")
	f.StringVar(&o.ReleaseTime, "release-time", "", "Huawei scheduled release time with numeric offset")
	f.StringVar(&o.Remark, "remark", "", "reviewer note")
	f.StringVar(&uploaded, "uploaded-at", "", "RFC3339 upload time to enforce the two-minute parse delay")
	return action
}
