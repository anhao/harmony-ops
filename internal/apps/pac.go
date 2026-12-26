// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/titanous/json5"
)

//go:embed pac_spec.json
var pacSpecRaw []byte

// PACSpec holds Huawei's official HarmonyOS pac.json5 privacy manifest dictionary.
type PACSpec struct {
	DocURL           string              `json:"docUrl"`
	MinDevEcoVersion string              `json:"minDevEcoVersion"`
	DataTypes        []PACNamedItem      `json:"dataTypes"`
	DataLabels       []PACDataLabelSpec  `json:"dataLabels"`
	Purposes         []PACNamedItem      `json:"purposes"`
	SpecialAPIs      []PACSpecialAPISpec `json:"specialAPIs"`
}

type PACNamedItem struct {
	ID string `json:"id"`
	ZH string `json:"zh"`
}

type PACDataLabelSpec struct {
	Label    string `json:"label"`
	ZH       string `json:"zh"`
	DataType string `json:"dataType"`
}

type PACSpecialAPISpec struct {
	APIType string         `json:"apiType"`
	Aliases []string       `json:"aliases,omitempty"`
	ZH      string         `json:"zh"`
	APIs    []string       `json:"apis"`
	Reasons []PACNamedItem `json:"reasons"`
}

// PACManifest represents a HarmonyOS AppScope/pac.json5 (or HSP/HAR pac.json5) file.
type PACManifest struct {
	DataProcess []PACDataProcess `json:"dataProcess,omitempty"`
	SpecialAPIs []PACSpecialAPI  `json:"specialAPIs,omitempty"`
}

type PACDataProcess struct {
	DataType   string         `json:"dataType"`
	DataLabels []PACDataLabel `json:"dataLabels"`
}

type PACDataLabel struct {
	Label      string   `json:"label"`
	Purposes   []string `json:"purposes"`
	UserLinked *bool    `json:"userLinked,omitempty"`
	Tracking   *bool    `json:"tracking,omitempty"`
}

type PACSpecialAPI struct {
	APIType string   `json:"apiType"`
	Reasons []string `json:"reasons"`
}

// PACCheckResult summarizes validation of a pac.json5 file against Huawei's agc-pac spec.
type PACCheckResult struct {
	Path                string          `json:"path,omitempty"`
	Valid               bool            `json:"valid"`
	DataProcessCount    int             `json:"dataProcessCount"`
	DataLabelCount      int             `json:"dataLabelCount"`
	SpecialAPICount     int             `json:"specialAPICount"`
	DeclaredSpecialAPIs map[string]bool `json:"-"` // Normalized types from the same snapshot used for validation.
	Errors              []string        `json:"errors,omitempty"`
	Warnings            []string        `json:"warnings,omitempty"`
}

// PACInitOptions configures building a pac.json5 file from CLI shortcut flags.
type PACInitOptions struct {
	DataSpecs       []string // "label=purpose1,purpose2[;userLinked=true][;tracking=false]"
	SpecialAPISpecs []string // "apiType=reason1,reason2"
}

var (
	pacSpec             PACSpec
	pacDataTypeExact    map[string]bool
	pacDataTypeLower    map[string]string
	pacLabelToType      map[string]string
	pacLabelLower       map[string]PACDataLabelSpec
	pacLabelZH          map[string]PACDataLabelSpec
	pacPurposeExact     map[string]bool
	pacPurposeLower     map[string]string
	pacSpecialAPIExact  map[string]PACSpecialAPISpec
	pacSpecialAPILower  map[string]PACSpecialAPISpec
	pacSpecialReasonMap map[string]map[string]string // apiType -> lower(reason) -> canonical reason
)

