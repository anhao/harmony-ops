// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"harmony-ops/internal/apps"
)

var sensitivePermissions = map[string]bool{
	"ohos.permission.LOCATION":               true,
	"ohos.permission.APPROXIMATELY_LOCATION": true,
	"ohos.permission.CAMERA":                 true,
	"ohos.permission.MICROPHONE":             true,
	"ohos.permission.READ_MEDIA":             true,
	"ohos.permission.WRITE_MEDIA":            true,
	"ohos.permission.READ_CALENDAR":          true,
	"ohos.permission.WRITE_CALENDAR":         true,
	"ohos.permission.WRITE_CONTACTS":         true,
	"ohos.permission.LOCATION_IN_BACKGROUND": true,
	"ohos.permission.READ_IMAGEVIDEO":        true,
	"ohos.permission.WRITE_IMAGEVIDEO":       true,
	"ohos.permission.READ_AUDIO":             true,
	"ohos.permission.WRITE_AUDIO":            true,
	"ohos.permission.ACCESS_BIOMETRIC":       true,
	"ohos.permission.ACCESS_BLUETOOTH":       true,
	"ohos.permission.ACTIVITY_MOTION":        true,
	"ohos.permission.READ_HEALTH_MOTION":     true,
	"ohos.permission.READ_HEALTH_DATA":       true,
	"ohos.permission.APP_TRACKING_CONSENT":   true,
	"ohos.permission.READ_CONTACTS":          true,
	"ohos.permission.READ_MESSAGES":          true,
	"ohos.permission.RECEIVE_SMS":            true,
	"ohos.permission.READ_PASTEBOARD":        true,
	"ohos.permission.DISTRIBUTED_DATASYNC":   true,
}

func appendPermissionChecks(report *Report, state projectState) {
	if len(state.permissions) == 0 {
		report.AddCheck(Check{
			ID:       "privacy.permissions",
			Category: "privacy",
			Status:   StatusPass,
			Title:    "No requestPermissions are declared",
		})
		return
	}
	var sensitive []string
	for _, permission := range state.permissions {
		if sensitivePermissions[permission] {
			sensitive = append(sensitive, permission)
		}
	}
	if len(sensitive) > 0 {
		report.AddCheck(Check{
			ID:             "privacy.sensitive_permissions",
			Category:       "privacy",
			Status:         StatusWarn,
			Title:          "Sensitive permissions need matching user-facing disclosure",
			Detail:         strings.Join(sensitive, ", "),
			Recommendation: "Confirm each sensitive permission has an in-app rationale, privacy-policy disclosure and a graceful denial path.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "privacy.permissions",
			Category: "privacy",
			Status:   StatusPass,
			Title:    "No declared permission matched the local sensitive-permission list",
			Detail:   strings.Join(state.permissions, ", "),
		})
	}

	if slices.Contains(state.permissions, "ohos.permission.INTERNET") {
		report.AddCheck(networkPermissionCheck(state.info.Root))
	}
}

