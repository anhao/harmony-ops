// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package precheck performs a read-only, explainable review-risk assessment
// against a local HarmonyOS project. It is an early-warning tool, not a
// substitute for AppGallery review or a guarantee of approval.
package precheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/titanous/json5"

	"harmony-ops/internal/apps"
	"harmony-ops/internal/project"
)

const (
	SchemaVersion = 1

	StatusPass = "pass"
	StatusWarn = "warn"
	StatusFail = "fail"
	StatusSkip = "skip"
)

const defaultEvidenceAge = 30 * 24 * time.Hour

// Options configures a read-only precheck. EvidencePath is optional unless
// RequireEvidence or RequiredScenarios asks for proof of device testing.
type Options struct {
	Root              string
	HarmonyDir        string
	AppID             string
	EvidencePath      string
	RequireEvidence   bool
	RequiredScenarios []string
	MaxEvidenceAge    time.Duration
	Now               time.Time
}

// Check is one explainable finding in the precheck report.
type Check struct {
	ID             string   `json:"id"`
	Category       string   `json:"category"`
	Status         string   `json:"status"`
	Title          string   `json:"title"`
	Detail         string   `json:"detail,omitempty"`
	Recommendation string   `json:"recommendation,omitempty"`
	Evidence       []string `json:"evidence,omitempty"`
}