func init() {
	if err := json.Unmarshal(pacSpecRaw, &pacSpec); err != nil {
		panic(err)
	}
	pacDataTypeExact = make(map[string]bool, len(pacSpec.DataTypes))
	pacDataTypeLower = make(map[string]string, len(pacSpec.DataTypes))
	for _, dt := range pacSpec.DataTypes {
		pacDataTypeExact[dt.ID] = true
		pacDataTypeLower[strings.ToLower(dt.ID)] = dt.ID
	}
	pacLabelToType = make(map[string]string, len(pacSpec.DataLabels))
	pacLabelLower = make(map[string]PACDataLabelSpec, len(pacSpec.DataLabels))
	pacLabelZH = make(map[string]PACDataLabelSpec, len(pacSpec.DataLabels))
	for _, dl := range pacSpec.DataLabels {
		pacLabelToType[dl.Label] = dl.DataType
		pacLabelLower[strings.ToLower(dl.Label)] = dl
		pacLabelZH[strings.TrimSpace(dl.ZH)] = dl
	}
	pacPurposeExact = make(map[string]bool, len(pacSpec.Purposes))
	pacPurposeLower = make(map[string]string, len(pacSpec.Purposes))
	for _, p := range pacSpec.Purposes {
		pacPurposeExact[p.ID] = true
		pacPurposeLower[strings.ToLower(p.ID)] = p.ID
	}
	pacSpecialAPIExact = make(map[string]PACSpecialAPISpec, len(pacSpec.SpecialAPIs))
	pacSpecialAPILower = make(map[string]PACSpecialAPISpec, len(pacSpec.SpecialAPIs)*3)
	pacSpecialReasonMap = make(map[string]map[string]string, len(pacSpec.SpecialAPIs))
	for _, api := range pacSpec.SpecialAPIs {
		pacSpecialAPIExact[api.APIType] = api
		pacSpecialAPILower[strings.ToLower(api.APIType)] = api
		for _, alias := range api.Aliases {
			pacSpecialAPILower[strings.ToLower(alias)] = api
		}
		rm := make(map[string]string, len(api.Reasons))
		for _, r := range api.Reasons {
			rm[strings.ToLower(r.ID)] = r.ID
		}
		pacSpecialReasonMap[api.APIType] = rm
	}
}

// PACSpecCatalog returns a copy of Huawei's official pac.json5 specification catalog.
func PACSpecCatalog() PACSpec {
	return pacSpec
}

// ValidatePACFile reads and validates a pac.json5 file on disk.
func ValidatePACFile(path string) (PACCheckResult, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return PACCheckResult{Path: path, Valid: false}, err
	}
	res := ValidatePACBytes(raw)
	res.Path = path
	return res, nil
}

