// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package precheck

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	signingCanary         = "precheck-redaction-canary"
	syntheticProfile      = `{app:{signingConfigs:[{name:'release',material:{storePassword:'` + signingCanary + `'}}]}}`
	profileWithReferences = `{app:{signingConfigs:[{name:'release',material:{
        privateKey:'keys/release.key',profile:'release.p7b',certpath:'release.cer',keyAlias:'release',signAlg:'SHA256withECDSA',
        storeFile:'release.p12',storePassword:'${env.STORE_PASSWORD}',keyPassword:'process.env.KEY_PASSWORD'
    }}]}}`
)

func securityFixtureGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	// Keep fixture commits isolated from user hooks, identities and signing.
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if err := cmd.Run(); err != nil {
		t.Fatalf("git fixture setup failed: %v", err)
	}
}

func assertSecurityResult(t *testing.T, root, rule, want string, evidence ...string) {
	t.Helper()
	report := Run(Options{Root: root})
	serialized, err := json.Marshal(report)
	if err != nil || strings.Contains(string(serialized), signingCanary) {
		t.Fatal("unsafe or invalid report")
	}
	for _, c := range report.Checks {
		if c.ID == rule {
			if c.Status != want || !slices.Equal(c.Evidence, evidence) {
				t.Fatalf("%s: expected %s with sources %v, got %s with %d sources", rule, want, evidence, c.Status, len(c.Evidence))
			}
			return
		}
	}
	t.Fatalf("missing check %s", rule)
}

func TestSigningGitSnapshots(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, "nested app")
	writeTestFile(t, root, "pubspec.yaml", "name: test")
	writeMinimalProjectAt(t, filepath.Join(root, "ohos"))
	const profile = "ohos/build-profile.json5"
	const rule = "security.signing_material"
	securityFixtureGit(t, repo, "init", "-q")
	writeTestFile(t, root, profile, syntheticProfile)
	assertSecurityResult(t, root, rule, StatusWarn) // Untracked.
	writeTestFile(t, root, profile, `{app:{signingConfigs:[{name:'release'}]}}`)
	securityFixtureGit(t, root, "add", "--", profile)
	assertSecurityResult(t, root, rule, StatusPass)
	securityFixtureGit(t, root, "commit", "-qm", "named configuration")
	writeTestFile(t, root, profile, profileWithReferences)
	securityFixtureGit(t, root, "add", "--", profile)
	assertSecurityResult(t, root, rule, StatusPass)
	writeTestFile(t, root, profile, "\xef\xbb\xbf"+syntheticProfile)
	assertSecurityResult(t, root, rule, StatusWarn) // Only unstaged additions.
	securityFixtureGit(t, root, "add", "--", profile)
	writeTestFile(t, root, profile, profileWithReferences)
	assertSecurityResult(t, root, rule, StatusFail, "index") // Staged content was overwritten locally.
	if err := os.Remove(filepath.Join(root, profile)); err != nil {
		t.Fatal(err)
	}
	assertSecurityResult(t, root, rule, StatusFail, "index")
	securityFixtureGit(t, root, "commit", "-qm", "synthetic fixture")
	assertSecurityResult(t, root, rule, StatusFail, "index", "HEAD")
	securityFixtureGit(t, root, "add", "-u", "--", profile)
	assertSecurityResult(t, root, rule, StatusFail, "HEAD") // Staged deletion.
	writeTestFile(t, root, profile, profileWithReferences)
	securityFixtureGit(t, root, "add", "--", profile)
	assertSecurityResult(t, root, rule, StatusFail, "HEAD") // Staged replacement.
}

func TestSigningGitUnavailable(t *testing.T) {
	root := writeMinimalProject(t)
	initGitAndTrack(t, root, "build-profile.json5")
	t.Setenv("PATH", t.TempDir())
	assertSecurityResult(t, root, "security.signing_material", StatusWarn)
}

func TestSigningGitUnparseableIndex(t *testing.T) {
	root := writeMinimalProject(t)
	writeTestFile(t, root, "build-profile.json5", syntheticProfile+"(")
	assertSecurityResult(t, root, "project.detected", StatusFail)
	initGitAndTrack(t, root, "build-profile.json5")
	writeTestFile(t, root, "build-profile.json5", profileWithReferences)
	assertSecurityResult(t, root, "security.signing_material", StatusWarn)
}

func TestSigningPrivateStateGitSnapshots(t *testing.T) {
	root := writeMinimalProject(t)
	const path = ".harmony-ops/service-account.json"
	const rule = "security.harmony_ops_ignore"
	securityFixtureGit(t, root, "init", "-q")
	writeTestFile(t, root, path, `{private_key:'`+signingCanary+`'}`)
	assertSecurityResult(t, root, rule, StatusPass) // Effective ignore rule.
	securityFixtureGit(t, root, "add", "-f", "--", path)
	writeTestFile(t, root, path, `{private_key:'<PLACEHOLDER>'}`)
	assertSecurityResult(t, root, rule, StatusFail, "index")
	securityFixtureGit(t, root, "commit", "-qm", "synthetic fixture")
	if err := os.RemoveAll(filepath.Join(root, ".harmony-ops")); err != nil {
		t.Fatal(err)
	}
	securityFixtureGit(t, root, "add", "-u", "--", path)
	assertSecurityResult(t, root, rule, StatusFail, "HEAD")
}

func TestSigningCredentialFields(t *testing.T) {
	placeholders := []string{
		"", "   ", "$KEY_PASSWORD", "${env.STORE_PASSWORD}", "${KEY_PASSWORD}", "${{ secrets.KEY_PASSWORD }}",
		"$ENV{STORE_PASSWORD}", "$(STORE_PASSWORD)", "%STORE_PASSWORD%", "process.env.KEY_PASSWORD", "env:KEY_PASSWORD", "REPLACE_WITH_PASSWORD",
		"process.env['KEY_PASSWORD']", "System.getenv('STORE_PASSWORD')", "env.KEY_PASSWORD", "YOUR_PASSWORD", "*****", "__PASSWORD__", "<replace-me>",
	}
	for i, placeholder := range placeholders {
		value, err := json.Marshal(placeholder)
		if err != nil {
			t.Fatal(err)
		}
		data := []byte(`{app:{signingConfigs:[{material:{keyPassword:` + string(value) + `}}]}}`)
		if inspectCredentials(data, false) != credentialAbsent {
			t.Errorf("mistook placeholder #%d for a literal credential", i)
		}
	}
	for i, sample := range []string{
		`{app:{signingConfigs:[{keyPassword:'` + signingCanary + `'}]}}`,
		`{app:{signingConfigs:[{material:{storePassword:'` + signingCanary + `$ENV'}}]}}`,
		`{client_secret:'` + signingCanary + `'}`,
		`{access_token:'` + signingCanary + `'}`,
		`{app:{signingConfigs:[{keyPassword:'${ENV:-` + signingCanary + `}'}]}}`,
	} {
		if inspectCredentials([]byte(sample), false) != credentialFound {
			t.Errorf("missed synthetic credential #%d", i)
		}
	}
}
