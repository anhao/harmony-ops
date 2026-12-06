package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"harmony-ops/internal/distribution"
	"harmony-ops/internal/provisioning"
)

func New() *cobra.Command {

	root := &cobra.Command{Use: "harmony-ops", Short: "Manage HarmonyOS applications with Huawei Connect API", Version: distribution.Version, SilenceUsage: true, SilenceErrors: true}
	for _, cr := range credentialFlags {
		root.PersistentFlags().String(cr.flag, "", cr.kind+" credentials file (env "+cr.env+")")
	}
	root.MarkFlagsMutuallyExclusive("credentials", "api-client", "oauth-client")
	cert := &cobra.Command{Use: "cert", Short: "Manage signing certificates"}
	list := &cobra.Command{Use: "list", Short: "List release certificates as JSON (read-only)", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		client, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		certs, err := provisioning.ListReleaseCertificates(cmd.Context(), client)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"certificates": certs})
	}}
	cert.AddCommand(list, ensureCommand(), setDefaultCertificateCommand())
	root.AddCommand(cert, configCommand(), gameGroup())
	root.AddCommand(releaseGroup(), upgradeCommand())
	addOperations(root)
	return root
}