// ValidatePACBytes parses JSON5 bytes and validates them against Huawei's agc-pac rules.
func ValidatePACBytes(raw []byte) PACCheckResult {
	res := PACCheckResult{}
	trimmed := bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})

	var top map[string]any
	if err := json5.Unmarshal(trimmed, &top); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("invalid JSON5 syntax: %v", err))
		return res
	}
	if top == nil {
		res.Errors = append(res.Errors, "pac.json5 root must be a JSON object")
		return res
	}
	for k := range top {
		if k != "dataProcess" && k != "specialAPIs" {
			res.Errors = append(res.Errors, fmt.Sprintf("unknown top-level field %q (allowed: dataProcess, specialAPIs)", k))
		}
	}

	var manifest PACManifest
	if err := json5.Unmarshal(trimmed, &manifest); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("invalid pac.json5 schema: %v", err))
		return res
	}

	res.DataProcessCount = len(manifest.DataProcess)
	res.SpecialAPICount = len(manifest.SpecialAPIs)
	if len(manifest.DataProcess) == 0 && len(manifest.SpecialAPIs) == 0 {
		res.Errors = append(res.Errors, "dataProcess and specialAPIs cannot both be empty (if your app collects no personal data and uses no special APIs, omit pac.json5 and select '否' once in AGC Console)")
	}

	seenDataTypes := map[string]bool{}
	for i, dp := range manifest.DataProcess {
		dt := strings.TrimSpace(dp.DataType)
		if dt == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataType is required", i))
			continue
		}
		if !pacDataTypeExact[dt] {
			if canonical, ok := pacDataTypeLower[strings.ToLower(dt)]; ok {
				res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataType %q has wrong casing (use %q)", i, dt, canonical))
			} else {
				res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataType %q is not in Huawei's 12 official dataTypes", i, dt))
			}
			continue
		}
		if seenDataTypes[dt] {
			res.Warnings = append(res.Warnings, fmt.Sprintf("duplicate dataProcess entry for dataType %q (consider merging dataLabels)", dt))
		}
		seenDataTypes[dt] = true

		if len(dp.DataLabels) == 0 {
			res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d] (%s) must declare at least one dataLabels item", i, dt))
			continue
		}
		seenLabels := map[string]bool{}
		for j, dl := range dp.DataLabels {
			res.DataLabelCount++
			lbl := strings.TrimSpace(dl.Label)
			if lbl == "" {
				res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d].label is required", i, j))
			} else if expectedType, ok := pacLabelToType[lbl]; !ok {
				if spec, lowOK := pacLabelLower[strings.ToLower(lbl)]; lowOK {
					res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d].label %q has wrong casing (use %q under %q)", i, j, lbl, spec.Label, spec.DataType))
				} else {
					res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d].label %q is not an official Huawei pac.json5 data label", i, j, lbl))
				}
			} else if expectedType != dt {
				res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d].label %q belongs to dataType %q, not %q", i, j, lbl, expectedType, dt))
			} else {
				if seenLabels[lbl] {
					res.Warnings = append(res.Warnings, fmt.Sprintf("duplicate label %q under dataType %q", lbl, dt))
				}
				seenLabels[lbl] = true
			}

			if len(dl.Purposes) == 0 {
				res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d] (%s) must declare at least one purpose", i, j, lbl))
				continue
			}
			seenPurposes := map[string]bool{}
			for k, p := range dl.Purposes {
				p = strings.TrimSpace(p)
				if !pacPurposeExact[p] {
					if canonical, ok := pacPurposeLower[strings.ToLower(p)]; ok {
						res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d].purposes[%d] %q has wrong casing (use %q)", i, j, k, p, canonical))
					} else {
						res.Errors = append(res.Errors, fmt.Sprintf("dataProcess[%d].dataLabels[%d].purposes[%d] %q is not an official purpose", i, j, k, p))
					}
					continue
				}
				if seenPurposes[p] {
					res.Warnings = append(res.Warnings, fmt.Sprintf("duplicate purpose %q for label %q", p, lbl))
				}
				seenPurposes[p] = true
			}
		}
	}

	seenAPIs := map[string]bool{}
	for i, sa := range manifest.SpecialAPIs {
		apiType := strings.TrimSpace(sa.APIType)
		if apiType == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("specialAPIs[%d].apiType is required", i))
			continue
		}
		if _, ok := pacSpecialAPIExact[apiType]; !ok {
			if spec, lowOK := pacSpecialAPILower[strings.ToLower(apiType)]; lowOK {
				res.Errors = append(res.Errors, fmt.Sprintf("specialAPIs[%d].apiType %q must use exact official name %q", i, apiType, spec.APIType))
			} else {
				res.Errors = append(res.Errors, fmt.Sprintf("specialAPIs[%d].apiType %q is not one of Huawei's 5 official specialAPIs", i, apiType))
			}
			continue
		}
		if seenAPIs[apiType] {
			res.Warnings = append(res.Warnings, fmt.Sprintf("duplicate specialAPIs entry for %q", apiType))
		}
		seenAPIs[apiType] = true

		if len(sa.Reasons) == 0 {
			res.Errors = append(res.Errors, fmt.Sprintf("specialAPIs[%d] (%s) must declare at least one reason", i, apiType))
			continue
		}
		validReasons := pacSpecialReasonMap[apiType]
		seenReasons := map[string]bool{}
		for j, r := range sa.Reasons {
			r = strings.TrimSpace(r)
			canonical, ok := validReasons[strings.ToLower(r)]
			if !ok {
				res.Errors = append(res.Errors, fmt.Sprintf("specialAPIs[%d].reasons[%d] %q is not valid for %q", i, j, r, apiType))
				continue
			}
			if canonical != r {
				res.Errors = append(res.Errors, fmt.Sprintf("specialAPIs[%d].reasons[%d] %q has wrong casing (use %q)", i, j, r, canonical))
				continue
			}
			if seenReasons[r] {
				res.Warnings = append(res.Warnings, fmt.Sprintf("duplicate reason %q for specialAPI %q", r, apiType))
			}
			seenReasons[r] = true
		}
	}

	res.Valid = len(res.Errors) == 0
	if res.Valid {
		res.DeclaredSpecialAPIs = seenAPIs
	}
	return res
}

