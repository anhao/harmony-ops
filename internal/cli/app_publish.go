// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"harmony-ops/internal/apps"
	"harmony-ops/internal/config"
	"harmony-ops/internal/operations"
	"harmony-ops/internal/project"
)

func appCategoriesCommand() *cobra.Command {
	var scope, query string
	var summary bool
	cmd := &cobra.Command{
		Use:   "categories",
		Short: "Search Huawei's built-in official HarmonyOS app, game, and atomic service category IDs",
		Long: "Offline lookup for Huawei AppGallery Connect category IDs (parentType, harmonyChildType, kindMainTag / kindSubTags).\n" +
			"Source: Huawei Connect API Appendix - App & Game Categories (https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-connect-api-appendix-apptype-0000002271160689).\n\n" +
			"Examples:\n" +
			"  harmony-ops app categories --summary\n" +
			"  harmony-ops app categories --query 效率\n" +
			"  harmony-ops app categories --type game --query 射击\n" +
			"  harmony-ops app categories --type atomic --query 记账",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if summary && strings.TrimSpace(query) != "" {
				return errors.New("cannot combine --summary with --query")
			}
			if summary {
				items, err := apps.SummarizeCategoryChildren(scope)
				if err != nil {
					return err
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
					"scope":      scope,
					"count":      len(items),
					"categories": items,
				})
			}
			entries, err := apps.SearchCategories(scope, query)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"scope":   scope,
				"query":   strings.TrimSpace(query),
				"count":   len(entries),
				"entries": entries,
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&scope, "type", "app", "catalog scope: app, game, game-legacy, atomic, or all")
	f.StringVarP(&query, "query", "q", "", "filter by Chinese/English category or tag keyword, or numeric ID")
	f.BoolVar(&summary, "summary", false, "list unique secondary categories (harmonyChildType) only")
	return cmd
}

