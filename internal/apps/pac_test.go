// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"strings"
	"testing"
)

func TestPACSpecCatalogIntegrity(t *testing.T) {
	spec := PACSpecCatalog()
	if len(spec.DataTypes) != 12 {
		t.Fatalf("expected 12 official dataTypes, got %d", len(spec.DataTypes))
	}
	if len(spec.DataLabels) != 90 {
		t.Fatalf("expected 90 official dataLabels, got %d", len(spec.DataLabels))
	}
	if len(spec.Purposes) != 7 {
		t.Fatalf("expected 7 official purposes, got %d", len(spec.Purposes))
	}
	if len(spec.SpecialAPIs) != 5 {
		t.Fatalf("expected 5 official specialAPIs, got %d", len(spec.SpecialAPIs))
	}
	for _, dl := range spec.DataLabels {
		if !pacDataTypeExact[dl.DataType] {
			t.Fatalf("dataLabel %q references unknown dataType %q", dl.Label, dl.DataType)
		}
	}
}

func TestValidatePACBytes(t *testing.T) {
	// Valid JSON5 with comments and trailing commas.
	validJSON5 := `{
  // official example
  "dataProcess": [
    {
      "dataType": "Identifiers",
      "dataLabels": [
        {
          "label": "MAC",
          "purposes": ["App functionality"],
          "userLinked": true,
          "tracking": false,
        },
      ],
    },
  ],
  "specialAPIs": [
    {
      "apiType": "User preferences APIs",
      "reasons": ["Access preferences data in-app"],
    },
  ],
}`
	res := ValidatePACBytes([]byte(validJSON5))
	if !res.Valid || res.DataProcessCount != 1 || res.DataLabelCount != 1 || res.SpecialAPICount != 1 || len(res.Errors) != 0 {
		t.Fatalf("expected valid pac.json5, got %+v", res)
	}

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"both empty", `{}`, "cannot both be empty"},
		{"unknown top key", `{"dataProcess":[],"extra":1}`, "unknown top-level field"},
		{"wrong label dataType", `{"dataProcess":[{"dataType":"Identifiers","dataLabels":[{"label":"GPS location","purposes":["App functionality"]}]}]}`, `belongs to dataType "Location information"`},
		{"wrong casing", `{"dataProcess":[{"dataType":"identifiers","dataLabels":[{"label":"mac","purposes":["app functionality"]}]}]}`, "wrong casing"},
		{"unknown purpose", `{"dataProcess":[{"dataType":"Identifiers","dataLabels":[{"label":"MAC","purposes":["Unknown"]}]}]}`, "not an official purpose"},
		{"mismatched specialAPI reason", `{"specialAPIs":[{"apiType":"User preferences APIs","reasons":["Display to user on-device"]}]}`, "not valid for"},
		{"unknown specialAPI", `{"specialAPIs":[{"apiType":"Unknown APIs","reasons":["foo"]}]}`, "5 official specialAPIs"},
	}
	for _, tc := range cases {
		r := ValidatePACBytes([]byte(tc.raw))
		if r.Valid || !strings.Contains(strings.Join(r.Errors, "; "), tc.want) {
			t.Fatalf("%s: expected error containing %q, got %+v", tc.name, tc.want, r)
		}
	}
}

func TestBuildPACManifest(t *testing.T) {
	manifest, raw, err := BuildPACManifest(PACInitOptions{
		DataSpecs: []string{
			"account information=app functionality;userLinked=true;tracking=false",
			"电子邮件地址=App functionality,Analytics",
			"GPS location=App functionality",
		},
		SpecialAPISpecs: []string{
			"preferences=Access preferences data in-app",
			"file-timestamp=Display to user on-device,Access file metadata in-app",
		},
	})
	if err != nil {
		t.Fatalf("BuildPACManifest failed: %v", err)
	}
	if len(manifest.DataProcess) != 2 {
		t.Fatalf("expected 2 grouped dataProcess blocks (Basic information + Location information), got %+v", manifest.DataProcess)
	}
	if manifest.DataProcess[0].DataType != "Basic information" || len(manifest.DataProcess[0].DataLabels) != 2 {
		t.Fatalf("expected Basic information with 2 labels, got %+v", manifest.DataProcess[0])
	}
	if manifest.DataProcess[0].DataLabels[0].UserLinked == nil || !*manifest.DataProcess[0].DataLabels[0].UserLinked {
		t.Fatalf("expected userLinked=true, got %+v", manifest.DataProcess[0].DataLabels[0])
	}
	if manifest.DataProcess[0].DataLabels[1].Label != "Email address" {
		t.Fatalf("expected Chinese label 电子邮件地址 resolved to Email address, got %+v", manifest.DataProcess[0].DataLabels[1])
	}
	if len(manifest.SpecialAPIs) != 2 || manifest.SpecialAPIs[0].APIType != "User preferences APIs" {
		t.Fatalf("unexpected specialAPIs: %+v", manifest.SpecialAPIs)
	}
	check := ValidatePACBytes(raw)
	if !check.Valid {
		t.Fatalf("expected generated manifest to validate cleanly, got %+v", check)
	}

	if _, _, err := BuildPACManifest(PACInitOptions{}); err == nil {
		t.Fatal("expected error when both data and specialAPIs are empty")
	}
	if _, _, err := BuildPACManifest(PACInitOptions{SpecialAPISpecs: []string{"preferences"}}); err == nil || !strings.Contains(err.Error(), "Access preferences data in-app") {
		t.Fatalf("expected error listing allowed reasons, got %v", err)
	}
}
