// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/titanous/json5"
)

type signingMaterialInfo struct {
	Present        bool
	PasswordFields int
}

func appendSigningChecks(report *Report, state projectState) {
	info := inspectSigningMaterial(state.info.BuildProfilePath)
	switch {
	case state.uniAppConfigOnly && state.info.BuildProfilePath == "":
		report.AddCheck(Check{
			ID:       "security.signing_material",
			Category: "security",
			Status:   StatusSkip,
			Title:    "No native uni-app build-profile.json5 is available to inspect",
		})
	case !info.Present:
		report.AddCheck(Check{
			ID:       "security.signing_material",
			Category: "security",
			Status:   StatusPass,
			Title:    "No signing material was found in build-profile.json5",
		})
	case trackedInGit(state.info.Root, state.info.BuildProfilePath):
		detail := "Signing-related fields are present in a build-profile.json5 that is tracked by Git."
		if info.PasswordFields > 0 {
			detail += " Password-like fields were also detected."
		}
		report.AddCheck(Check{
			ID:             "security.signing_material",
			Category:       "security",
			Status:         StatusFail,
			Title:          "Signing configuration in build-profile.json5 is tracked by Git",
			Detail:         detail,
			Recommendation: "Remove signing configuration and secrets from version control, rotate any exposed credentials, and keep private material outside the repository.",
		})
	default:
		detail := "Local signing-related fields are present, but build-profile.json5 is not tracked by Git or its tracking status could not be verified."
		if info.PasswordFields > 0 {
			detail += " Password-like fields were detected; do not commit or publish this file."
		}
		report.AddCheck(Check{
			ID:             "security.signing_material",
			Category:       "security",
			Status:         StatusWarn,
			Title:          "Local signing configuration is present in build-profile.json5",
			Detail:         detail,
			Recommendation: "Keep build-profile.json5 signing fields, password material and local signing files out of commits and CI artifacts.",
		})
	}

	harmonyOpsDir := filepath.Join(state.info.Root, ".harmony-ops")
	if _, err := os.Stat(harmonyOpsDir); err == nil && !harmonyOpsIgnored(state.info.Root) {
		report.AddCheck(Check{
			ID:             "security.harmony_ops_ignore",
			Category:       "security",
			Status:         StatusFail,
			Title:          "Local .harmony-ops state is tracked or not fully ignored",
			Recommendation: "Check 'git ls-files -- .harmony-ops' for tracked data and ensure '/.harmony-ops/' is ignored before committing.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "security.harmony_ops_ignore",
			Category: "security",
			Status:   StatusPass,
			Title:    "Local credential state is not exposed to version control",
		})
	}
}

func inspectSigningMaterial(path string) signingMaterialInfo {
	if path == "" {
		return signingMaterialInfo{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return signingMaterialInfo{}
	}
	var root map[string]any
	if json5.Unmarshal(data, &root) != nil {
		return signingMaterialInfo{}
	}
	present, passwordFields := signingFields(root)
	return signingMaterialInfo{Present: present, PasswordFields: passwordFields}
}

func signingFields(value any) (bool, int) {
	present := false
	passwordFields := 0
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			lower := strings.ToLower(key)
			switch lower {
			case "signingconfigs":
				if nonEmpty(child) {
					present = true
				}
			case "storepassword", "keypassword":
				if nonEmpty(child) {
					present = true
					if _, ok := child.(string); ok {
						passwordFields++
					}
				}
			case "keyalias", "signalg", "profile":
				if nonEmpty(child) {
					present = true
				}
			}
			childPresent, childPasswords := signingFields(child)
			present = present || childPresent
			passwordFields += childPasswords
		}
	case []any:
		for _, child := range v {
			childPresent, childPasswords := signingFields(child)
			present = present || childPresent
			passwordFields += childPasswords
		}
	}
	return present, passwordFields
}

func nonEmpty(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	default:
		return true
	}
}

func trackedInGit(root, path string) bool {
	if root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	cmd := exec.Command("git", "-C", root, "ls-files", "--error-unmatch", "--", filepath.ToSlash(rel))
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	return cmd.Run() == nil
}

func harmonyOpsIgnored(root string) bool {
	// Ask Git about both tracked and unignored files, including exceptions to
	// the wildcard written by config.Store.Init. The ignore file itself is safe.
	cmd := exec.Command("git", "-C", root, "ls-files", "--cached", "--others", "--exclude-standard", "--", ".harmony-ops", ":(exclude).harmony-ops/.gitignore")
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	if exposed, err := cmd.Output(); err == nil {
		if len(exposed) != 0 {
			return false
		}
		// An empty directory also needs an effective rule for new settings.
		check := exec.Command("git", "-C", root, "check-ignore", "-q", "--", ".harmony-ops/project.json")
		check.Env = cmd.Env
		return check.Run() == nil
	}

	// Projects may be configured before git init or on machines without Git.
	local, err := os.ReadFile(filepath.Join(root, ".harmony-ops", ".gitignore"))
	return (err == nil && strings.TrimSpace(string(local)) == "*") || gitignoreMentionsHarmonyOps(root)
}

func gitignoreMentionsHarmonyOps(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		normalized := strings.Trim(trimmed, "/")
		if normalized == ".harmony-ops" || normalized == "**/.harmony-ops" {
			return true
		}
	}
	return false
}