func appCreateCommand(op operations.Operation) *cobra.Command {
	var values []string
	var name, pkgName, appType, projectID, input, output string
	var atomic, saveDefault bool

	longHelp := fmt.Sprintf(
		"%s\n%s %s\n\n"+
			"Recommended shortcut flags (no need to hand-craft --body JSON):\n"+
			"  --name NAME        Application display name (appName!)\n"+
			"  --package BUNDLE   Bundle name (packageName; auto-detected from current project for apps; omitted for --atomic)\n"+
			"  --type app|game    Category parentType: app=13 (default), game=2\n"+
			"  --atomic           Create an atomic service (installationFree=1; Huawei auto-generates packageName)\n"+
			"  --project-id ID    Optional AGC project ID (defaults to project config project-id; if omitted Huawei creates a project with the same name)\n"+
			"  --save-default     Save the returned appId as project default in .harmony-ops/project.json\n\n"+
			"Examples:\n"+
			"  harmony-ops app create --name \"我的应用\" --package com.example.demo --save-default\n"+
			"  harmony-ops app create --name \"我的元服务\" --atomic --save-default\n\n"+
			"Raw JSON body fields (! required by the reference): %s\n"+
			"  parentType: 13 (应用) | 2 (游戏)\n"+
			"  installationFree: 0 (HarmonyOS应用) | 1 (元服务)\n"+
			"Authentication: %s\n%s",
		op.Title, op.Method, op.Path, strings.Join(op.BodyFields, ", "), op.Auth, op.Doc,
	)

	cmd := &cobra.Command{
		Use:   op.Name,
		Short: "Create an AGC HarmonyOS app or atomic service APP ID (supports --name/--package/--type/--atomic)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseKeyValues(values)
			if err != nil {
				return err
			}
			hasShortcut := cmd.Flags().Changed("name") || cmd.Flags().Changed("package") || cmd.Flags().Changed("type") || atomic
			if input != "" && hasShortcut {
				return errors.New("cannot combine --body with --name/--package/--type/--atomic")
			}

			effectiveProjectID := strings.TrimSpace(projectID)
			if effectiveProjectID == "" && !params.Has("projectId") {
				if store, storeErr := config.Current(); storeErr == nil {
					if ps, loadErr := store.LoadProjectSettings(); loadErr == nil {
						effectiveProjectID = ps.ProjectID
					}
				}
			}
			if effectiveProjectID != "" {
				if params.Has("projectId") {
					return errors.New("duplicate projectId")
				}
				params.Set("projectId", effectiveProjectID)
			}

			var body []byte
			if input != "" {
				if strings.HasPrefix(input, "@") {
					body, err = os.ReadFile(input[1:])
				} else {
					body = []byte(input)
				}
				if err != nil {
					return err
				}
			} else {
				name = strings.TrimSpace(name)
				pkgName = strings.TrimSpace(pkgName)
				if name == "" {
					return errors.New("provide --name (or pass --body JSON)")
				}
				var parentType int
				switch strings.ToLower(strings.TrimSpace(appType)) {
				case "", "app":
					parentType = 13
				case "game":
					parentType = 2
				default:
					return fmt.Errorf("invalid --type %q (use app or game)", appType)
				}
				installFree := 0
				if atomic {
					installFree = 1
					if pkgName != "" {
						return errors.New("do not pass --package with --atomic; Huawei auto-generates the packageName for atomic services")
					}
				} else if pkgName == "" {
					// Try auto-detecting bundleName from current HarmonyOS project.
					if cwd, cwdErr := os.Getwd(); cwdErr == nil {
						var customDir string
						if store, storeErr := config.Current(); storeErr == nil {
							if ps, loadErr := store.LoadProjectSettings(); loadErr == nil {
								customDir = ps.HarmonyDir
							}
						}
						if info, detErr := project.Detect(cwd, customDir); detErr == nil && info.BundleName != "" {
							pkgName = info.BundleName
						}
					}
					if pkgName == "" {
						return errors.New("missing --package (could not detect bundleName from current project; pass --package com.example.app or --atomic)")
					}
				}
				payload := map[string]any{
					"appName":          name,
					"parentType":       parentType,
					"installationFree": installFree,
				}
				if pkgName != "" {
					payload["packageName"] = pkgName
				}
				body, err = json.Marshal(payload)
				if err != nil {
					return err
				}
			}

			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}

			var receipt *os.File
			if output != "" {
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}
			raw, err := op.Call(cmd.Context(), client, params, body)
			if err == nil && saveDefault {
				var created struct {
					AppID string `json:"appId"`
				}
				if json.Unmarshal(raw, &created) == nil && created.AppID != "" {
					if store, storeErr := config.Current(); storeErr == nil {
						if _, _, setErr := store.SetProjectSetting("app-id", created.AppID); setErr != nil {
							emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("app created (%s), but failed to save default app-id: %v", created.AppID, setErr))
						}
					}
				}
			}
			return writeOperationResult(cmd, receipt, output, raw, err)
		},
	}

	f := cmd.Flags()
	f.StringVar(&name, "name", "", "application display name (appName)")
	f.StringVar(&pkgName, "package", "", "application bundle name (auto-detected from project if omitted; omit for --atomic)")
	f.StringVar(&appType, "type", "app", "parent category: app (13) or game (2)")
	f.BoolVar(&atomic, "atomic", false, "create an atomic service (installationFree=1)")
	f.StringVar(&projectID, "project-id", "", "optional AGC project ID (defaults to project config project-id)")
	f.BoolVar(&saveDefault, "save-default", false, "save returned appId to .harmony-ops/project.json")
	f.StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	f.StringVar(&input, "body", "", "JSON or @file.json (alternative to shortcut flags)")
	f.StringVar(&output, "out", "", "save response in a new private file")
	return cmd
}

