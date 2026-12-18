// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type aclFixture string

func (f aclFixture) Request(_ context.Context, _ string, _ string, _ url.Values, h http.Header, _ io.Reader, _ string) ([]byte, error) {
	if h.Get("appId") != "a" {
		panic("unexpected app")
	}
	return []byte(f), nil
}
func TestProfileRequiresApprovedACL(t *testing.T) {
	body := []byte(`{"appId":"a","certId":"c","provisionName":"release","provisionType":2,"aclPermissionList":["permission"]}`)
	for _, c := range []struct {
		response string
		success  bool
	}{{`{"aclPermissionList":[{"name":"permission","status":1}]}`, true}, {`{"aclPermissionList":[{"name":"permission","status":0}]}`, false}, {`{"aclPermissionList":[]}`, false}, {`{"ret":{"code":10}}`, false}} {
		err := CheckProfileRequest(t.Context(), aclFixture(c.response), body)
		if (err == nil) != c.success {
			t.Fatal(c, err)
		}
	}
}

func TestDeveloperIDProfileAndKindParsing(t *testing.T) {
	if err := CheckProfileRequest(t.Context(), aclFixture(""), []byte(`{"appId":"a","certId":"c","provisionName":"devid","provisionType":9}`)); err != nil {
		t.Fatalf("expected provisionType 9 to be accepted, got %v", err)
	}
	if err := CheckProfileRequest(t.Context(), aclFixture(""), []byte(`{"appId":"a","certId":"c","provisionName":"bad","provisionType":5}`)); err == nil {
		t.Fatal("expected unsupported provisionType 5 to fail")
	}
	if ct, err := ParseCertKind("developer-id"); err != nil || ct != CertTypeDeveloperID {
		t.Fatalf("ParseCertKind(developer-id) = %d, %v", ct, err)
	}
	if ct, err := ParseCertKind("release"); err != nil || ct != CertTypeRelease {
		t.Fatalf("ParseCertKind(release) = %d, %v", ct, err)
	}
	if _, err := ParseCertKind("unknown"); err == nil {
		t.Fatal("expected ParseCertKind(unknown) to fail")
	}
	if pt, err := ParseProvisionKind("developer-id"); err != nil || pt != ProvisionTypeDeveloperID {
		t.Fatalf("ParseProvisionKind(developer-id) = %d, %v", pt, err)
	}
	if _, err := ParseProvisionKind("unknown"); err == nil {
		t.Fatal("expected ParseProvisionKind(unknown) to fail")
	}
	certErr := FormatDeveloperIDError(errors.New("Connect API ret.code=204144856: no permission."), "certificate")
	if !strings.Contains(certErr.Error(), DeveloperIDWhitelistEmail) || !strings.Contains(certErr.Error(), DeveloperIDWhitelistDoc) {
		t.Fatalf("expected whitelist guidance in certificate error, got: %v", certErr)
	}
	profileErr := FormatDeveloperIDError(errors.New("Connect API ret.code=204144803: the user is not an internal developer of the enterprise."), "profile")
	if !strings.Contains(profileErr.Error(), DeveloperIDWhitelistEmail) || !strings.Contains(profileErr.Error(), "APP ID") {
		t.Fatalf("expected per-APP-ID whitelist guidance in profile error, got: %v", profileErr)
	}
}
