// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"harmony-ops/internal/upgrade"
)

func upgradeCommand() *cobra.Command {
	var source, archive string
	var check bool
	cmd := &cobra.Command{Use: "upgrade", Short: "Check or install a stable CLI release and sync installed Skills", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		result, err := upgrade.Run(cmd.Context(), source, check, archive)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	cmd.Flags().StringVar(&source, "source", "auto", "Release source: auto (atomgit then github), atomgit, or github")
	cmd.Flags().StringVar(&archive, "file", "", "Local platform release archive with SHA256SUMS in the same directory")
	cmd.Flags().BoolVar(&check, "check", false, "Show available version without installing")
	cmd.MarkFlagsMutuallyExclusive("source", "file")
	return cmd
}
