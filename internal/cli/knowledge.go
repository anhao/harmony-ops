// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/knowledge"
)

func knowledgeCommand() *cobra.Command {
	group := &cobra.Command{
		Use:   "knowledge",
		Short: "Search official HarmonyOS documentation via the Knowledge MCP and llms.txt index",
		Long: "Query Huawei's official HarmonyOS developer documentation without leaving the CLI,\n" +
			"so AI agents can ground code generation and release decisions in current docs.\n\n" +
			"Sources (both official, no credentials required):\n" +
			"  - Knowledge MCP: https://connect-api.cloud.huawei.com/api/developerknowledge/mcp\n" +
			"    (searchDocuments / getDocumentsById, synced with the doc center within 30 minutes)\n" +
			"  - llms.txt index: https://developer.huawei.com/config/llms.txt",
	}

	var searchTopK int
	search := &cobra.Command{
		Use:   "search <query>",
		Short: "Search official HarmonyOS docs via the Knowledge MCP (searchDocuments)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := knowledge.Search(cmd.Context(), args[0], searchTopK)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		},
	}
	search.Flags().IntVar(&searchTopK, "top-k", 5, "maximum number of matched fragments")

	doc := &cobra.Command{
		Use:   "doc <parent> [parent...]",
		Short: "Fetch full official documents by identifier (getDocumentsById, max 10)",
		Long: "Fetch complete official documents by their unique identifiers (parent values\n" +
			"returned by 'knowledge search'). At most 10 identifiers per call.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			docs, err := knowledge.GetDocuments(cmd.Context(), args)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"documentList": docs})
		},
	}

	var indexFormat string
	llms := &cobra.Command{
		Use:   "llms",
		Short: "List the official llms.txt documentation index for AI tools",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format := strings.ToLower(strings.TrimSpace(indexFormat))
			if format != "json" && format != "text" {
				return fmt.Errorf("unsupported --format %q (supported: json, text)", indexFormat)
			}
			entries, err := knowledge.LLMsIndex(cmd.Context())
			if err != nil {
				return err
			}
			if format == "text" {
				for _, e := range entries {
					line := "- " + e.Title + ": " + e.URL
					if e.Description != "" {
						line += " — " + e.Description
					}
					_, err := fmt.Fprintln(cmd.OutOrStdout(), line)
					if err != nil {
						return err
					}
				}
				return nil
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"index": entries})
		},
	}
	llms.Flags().StringVar(&indexFormat, "format", "json", "output format: json or text")

	var configFormat string
	mcpConfig := &cobra.Command{
		Use:   "mcp-config",
		Short: "Print a ready-to-use Knowledge MCP configuration for AI clients",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format := strings.ToLower(strings.TrimSpace(configFormat))
			switch format {
			case "toml":
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "[mcp_servers.%s]\nurl = %q\n", "harmonyos_developer_knowledge", knowledge.MCPURL)
				return err
			case "json":
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
					"mcpServers": map[string]any{
						"harmonyos_developer_knowledge": map[string]any{
							"url":  knowledge.MCPURL,
							"type": "http",
						},
					},
				})
			default:
				return fmt.Errorf("unsupported --format %q (supported: json, toml)", configFormat)
			}
		},
	}
	mcpConfig.Flags().StringVar(&configFormat, "format", "json", "output format: json (mcpServers) or toml (codex)")

	group.AddCommand(search, doc, llms, mcpConfig)
	return group
}