// Summary counts findings by status.
type Summary struct {
	Pass int `json:"pass"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
	Skip int `json:"skip"`
}

// ProjectSummary contains safe project metadata used by the checks.
type ProjectSummary struct {
	Detected     bool     `json:"detected"`
	Framework    string   `json:"framework,omitempty"`
	BundleName   string   `json:"bundle_name,omitempty"`
	VersionName  string   `json:"version_name,omitempty"`
	VersionCode  int64    `json:"version_code,omitempty"`
	HarmonyRoot  string   `json:"harmony_root,omitempty"`
	ManifestPath string   `json:"manifest_path,omitempty"`
	PACStatus    string   `json:"pac_status,omitempty"`
	AppID        string   `json:"app_id,omitempty"`
	Permissions  []string `json:"permissions,omitempty"`
	Modules      int      `json:"modules,omitempty"`
}

// Report is the stable JSON output of `harmony-ops precheck`.
type Report struct {
	Schema      int            `json:"schema"`
	GeneratedAt string         `json:"generatedAt"`
	Mode        string         `json:"mode"`
	Status      string         `json:"status"`
	Score       int            `json:"score"`
	Summary     Summary        `json:"summary"`
	Project     ProjectSummary `json:"project"`
	Checks      []Check        `json:"checks"`
	Warnings    []string       `json:"warnings,omitempty"`
	NextSteps   []string       `json:"next_steps,omitempty"`
	Online      any            `json:"online,omitempty"`
	Disclaimer  string         `json:"disclaimer"`
}

// EvidenceFile is an optional local declaration of device verification and
// differentiated product capabilities. It can live at docs/review-evidence.json.
type EvidenceFile struct {
	Schema      int                 `json:"schema"`
	TestedAt    string              `json:"testedAt"`
	Device      EvidenceDevice      `json:"device"`
	Positioning EvidencePositioning `json:"positioning"`
	Scenarios   []EvidenceScenario  `json:"scenarios"`
}

type EvidenceDevice struct {
	Model string `json:"model,omitempty"`
	OS    string `json:"os,omitempty"`
	API   string `json:"api,omitempty"`
}

type EvidencePositioning struct {
	OneLine            string   `json:"oneLine,omitempty"`
	UniqueCapabilities []string `json:"uniqueCapabilities,omitempty"`
}

type EvidenceScenario struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

type moduleConfig struct {
	Module struct {
		Name               string   `json:"name"`
		Type               string   `json:"type"`
		DeviceTypes        []string `json:"deviceTypes"`
		RequestPermissions []struct {
			Name string `json:"name"`
		} `json:"requestPermissions"`
	} `json:"module"`
}

type appConfig struct {
	App struct {
		BundleName  string `json:"bundleName"`
		VersionName string `json:"versionName"`
		VersionCode int64  `json:"versionCode"`
	} `json:"app"`
}

type projectState struct {
	info        project.Info
	permissions []string
	modules     []moduleConfig
	app         appConfig
}

var sensitivePermissions = map[string]bool{
	"ohos.permission.LOCATION":               true,
	"ohos.permission.APPROXIMATELY_LOCATION": true,
	"ohos.permission.CAMERA":                 true,
	"ohos.permission.MICROPHONE":             true,
	"ohos.permission.READ_MEDIA":             true,
	"ohos.permission.WRITE_MEDIA":            true,
	"ohos.permission.READ_CALENDAR":          true,
	"ohos.permission.WRITE_CALENDAR":         true,
	"ohos.permission.READ_CONTACTS":          true,
	"ohos.permission.READ_MESSAGES":          true,
	"ohos.permission.RECEIVE_SMS":            true,
	"ohos.permission.READ_PASTEBOARD":        true,
	"ohos.permission.DISTRIBUTED_DATASYNC":   true,
}

// Run inspects the project and returns a report. It never writes project files
// and never calls Huawei APIs.
func Run(opts Options) Report {
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if opts.Root == "" {
		opts.Root = "."
	}
	if opts.MaxEvidenceAge <= 0 {
		opts.MaxEvidenceAge = defaultEvidenceAge
	}

	report := Report{
		Schema:      SchemaVersion,
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Mode:        "offline",
		Project:     ProjectSummary{AppID: opts.AppID},
		Checks:      []Check{},
		Warnings:    []string{},
		NextSteps:   []string{},
		Disclaimer:  "This precheck is an early warning based on local evidence and read-only checks; it does not replace Huawei AppGallery review.",
	}

	state, err := inspectProject(opts)
	if err != nil {
		report.AddCheck(Check{
			ID:             "project.detected",
			Category:       "project",
			Status:         StatusFail,
			Title:          "HarmonyOS project could not be inspected",
			Detail:         err.Error(),
			Recommendation: "Run precheck from the app project root or bind a custom directory with 'harmony-ops config set harmony-dir <subdir>'.",
		})
		report.Finalize()
		return report
	}
	report.Project = ProjectSummary{
		Detected:     true,
		Framework:    state.info.Framework,
		BundleName:   state.app.App.BundleName,
		VersionName:  state.app.App.VersionName,
		VersionCode:  state.app.App.VersionCode,
		HarmonyRoot:  state.info.HarmonyRoot,
		ManifestPath: state.info.ManifestPath,
		AppID:        opts.AppID,
		Permissions:  state.permissions,
		Modules:      len(state.modules),
	}
	if report.Project.BundleName == "" {
		report.Project.BundleName = state.info.BundleName
	}

	report.AddCheck(projectCheck(state))
	appendPermissionChecks(&report, state)
	appendSigningChecks(&report, opts.Root, state)
	appendPackageChecks(&report, opts.Root)
	appendPACChecks(&report, state)
	appendInteractionChecks(&report, opts.Root, state.info.HarmonyRoot)
	appendTestSourceChecks(&report, state.info.HarmonyRoot)
	appendEvidenceChecks(&report, opts, now)
	report.Finalize()
	return report
}

// AddCheck appends a finding. Call Finalize after adding online checks.
func (r *Report) AddCheck(c Check) {
	r.Checks = append(r.Checks, c)
	r.Finalize()
}

// Finalize recalculates summary, status and score. Warnings remain non-blocking
// unless the caller applies strict mode.
func (r *Report) Finalize() {
	summary := Summary{}
	score := 100
	for _, c := range r.Checks {
		switch c.Status {
		case StatusPass:
			summary.Pass++
		case StatusWarn:
			summary.Warn++
			score -= 8
			r.Warnings = append(r.Warnings, c.Title)
		case StatusFail:
			summary.Fail++
			score -= 25
			r.Warnings = append(r.Warnings, c.Title)
		case StatusSkip:
			summary.Skip++
		}
		if c.Recommendation != "" && c.Status != StatusPass {
			r.NextSteps = append(r.NextSteps, c.Recommendation)
		}
	}
	if score < 0 {
		score = 0
	}
	r.Summary = summary
	r.Score = score
	switch {
	case summary.Fail > 0:
		r.Status = StatusFail
	case summary.Warn > 0:
		r.Status = StatusWarn
	default:
		r.Status = StatusPass
	}
	r.Warnings = dedupe(r.Warnings)
	r.NextSteps = dedupe(r.NextSteps)
}

func inspectProject(opts Options) (projectState, error) {
	info, err := project.Detect(opts.Root, opts.HarmonyDir)
	if err != nil {
		return projectState{}, err
	}
	if !info.Detected || info.HarmonyRoot == "" {
		return projectState{}, errors.New("no HarmonyOS project detected")
	}

	state := projectState{info: info}
	if err := readJSON5(filepath.Join(info.HarmonyRoot, "AppScope", "app.json5"), &state.app); err != nil {
		return projectState{}, fmt.Errorf("read AppScope/app.json5: %w", err)
	}
	modules, err := readModuleConfigs(info.HarmonyRoot)
	if err != nil {
		return projectState{}, err
	}
	state.modules = modules
	permissionSet := map[string]bool{}
	for _, m := range modules {
		for _, p := range m.Module.RequestPermissions {
			name := strings.TrimSpace(p.Name)
			if name != "" {
				permissionSet[name] = true
			}
		}
	}
	for name := range permissionSet {
		state.permissions = append(state.permissions, name)
	}
	sort.Strings(state.permissions)
	return state, nil
}

func readModuleConfigs(harmonyRoot string) ([]moduleConfig, error) {
	var modules []moduleConfig
	err := filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != harmonyRoot && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "module.json5" {
			return nil
		}
		slash := filepath.ToSlash(path)
		if !strings.Contains(slash, "/src/main/") {
			return nil
		}
		var cfg moduleConfig
		if err := readJSON5(path, &cfg); err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if cfg.Module.Name == "" {
			return fmt.Errorf("module manifest %s has no module.name", path)
		}
		modules = append(modules, cfg)
		return nil
	})
	sort.Slice(modules, func(i, j int) bool { return modules[i].Module.Name < modules[j].Module.Name })
	return modules, err
}

func readJSON5(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json5.Unmarshal(data, dest)
}

func projectCheck(state projectState) Check {
	if len(state.modules) == 0 {
		return Check{
			ID:             "project.modules",
			Category:       "project",
			Status:         StatusFail,
			Title:          "No main module manifest was found",
			Detail:         "Expected at least one */src/main/module.json5.",
			Recommendation: "Confirm the HarmonyOS project root and module layout before packaging.",
		}
	}
	if state.app.App.BundleName == "" || state.app.App.VersionName == "" || state.app.App.VersionCode <= 0 {
		return Check{
			ID:             "project.identity",
			Category:       "project",
			Status:         StatusFail,
			Title:          "Application identity or version metadata is incomplete",
			Recommendation: "Set bundleName, versionName and a positive versionCode in AppScope/app.json5.",
		}
	}
	return Check{
		ID:       "project.identity",
		Category: "project",
		Status:   StatusPass,
		Title:    "Project identity and module manifests are readable",
		Detail:   fmt.Sprintf("%s %s (%d), %d main module(s)", state.app.App.BundleName, state.app.App.VersionName, state.app.App.VersionCode, len(state.modules)),
	}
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
	for _, p := range state.permissions {
		if sensitivePermissions[p] {
			sensitive = append(sensitive, p)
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
			Title:    "Declared permissions contain no high-risk sensitive permissions",
			Detail:   strings.Join(state.permissions, ", "),
		})
	}

	hasInternet := false
	for _, p := range state.permissions {
		if p == "ohos.permission.INTERNET" {
			hasInternet = true
			break
		}
	}
	if hasInternet {
		claimsOffline := projectClaimsOffline(reportProjectRoot(state))
		if claimsOffline {
			report.AddCheck(Check{
				ID:             "privacy.offline_claim_conflict",
				Category:       "privacy",
				Status:         StatusFail,
				Title:          "Project declares INTERNET while documentation claims offline-only operation",
				Detail:         "An offline/zero-network claim conflicts with ohos.permission.INTERNET.",
				Recommendation: "Remove the permission or correct the offline claim so the store listing and package agree.",
			})
		} else {
			report.AddCheck(Check{
				ID:             "privacy.network_permission",
				Category:       "privacy",
				Status:         StatusWarn,
				Title:          "Network permission is declared",
				Detail:         "Review whether every network request is necessary and disclosed.",
				Recommendation: "Verify privacy labels, SDK data sharing and user consent before submission.",
			})
		}
	}
}

func reportProjectRoot(state projectState) string {
	return state.info.Root
}

func projectClaimsOffline(root string) bool {
	var combined strings.Builder
	for _, rel := range []string{"README.md", "docs/privacy-statement.zh_CN.md", "docs/privacy-statement.en.md"} {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err == nil {
			combined.Write(data)
			combined.WriteByte('\n')
		}
	}
	text := strings.ToLower(combined.String())
	for _, phrase := range []string{"100% offline", "zero network", "no network permissions", "不申请网络权限", "零联网", "完全离线"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func appendSigningChecks(report *Report, root string, state projectState) {
	if buildProfileHasSigningMaterial(state.info.BuildProfilePath) {
		report.AddCheck(Check{
			ID:             "security.signing_material",
			Category:       "security",
			Status:         StatusFail,
			Title:          "Signing configuration or secret fields are present in build-profile.json5",
			Recommendation: "Remove committed signing configs and keep .harmony-ops and credentials in private local storage.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "security.signing_material",
			Category: "security",
			Status:   StatusPass,
			Title:    "No signing material was found in build-profile.json5",
		})
	}

	harmonyOpsDir := filepath.Join(root, ".harmony-ops")
	if _, err := os.Stat(harmonyOpsDir); err == nil && !gitignoreMentionsHarmonyOps(root) {
		report.AddCheck(Check{
			ID:             "security.harmony_ops_ignore",
			Category:       "security",
			Status:         StatusFail,
			Title:          "Local .harmony-ops state exists without a .gitignore rule",
			Recommendation: "Add '/.harmony-ops' to .gitignore before any commit or push.",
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

func buildProfileHasSigningMaterial(path string) bool {
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var root map[string]any
	if json5.Unmarshal(data, &root) != nil {
		return false
	}
	return containsSigningMaterial(root)
}

func containsSigningMaterial(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			lower := strings.ToLower(key)
			if lower == "signingconfigs" && nonEmpty(child) {
				return true
			}
			switch lower {
			case "storepassword", "keypassword", "keyalias", "signalg", "profile":
				if nonEmpty(child) {
					return true
				}
			}
			if containsSigningMaterial(child) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if containsSigningMaterial(child) {
				return true
			}
		}
	}
	return false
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

func appendPackageChecks(report *Report, root string) {
	var packages []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".hvigor", ".harmony-ops", "node_modules", "oh_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".app") {
			packages = append(packages, path)
		}
		return nil
	})
	sort.Strings(packages)
	if len(packages) == 0 {
		report.AddCheck(Check{
			ID:       "package.app_outer_signature",
			Category: "package",
			Status:   StatusSkip,
			Title:    "No built .app package was found for outer-signature inspection",
		})
		return
	}

	var unsigned []string
	signed := 0
	for _, path := range packages {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			continue
		}
		if bytes.Contains(data, []byte("<hap sign block>")) {
			signed++
			continue
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		unsigned = append(unsigned, filepath.ToSlash(rel))
	}
	if signed == 0 {
		report.AddCheck(Check{
			ID:             "package.app_outer_signature",
			Category:       "package",
			Status:         StatusFail,
			Title:          "No .app package contains the official outer signing block",
			Detail:         strings.Join(unsigned, ", "),
			Recommendation: "Sign the official .app with hap-sign-tool sign-app; signing only the inner HAP is not sufficient for AGC and can fail compilation with errorCode 991.",
			Evidence:       unsigned,
		})
		return
	}
	report.AddCheck(Check{
		ID:       "package.app_outer_signature",
		Category: "package",
		Status:   StatusPass,
		Title:    "An outer-signed .app package is available",
		Detail:   fmt.Sprintf("%d signed, %d unsigned intermediate .app package(s) inspected", signed, len(unsigned)),
	})
}

func appendPACChecks(report *Report, state projectState) {
	if state.info.PACManifestPath != "" {
		res, err := apps.ValidatePACFile(state.info.PACManifestPath)
		if err != nil || !res.Valid {
			detail := "pac.json5 could not be parsed"
			if err == nil && len(res.Errors) > 0 {
				detail = strings.Join(res.Errors, "; ")
			}
			report.Project.PACStatus = "invalid"
			report.AddCheck(Check{
				ID:             "privacy.pac_manifest",
				Category:       "privacy",
				Status:         StatusFail,
				Title:          "pac.json5 is invalid",
				Detail:         detail,
				Recommendation: "Fix pac.json5 with 'harmony-ops app pac-check' before packaging.",
			})
			return
		}
		report.Project.PACStatus = "valid"
		report.AddCheck(Check{
			ID:       "privacy.pac_manifest",
			Category: "privacy",
			Status:   StatusPass,
			Title:    "pac.json5 validates against Huawei's bundled schema",
			Detail:   fmt.Sprintf("%d data label(s), %d special API declaration(s)", res.DataLabelCount, res.SpecialAPICount),
		})
		appendSpecialAPIDeclarationCheck(report, state)
		return
	}

	report.Project.PACStatus = "absent"
	usedSpecial := findSpecialAPIs(state.info.HarmonyRoot)
	if len(usedSpecial) > 0 {
		report.AddCheck(Check{
			ID:             "privacy.special_api_manifest",
			Category:       "privacy",
			Status:         StatusFail,
			Title:          "Special APIs are used without pac.json5",
			Detail:         strings.Join(usedSpecial, ", "),
			Recommendation: "Create AppScope/pac.json5 with 'harmony-ops app pac-init' and include every used special API.",
		})
		return
	}
	report.AddCheck(Check{
		ID:             "privacy.pac_manifest",
		Category:       "privacy",
		Status:         StatusWarn,
		Title:          "No pac.json5 is present",
		Detail:         "If the app truly collects no personal data and uses no special API, omit pac.json5 and confirm 'no personal information collection' once in AGC.",
		Recommendation: "If any data is collected or a special API is added, create pac.json5 before the next package upload.",
	})
}

func appendSpecialAPIDeclarationCheck(report *Report, state projectState) {
	raw, readErr := os.ReadFile(state.info.PACManifestPath)
	var manifest apps.PACManifest
	parseErr := json5.Unmarshal(raw, &manifest)
	declared := map[string]bool{}
	if readErr == nil && parseErr == nil {
		for _, api := range manifest.SpecialAPIs {
			declared[strings.TrimSpace(api.APIType)] = true
		}
	}

	usage := findSpecialAPIUsage(state.info.HarmonyRoot)
	var missingTypes []string
	var evidence []string
	for apiType, patterns := range usage {
		if declared[apiType] {
			continue
		}
		missingTypes = append(missingTypes, apiType)
		sort.Strings(patterns)
		evidence = append(evidence, apiType+": "+strings.Join(patterns, ", "))
	}
	sort.Strings(missingTypes)
	sort.Strings(evidence)
	if len(missingTypes) > 0 {
		report.AddCheck(Check{
			ID:             "privacy.special_api_manifest",
			Category:       "privacy",
			Status:         StatusFail,
			Title:          "Special APIs used in source are missing from pac.json5",
			Detail:         strings.Join(missingTypes, ", "),
			Recommendation: "Add every used special API and its valid in-app reason to pac.json5, then run 'harmony-ops app pac-check'.",
			Evidence:       evidence,
		})
		return
	}
	report.AddCheck(Check{
		ID:       "privacy.special_api_manifest",
		Category: "privacy",
		Status:   StatusPass,
		Title:    "Special APIs used in source are declared in pac.json5",
		Detail:   fmt.Sprintf("%d special API type(s) declared", len(declared)),
	})
}

func findSpecialAPIs(harmonyRoot string) []string {
	usage := findSpecialAPIUsage(harmonyRoot)
	found := map[string]bool{}
	for _, patterns := range usage {
		for _, pattern := range patterns {
			found[pattern] = true
		}
	}
	out := make([]string, 0, len(found))
	for pattern := range found {
		out = append(out, pattern)
	}
	sort.Strings(out)
	return out
}

func findSpecialAPIUsage(harmonyRoot string) map[string][]string {
	found := map[string]map[string]bool{}
	specs := apps.PACSpecCatalog().SpecialAPIs
	_ = filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != harmonyRoot && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSourceFile(path) || !isMainSource(path, harmonyRoot) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		text := string(data)
		for _, spec := range specs {
			for _, pattern := range spec.APIs {
				if strings.Contains(text, pattern) {
					if found[spec.APIType] == nil {
						found[spec.APIType] = map[string]bool{}
					}
					found[spec.APIType][pattern] = true
				}
			}
		}
		return nil
	})
	out := make(map[string][]string, len(found))
	for apiType, patterns := range found {
		for pattern := range patterns {
			out[apiType] = append(out[apiType], pattern)
		}
		sort.Strings(out[apiType])
	}
	return out
}

func appendInteractionChecks(report *Report, root, harmonyRoot string) {
	var evidence []string
	_ = filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != harmonyRoot && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSourceFile(path) || !isMainSource(path, harmonyRoot) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		for _, line := range findChainedBindSheets(string(data)) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			evidence = append(evidence, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), line))
		}
		return nil
	})
	if len(evidence) > 0 {
		report.AddCheck(Check{
			ID:             "interaction.chained_bind_sheet",
			Category:       "interaction",
			Status:         StatusFail,
			Title:          "Multiple bindSheet calls are chained on one component",
			Detail:         "ArkUI keeps only the last chained bindSheet in common cases, which can make an earlier action appear unresponsive.",
			Recommendation: "Use one bindSheet and switch its builder by explicit state; add a UI test for every primary action.",
			Evidence:       evidence,
		})
	} else {
		report.AddCheck(Check{
			ID:       "interaction.chained_bind_sheet",
			Category: "interaction",
			Status:   StatusPass,
			Title:    "No chained bindSheet pattern was detected",
		})
	}
}

func findChainedBindSheets(src string) []int {
	var lines []int
	for offset := 0; offset < len(src); {
		rel := strings.Index(src[offset:], ".bindSheet(")
		if rel < 0 {
			break
		}
		start := offset + rel
		open := start + len(".bindSheet")
		close, ok := matchingParen(src, open)
		if !ok {
			break
		}
		next := close + 1
		for next < len(src) && unicode.IsSpace(rune(src[next])) {
			next++
		}
		if strings.HasPrefix(src[next:], ".bindSheet(") {
			lines = append(lines, lineNumber(src, start))
		}
		offset = close + 1
	}
	return lines
}

func matchingParen(src string, open int) (int, bool) {
	if open < 0 || open >= len(src) || src[open] != '(' {
		return -1, false
	}
	depth := 0
	var quote byte
	escaped := false
	lineComment := false
	blockComment := false
	for i := open; i < len(src); i++ {
		c := src[i]
		if lineComment {
			if c == '\n' {
				lineComment = false
			}
			continue
		}
		if blockComment {
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				blockComment = false
				i++
			}
			continue
		}
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '/' && i+1 < len(src) {
			switch src[i+1] {
			case '/':
				lineComment = true
				i++
				continue
			case '*':
				blockComment = true
				i++
				continue
			}
		}
		if c == '\'' || c == '"' || c == '`' {
			quote = c
			continue
		}
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return -1, false
}

