// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package doctor inspects the local CLI, multi-framework HarmonyOS project,
// credentials, signing materials, and installed AI Skills in one read-only report.
package doctor

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/smallstep/pkcs7"

	"harmony-ops/internal/apps"
	"harmony-ops/internal/config"
	"harmony-ops/internal/connect"
	"harmony-ops/internal/distribution"
	"harmony-ops/internal/project"
	"harmony-ops/internal/signing"
	"harmony-ops/internal/skill"
)

const expiryWarningDays = 30

type CLIInfo struct {
	Version       string `json:"version"`
	Executable    string `json:"executable,omitempty"`
	InstallMethod string `json:"install_method"`
	Platform      string `json:"platform,omitempty"`
	CodeSignature string `json:"code_signature,omitempty"`
}

type ProjectReport struct {
	project.Info
	PACStatus string                 `json:"pac_status,omitempty"`
	Settings  config.ProjectSettings `json:"settings,omitempty"`
	Error     string                 `json:"error,omitempty"`
}

type CredentialCheck struct {
	Kind       string `json:"kind"`
	Configured bool   `json:"configured"`
	Source     string `json:"source,omitempty"`
	Path       string `json:"path,omitempty"`
	Error      string `json:"error,omitempty"`
}

type CertificateCheck struct {
	Configured    bool       `json:"configured"`
	Source        string     `json:"source,omitempty"`
	Path          string     `json:"path,omitempty"`
	Subject       string     `json:"subject,omitempty"`
	SHA256        string     `json:"sha256,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	DaysRemaining *int       `json:"days_remaining,omitempty"`
	Status        string     `json:"status"`
	Error         string     `json:"error,omitempty"`
}

type ProfileCheck struct {
	Scope                string     `json:"scope"`
	Path                 string     `json:"path"`
	ProfileID            string     `json:"profile_id,omitempty"`
	AppID                string     `json:"app_id,omitempty"`
	BundleName           string     `json:"bundle_name,omitempty"`
	ProfileType          string     `json:"profile_type,omitempty"`
	Product              string     `json:"product,omitempty"`
	ExpiresAt            *time.Time `json:"expires_at,omitempty"`
	DaysRemaining        *int       `json:"days_remaining,omitempty"`
	BundleMatchesProject *bool      `json:"bundle_matches_project,omitempty"`
	Status               string     `json:"status"`
	Error                string     `json:"error,omitempty"`
}

type KeystoreInfo struct {
	Scope string `json:"scope"`
	Name  string `json:"name"`
	Path  string `json:"path"`
}

type SigningReport struct {
	DefaultCertificate CertificateCheck `json:"default_certificate"`
	Profiles           []ProfileCheck   `json:"profiles"`
	Keystores          []KeystoreInfo   `json:"keystores"`
}

type VerifyCheck struct {
	Credential string `json:"credential"`
	Check      string `json:"check"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
}

