package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"harmony-ops/internal/upgrade"
)

func upgradeCommand() *cobra.Command {
	var source, archive string
	var check bool
	cmd := &cobra.Command{Use: "upgrade", Short: "Check or install a stable CLI and Skill release", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		result, err := upgrade.Run(cmd.Context(), source, check, archive)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	cmd.Flags().StringVar(&source, "source", "github", "Release source: github or atomgit")
	cmd.Flags().StringVar(&archive, "file", "", "Local platform ZIP with SHA256SUMS in the same directory")
	cmd.Flags().BoolVar(&check, "check", false, "Show available version without installing")
	cmd.MarkFlagsMutuallyExclusive("source", "file")
	return cmd
}
