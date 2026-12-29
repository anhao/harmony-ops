// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"bytes"
	"encoding/pem"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/titanous/json5"
)

func appendSigningChecks(report *Report, state projectState) {
	report.AddCheck(signingMaterialCheck(state))
	report.AddCheck(harmonyOpsIgnoreCheck(state.info.Root))
}

func signingMaterialCheck(state projectState) Check {
	check := Check{ID: "security.signing_material", Category: "security"}
	versions := inspectVersionedCredentials(state.info.HarmonyRoot, "build-profile.json5")
	if len(versions.sources) > 0 {
		return exposedCredentials(check, "build-profile.json5", versions.sources)
	}
	path := state.info.BuildProfilePath
	local := credentialAbsent
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			local = credentialUnknown
		} else {
			local = inspectCredentials(data, false)
		}
	}
	switch {
	case local == credentialFound:
		check.Status = StatusWarn
		check.Title = "A signing credential value was found in the working copy of build-profile.json5"
		check.Detail = "The build profile is untracked or outside Git."
		if versions.tracked {
			check.Detail = "The working copy differs from the Git snapshots. Review unstaged changes."
		}
		if versions.incomplete {
			check.Detail = "Git exposure could not be fully verified."
		}
		check.Recommendation = "Keep local signing credentials out of commits, logs and shared build artifacts."
	case versions.incomplete || local == credentialUnknown:
		check.Status = StatusWarn
		check.Title = "Signing credentials could not be fully inspected"
		check.Recommendation = "Check the working copy, Git index and HEAD locally without exposing their contents."
	case state.uniAppConfigOnly && path == "" && !versions.tracked:
		check.Status = StatusSkip
		check.Title = "No native uni-app build-profile.json5 is available to inspect"
	default:
		check.Status = StatusPass
		check.Title = "No literal signing credentials detected in build-profile.json5"
	}
	return check
}

func harmonyOpsIgnoreCheck(root string) Check {
	check := Check{ID: "security.harmony_ops_ignore", Category: "security"}
	versions := inspectVersionedCredentials(root, ".harmony-ops")
	if len(versions.sources) > 0 {
		return exposedCredentials(check, ".harmony-ops", versions.sources)
	}
	_, err := os.Lstat(filepath.Join(root, ".harmony-ops"))
	if versions.tracked || versions.incomplete || (!os.IsNotExist(err) && !harmonyOpsIgnored(root)) {
		check.Status = StatusWarn
		check.Title = "Git protection of .harmony-ops is incomplete or could not be verified"
		check.Recommendation = "Review tracked files and ignore rules. Keep private assets out of Git even when sharing project settings."
	} else {
		check.Status = StatusPass
		check.Title = "No exposed .harmony-ops files detected"
	}
	return check
}

func exposedCredentials(check Check, target string, sources []string) Check {
	check.Status = StatusFail
	check.Title = "Credential values in " + target + " are present in Git"
	check.Detail = "Detected in: " + strings.Join(sources, ", ") + ". No credential values are shown."
	check.Evidence = sources
	check.Recommendation = "Remove credentials from the index and repository, rotate exposed credentials and review history before sharing."
	return check
}

type credentialResult int

const (
	credentialAbsent credentialResult = iota
	credentialUnknown
	credentialFound
)

func credentialFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json", ".json5", ".pem", ".key":
		return true
	}
	return false
}

func inspectCredentials(data []byte, privateStore bool) credentialResult {
	if privateStore {
		for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
			if strings.HasSuffix(block.Type, "PRIVATE KEY") && len(block.Bytes) > 0 {
				return credentialFound
			}
		}
	}
	var root map[string]any
	if err := json5.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &root); err != nil {
		return credentialUnknown
	}
	return inspectCredentialFields(root, privateStore)
}

func inspectCredentialFields(value any, signing bool) credentialResult {
	result := credentialAbsent
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			field := strings.ReplaceAll(strings.ToLower(key), "_", "")
			switch field {
			case "storepassword", "keypassword", "privatekey", "clientsecret", "accesstoken", "refreshtoken", "oauth2token", "password", "passphrase":
				if !signing && (field == "password" || field == "passphrase") {
					continue
				}
				if text, ok := child.(string); ok {
					if field == "privatekey" && isKeyFileReference(text) {
						continue
					}
					if !credentialPlaceholder(text) {
						return credentialFound
					}
				} else if child != nil {
					result = max(result, credentialUnknown)
				}
			default:
				result = max(result, inspectCredentialFields(child, signing || field == "signingconfigs"))
			}
		}
	case []any:
		for _, child := range v {
			result = max(result, inspectCredentialFields(child, signing))
		}
	}
	return result
}

// A path to a private key is not the key itself.
func isKeyFileReference(value string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(value))) {
	case ".pem", ".key", ".p12", ".pfx":
		return true
	}
	return false
}

// Match entire references only. A value containing a dollar sign, an env-like
// substring, or a literal fallback is not automatically a placeholder.
var credentialReference = regexp.MustCompile(
	`(?i)^(?:` +
		`\$\{(?:env:)?[\w.]+\}|\$[a-z_]\w*|\$env\{\w+\}|\$\(\w+\)|%\w+%|\$?\{\{\s*[\w.]+\s*\}\}|` +
		`(?:process\.)?env(?:[.:]\w+|\[['"]\w+['"]\])|(?:(?:system\.)?getenv|env)\(\s*['"]\w+['"]\s*\)|` +
		`<[^<>]+>|__\w+__|(?:your|replace[_-]with)[_-][\w-]+|\*+|x{3,}` +
		`)$`,
)

func credentialPlaceholder(value string) bool {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "", "redacted", "placeholder", "changeme", "change_me", "replace_me", "replace-me":
		return true
	}
	return credentialReference.MatchString(value)
}
