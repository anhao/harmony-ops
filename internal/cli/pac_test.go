// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppPacInitCheckAndDoctorCLI(t *testing.T) {
	tmp := t.TempDir()
	t.Chdir(tmp)
	t.Setenv("HOME", t.TempDir())

	if err := os.MkdirAll("AppScope", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("AppScope/app.json5", []byte(`{"app":{"bundleName":"com.example.pac","versionCode":1,"versionName":"1.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, error) {
		cmd := New()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), err
	}

	// 1. --spec outputs official catalog offline.
	specOut, err := run("app", "pac-init", "--spec")
	if err != nil || !strings.Contains(specOut, `"User preferences APIs"`) || !strings.Contains(specOut, `"App functionality"`) {
		t.Fatalf("pac-init --spec failed: %s %v", specOut, err)
	}

	// 2. doctor reports pac_status=absent before pac.json5 exists.
	docOut, err := run("doctor")
	if err != nil || !strings.Contains(docOut, `"pac_status":"absent"`) {
		t.Fatalf("expected doctor pac_status=absent, got %s %v", docOut, err)
	}

	// 3. pac-init --dry-run previews without writing.
	dryOut, err := run("app", "pac-init", "--special-api", "preferences=Access preferences data in-app", "--dry-run")
	if err != nil || !strings.Contains(dryOut, `"dryRun":true`) || !strings.Contains(dryOut, `"written":false`) {
		t.Fatalf("pac-init --dry-run failed: %s %v", dryOut, err)
	}
	if _, err := os.Stat("AppScope/pac.json5"); !os.IsNotExist(err) {
		t.Fatal("dry-run should not write AppScope/pac.json5")
	}

	// 4. pac-init writes AppScope/pac.json5 automatically for detected HarmonyOS project.
	initOut, err := run("app", "pac-init",
		"--data", "Account information=App functionality;userLinked=true",
		"--special-api", "preferences=Access preferences data in-app",
	)
	if err != nil || !strings.Contains(initOut, `"written":true`) {
		t.Fatalf("pac-init write failed: %s %v", initOut, err)
	}

	// 5. Re-running without --force refuses to overwrite.
	if _, err := run("app", "pac-init", "--special-api", "preferences=Access preferences data in-app"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected overwrite protection error, got %v", err)
	}

	// 6. pac-check validates auto-detected AppScope/pac.json5 cleanly.
	checkOut, err := run("app", "pac-check")
	if err != nil || !strings.Contains(checkOut, `"valid":true`) || !strings.Contains(checkOut, `"specialAPICount":1`) {
		t.Fatalf("pac-check failed: %s %v", checkOut, err)
	}

	// 7. doctor reports pac_status=valid and pac_manifest_path.
	docOut2, err := run("doctor")
	if err != nil || !strings.Contains(docOut2, `"pac_status":"valid"`) || !strings.Contains(docOut2, "pac.json5") {
		t.Fatalf("expected doctor pac_status=valid, got %s %v", docOut2, err)
	}

	// 8. Corrupt pac.json5 fails pac-check and triggers doctor warning.
	badFile := filepath.Join(tmp, "AppScope", "pac.json5")
	if err := os.WriteFile(badFile, []byte(`{"dataProcess":[],"specialAPIs":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := run("app", "pac-check"); err == nil || !strings.Contains(err.Error(), "cannot both be empty") {
		t.Fatalf("expected pac-check failure on empty manifest, got %v", err)
	}
	docOut3, err := run("doctor")
	if err != nil || !strings.Contains(docOut3, `"pac_status":"invalid"`) {
		t.Fatalf("expected doctor pac_status=invalid, got %s %v", docOut3, err)
	}
}

func TestAppRequiredQualificationsFilterAndHelpCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile("api.json", []byte(`{"client_id":"client","client_secret":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}

	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var raw string
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			raw = `{"access_token":"tok"}`
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/publish/v2/tag-qual-dependent"):
			raw = `{"ret":{"code":0,"msg":"Success"},"tagQuals":[` +
				`{"tagId":15000005,"dependentQuals":[{"qualCodes":"200001","qualLangInfos":[{"language":"zh_CN","description":"可选材料"}],"required":0,"sort":1}]},` +
				`{"tagId":15000099,"dependentQuals":[{"qualCodes":"300001","qualLangInfos":[{"language":"zh_CN","description":"必传资质"}],"required":1,"sort":1},{"qualCodes":"200001","qualLangInfos":[{"language":"zh_CN","description":"可选材料"}],"required":0,"sort":2}]}` +
				`]}`
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})

	run := func(args ...string) (string, error) {
		cmd := New()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), err
	}

	// 1. Filter by --tag-id.
	out, err := run("--api-client", "api.json", "app", "required-qualifications", "--tag-id", "15000099", "--required-only")
	if err != nil {
		t.Fatalf("required-qualifications filter failed: %v", err)
	}
	var parsed struct {
		Filtered     bool `json:"filtered"`
		MatchedCount int  `json:"matchedCount"`
		TagQuals     []struct {
			TagID          int64 `json:"tagId"`
			DependentQuals []struct {
				QualCodes string `json:"qualCodes"`
				Required  int    `json:"required"`
			} `json:"dependentQuals"`
		} `json:"tagQuals"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("invalid filtered JSON: %v (%s)", err, out)
	}
	if !parsed.Filtered || parsed.MatchedCount != 1 || parsed.TagQuals[0].TagID != 15000099 || len(parsed.TagQuals[0].DependentQuals) != 1 || parsed.TagQuals[0].DependentQuals[0].QualCodes != "300001" {
		t.Fatalf("unexpected filtered output: %s", out)
	}

	// 2. Unfiltered returns raw response unchanged.
	rawOut, err := run("--api-client", "api.json", "app", "required-qualifications")
	if err != nil || !strings.Contains(rawOut, "15000005") || !strings.Contains(rawOut, "15000099") {
		t.Fatalf("unexpected raw required-qualifications output: %s %v", rawOut, err)
	}

	// 3. Enriched help for app update and app file-update.
	updHelp, err := run("app", "update", "--help")
	if err != nil || !strings.Contains(updHelp, "appTariffType") || !strings.Contains(updHelp, "isAiGenerate") || !strings.Contains(updHelp, "registeredDclType") {
		t.Fatalf("app update --help missing expected enums: %s %v", updHelp, err)
	}
	fileHelp, err := run("app", "file-update", "--help")
	if err != nil || !strings.Contains(fileHelp, "elecCertificate") || !strings.Contains(fileHelp, "certificateList") {
		t.Fatalf("app file-update --help missing copyright fields: %s %v", fileHelp, err)
	}
}