type ChannelCheck struct {
	Channel          string     `json:"channel"`
	Configured       bool       `json:"configured"`
	Scope            string     `json:"scope,omitempty"`
	Path             string     `json:"path,omitempty"`
	BaseURL          string     `json:"base_url,omitempty"`
	Username         string     `json:"username,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	RefreshExpiresAt *time.Time `json:"refresh_expires_at,omitempty"`
	Status           string     `json:"status"`
	Error            string     `json:"error,omitempty"`
}

type Report struct {
	CLI         CLIInfo           `json:"cli"`
	Project     ProjectReport     `json:"project"`
	Credentials []CredentialCheck `json:"credentials"`
	Signing     SigningReport     `json:"signing"`
	Channels    []ChannelCheck    `json:"channels,omitempty"`
	Skill       *skill.Report     `json:"skill,omitempty"`
	Verify      []VerifyCheck     `json:"verify,omitempty"`
	Warnings    []string          `json:"warnings"`
	NextSteps   []string          `json:"next_steps"`
}

type Options struct {
	Root       string
	Store      config.Store
	SkillMgr   *skill.Manager
	Executable string
	Now        time.Time
	Creds      []CredentialCheck
}

func Run(opts Options) Report {
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	report := Report{
		CLI:         inspectCLI(opts.Executable),
		Credentials: opts.Creds,
		Signing: SigningReport{
			Profiles:  []ProfileCheck{},
			Keystores: []KeystoreInfo{},
		},
		Warnings:  []string{},
		NextSteps: []string{},
	}

	// 1. Project settings & multi-framework HarmonyOS detection.
	settings, settingsErr := opts.Store.LoadProjectSettings()
	if settingsErr != nil {
		report.Project.Error = settingsErr.Error()
		report.Warnings = append(report.Warnings, "project settings file is invalid: "+settingsErr.Error())
	} else {
		report.Project.Settings = settings
	}

	projInfo, projErr := project.Detect(opts.Root, settings.HarmonyDir)
	report.Project.Info = projInfo
	if projErr != nil {
		report.Project.Error = projErr.Error()
		report.Warnings = append(report.Warnings, "HarmonyOS project manifest error: "+projErr.Error())
	} else if !projInfo.Detected {
		report.Warnings = append(report.Warnings, "no HarmonyOS project detected in current directory (checked native, Flutter ohos/, React Native harmony/, uni-app manifest.json)")
		report.NextSteps = append(report.NextSteps, "run inside your app project root, or bind a custom subdirectory with 'harmony-ops config set harmony-dir <subdir>'")
	} else {
		report.Warnings = append(report.Warnings, projInfo.Notes...)
		if projInfo.PACManifestPath != "" {
			if pacRes, pacErr := apps.ValidatePACFile(projInfo.PACManifestPath); pacErr != nil {
				report.Project.PACStatus = "error"
				report.Warnings = append(report.Warnings, "failed to read AppScope/pac.json5: "+pacErr.Error())
			} else if !pacRes.Valid {
				report.Project.PACStatus = "invalid"
				report.Warnings = append(report.Warnings, "AppScope/pac.json5 has validation errors (run 'harmony-ops app pac-check'): "+strings.Join(pacRes.Errors, "; "))
			} else {
				report.Project.PACStatus = "valid"
				report.Warnings = append(report.Warnings, pacRes.Warnings...)
			}
		} else {
			report.Project.PACStatus = "absent"
		}
		if settings.AppID == "" {
			report.NextSteps = append(report.NextSteps, "bind a default App ID for this project with 'harmony-ops config set app-id <APP_ID>'")
		}
	}

	// 2. Credentials check.
	anyCred := false
	for _, c := range report.Credentials {
		if c.Configured && c.Error == "" {
			anyCred = true
		}
		if c.Error != "" {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s credential issue: %s", c.Kind, c.Error))
		}
	}
	if !anyCred {
		report.Warnings = append(report.Warnings, "no Huawei Connect API credentials configured in env, project, or global store")
		report.NextSteps = append(report.NextSteps, "import credentials with 'harmony-ops config import service-account <file>' or 'harmony-ops config import api-client <file>'")
	}

	// 3. Signing materials (default certificate, stored profiles, keystores).
	report.Signing.DefaultCertificate = inspectDefaultCert(opts.Store, now)
	switch report.Signing.DefaultCertificate.Status {
	case "expired":
		report.Warnings = append(report.Warnings, "default production certificate has expired")
	case "expiring_soon":
		report.Warnings = append(report.Warnings, fmt.Sprintf("default production certificate expires in %d days", *report.Signing.DefaultCertificate.DaysRemaining))
	case "invalid":
		report.Warnings = append(report.Warnings, "default production certificate could not be parsed: "+report.Signing.DefaultCertificate.Error)
	}

	projectBundles := collectProjectBundles(projInfo)
	report.Signing.Profiles = inspectProfiles(opts.Store, projectBundles, now)
	for _, p := range report.Signing.Profiles {
		switch p.Status {
		case "expired":
			report.Warnings = append(report.Warnings, fmt.Sprintf("stored Profile %s has expired", p.Path))
		case "expiring_soon":
			report.Warnings = append(report.Warnings, fmt.Sprintf("stored Profile %s expires in %d days", p.Path, *p.DaysRemaining))
		case "bundle_mismatch":
			report.Warnings = append(report.Warnings, fmt.Sprintf("stored Profile %s bundleName %q does not match detected project bundleName", p.Path, p.BundleName))
		case "invalid":
			report.Warnings = append(report.Warnings, fmt.Sprintf("stored Profile %s is invalid: %s", p.Path, p.Error))
		}
	}
	report.Signing.Keystores = inspectKeystores(opts.Store)

	// 4. Skill status.
	if opts.SkillMgr != nil {
		if sr, err := opts.SkillMgr.Status(); err == nil {
			report.Skill = &sr
			if len(sr.Targets) == 0 {
				report.NextSteps = append(report.NextSteps, "install the embedded AI Skill into your agent directories with 'harmony-ops skill install'")
			} else {
				for _, t := range sr.Targets {
					if t.Status == "outdated" {
						report.Warnings = append(report.Warnings, "installed AI Skill is outdated: "+t.Path)
						report.NextSteps = append(report.NextSteps, "run 'harmony-ops skill sync' to update installed AI Skills")
						break
					}
				}
			}
		}
	}

	report.NextSteps = dedupeStrings(report.NextSteps)
	report.Warnings = dedupeStrings(report.Warnings)
	return report
}

func inspectCLI(exe string) CLIInfo {
	method := "standalone"
	if distribution.IsHomebrewPath(exe) {
		method = "homebrew"
	} else if !distribution.ValidVersion(distribution.Version) {
		method = "dev"
	}
	info := CLIInfo{
		Version:       distribution.Version,
		Executable:    exe,
		InstallMethod: method,
	}
	// HarmonyOS PC enforces ELF code signatures in its system terminal, so
	// expose the release platform and signature state for troubleshooting.
	if platform := distribution.OS(); platform != runtime.GOOS {
		info.Platform = platform
		info.CodeSignature = "missing"
		if distribution.FileHasCodeSignature(exe) {
			info.CodeSignature = "present"
		}
	}
	return info
}

func ValidateCredentialFile(kind, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	switch kind {
	case "service-account":
		_, err = connect.FromCredentials(data)
		return err
	case "api-client":
		var f struct {
			ID     string `json:"client_id"`
			Secret string `json:"client_secret"`
		}
		if json.Unmarshal(data, &f) != nil || f.ID == "" || f.Secret == "" {
			return errors.New("missing client_id or client_secret")
		}
		return nil
	case "oauth-client":
		var f struct {
			Token string `json:"access_token"`
		}
		if json.Unmarshal(data, &f) != nil || f.Token == "" {
			return errors.New("missing access_token")
		}
		return nil
	default:
		return nil
	}
}

func inspectDefaultCert(store config.Store, now time.Time) CertificateCheck {
	loc, err := store.Resolve("certificate", "")
	if errors.Is(err, fs.ErrNotExist) {
		return CertificateCheck{Configured: false, Status: "missing"}
	}
	if err != nil {
		return CertificateCheck{Configured: false, Status: "invalid", Error: err.Error()}
	}
	data, err := os.ReadFile(loc.Path)
	if err != nil {
		return CertificateCheck{Configured: true, Source: loc.Source, Path: loc.Path, Status: "invalid", Error: err.Error()}
	}
	cert, err := signing.Leaf(data)
	if err != nil {
		return CertificateCheck{Configured: true, Source: loc.Source, Path: loc.Path, Status: "invalid", Error: err.Error()}
	}
	exp := cert.NotAfter.UTC()
	days := int(exp.Sub(now).Hours() / 24)
	status := "ok"
	if !exp.After(now) {
		status = "expired"
	} else if days <= expiryWarningDays {
		status = "expiring_soon"
	}
	return CertificateCheck{
		Configured:    true,
		Source:        loc.Source,
		Path:          loc.Path,
		Subject:       cert.Subject.CommonName,
		SHA256:        fmt.Sprintf("%x", sha256.Sum256(cert.Raw)),
		ExpiresAt:     &exp,
		DaysRemaining: &days,
		Status:        status,
	}
}

func collectProjectBundles(info project.Info) map[string]bool {
	bundles := map[string]bool{}
	if info.BundleName != "" {
		bundles[info.BundleName] = true
	}
	for _, b := range info.Products {
		if b != "" {
			bundles[b] = true
		}
	}
	return bundles
}

func inspectProfiles(store config.Store, projectBundles map[string]bool, now time.Time) []ProfileCheck {
	out := []ProfileCheck{}
	scopes := []struct {
		name string
		dir  string
	}{
		{name: string(config.Project), dir: filepath.Join(store.ProjectDir, "profiles")},
		{name: string(config.Global), dir: filepath.Join(store.GlobalDir, "profiles")},
	}
	for _, sc := range scopes {
		entries, err := os.ReadDir(sc.dir)
		if err != nil {
			continue
		}
		coveredP7B := map[string]bool{}
		for _, e := range entries {
			if e.IsDir() || strings.ToLower(filepath.Ext(e.Name())) != ".json" {
				continue
			}
			full := filepath.Join(sc.dir, e.Name())
			pc, p7bName := inspectProfileManifest(sc.name, full, projectBundles, now)
			if p7bName != "" {
				coveredP7B[p7bName] = true
			}
			out = append(out, pc)
		}
		for _, e := range entries {
			if e.IsDir() || strings.ToLower(filepath.Ext(e.Name())) != ".p7b" {
				continue
			}
			if coveredP7B[e.Name()] {
				continue
			}
			full := filepath.Join(sc.dir, e.Name())
			out = append(out, inspectRawProfile(sc.name, full, projectBundles, now))
		}
	}
	return out
}

func inspectProfileManifest(scope, path string, projectBundles map[string]bool, now time.Time) (ProfileCheck, string) {
	pc := ProfileCheck{Scope: scope, Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		pc.Status = "invalid"
		pc.Error = err.Error()
		return pc, ""
	}
	var m struct {
		ProfileID   string    `json:"profileId"`
		AppID       string    `json:"appId"`
		BundleName  string    `json:"bundleName"`
		ProfileType string    `json:"profileType"`
		Product     string    `json:"product"`
		Profile     string    `json:"profile"`
		ExpiresAt   time.Time `json:"expiresAt"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		pc.Status = "invalid"
		pc.Error = err.Error()
		return pc, ""
	}
	pc.ProfileID = m.ProfileID
	pc.AppID = m.AppID
	pc.BundleName = m.BundleName
	pc.ProfileType = m.ProfileType
	pc.Product = m.Product
	applyProfileStatus(&pc, m.ExpiresAt, projectBundles, now)
	return pc, filepath.Base(m.Profile)
}

