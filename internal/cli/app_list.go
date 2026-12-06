// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"harmony-ops/internal/apps"
)

func appList() *cobra.Command {
	var projectID string
	cmd := &cobra.Command{Use: "list", Short: "List applications by project using a Service Account", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		c, err := clientFor(cmd, "service-account")
		if err != nil {
			return err
		}
		result, err := apps.List(cmd.Context(), c, projectID)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	cmd.Flags().StringVar(&projectID, "project-id", "", "only list applications in this project")
	return cmd
}
