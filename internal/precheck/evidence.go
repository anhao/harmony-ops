// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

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

func appendEvidenceChecks(report *Report, opts Options, now time.Time) {
	if strings.TrimSpace(opts.EvidencePath) == "" && !opts.RequireEvidence && len(opts.RequiredScenarios) == 0 {
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   StatusSkip,
			Title:    "Optional device acceptance evidence was not requested",
			Detail:   "Pass --evidence, --require-evidence or --scenario to inspect a local acceptance evidence file.",
		})
		return
	}

	path := evidencePath(opts)
	if path == "" {
		report.AddCheck(Check{
			ID:             "evidence.device_acceptance",
			Category:       "evidence",
			Status:         StatusFail,
			Title:          "No device acceptance evidence was provided",
			Recommendation: "Record tested scenarios in a local JSON file and pass --evidence <file>; docs/review-evidence.json is used automatically when present.",
		})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   StatusFail,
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
	} else {
		report.AddCheck(Check{
			ID:       "evidence.device_acceptance",
			Category: "evidence",
			Status:   StatusPass,
			Title:    "Device acceptance evidence is fresh",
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
			Recommendation: "If using team evidence, document at least two user-visible capabilities beyond a simple record list and include them in store review notes.",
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

func evidencePath(opts Options) string {
	if path := strings.TrimSpace(opts.EvidencePath); path != "" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(opts.Root, path)
		}
		return filepath.Clean(path)
	}
	candidate := filepath.Join(opts.Root, "docs", "review-evidence.json")
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return ""
}