func appRequiredQualificationsCommand(op operations.Operation) *cobra.Command {
	var values, tagIDs []string
	var requiredOnly bool
	var output string

	longHelp := fmt.Sprintf(
		"%s\n%s %s\n\n"+
			"Queries Huawei AGC's tag-to-qualification dependency table.\n"+
			"Pass --tag-id (from 'harmony-ops app categories --query ...' kindMainTag / kindSubTags)\n"+
			"to filter only the qualifications relevant to your app's category tags.\n\n"+
			"Examples:\n"+
			"  harmony-ops app required-qualifications --tag-id 15000005\n"+
			"  harmony-ops app required-qualifications --tag-id 15000005,15000007 --required-only\n"+
			"  harmony-ops app required-qualifications\n\n"+
			"Authentication: %s\n%s",
		op.Title, op.Method, op.Path, op.Auth, op.Doc,
	)

	cmd := &cobra.Command{
		Use:   op.Name,
		Short: "Query required qualifications by category tag ID (supports --tag-id and --required-only)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseKeyValues(values)
			if err != nil {
				return err
			}
			filterTags := map[int64]bool{}
			var orderedTagIDs []int64
			for _, raw := range tagIDs {
				for _, part := range strings.Split(raw, ",") {
					p := strings.TrimSpace(part)
					if p == "" {
						continue
					}
					id, parseErr := strconv.ParseInt(p, 10, 64)
					if parseErr != nil {
						return fmt.Errorf("invalid --tag-id %q (expected numeric tagId)", p)
					}
					if !filterTags[id] {
						filterTags[id] = true
						orderedTagIDs = append(orderedTagIDs, id)
					}
				}
			}

			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}
			var receipt *os.File
			if output != "" {
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}
			raw, err := op.Call(cmd.Context(), client, params, nil)
			if err != nil || (len(filterTags) == 0 && !requiredOnly) {
				return writeOperationResult(cmd, receipt, output, raw, err)
			}

			filtered, filterErr := filterTagQualifications(raw, filterTags, orderedTagIDs, requiredOnly)
			if filterErr != nil {
				return writeOperationResult(cmd, receipt, output, raw, filterErr)
			}
			return writeOperationResult(cmd, receipt, output, filtered, nil)
		},
	}

	f := cmd.Flags()
	f.StringArrayVar(&tagIDs, "tag-id", nil, "filter by category tagId (repeatable or comma-separated, e.g. 15000005,15000007)")
	f.BoolVar(&requiredOnly, "required-only", false, "include only mandatory qualifications (required=1)")
	f.StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	f.StringVar(&output, "out", "", "save response in a new private file")
	return cmd
}

func filterTagQualifications(raw []byte, filterTags map[int64]bool, orderedTagIDs []int64, requiredOnly bool) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var resp struct {
		Ret      json.RawMessage `json:"ret"`
		TagQuals []struct {
			TagID          json.Number `json:"tagId"`
			DependentQuals []struct {
				QualCodes     string          `json:"qualCodes"`
				QualLangInfos json.RawMessage `json:"qualLangInfos"`
				Required      int             `json:"required"`
				Sort          int             `json:"sort"`
			} `json:"dependentQuals"`
		} `json:"tagQuals"`
	}
	if err := dec.Decode(&resp); err != nil {
		return nil, fmt.Errorf("parse required-qualifications response: %w", err)
	}

	type filteredEntry struct {
		TagID          int64 `json:"tagId"`
		DependentQuals []any `json:"dependentQuals"`
	}
	matched := make([]filteredEntry, 0)
	for _, tq := range resp.TagQuals {
		id, err := tq.TagID.Int64()
		if err != nil {
			continue
		}
		if len(filterTags) > 0 && !filterTags[id] {
			continue
		}
		quals := make([]any, 0, len(tq.DependentQuals))
		for _, dq := range tq.DependentQuals {
			if requiredOnly && dq.Required != 1 {
				continue
			}
			quals = append(quals, dq)
		}
		if requiredOnly && len(quals) == 0 {
			continue
		}
		matched = append(matched, filteredEntry{TagID: id, DependentQuals: quals})
	}
	return json.Marshal(map[string]any{
		"filtered":     true,
		"tagIds":       orderedTagIDs,
		"requiredOnly": requiredOnly,
		"matchedCount": len(matched),
		"tagQuals":     matched,
		"ret":          resp.Ret,
	})
}