// BuildPACManifest constructs and validates a Huawei pac.json5 manifest from CLI flags.
func BuildPACManifest(opts PACInitOptions) (PACManifest, []byte, error) {
	if len(opts.DataSpecs) == 0 && len(opts.SpecialAPISpecs) == 0 {
		return PACManifest{}, nil, errors.New("provide at least one --data or --special-api (Huawei pac.json5 does not allow both dataProcess and specialAPIs to be empty; if your app collects no personal data and uses no special APIs, omit pac.json5 and select '否' once in AGC Console)")
	}

	var manifest PACManifest
	typeOrder := []string{}
	byType := map[string][]PACDataLabel{}

	for _, raw := range opts.DataSpecs {
		spec, dl, err := parsePACDataSpec(raw)
		if err != nil {
			return PACManifest{}, nil, err
		}
		if _, exists := byType[spec.DataType]; !exists {
			typeOrder = append(typeOrder, spec.DataType)
		}
		byType[spec.DataType] = append(byType[spec.DataType], dl)
	}
	for _, dt := range typeOrder {
		manifest.DataProcess = append(manifest.DataProcess, PACDataProcess{
			DataType:   dt,
			DataLabels: byType[dt],
		})
	}

	apiOrder := []string{}
	byAPI := map[string][]string{}
	for _, raw := range opts.SpecialAPISpecs {
		apiType, reasons, err := parsePACSpecialAPISpec(raw)
		if err != nil {
			return PACManifest{}, nil, err
		}
		if _, exists := byAPI[apiType]; !exists {
			apiOrder = append(apiOrder, apiType)
		}
		for _, r := range reasons {
			if !slices.Contains(byAPI[apiType], r) {
				byAPI[apiType] = append(byAPI[apiType], r)
			}
		}
	}
	for _, apiType := range apiOrder {
		manifest.SpecialAPIs = append(manifest.SpecialAPIs, PACSpecialAPI{
			APIType: apiType,
			Reasons: byAPI[apiType],
		})
	}

	formatted, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return PACManifest{}, nil, err
	}
	formatted = append(formatted, '\n')

	check := ValidatePACBytes(formatted)
	if !check.Valid {
		return PACManifest{}, nil, fmt.Errorf("generated pac.json5 failed validation: %s", strings.Join(check.Errors, "; "))
	}
	return manifest, formatted, nil
}

