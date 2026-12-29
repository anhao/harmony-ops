// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package precheck performs a read-only, explainable review-risk assessment
// against a local HarmonyOS project. It is an early-warning tool, not a
// substitute for AppGallery review or a guarantee of approval.
package precheck

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"harmony-ops/internal/upload"
)

const (
	SchemaVersion = 1

	StatusPass = "pass"
	StatusInfo = "info"
	StatusWarn = "warn"
	StatusFail = "fail"
	StatusSkip = "skip"
)

const defaultEvidenceAge = 30 * 24 * time.Hour

// Options configures a read-only precheck. Device evidence is inspected only
// when EvidencePath, RequireEvidence or RequiredScenarios requests it.
type Options struct {
	Root              string
	HarmonyDir        string
	AppID             string
	PackagePath       string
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
	Info int `json:"info"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
	Skip int `json:"skip"`
}

// ProjectSummary contains safe project metadata used by the checks.
type ProjectSummary struct {
	Detected       bool   `json:"detected"`
	Framework      string `json:"framework,omitempty"`
	BundleName     string `json:"bundle_name,omitempty"`
	VersionName    string `json:"version_name,omitempty"`
	VersionCode    int64  `json:"version_code,omitempty"`
	hasVersionCode bool
	HarmonyRoot    string   `json:"harmony_root,omitempty"`
	ManifestPath   string   `json:"manifest_path,omitempty"`
	PACStatus      string   `json:"pac_status,omitempty"`
	AppID          string   `json:"app_id,omitempty"`
	Permissions    []string `json:"permissions,omitempty"`
	Modules        int      `json:"modules,omitempty"`
}

// Report is the stable JSON output of `harmony-ops precheck`.
type Report struct {
	Schema      int                 `json:"schema"`
	GeneratedAt string              `json:"generatedAt"`
	Mode        string              `json:"mode"`
	Status      string              `json:"status"`
	Score       int                 `json:"score"`
	Summary     Summary             `json:"summary"`
	Project     ProjectSummary      `json:"project"`
	Package     *upload.PackageMeta `json:"package,omitempty"`
	Checks      []Check             `json:"checks"`
	Warnings    []string            `json:"warnings,omitempty"`
	NextSteps   []string            `json:"next_steps,omitempty"`
	Online      any                 `json:"online,omitempty"`
	Disclaimer  string              `json:"disclaimer"`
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
		// The working tree may be broken even though a valid profile with
		// credentials has already been staged. Inspect those blobs independently.
		if state.info.HarmonyRoot != "" {
			appendSigningChecks(&report, state)
			if opts.PackagePath != "" {
				appendPackageChecks(&report, state.info.HarmonyRoot, state.info.Root, opts.PackagePath)
			}
		}
		report.Finalize()
		return report
	}
	report.Project = ProjectSummary{
		Detected:     true,
		Framework:    state.info.Framework,
		BundleName:   state.app.App.BundleName,
		VersionName:  state.app.App.VersionName,
		HarmonyRoot:  state.info.HarmonyRoot,
		ManifestPath: state.info.ManifestPath,
		AppID:        opts.AppID,
		Permissions:  state.permissions,
		Modules:      len(state.modules),
	}
	if state.app.App.VersionCode != nil {
		report.Project.VersionCode = *state.app.App.VersionCode
		report.Project.hasVersionCode = true
	}
	if report.Project.BundleName == "" {
		report.Project.BundleName = state.info.BundleName
	}

	report.AddCheck(projectCheck(state))
	if state.uniAppConfigOnly && len(state.modules) == 0 {
		report.AddCheck(Check{ID: "project.modules", Category: "project", Status: StatusSkip,
			Title: "The uni-app configuration has no native module manifest"})
		report.AddCheck(Check{ID: "privacy.permissions", Category: "privacy", Status: StatusSkip,
			Title: "Permission checks need a native module.json5"})
	} else {
		appendPermissionChecks(&report, state)
	}
	appendSigningChecks(&report, state)
	appendPackageChecks(&report, state.info.HarmonyRoot, state.info.Root, opts.PackagePath)
	appendPACChecks(&report, state)
	if state.uniAppConfigOnly && !state.hasMainSource {
		report.AddCheck(Check{ID: "interaction.chained_bind_sheet", Category: "interaction", Status: StatusSkip,
			Title: "The uni-app configuration has no native main source to inspect"})
	} else {
		appendInteractionChecks(&report, state.info.Root, state.info.HarmonyRoot)
	}
	if state.uniAppConfigOnly && !state.hasTestDir && !state.hasMainSource {
		report.AddCheck(Check{ID: "testing.device_source", Category: "testing", Status: StatusSkip,
			Title: "The uni-app configuration has no native source tree for device tests"})
	} else {
		appendTestSourceChecks(&report, state.info.HarmonyRoot)
	}
	appendEvidenceChecks(&report, opts, now)
	report.Finalize()
	return report
}

// AddCheck appends a finding. Call Finalize after adding all checks.
func (r *Report) AddCheck(c Check) {
	r.Checks = append(r.Checks, c)
}

// Finalize recalculates summary, status and score. Warnings remain non-blocking
// unless the caller applies strict mode.
func (r *Report) Finalize() {
	r.Warnings = nil
	r.NextSteps = nil

	summary := Summary{}
	for _, c := range r.Checks {
		switch c.Status {
		case StatusPass:
			summary.Pass++
		case StatusInfo:
			summary.Info++
		case StatusWarn:
			summary.Warn++
			r.Warnings = append(r.Warnings, c.Title)
		case StatusFail:
			summary.Fail++
			r.Warnings = append(r.Warnings, c.Title)
		case StatusSkip:
			summary.Skip++
		}
		if (c.Status == StatusWarn || c.Status == StatusFail) && c.Recommendation != "" {
			r.NextSteps = append(r.NextSteps, c.Recommendation)
		}
	}
	// Advice never affects readiness. Keep the entire warning penalty below
	// the cost of one confirmed blocker, even on projects with many modules.
	r.Summary = summary
	r.Score = max(0, 100-25*summary.Fail-min(20, 4*summary.Warn))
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
	sort.Strings(r.Warnings)
	sort.Strings(r.NextSteps)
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

func isSourceFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ets", ".ts", ".js", ".jsx", ".tsx":
		return true
	default:
		return false
	}
}

func skipBuildOrDependencyDir(name string) bool {
	switch name {
	case ".git", ".hvigor", ".idea", ".harmony-ops", ".test", ".cache", ".cxx", ".gradle", ".dart_tool",
		".tmp", ".temp", ".build", ".preview", ".ohpm", "unpackage", "coverage", "build", "dist", "node_modules", "oh_modules":
		return true
	default:
		return false
	}
}

func skipDir(name string) bool {
	return skipBuildOrDependencyDir(name) || name == "ohosTest" || name == "__tests__"
}

func isMainSource(path, harmonyRoot string) bool {
	rel, err := filepath.Rel(harmonyRoot, path)
	if err != nil {
		return false
	}
	slash := filepath.ToSlash(rel)
	return slash == "src/main" || strings.HasPrefix(slash, "src/main/") || strings.Contains(slash, "/src/main/")
}