func inspectRawProfile(scope, path string, projectBundles map[string]bool, now time.Time) ProfileCheck {
	pc := ProfileCheck{Scope: scope, Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		pc.Status = "invalid"
		pc.Error = err.Error()
		return pc
	}
	cms, err := pkcs7.Parse(data)
	if err != nil {
		pc.Status = "invalid"
		pc.Error = "invalid CMS/PKCS#7 profile"
		return pc
	}
	var doc struct {
		Type     string `json:"type"`
		Validity struct {
			End int64 `json:"not-after"`
		} `json:"validity"`
		Bundle struct {
			AppID string `json:"app-identifier"`
			Name  string `json:"bundle-name"`
		} `json:"bundle-info"`
	}
	if err := json.Unmarshal(cms.Content, &doc); err != nil {
		pc.Status = "invalid"
		pc.Error = err.Error()
		return pc
	}
	pc.AppID = doc.Bundle.AppID
	pc.BundleName = doc.Bundle.Name
	pc.ProfileType = doc.Type
	var exp time.Time
	if doc.Validity.End > 0 {
		exp = time.Unix(doc.Validity.End, 0).UTC()
	}
	applyProfileStatus(&pc, exp, projectBundles, now)
	return pc
}

func applyProfileStatus(pc *ProfileCheck, exp time.Time, projectBundles map[string]bool, now time.Time) {
	status := "ok"
	if !exp.IsZero() {
		u := exp.UTC()
		days := int(u.Sub(now).Hours() / 24)
		pc.ExpiresAt = &u
		pc.DaysRemaining = &days
		if !u.After(now) {
			status = "expired"
		} else if days <= expiryWarningDays {
			status = "expiring_soon"
		}
	}
	if len(projectBundles) > 0 && pc.BundleName != "" {
		matches := projectBundles[pc.BundleName]
		pc.BundleMatchesProject = &matches
		if !matches && status == "ok" {
			status = "bundle_mismatch"
		}
	}
	pc.Status = status
}

func inspectKeystores(store config.Store) []KeystoreInfo {
	out := []KeystoreInfo{}
	for _, sc := range []struct {
		name string
		dir  string
	}{
		{name: string(config.Project), dir: filepath.Join(store.ProjectDir, "keystores")},
		{name: string(config.Global), dir: filepath.Join(store.GlobalDir, "keystores")},
	} {
		entries, err := os.ReadDir(sc.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".p12" || ext == ".pfx" {
				out = append(out, KeystoreInfo{
					Scope: sc.name,
					Name:  e.Name(),
					Path:  filepath.Join(sc.dir, e.Name()),
				})
			}
		}
	}
	return out
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
