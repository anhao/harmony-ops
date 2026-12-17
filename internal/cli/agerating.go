// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/apps"
	"harmony-ops/internal/operations"
)

var ageRatingNow = func() time.Time { return time.Now().UTC() }

func appAgeRatingCommand(op operations.Operation) *cobra.Command {
	var values []string
	var appID, preset, releaseType, releasePhase, input, output string
	var answers []string
	var expectedRating, ratingRule int
	var collectInfo, location, iap, unrestrictedWeb, financeOnly, childOnly, dryRun, listQuestions bool

	longHelp := fmt.Sprintf(
		"%s\n%s %s\n\n"+
			"Recommended shortcut workflow (no browser needed for standard HarmonyOS apps; uses Huawei's CN app questionnaire %s):\n"+
			"  By default (--preset standard), all 13 root questions default to '否' (3+). Toggle only the features present in your app:\n"+
			"    --collect-info      Q37: app requires account creation or collects personal information\n"+
			"    --location          Q38: app collects location or provides location-based services\n"+
			"    --iap               Q39: app supports in-app purchases\n"+
			"    --unrestricted-web  Q40: app includes unrestricted web browsing/search (16+)\n"+
			"    --finance-only      Q41: app contains financial/wealth content only (16+)\n"+
			"    --answer Q31=1,...  Override any of the 41 questions (follow-up sub-questions are validated automatically)\n\n"+
			"Examples:\n"+
			"  harmony-ops app age-rating\n"+
			"  harmony-ops app age-rating --collect-info --iap\n"+
			"  harmony-ops app age-rating --collect-info --answer Q31=1,Q32=1,Q33=2,Q34=2,Q35=2,Q36=2\n"+
			"  harmony-ops app age-rating --questions\n"+
			"  harmony-ops app age-rating --collect-info --dry-run\n\n"+
			"Prerequisite: app category must be set via 'app update' first; requires API Client credentials.\n"+
			"For games or custom payloads, pass --body @rating.json directly.\n"+
			"Authentication: %s\n%s",
		op.Title, op.Method, op.Path, apps.AgeRatingQuestionnaireIDCNApp, op.Auth, op.Doc,
	)

	cmd := &cobra.Command{
		Use:   op.Name,
		Short: "Apply app age rating without a browser (built-in 41-question CN app preset, or raw --body)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if listQuestions {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(apps.CNAppAgeRatingQuestionnaire())
			}
			params, err := parseKeyValues(values)
			if err != nil {
				return err
			}
			if releaseType != "" {
				if params.Has("releaseType") {
					return errors.New("duplicate releaseType")
				}
				params.Set("releaseType", strings.TrimSpace(releaseType))
			}
			if releasePhase != "" {
				if params.Has("releasePhase") {
					return errors.New("duplicate releasePhase")
				}
				params.Set("releasePhase", strings.TrimSpace(releasePhase))
			}

			hasShortcut := cmd.Flags().Changed("preset") ||
				collectInfo || location || iap || unrestrictedWeb || financeOnly || childOnly ||
				len(answers) > 0 || cmd.Flags().Changed("expected-rating") || cmd.Flags().Changed("rating-rule")
			if input != "" && hasShortcut {
				return errors.New("cannot combine --body with age-rating shortcut flags")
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
				if dryRun {
					if !json.Valid(body) {
						return errors.New("invalid JSON request body")
					}
					return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
						"dryRun":      true,
						"requestBody": json.RawMessage(body),
					})
				}
			} else {
				built, buildErr := apps.BuildAgeRatingRequest(apps.AgeRatingOptions{
					Preset:          preset,
					CollectInfo:     collectInfo,
					Location:        location,
					IAP:             iap,
					UnrestrictedWeb: unrestrictedWeb,
					FinanceOnly:     financeOnly,
					Answers:         answers,
					ExpectedRating:  expectedRating,
					HasExpected:     cmd.Flags().Changed("expected-rating"),
					RatingRule:      ratingRule,
					HasRatingRule:   cmd.Flags().Changed("rating-rule"),
					ChildOnly:       childOnly,
					Now:             ageRatingNow(),
				})
				if buildErr != nil {
					return buildErr
				}
				if dryRun {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
						"dryRun":          true,
						"questionnaireId": built.QuestionnaireID,
						"computedRating":  built.ComputedRating,
						"computedLabel":   built.ComputedLabel,
						"effectiveRating": built.EffectiveRating,
						"effectiveLabel":  built.EffectiveLabel,
						"expectedRating":  built.ExpectedRating,
						"ratingRule":      built.RatingRule,
						"childFlag":       built.ChildFlag,
						"answeredCount":   built.AnsweredCount,
						"answers":         built.Answers,
						"requestBody":     built.RequestBody,
					})
				}
				body = built.RequestBody
			}

			effectiveAppID := appID
			if effectiveAppID == "" && !params.Has("appId") {
				effectiveAppID = defaultProjectAppID()
			}
			if effectiveAppID != "" {
				if params.Has("appId") {
					return errors.New("duplicate appId")
				}
				params.Set("appId", effectiveAppID)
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
			if err == nil && receipt == nil {
				if enriched, enrichErr := apps.EnrichAgeRatingResponse(raw); enrichErr == nil {
					raw = enriched
				}
			}
			return writeOperationResult(cmd, receipt, output, raw, err)
		},
	}

	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&preset, "preset", "standard", "built-in CN app questionnaire preset (standard: all 13 root questions default to '否' / 3+)")
	f.BoolVar(&collectInfo, "collect-info", false, "Q37: app requires account creation or collects personal information")
	f.BoolVar(&location, "location", false, "Q38: app collects geographic location or provides location-based services")
	f.BoolVar(&iap, "iap", false, "Q39: app supports in-app purchases")
	f.BoolVar(&unrestrictedWeb, "unrestricted-web", false, "Q40: app includes unrestricted web browsing or search (16+)")
	f.BoolVar(&financeOnly, "finance-only", false, "Q41: app contains financial/wealth content only (16+)")
	f.StringArrayVar(&answers, "answer", nil, "override questionnaire answers as Q<no>=<optionNo> (repeatable or comma-separated, e.g. Q31=1,Q32=1,...)")
	f.IntVar(&expectedRating, "expected-rating", 0, "optional expected age rating: 1(3+), 2(8+/7+), 3(12+), 4(16+), 5(18+)")
	f.IntVar(&ratingRule, "rating-rule", 0, "0: use questionnaire result; 1: use max(expectedRating, questionnaire result)")
	f.BoolVar(&childOnly, "child-only", false, "set childFlag=1 (app targets children exclusively)")
	f.StringVar(&releaseType, "release-type", "", "optional releaseType query parameter (1 full network, 7 enterprise)")
	f.StringVar(&releasePhase, "release-phase", "", "optional releasePhase query parameter (0 full, 3 phased)")
	f.BoolVar(&dryRun, "dry-run", false, "preview computed rating and generated request body without calling Huawei")
	f.BoolVar(&listQuestions, "questions", false, "print the built-in 41-question CN app questionnaire as JSON")
	f.StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	f.StringVar(&input, "body", "", "raw JSON or @file.json (for games or custom questionnaire payloads)")
	f.StringVar(&output, "out", "", "save response in a new private file")
	return cmd
}
