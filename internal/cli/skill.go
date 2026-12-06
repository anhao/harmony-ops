// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"harmony-ops/internal/skill"
)

func skillCommand() *cobra.Command {
	group := &cobra.Command{Use: "skill", Short: "Install and synchronize the embedded AI Skill across AI agents"}

	var installOpts skill.InstallOptions
	install := &cobra.Command{
		Use:   "install",
		Short: "Install the embedded harmony-ops Skill into AI agent directories",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := skill.Default()
			if err != nil {
				return err
			}
			report, err := mgr.Install(installOpts)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	install.Flags().StringSliceVar(&installOpts.Agents, "agent", nil, "Target agents, comma-separated (run 'skill agents' to list; default auto-detects installed agents)")
	install.Flags().StringVar(&installOpts.Project, "project", "", "Project root directory for project-level Skill installation")
	install.Flags().StringVar(&installOpts.Path, "path", "", "Direct directory to install the Skill into (cannot be combined with --agent or --project)")
	install.Flags().BoolVarP(&installOpts.Force, "force", "f", false, "Replace existing Skill content or convert copied installs to symlinks")

	var agentsProject string
	agentsCmd := &cobra.Command{
		Use:   "agents",
		Short: "List all supported AI agents and whether they are detected",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := skill.Default()
			if err != nil {
				return err
			}
			report, err := mgr.Agents(agentsProject)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	agentsCmd.Flags().StringVar(&agentsProject, "project", "", "Check agent detection in the given project directory")

	syncCmd := &cobra.Command{
		Use:   "sync",
		Short: "Update the local Skill store and synchronize all registered Skill directories",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := skill.Default()
			if err != nil {
				return err
			}
			report, err := mgr.Sync()
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}

	status := &cobra.Command{
		Use:   "status",
		Short: "Show the local Skill store and installed Skill directories",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := skill.Default()
			if err != nil {
				return err
			}
			report, err := mgr.Status()
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}

	var uninstallOpts skill.UninstallOptions
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove managed Skill links or files and unregister directories",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := skill.Default()
			if err != nil {
				return err
			}
			report, err := mgr.Uninstall(uninstallOpts)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	uninstall.Flags().StringSliceVar(&uninstallOpts.Agents, "agent", nil, "Target agents to uninstall from, comma-separated")
	uninstall.Flags().StringVar(&uninstallOpts.Project, "project", "", "Project root directory for project-level uninstall")
	uninstall.Flags().StringVar(&uninstallOpts.Path, "path", "", "Explicit Skill directory to uninstall")
	uninstall.Flags().BoolVar(&uninstallOpts.All, "all", false, "Remove all registered Skill installations")

	group.AddCommand(install, agentsCmd, syncCmd, status, uninstall)
	return group
}