func lineNumber(src string, offset int) int {
	if offset > len(src) {
		offset = len(src)
	}
	return 1 + strings.Count(src[:offset], "\n")
}

func appendTestSourceChecks(report *Report, harmonyRoot string) {
	found := 0
	_ = filepath.WalkDir(harmonyRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		slash := filepath.ToSlash(path)
		if strings.Contains(slash, "/src/ohosTest/") && isSourceFile(path) {
			found++
		}
		return nil
	})
	if found == 0 {
		report.AddCheck(Check{
			ID:             "testing.device_source",
			Category:       "testing",
			Status:         StatusWarn,
			Title:          "No ohosTest source was found",
			Recommendation: "Add at least one device UI regression for the primary create/save flow.",
		})
		return
	}
	report.AddCheck(Check{
		ID:       "testing.device_source",
		Category: "testing",
		Status:   StatusPass,
		Title:    "Device test sources are present",
		Detail:   fmt.Sprintf("%d ohosTest source file(s); execution still requires a signed test build", found),
	})
}

func appendEvidenceChecks(report *Report, opts Options, now time.Time) {
	path, explicit := evidencePath(opts)
	if path == "" {
		status := StatusWarn
		if opts.RequireEvidence || len(opts.RequiredScenarios) > 0 {
			status = StatusFail
		}
		report.AddCheck(Check{
			ID:             "evidence.device_acceptance",
			Category:       "evidence",
			Status:         status,
			Title:          "No device acceptance evidence was provided",
			Recommendation: "Record tested scenarios in docs/review-evidence.json and pass --evidence <file>; use --require-evidence to enforce it.",
		})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		status := StatusWarn
		if explicit || opts.RequireEvidence {
			status = StatusFail
		}
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   status,
			Title:    "Device acceptance evidence could not be read",
			Detail:   err.Error(),
		})
		return
	}
	var evidence EvidenceFile
	if err := json.Unmarshal(data, &evidence); err != nil {
		report.AddCheck(Check{
			ID:             "evidence.device_acceptance",
			Category:       "evidence",
			Status:         StatusFail,
			Title:          "Device acceptance evidence is not valid JSON",
			Detail:         err.Error(),
			Recommendation: "Use schema=1, RFC3339 testedAt, device metadata, positioning and scenarios[].",
		})
		return
	}
	if evidence.Schema != 1 {
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   StatusFail,
			Title:    "Device acceptance evidence uses an unsupported schema",
			Detail:   fmt.Sprintf("schema=%d; expected 1", evidence.Schema),
		})
		return
	}

	testedAt, parseErr := time.Parse(time.RFC3339, evidence.TestedAt)
	if parseErr != nil {
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   StatusFail,
			Title:    "Device acceptance evidence has no valid testedAt timestamp",
		})
		return
	}
	age := now.Sub(testedAt)
	if age < 0 {
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   StatusFail,
			Title:    "Device acceptance evidence is dated in the future",
		})
		return
	}
	if age > opts.MaxEvidenceAge {
		status := StatusWarn
		if opts.RequireEvidence {
			status = StatusFail
		}
		report.AddCheck(Check{
			ID:             "evidence.device_acceptance",
			Category:       "evidence",
			Status:         status,
			Title:          "Device acceptance evidence is stale",
			Detail:         fmt.Sprintf("Tested %.0f day(s) ago; current limit is %.0f day(s)", age.Hours()/24, opts.MaxEvidenceAge.Hours()/24),
			Recommendation: "Re-run the critical flows on the target OS/device and refresh the evidence file.",
		})
	}

	statuses := map[string]string{}
	for _, scenario := range evidence.Scenarios {
		statuses[strings.TrimSpace(scenario.ID)] = strings.ToLower(strings.TrimSpace(scenario.Status))
	}
	var failed []string
	for id, status := range statuses {
		if status != StatusPass {
			failed = append(failed, id+"="+status)
		}
	}
	sort.Strings(failed)
	if len(statuses) == 0 {
		report.AddCheck(Check{
			ID:             "evidence.scenarios",
			Category:       "evidence",
			Status:         StatusFail,
			Title:          "Device acceptance evidence contains no scenarios",
			Recommendation: "Add at least one scenario with status=pass, expected and actual results.",
		})
	} else if len(failed) > 0 {
		report.AddCheck(Check{
			ID:             "evidence.scenarios",
			Category:       "evidence",
			Status:         StatusFail,
			Title:          "One or more device scenarios did not pass",
			Detail:         strings.Join(failed, ", "),
			Recommendation: "Fix the failed flow and re-run the scenario before submission.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "evidence.scenarios",
			Category: "evidence",
			Status:   StatusPass,
			Title:    "Recorded device scenarios passed",
			Detail:   fmt.Sprintf("%d scenario(s) marked pass", len(statuses)),
		})
	}

	var incomplete []string
	for _, scenario := range evidence.Scenarios {
		id := strings.TrimSpace(scenario.ID)
		if strings.ToLower(strings.TrimSpace(scenario.Status)) != StatusPass {
			continue
		}
		if strings.TrimSpace(scenario.Expected) == "" || strings.TrimSpace(scenario.Actual) == "" {
			incomplete = append(incomplete, id)
		}
	}
	sort.Strings(incomplete)
	if len(incomplete) > 0 {
		status := StatusWarn
		if opts.RequireEvidence {
			status = StatusFail
		}
		report.AddCheck(Check{
			ID:             "evidence.scenario_details",
			Category:       "evidence",
			Status:         status,
			Title:          "One or more passed scenarios lack expected/actual details",
			Detail:         strings.Join(incomplete, ", "),
			Recommendation: "Record a concrete expected result and observed result for every scenario; do not rely on a bare status=pass.",
		})
	}

	var missing []string
	for _, required := range opts.RequiredScenarios {
		id := strings.TrimSpace(required)
		if id == "" {
			continue
		}
		if statuses[id] != StatusPass {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		report.AddCheck(Check{
			ID:             "evidence.required_scenarios",
			Category:       "evidence",
			Status:         StatusFail,
			Title:          "Required device scenarios are missing or did not pass",
			Detail:         strings.Join(missing, ", "),
			Recommendation: "Execute and record every --scenario required for this release.",
		})
	} else if len(opts.RequiredScenarios) > 0 {
		report.AddCheck(Check{
			ID:       "evidence.required_scenarios",
			Category: "evidence",
			Status:   StatusPass,
			Title:    "All explicitly required device scenarios passed",
		})
	}

	deviceOK := strings.TrimSpace(evidence.Device.Model) != "" &&
		strings.TrimSpace(evidence.Device.OS) != "" &&
		strings.TrimSpace(evidence.Device.API) != ""
	if !deviceOK {
		status := StatusWarn
		if opts.RequireEvidence {
			status = StatusFail
		}
		report.AddCheck(Check{
			ID:             "evidence.device_context",
			Category:       "evidence",
			Status:         status,
			Title:          "Device OS/API context is incomplete",
			Recommendation: "Record the target device model, HarmonyOS version and API level with the test evidence.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "evidence.device_context",
			Category: "evidence",
			Status:   StatusPass,
			Title:    "Device model/OS/API context is recorded",
			Detail:   strings.TrimSpace(evidence.Device.Model + " · " + evidence.Device.OS + " · API " + evidence.Device.API),
		})
	}

	capabilities := 0
	for _, capability := range evidence.Positioning.UniqueCapabilities {
		if strings.TrimSpace(capability) != "" {
			capabilities++
		}
	}
	if capabilities < 2 {
		status := StatusWarn
		if opts.RequireEvidence {
			status = StatusFail
		}
		report.AddCheck(Check{
			ID:             "product.differentiation",
			Category:       "product",
			Status:         status,
			Title:          "Differentiation evidence is weak or missing",
			Detail:         "The positioning section declares fewer than two concrete unique capabilities.",
			Recommendation: "Document at least two user-visible capabilities that go beyond a simple record list and include them in store review notes.",
		})
	} else {
		report.AddCheck(Check{
			ID:       "product.differentiation",
			Category: "product",
			Status:   StatusPass,
			Title:    "At least two differentiated capabilities are documented",
			Detail:   fmt.Sprintf("%d declared capability/capabilities", capabilities),
		})
	}
}

func evidencePath(opts Options) (string, bool) {
	if strings.TrimSpace(opts.EvidencePath) != "" {
		path := opts.EvidencePath
		if !filepath.IsAbs(path) {
			path = filepath.Join(opts.Root, path)
		}
		return filepath.Clean(path), true
	}
	candidate := filepath.Join(opts.Root, "docs", "review-evidence.json")
	if _, err := os.Stat(candidate); err == nil {
		return candidate, false
	}
	return "", false
}

func isSourceFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ets", ".ts", ".js", ".jsx", ".tsx":
		return true
	default:
		return false
	}
}

func isMainSource(path, harmonyRoot string) bool {
	rel, err := filepath.Rel(harmonyRoot, path)
	if err != nil {
		return false
	}
	slash := filepath.ToSlash(rel)
	return strings.Contains(slash, "/src/main/")
}

func skipDir(name string) bool {
	switch name {
	case ".git", ".hvigor", ".idea", ".harmony-ops", "build", "dist", "node_modules", "oh_modules", "ohosTest":
		return true
	default:
		return false
	}
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
