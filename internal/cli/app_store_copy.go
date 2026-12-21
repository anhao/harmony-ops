// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/operations"
)

// StoreLanguage is the store-facing copy for one language. It intentionally
// keeps only the fields a developer or AI assistant needs to review before a
// release, and preserves the raw newFeatures text so nothing is truncated.
type StoreLanguage struct {
	Lang        string `json:"lang,omitempty"`
	AppName     string `json:"appName,omitempty"`
	BriefInfo   string `json:"briefInfo,omitempty"`
	NewFeatures string `json:"newFeatures,omitempty"`
	AppDesc     string `json:"appDesc,omitempty"`
}

type storeCopyReport struct {
	AppID       string          `json:"appId"`
	DefaultLang string          `json:"defaultLang,omitempty"`
	Languages   []StoreLanguage `json:"languages"`
	Count       int             `json:"count"`
}

// appStoreCopyCommand exposes the store copy returned by the app-info API in a
// compact, read-only form. Previously the only way to see newFeatures was to
// save the entire app show response and dig into languages[].newFeatures,
// which hid the exact text users would see in the store.
func appStoreCopyCommand(op operations.Operation) *cobra.Command {
	var appID, lang, versionID string
	var releaseType int
	var includeDesc bool

	longHelp := fmt.Sprintf("%s\n%s %s\nAuthentication: %s\n%s\n\n"+
		"Returns only the store-facing copy (name, brief info, release notes and, with --app-desc, full description).\n"+
		"Use this before 'release submit' to confirm what users will see in the store.",
		op.Title, op.Method, op.Path, op.Auth, op.Doc)

	cmd := &cobra.Command{
		Use:   "store-copy",
		Short: "Show the current store copy (name, brief info, release notes) as compact JSON (read-only)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			resolvedID, err := resolveAppID(appID)
			if err != nil {
				return err
			}
			params := url.Values{"appId": {resolvedID}}
			if lang != "" {
				params.Set("lang", lang)
			}
			if versionID != "" {
				params.Set("versionId", versionID)
			}
			if cmd.Flags().Changed("release-type") {
				params.Set("releaseType", fmt.Sprintf("%d", releaseType))
			}
			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}
			raw, err := op.Call(cmd.Context(), client, params, nil)
			if err != nil {
				return err
			}
			var resp struct {
				AppInfo struct {
					DefaultLang string `json:"defaultLang"`
				} `json:"appInfo"`
				Languages []StoreLanguage `json:"languages"`
			}
			if err := json.Unmarshal(raw, &resp); err != nil {
				return fmt.Errorf("parse app-info response: %w", err)
			}
			if len(resp.Languages) == 0 {
				return errors.New("app-info response has no languages; check --app-id / --lang")
			}
			report := storeCopyReport{
				AppID:       resolvedID,
				DefaultLang: resp.AppInfo.DefaultLang,
				Languages:   make([]StoreLanguage, 0, len(resp.Languages)),
			}
			for _, l := range resp.Languages {
				if !includeDesc {
					l.AppDesc = ""
				}
				report.Languages = append(report.Languages, l)
			}
			report.Count = len(report.Languages)
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}

	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&lang, "lang", "", "filter by language, e.g. zh-CN (default: all languages)")
	f.StringVar(&versionID, "version-id", "", "query the copy of a specific version")
	f.IntVar(&releaseType, "release-type", 1, "1 public or 7 enterprise (only sent when explicitly set)")
	f.BoolVar(&includeDesc, "app-desc", false, "include the full app description (long text; omitted by default)")
	return cmd
}

// storeCopySummary returns a one-line peek at the release notes for the given
// languages, used by release check to surface what users will actually see.
func storeCopySummary(copy storeCopyReport) string {
	parts := make([]string, 0, len(copy.Languages))
	for _, l := range copy.Languages {
		text := strings.TrimSpace(l.NewFeatures)
		if text == "" {
			text = "(empty newFeatures)"
		}
		label := l.Lang
		if label == "" {
			label = copy.DefaultLang
		}
		if label == "" {
			parts = append(parts, text)
		} else {
			parts = append(parts, label+": "+text)
		}
	}
	return strings.Join(parts, " | ")
}