// PAC is a recommended input to AGC privacy labels. Its absence is not
// evidence that the app has no privacy policy or that it collects data.
func appendPACChecks(report *Report, state projectState) {
	path := state.info.PACManifestPath
	var declared map[string]bool
	if path != "" {
		res, err := apps.ValidatePACFile(path)
		if err != nil {
			report.Project.PACStatus = "unreadable"
			report.AddCheck(Check{ID: "privacy.pac_manifest", Category: "privacy", Status: StatusWarn,
				Title: "The privacy manifest could not be read", Recommendation: "Check access to AppScope/pac.json5 and repeat the validation."})
			return
		}
		if !res.Valid {
			report.Project.PACStatus = "invalid"
			report.AddCheck(Check{ID: "privacy.pac_manifest", Category: "privacy", Status: StatusFail,
				Title: "pac.json5 is invalid", Detail: strings.Join(res.Errors, "; "),
				Recommendation: "Fix the JSON5 structure, fields and values using 'harmony-ops app pac-check' and the target DevEco schema."})
			return
		}
		report.Project.PACStatus = "valid"
		declared = res.DeclaredSpecialAPIs
		report.AddCheck(Check{ID: "privacy.pac_manifest", Category: "privacy", Status: StatusPass,
			Title:  "pac.json5 matches the bundled schema",
			Detail: fmt.Sprintf("%d data label(s), %d special API declaration(s)", res.DataLabelCount, res.SpecialAPICount)})
		if len(res.Warnings) > 0 {
			report.AddCheck(Check{ID: "privacy.pac_duplicates", Category: "privacy", Status: StatusInfo,
				Title: "Consider merging duplicate PAC entries", Detail: strings.Join(res.Warnings, "; ")})
		}
	} else {
		report.Project.PACStatus = "absent"
	}

	if state.uniAppConfigOnly && !state.hasMainSource {
		report.AddCheck(Check{ID: "privacy.special_api_manifest", Category: "privacy", Status: StatusSkip,
			Title: "No native uni-app source is available to compare against pac.json5"})
	} else {
		usage := findSpecialAPIUsage(state.info.HarmonyRoot)
		if len(usage.unreadable) > 0 {
			report.AddCheck(Check{ID: "privacy.source_coverage", Category: "privacy", Status: StatusWarn,
				Title: "Some release sources could not be inspected", Evidence: usage.unreadable[:min(8, len(usage.unreadable))],
				Recommendation: "Review file access and dependencies before relying on static API findings."})
		}
		high := usage.missingTypes(declared, specialAPIHigh)
		review := usage.missingTypes(declared, specialAPIReview)
		if len(high)+len(review) > 0 {
			title := "Review special API use without AppScope/pac.json5"
			if path != "" {
				title = "Review API categories not found in AppScope/pac.json5"
			}
			var details, evidence []string
			if len(high) > 0 {
				details = append(details, "SDK calls: "+strings.Join(high, ", "))
				evidence = append(evidence, usage.evidenceForTypes(high, specialAPIHigh)...)
			}
			if len(review) > 0 {
				details = append(details, "Check context: "+strings.Join(review, ", "))
				evidence = append(evidence, usage.evidenceForTypes(review, specialAPIReview)...)
			}
			report.AddCheck(Check{ID: "privacy.special_api_manifest", Category: "privacy", Status: StatusWarn,
				Title: title, Detail: strings.Join(details, ". "), Evidence: evidence,
				Recommendation: "Confirm actual purposes, including size-only metadata and SDK use. Check merged HAR/HSP declarations and AGC privacy labels. Align PAC entries with confirmed uses."})
			return
		}
		if path != "" {
			c := Check{ID: "privacy.special_api_manifest", Category: "privacy", Status: StatusPass, Title: "No undeclared special API category found in the scanned source"}
			if len(usage.unreadable) > 0 {
				c.Status = StatusSkip
				c.Title = "Special API comparison is incomplete"
			}
			report.AddCheck(c)
		}
	}
	if path == "" {
		report.AddCheck(Check{ID: "privacy.pac_manifest", Category: "privacy", Status: StatusWarn,
			Title:          "No AppScope/pac.json5 was found",
			Detail:         "PAC is recommended for generating privacy labels. Its absence does not establish what data the app handles.",
			Recommendation: "Confirm the app and SDK data practices in AGC privacy labels and review the privacy policy separately. Do not create an empty PAC."})
	}
}

type specialAPIConfidence string

const (
	specialAPIHigh   specialAPIConfidence = "high"
	specialAPIReview specialAPIConfidence = "review"
)

type specialAPIMatch struct {
	APIType    string
	Pattern    string
	File       string
	Line       int
	Confidence specialAPIConfidence
}

type specialAPIUsage struct {
	unreadable []string
	matches    map[string]specialAPIMatch
}

func newSpecialAPIUsage() specialAPIUsage {
	return specialAPIUsage{matches: map[string]specialAPIMatch{}}
}

func (u *specialAPIUsage) add(match specialAPIMatch) {
	if u.matches == nil {
		u.matches = map[string]specialAPIMatch{}
	}
	key := match.APIType + "\x00" + match.Pattern + "\x00" + string(match.Confidence)
	if _, exists := u.matches[key]; !exists {
		u.matches[key] = match
	}
}

func (u specialAPIUsage) list(confidence specialAPIConfidence) []specialAPIMatch {
	matches := make([]specialAPIMatch, 0, len(u.matches))
	for _, match := range u.matches {
		if match.Confidence == confidence {
			matches = append(matches, match)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].APIType != matches[j].APIType {
			return matches[i].APIType < matches[j].APIType
		}
		if matches[i].Pattern != matches[j].Pattern {
			return matches[i].Pattern < matches[j].Pattern
		}
		if matches[i].File != matches[j].File {
			return matches[i].File < matches[j].File
		}
		return matches[i].Line < matches[j].Line
	})
	return matches
}

func (u specialAPIUsage) missingTypes(declared map[string]bool, confidence specialAPIConfidence) []string {
	seen := map[string]bool{}
	var result []string
	for _, match := range u.list(confidence) {
		if declared[match.APIType] || seen[match.APIType] {
			continue
		}
		seen[match.APIType] = true
		result = append(result, match.APIType)
	}
	sort.Strings(result)
	return result
}

func (u specialAPIUsage) evidenceForTypes(apiTypes []string, confidence specialAPIConfidence) []string {
	allowed := map[string]bool{}
	for _, apiType := range apiTypes {
		allowed[apiType] = true
	}
	matches := u.list(confidence)
	result := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(allowed) > 0 && !allowed[match.APIType] {
			continue
		}
		result = append(result, fmt.Sprintf("%s: %s at %s:%d", match.APIType, match.Pattern, match.File, match.Line))
	}
	return result
}