func parsePACDataSpec(raw string) (PACDataLabelSpec, PACDataLabel, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return PACDataLabelSpec{}, PACDataLabel{}, errors.New("--data cannot be empty")
	}
	segments := strings.Split(s, ";")
	mainPart := strings.TrimSpace(segments[0])
	rawLabel, rawPurposes, hasEq := strings.Cut(mainPart, "=")
	rawLabel = strings.TrimSpace(rawLabel)
	rawPurposes = strings.TrimSpace(rawPurposes)
	if !hasEq || rawLabel == "" || rawPurposes == "" {
		return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("invalid --data %q (expected 'label=purpose1,purpose2[;userLinked=true][;tracking=false]', e.g. 'Email address=App functionality;userLinked=true')", raw)
	}

	labelSpec, ok := resolvePACLabel(rawLabel)
	if !ok {
		return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("unknown pac.json5 data label %q (run 'harmony-ops app pac-init --spec' to view all 90 official labels)", rawLabel)
	}

	var purposes []string
	for _, part := range strings.Split(rawPurposes, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		canonical, ok := pacPurposeLower[strings.ToLower(p)]
		if !ok {
			return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("unknown pac.json5 purpose %q for label %q (allowed: App functionality, Product personalization, Analytics, Advertising and marketing, Disclosure to third parties, Cross-border transfer, Others)", p, labelSpec.Label)
		}
		if !slices.Contains(purposes, canonical) {
			purposes = append(purposes, canonical)
		}
	}
	if len(purposes) == 0 {
		return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("missing purpose in --data %q", raw)
	}

	dl := PACDataLabel{
		Label:    labelSpec.Label,
		Purposes: purposes,
	}
	for _, opt := range segments[1:] {
		opt = strings.TrimSpace(opt)
		if opt == "" {
			continue
		}
		k, v, ok := strings.Cut(opt, "=")
		if !ok {
			return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("invalid option %q in --data %q (expected userLinked=true|false or tracking=true|false)", opt, raw)
		}
		b, parseErr := strconv.ParseBool(strings.TrimSpace(v))
		if parseErr != nil {
			return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("invalid boolean value %q for %s in --data %q", v, k, raw)
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "userlinked", "user-linked":
			val := b
			dl.UserLinked = &val
		case "tracking":
			val := b
			dl.Tracking = &val
		default:
			return PACDataLabelSpec{}, PACDataLabel{}, fmt.Errorf("unknown option %q in --data %q (allowed: userLinked, tracking)", k, raw)
		}
	}
	return labelSpec, dl, nil
}

func resolvePACLabel(raw string) (PACDataLabelSpec, bool) {
	if spec, ok := pacLabelLower[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return spec, true
	}
	if spec, ok := pacLabelZH[strings.TrimSpace(raw)]; ok {
		return spec, true
	}
	return PACDataLabelSpec{}, false
}

func parsePACSpecialAPISpec(raw string) (string, []string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil, errors.New("--special-api cannot be empty")
	}
	rawAPI, rawReasons, hasEq := strings.Cut(s, "=")
	rawAPI = strings.TrimSpace(rawAPI)
	rawReasons = strings.TrimSpace(rawReasons)
	spec, ok := pacSpecialAPILower[strings.ToLower(rawAPI)]
	if !ok {
		return "", nil, fmt.Errorf("unknown special API %q (allowed: File timestamp APIs, System boot time APIs, Disk space APIs, Active keyboard APIs, User preferences APIs; aliases: file-timestamp, boot-time, disk-space, keyboard, preferences)", rawAPI)
	}
	var allowedNames []string
	for _, r := range spec.Reasons {
		allowedNames = append(allowedNames, r.ID)
	}
	if !hasEq || rawReasons == "" {
		return "", nil, fmt.Errorf("missing reason for %q in --special-api %q (allowed reasons: %s)", spec.APIType, raw, strings.Join(allowedNames, ", "))
	}

	validMap := pacSpecialReasonMap[spec.APIType]
	var reasons []string
	for _, part := range strings.Split(rawReasons, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		canonical, ok := validMap[strings.ToLower(p)]
		if !ok {
			return "", nil, fmt.Errorf("invalid reason %q for %q (allowed: %s)", p, spec.APIType, strings.Join(allowedNames, ", "))
		}
		if !slices.Contains(reasons, canonical) {
			reasons = append(reasons, canonical)
		}
	}
	if len(reasons) == 0 {
		return "", nil, fmt.Errorf("missing reason for %q (allowed: %s)", spec.APIType, strings.Join(allowedNames, ", "))
	}
	return spec.APIType, reasons, nil
}
