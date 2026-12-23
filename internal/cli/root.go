// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"harmony-ops/internal/distribution"
	"harmony-ops/internal/provisioning"
)

const (
	groupCore      = "core"
	groupDomain    = "domain"
	groupCommunity = "community"
	groupSetup     = "setup"
)

func New() *cobra.Command {
	root := &cobra.Command{
		Use:           "harmony-ops",
		Short:         "CLI and AI Skill for operating HarmonyOS apps on Huawei AppGallery Connect",
		Version:       distribution.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddGroup(
		&cobra.Group{ID: groupCore, Title: "Core Workflows:"},
		&cobra.Group{ID: groupDomain, Title: "Store, Testing & Game Operations:"},
		&cobra.Group{ID: groupCommunity, Title: "Community & Third-Party Channels:"},
		&cobra.Group{ID: groupSetup, Title: "Setup & Maintenance:"},
	)

	for _, cr := range credentialFlags {
		root.PersistentFlags().String(cr.flag, "", cr.kind+" credentials file (env "+cr.env+")")
	}
	root.MarkFlagsMutuallyExclusive("credentials", "api-client", "oauth-client")

	cert := &cobra.Command{Use: "cert", Short: "List, safely reuse, or set default release and Developer ID signing certificates", GroupID: groupCore}
	var listCertKind string
	list := &cobra.Command{
		Use:   "list",
		Short: "List release or Developer ID certificates as JSON (read-only)",
		Long: "List signing certificates via Connect API (read-only).\n\n" +
			"Supported --type values:\n" +
			"  release       AppGallery release certificates (certType=2, default)\n" +
			"  developer-id  HarmonyOS PC local-install Developer ID certificates (certType=6;\n" +
			"                currently requires email whitelist approval: " + provisioning.DeveloperIDWhitelistDoc + ")",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			certType, err := provisioning.ParseCertKind(listCertKind)
			if err != nil {
				return err
			}
			client, err := clientFor(cmd, connectMethods)
			if err != nil {
				return err
			}
			certs, err := provisioning.ListCertificates(cmd.Context(), client, certType)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"certificates": certs})
		},
	}
	list.Flags().StringVar(&listCertKind, "type", "release", "certificate type: release (certType=2) or developer-id (certType=6)")
	cert.AddCommand(list, ensureCommand(), setDefaultCertificateCommand())

	doc := doctorCommand()
	doc.GroupID = groupCore
	pre := precheckCommand()
	pre.GroupID = groupCore
	rel := releaseGroup()
	rel.GroupID = groupCore

	game := gameGroup()
	game.GroupID = groupDomain

	cfg := configCommand()
	cfg.GroupID = groupSetup
	sk := skillCommand()
	sk.GroupID = groupSetup
	upg := upgradeCommand()
	upg.GroupID = groupSetup
	kb := knowledgeCommand()
	kb.GroupID = groupSetup

	root.AddCommand(doc, pre, rel, cert, sideloadGroup(), game, hmappGroup(), cfg, sk, upg, kb)
	addOperations(root)
	return root
}
