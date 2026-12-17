// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNormalizePrivacyLang(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "zh"},
		{"zh", "zh"},
		{"zh-CN", "zh"},
		{"zh_CN", "zh"},
		{"zh-HK", "zh-Hant-HK"},
		{"zh-Hant-HK", "zh-Hant-HK"},
		{"zh-TW", "zh-Hant-TW"},
		{"zh-Hant", "zh-Hant-TW"},
		{"en", "en"},
		{"en-US", "en"},
		{"bo", "bo"},
		{"ug", "ug"},
	}
	for _, tc := range cases {
		got, err := NormalizePrivacyLang(tc.in)
		if err != nil {
			t.Fatalf("NormalizePrivacyLang(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizePrivacyLang(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := NormalizePrivacyLang("fr-FR"); err == nil {
		t.Fatal("expected error for unsupported lang fr-FR")
	}
}

func TestBuildPrivacyCreateRequestDefaultsAndValidation(t *testing.T) {
	fixedTime := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	built, err := BuildPrivacyCreateRequest(PrivacyOptions{
		AppName:       "演示应用",
		CompanyName:   "示例科技有限公司",
		BriefDesc:     "提供高效工具服务",
		Emails:        []string{"support@example.com,privacy@example.com"},
		EffectiveTime: fixedTime,
	})
	if err != nil {
		t.Fatalf("BuildPrivacyCreateRequest failed: %v", err)
	}
	if built.AgreementName != "演示应用" || built.AppName != "演示应用" {
		t.Fatalf("unexpected names: %+v", built)
	}
	if built.Lang != "zh" || built.CollectType != "1" || built.StoragePeriod != "-1" || built.Country != "中国境内" || built.IsCrossBorder {
		t.Fatalf("unexpected defaults: %+v", built)
	}

	var payload map[string]any
	if err := json.Unmarshal(built.RequestBody, &payload); err != nil {
		t.Fatalf("invalid JSON payload: %v", err)
	}
	if payload["type"] != float64(1) || payload["defaultLang"] != "zh" {
		t.Fatalf("unexpected top-level payload: %v", payload)
	}
	infos, ok := payload["agreementInfos"].([]any)
	if !ok || len(infos) != 1 {
		t.Fatalf("expected 1 agreementInfo, got %v", payload["agreementInfos"])
	}
	info := infos[0].(map[string]any)
	base := info["baseInfo"].(map[string]any)
	if base["companyName"] != "示例科技有限公司" || base["effectiveTime"] != float64(fixedTime.UnixMilli()) {
		t.Fatalf("unexpected baseInfo: %v", base)
	}
	if _, hasDevicePerms := info["devicePermissions"]; hasDevicePerms {
		t.Fatalf("expected devicePermissions omitted when empty, got %v", info["devicePermissions"])
	}
	ext := info["extInfo"].(map[string]any)
	storage := ext["storageInfo"].(map[string]any)
	if storage["storagePeriod"] != "-1" || storage["country"] != "中国境内" || storage["isCrossBorder"] != false {
		t.Fatalf("unexpected storageInfo: %v", storage)
	}
	contact := ext["contactInfo"].(map[string]any)
	emails := contact["email"].([]any)
	if len(emails) != 2 || emails[0] != "support@example.com" || emails[1] != "privacy@example.com" {
		t.Fatalf("unexpected contact emails: %v", emails)
	}

	// Validation error cases.
	badCases := []struct {
		name string
		opts PrivacyOptions
		want string
	}{
		{"missing name", PrivacyOptions{CompanyName: "A", BriefDesc: "B", Emails: []string{"a@b.com"}}, "--app-name"},
		{"missing company", PrivacyOptions{AppName: "App", BriefDesc: "B", Emails: []string{"a@b.com"}}, "--company"},
		{"missing brief", PrivacyOptions{AppName: "App", CompanyName: "A", Emails: []string{"a@b.com"}}, "--brief"},
		{"missing contact", PrivacyOptions{AppName: "App", CompanyName: "A", BriefDesc: "B", CustomContact: "only custom"}, "--email"},
		{"invalid collect mode", PrivacyOptions{AppName: "App", CompanyName: "A", BriefDesc: "B", Emails: []string{"a@b.com"}, CollectMode: "all"}, "--collect-mode"},
		{"cross border missing details", PrivacyOptions{AppName: "App", CompanyName: "A", BriefDesc: "B", Emails: []string{"a@b.com"}, CrossBorder: true}, "--cross-border-country"},
	}
	for _, bc := range badCases {
		if _, err := BuildPrivacyCreateRequest(bc.opts); err == nil || !strings.Contains(err.Error(), bc.want) {
			t.Fatalf("%s: got err=%v, want substring %q", bc.name, err, bc.want)
		}
	}
}

func TestBuildPrivacyCreateRequestFullFeatures(t *testing.T) {
	built, err := BuildPrivacyCreateRequest(PrivacyOptions{
		Name:                "自定义协议名",
		AppName:             "演示应用",
		CompanyName:         "示例科技有限公司",
		BriefDesc:           "工具服务",
		Lang:                "en-US",
		CollectMode:         "necessary",
		Phones:              []string{"400-800-1234"},
		CompanyAddress:      "深圳市南山区示例大厦",
		CustomContact:       "通过客服工单联系我们",
		StoragePeriod:       "账号注销后15日内删除",
		Country:             "中国境内",
		CrossBorder:         true,
		CrossBorderCountry:  "新加坡",
		CrossBorderReceiver: "Example SG Pte. Ltd.",
		CrossBorderReason:   "海外云同步服务",
		Permissions: []string{
			"ohos.permission.CAMERA=相机权限:用于扫描二维码",
			"ohos.permission.INTERNET:用于联网同步",
		},
		SDKs: []string{
			"演示SDK|示例服务商|1.2.3|https://example.com/sdk|扫码识别|使用扫码时|SDK采集|设备标识",
		},
		Abstracts:       "隐私政策摘要",
		ChildPrivacyURL: "https://example.com/child-privacy",
	})
	if err != nil {
		t.Fatalf("BuildPrivacyCreateRequest full failed: %v", err)
	}
	if built.Lang != "en" || built.CollectType != "2" || built.PermissionCount != 2 || built.SDKCount != 1 || !built.IsCrossBorder {
		t.Fatalf("unexpected built summary: %+v", built)
	}

	var payload map[string]any
	if err := json.Unmarshal(built.RequestBody, &payload); err != nil {
		t.Fatal(err)
	}
	info := payload["agreementInfos"].([]any)[0].(map[string]any)
	perms := info["devicePermissions"].([]any)
	if len(perms) != 2 {
		t.Fatalf("expected 2 permissions, got %d", len(perms))
	}
	p1 := perms[1].(map[string]any)["permissions"].([]any)[0].(map[string]any)
	if p1["permissionName"] != "ohos.permission.INTERNET" || p1["permissionDesc"] != "ohos.permission.INTERNET" {
		t.Fatalf("expected fallback permissionDesc, got %v", p1)
	}

	sdks := info["thirdSdkInfo"].(map[string]any)["sdkInfos"].([]any)
	if len(sdks) != 1 {
		t.Fatalf("expected 1 sdk, got %d", len(sdks))
	}
	sdk := sdks[0].(map[string]any)
	labels, ok := sdk["privacyLabels"].([]any)
	if !ok || len(labels) != 1 {
		t.Fatalf("expected privacyLabels on SDK (required by Huawei privacy-submit), got %v", sdk["privacyLabels"])
	}
	ext := info["extInfo"].(map[string]any)
	storage := ext["storageInfo"].(map[string]any)
	if storage["isCrossBorder"] != true || storage["crossBorderReceiveName"] != "Example SG Pte. Ltd." {
		t.Fatalf("unexpected cross-border storageInfo: %v", storage)
	}
	decls, ok := storage["crossBorderDeclarations"].([]any)
	if !ok || len(decls) != 1 {
		t.Fatalf("expected crossBorderDeclarations, got %v", storage["crossBorderDeclarations"])
	}
}

func TestParsePrivacyPermissionAndSDKErrors(t *testing.T) {
	if _, err := ParsePrivacyPermission("ohos.permission.CAMERA"); err == nil {
		t.Fatal("expected error when colon/reason is missing")
	}
	if _, err := ParsePrivacyPermission("ohos.permission.CAMERA:"); err == nil {
		t.Fatal("expected error when reason is empty")
	}
	if _, err := ParsePrivacySDK("only|three|parts"); err == nil {
		t.Fatal("expected error when SDK has fewer than 5 fields")
	}
	if _, err := ParsePrivacySDK("name||1.0|https://example.com|purpose"); err == nil {
		t.Fatal("expected error when SDK provider is empty")
	}
}
