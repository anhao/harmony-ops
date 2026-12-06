package cli

import (
	"encoding/json"
	"github.com/spf13/cobra"
	"harmony-ops/internal/config"
	"harmony-ops/internal/provisioning"
	"os"
)

func profileFetch() *cobra.Command {
	var app, id, certificate, scope string
	cmd := &cobra.Command{Use: "profile-fetch", Short: "Download and verify a signed Profile into the selected scope", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		c, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		s, err := config.Current()
		if err != nil {
			return err
		}
		var expected []byte
		if certificate != "" {
			loc, err := s.Resolve("certificate", certificate)
			if err != nil {
				return err
			}
			expected, err = os.ReadFile(loc.Path)
			if err != nil {
				return err
			}
		}
		result, err := provisioning.FetchProfile(cmd.Context(), c, app, id, expected)
		if err != nil {
			return err
		}
		loc, err := s.SaveProfile(config.Scope(scope), id, result.Data)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			provisioning.ProfileArtifact
			config.Location
		}{result, loc})
	}}
	cmd.Flags().StringVar(&app, "app-id", "", "application ID")
	cmd.MarkFlagRequired("app-id")
	cmd.Flags().StringVar(&id, "profile-id", "", "exact Profile ID")
	cmd.MarkFlagRequired("profile-id")
	cmd.Flags().StringVar(&scope, "scope", "project", "project or global")
	cmd.Flags().StringVar(&certificate, "certificate", "", "check the embedded certificate against this configured certificate filename")
	return cmd
}
