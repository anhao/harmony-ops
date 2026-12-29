// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"harmony-ops/internal/config"
	"harmony-ops/internal/operations"
	"harmony-ops/internal/precheck"
	"harmony-ops/internal/release"
	"harmony-ops/internal/upload"
)

func precheckCommand() *cobra.Command {
	var evidencePath, appID, packagePath string
	var requiredScenarios []string
	var maxEvidenceAge time.Duration
	var requireEvidence, online, strict bool

	cmd := &cobra.Command{
		Use:   "precheck",
		Short: "Run an offline-first review-risk precheck before AppGallery submission",
		Long: "Run a read-only precheck that combines local HarmonyOS project inspection, privacy/PAC and " +
			"signing safety checks, ArkUI interaction anti-patterns, optional device-test evidence and " +
			"optional AppGallery status/store-copy checks.\n\n" +
			"Offline by default. Use --online to add read-only Huawei Connect API checks. " +
			"Device evidence is optional and skipped by default. Pass --evidence <file>, --require-evidence " +
			"or --scenario <id> to inspect a local evidence file; docs/review-evidence.json is discovered " +
			"automatically when present in evidence mode. Only fail blocks by default. --strict additionally blocks warn. Info never blocks.\n\n" +
			"On failure the JSON report is written to stdout and an error object is written to stderr. " +
			"Do not merge stderr into a stdout JSON parser.\n\n" +
			"Examples:\n" +
			"  harmony-ops precheck\n" +
			"  harmony-ops precheck --package build/outputs/release/app-release-signed.app\n" +
			"  harmony-ops precheck --require-evidence --scenario login-flow --scenario core-create-flow\n" +
			"  harmony-ops precheck --online --app-id APP_ID --strict\n" +
			"  harmony-ops precheck --evidence docs/review-evidence.json --require-evidence",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			for _, flag := range []string{"package", "evidence"} {
				if cmd.Flags().Changed(flag) && strings.TrimSpace(cmd.Flag(flag).Value.String()) == "" {
					return fmt.Errorf("--%s requires a nonempty file path", flag)
				}
			}
			for _, scenario := range requiredScenarios {
				if strings.TrimSpace(scenario) == "" {
					return fmt.Errorf("--scenario requires a nonempty id")
				}
			}
			if maxEvidenceAge <= 0 {
				return fmt.Errorf("--max-evidence-age must be positive")
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			store, storeErr := config.Current()
			var settings config.ProjectSettings
			if storeErr == nil {
				if loaded, loadErr := store.LoadProjectSettings(); loadErr == nil {
					settings = loaded
				}
			}
			effectiveAppID := strings.TrimSpace(appID)
			if effectiveAppID == "" {
				effectiveAppID = strings.TrimSpace(settings.AppID)
			}

			report := precheck.Run(precheck.Options{
				Root:              cwd,
				HarmonyDir:        settings.HarmonyDir,
				AppID:             effectiveAppID,
				PackagePath:       packagePath,
				EvidencePath:      evidencePath,
				RequireEvidence:   requireEvidence,
				RequiredScenarios: requiredScenarios,
				MaxEvidenceAge:    maxEvidenceAge,
			})

			if online {
				report.Mode = "offline+online"
				if err := appendOnlinePrechecks(cmd, &report, effectiveAppID); err != nil {
					return err
				}
			}
			report.Finalize()

			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(report); err != nil {
				return err
			}
			if report.Status == precheck.StatusFail {
				return fmt.Errorf("precheck blocked: %d blocking finding(s); inspect checks[].status=fail", report.Summary.Fail)
			}
			if strict && report.Status == precheck.StatusWarn {
				return fmt.Errorf("precheck blocked by --strict: %d warning(s)", report.Summary.Warn)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&packagePath, "package", "", "target release .app (absolute or project-relative); without it only suggest candidates")
	f.StringVar(&evidencePath, "evidence", "", "device acceptance evidence JSON; in evidence mode docs/review-evidence.json is used automatically when present")
	f.BoolVar(&requireEvidence, "require-evidence", false, "require fresh device acceptance evidence with device context and detailed passing scenarios")
	f.StringArrayVar(&requiredScenarios, "scenario", nil, "required evidence scenario id; repeatable, all must be pass")
	f.DurationVar(&maxEvidenceAge, "max-evidence-age", 30*24*time.Hour, "maximum accepted age of device acceptance evidence")
	f.BoolVar(&online, "online", false, "add read-only AGC checks, including bundle lookup and version comparison for a selected package")
	f.BoolVar(&strict, "strict", false, "return a non-zero exit code for warnings as well as blocking findings")
	f.StringVar(&appID, "app-id", "", "application ID for --online checks (defaults to project config app-id)")
	return cmd
}

func appendOnlinePrechecks(cmd *cobra.Command, report *precheck.Report, appID string) error {
	resolvedID, err := resolveAppID(appID)
	if err != nil {
		return err
	}
	client, err := clientFor(cmd, connectMethods)
	if err != nil {
		return err
	}
	status, err := release.Read(cmd.Context(), client, resolvedID)
	if err != nil {
		return err
	}

	online := map[string]any{
		"appId":          resolvedID,
		"currentVersion": status.CurrentID,
		"onlineVersion":  status.OnlineName,
	}
	var current release.Version
	for _, version := range status.Versions {
		if status.CurrentID != "" && version.ID == status.CurrentID && (version.Type == 1 || version.Type == 7) {
			current = version
			break
		}
	}
	if current.Label != "" {
		online["stateLabel"] = current.Label
	}
	report.Project.AppID = resolvedID
	report.AddCheck(CheckForOnlineState(current))

	show, ok := operations.Find("app", "show")
	if !ok {
		report.AddCheck(precheck.Check{
			ID:       "store.copy",
			Category: "store",
			Status:   precheck.StatusSkip,
			Title:    "Store copy check is unavailable because app show is not in the operation catalog",
		})
		report.AddCheck(precheck.Check{
			ID:       "online.privacy_policy",
			Category: "release",
			Status:   precheck.StatusSkip,
			Title:    "Privacy-policy check is unavailable because app show is not in the operation catalog",
		})
		report.Online = online
		return nil
	}
	raw, err := show.Call(cmd.Context(), client, url.Values{"appId": {resolvedID}}, nil)
	if err != nil {
		return err
	}
	var resp struct {
		AppInfo struct {
			VersionID            string  `json:"versionId"`
			OnShelfVersionID     string  `json:"onShelfVersionId"`
			OnShelfVersionCode   *int64  `json:"onShelfVersionCode"`
			VersionNumber        string  `json:"versionNumber"`
			OnShelfVersionNumber string  `json:"onShelfVersionNumber"`
			PrivacyPolicy        *string `json:"privacyPolicy"`
			PrivacyAgreementID   *string `json:"privacyAgreementId"`
		} `json:"appInfo"`
		Languages []StoreLanguage `json:"languages"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("parse app-info response: %w", err)
	}
	copyReport := storeCopyReport{
		AppID:     resolvedID,
		Languages: resp.Languages,
		Count:     len(resp.Languages),
	}
	for i := range copyReport.Languages {
		copyReport.Languages[i].AppDesc = ""
	}
	summary := storeCopySummary(copyReport)
	online["currentVersionName"] = resp.AppInfo.VersionNumber
	online["onlineVersionName"] = resp.AppInfo.OnShelfVersionNumber
	online["storeCopySummary"] = summary
	report.Online = online
	report.AddCheck(CheckOnlineStoreCopy(resp.AppInfo.VersionNumber, resp.AppInfo.OnShelfVersionNumber, resp.Languages))
	app := resp.AppInfo
	report.AddCheck(onlinePolicyForVersion(current, app.VersionID, app.PrivacyPolicy, app.PrivacyAgreementID))
	if report.Package != nil {
		report.AddCheck(onlinePackageVersion(cmd.Context(), client, *report.Package, status, app.OnShelfVersionID, app.OnShelfVersionCode))
	}
	return nil
}

// The helpers below keep the online checks testable without exposing the
// Huawei client in the precheck package.
func CheckForOnlineState(version release.Version) precheck.Check {
	check := precheck.Check{ID: "online.version_state", Category: "release", Detail: version.Label}
	if version.State == nil {
		check.Status = precheck.StatusWarn
		check.Title = "Current commercial version state could not be identified"
		check.Recommendation = "Run 'harmony-ops release status' and confirm the target version before submission."
		return check
	}
	if version.Type != 1 && version.Type != 7 {
		check.Status = precheck.StatusSkip
		check.Title = "Online check applies to commercial versions only"
		return check
	}
	switch *version.State {
	case 0:
		check.Status = precheck.StatusSkip
		check.Title = "Current commercial version is already published"
		check.Recommendation = "Prepare a new version before submitting an update."
	case 3:
		check.Status = precheck.StatusSkip
		check.Title = "Current commercial version is awaiting publication"
		check.Recommendation = "Use 'release status' to monitor publication."
	case 1, 8, 13:
		check.Status = precheck.StatusWarn
		check.Title = "Current version has a previous rejection"
		check.Recommendation = "Resolve every listed issue, refresh device evidence and update release notes before resubmitting."
	case 4, 5, 12:
		check.Status = precheck.StatusSkip
		check.Title = "Current version is already under review"
		check.Recommendation = "Use 'release status' to monitor the review; do not submit a duplicate release."
	default:
		if version.StateAllowsSubmission() {
			check.Status = precheck.StatusPass
			check.Title = "Current commercial version is editable for submission"
		} else {
			check.Status = precheck.StatusWarn
			check.Title = "Current commercial version state does not allow submission"
			check.Recommendation = "Run 'harmony-ops release status' and confirm the target version before submission."
		}
	}
	return check
}

func CheckOnlineStoreCopy(currentVersion, onShelfVersion string, languages []StoreLanguage) precheck.Check {
	if len(languages) == 0 {
		return precheck.Check{
			ID:             "store.copy",
			Category:       "store",
			Status:         precheck.StatusWarn,
			Title:          "Store copy is empty",
			Recommendation: "Create at least one store language with app name, brief description, screenshots and current release notes.",
		}
	}
	var missing []string
	var stale []string
	for _, language := range languages {
		label := language.Lang
		if label == "" {
			label = "default"
		}
		features := strings.TrimSpace(language.NewFeatures)
		if features == "" {
			missing = append(missing, label)
			continue
		}
		if currentVersion != "" && onShelfVersion != "" && currentVersion != onShelfVersion {
			mentionsCurrent := containsVersionReference(features, currentVersion)
			mentionsOnShelf := containsVersionReference(features, onShelfVersion)
			if mentionsOnShelf && !mentionsCurrent {
				stale = append(stale, label)
			}
		}
	}
	if len(missing) > 0 {
		return precheck.Check{
			ID:             "store.copy",
			Category:       "store",
			Status:         precheck.StatusWarn,
			Title:          "Some store languages have empty release notes",
			Detail:         strings.Join(missing, ", "),
			Recommendation: "Update newFeatures with 'harmony-ops app language-update' before submission.",
		}
	}
	if len(stale) > 0 {
		return precheck.Check{
			ID:             "store.copy",
			Category:       "store",
			Status:         precheck.StatusWarn,
			Title:          "Some store release notes still reference the previous on-shelf version",
			Detail:         fmt.Sprintf("%s (on-shelf %s, target %s)", strings.Join(stale, ", "), onShelfVersion, currentVersion),
			Recommendation: "Confirm the release-notes text describes this build and update it with 'harmony-ops app language-update' when needed.",
		}
	}
	return precheck.Check{
		ID:       "store.copy",
		Category: "store",
		Status:   precheck.StatusPass,
		Title:    "Store release notes are present",
		Detail:   fmt.Sprintf("%d language(s)", len(languages)),
	}
}

func containsVersionReference(text, version string) bool {
	version = strings.TrimSpace(version)
	if version == "" {
		return false
	}
	for offset := 0; offset+len(version) <= len(text); {
		index := strings.Index(text[offset:], version)
		if index < 0 {
			return false
		}
		index += offset
		after := index + len(version)
		if validVersionStart(text, index) && (after == len(text) || !isVersionBoundaryByte(text[after])) {
			return true
		}
		offset = index + 1
	}
	return false
}

func validVersionStart(text string, index int) bool {
	if index == 0 {
		return true
	}
	previous := text[index-1]
	if (previous == 'v' || previous == 'V') && (index == 1 || !isVersionBoundaryByte(text[index-2])) {
		return true
	}
	return !isVersionBoundaryByte(previous)
}

func isVersionBoundaryByte(value byte) bool {
	return value == '.' ||
		(value >= '0' && value <= '9') ||
		(value >= 'a' && value <= 'z') ||
		(value >= 'A' && value <= 'Z')
}

func CheckOnlinePrivacyPolicy(privacyPolicy, privacyAgreementID string) precheck.Check {
	if strings.TrimSpace(privacyPolicy) != "" || strings.TrimSpace(privacyAgreementID) != "" {
		return precheck.Check{
			ID:       "online.privacy_policy",
			Category: "release",
			Status:   precheck.StatusPass,
			Title:    "A privacy policy is bound in AppGallery Connect",
		}
	}
	return precheck.Check{
		ID:             "online.privacy_policy",
		Category:       "release",
		Status:         precheck.StatusFail,
		Title:          "AppGallery Connect reports neither a policy URL nor a hosted policy ID",
		Recommendation: "Configure an applicable privacy policy in AGC. Check hosting requirements for atomic services.",
	}
}

// An omitted field or a different app-info snapshot cannot establish that
// the target commercial version actually lacks a privacy policy.
func onlinePolicyForVersion(current release.Version, id string, policy, agreement *string) precheck.Check {
	if id != "" && current.ID == id && (current.Type == 1 || current.Type == 7) {
		if policy != nil && strings.TrimSpace(*policy) != "" {
			return CheckOnlinePrivacyPolicy(*policy, "")
		}
		if agreement != nil && strings.TrimSpace(*agreement) != "" {
			return CheckOnlinePrivacyPolicy("", *agreement)
		}
		if policy != nil && agreement != nil && current.StateAllowsSubmission() {
			return CheckOnlinePrivacyPolicy("", "")
		}
	}
	return precheck.Check{ID: "online.privacy_policy", Category: "release", Status: precheck.StatusWarn,
		Title:          "Could not confirm the privacy policy binding for the target version",
		Recommendation: "Check the target version in AGC for a policy URL or an applicable hosted declaration."}
}

// AppInfo contains the on-shelf code but does not identify a local App Pack.
// Resolve exactly its bundle name before treating a rollback as a blocker.
var precheckBundleName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.]{0,127}$`)

func onlinePackageVersion(ctx context.Context, client operations.Caller, meta upload.PackageMeta, status release.Status, shelfID string, previous *int64) precheck.Check {
	check := precheck.Check{ID: "online.version_code", Category: "release", Status: precheck.StatusSkip,
		Title: "No unambiguous on-shelf package version to compare"}
	code, err := strconv.ParseInt(meta.VersionCode, 10, 64)
	if err != nil || code < 0 || !precheckBundleName.MatchString(meta.BundleName) || status.AppID == "" || shelfID == "" || shelfID != status.OnlineID || previous == nil || *previous < 0 {
		return check
	}
	resolve, ok := operations.Find("app", "resolve")
	if !ok {
		return check
	}
	query := url.Values{"packageName": {meta.BundleName}, "packageTypes": {"7"}}
	// Pair.key is a display name. This request contains one bundle only.
	data, err := resolve.Call(ctx, client, query, nil)
	var response struct {
		IDs []struct{ Value string } `json:"appids"`
	}
	if err != nil || json.Unmarshal(data, &response) != nil || len(response.IDs) != 1 || response.IDs[0].Value != status.AppID {
		check.Status = precheck.StatusWarn
		check.Title = "Could not match the selected package to the AGC app ID"
		check.Recommendation = "Confirm the app ID and release product before comparing versions."
		return check
	}
	check.Detail = fmt.Sprintf("Selected versionCode %d, on-shelf versionCode %d", code, *previous)
	switch {
	case code < *previous:
		check.Status = precheck.StatusFail
		check.Title = "Selected package versionCode is below the on-shelf version"
		check.Recommendation = "Rebuild the intended update with a higher versionCode."
	case code == *previous:
		check.Status = precheck.StatusWarn
		check.Title = "Selected package has the same versionCode as the on-shelf package"
		check.Recommendation = "Confirm whether this is the published artifact. Increment versionCode for an upgrade."
	default:
		check.Status = precheck.StatusPass
		check.Title = "Selected package versionCode exceeds the on-shelf version"
	}
	return check
}
