// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PrivacyOptions configures high-level creation of a Huawei hosted privacy policy
// via POST /api/publish/v2/agreement (type=1).
type PrivacyOptions struct {
	Name                string
	AppName             string
	CompanyName         string
	BriefDesc           string
	Lang                string
	CollectMode         string // "none" ("1") or "necessary" ("2")
	SelectPath          string
	BasicService        string
	ExtraService        string
	Emails              []string
	Phones              []string
	CompanyAddress      string
	CustomContact       string
	StoragePeriod       string // "-1" (shortest necessary) or custom description
	Country             string // default "中国境内"
	CrossBorder         bool
	CrossBorderReason   string
	CrossBorderReceiver string
	CrossBorderCountry  string
	Permissions         []string // "ohos.permission.CAMERA=相机权限:用于扫码"
	SDKs                []string // "name|provider|version|privacyUrl|purpose[|scene|collectType|dataDesc]"
	Abstracts           string
	ChildPrivacyURL     string
	EffectiveTime       time.Time
}

// BuiltPrivacyCreate holds the validated request payload and summary metadata.
type BuiltPrivacyCreate struct {
	AgreementName   string          `json:"agreementName"`
	AppName         string          `json:"appName"`
	CompanyName     string          `json:"companyName"`
	Lang            string          `json:"lang"`
	CollectType     string          `json:"personalCollectType"`
	StoragePeriod   string          `json:"storagePeriod"`
	Country         string          `json:"country"`
	IsCrossBorder   bool            `json:"isCrossBorder"`
	PermissionCount int             `json:"permissionCount"`
	SDKCount        int             `json:"sdkCount"`
	RequestBody     json.RawMessage `json:"requestBody"`
}

// NormalizePrivacyLang normalizes locale codes to Huawei's privacy agreement lang enum:
// zh, en, ug, bo, zh-Hant-HK, zh-Hant-TW.
func NormalizePrivacyLang(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "zh", nil
	}
	norm := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	switch {
	case norm == "zh-hant-hk" || norm == "zh-hk":
		return "zh-Hant-HK", nil
	case norm == "zh-hant-tw" || norm == "zh-tw" || norm == "zh-hant":
		return "zh-Hant-TW", nil
	case norm == "zh" || strings.HasPrefix(norm, "zh-"):
		return "zh", nil
	case norm == "en" || strings.HasPrefix(norm, "en-"):
		return "en", nil
	case norm == "bo" || strings.HasPrefix(norm, "bo-"):
		return "bo", nil
	case norm == "ug" || strings.HasPrefix(norm, "ug-"):
		return "ug", nil
	default:
		return "", fmt.Errorf("invalid --lang %q (supported: zh, en, ug, bo, zh-Hant-HK, zh-Hant-TW)", raw)
	}
}

// ParsePrivacyPermission parses "ohos.permission.CAMERA=相机权限:用于扫描二维码"
// or "ohos.permission.CAMERA:用于扫描二维码" into Huawei's DevicePermission map.
func ParsePrivacyPermission(raw string) (map[string]any, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("--permission cannot be empty")
	}
	left, reason, ok := strings.Cut(s, ":")
	if !ok {
		return nil, fmt.Errorf("invalid --permission %q (expected permissionName=permissionDesc:reason, e.g. ohos.permission.CAMERA=相机权限:用于扫码)", raw)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("missing reason in --permission %q", raw)
	}
	permName, permDesc, hasEq := strings.Cut(strings.TrimSpace(left), "=")
	permName = strings.TrimSpace(permName)
	permDesc = strings.TrimSpace(permDesc)
	if permName == "" {
		return nil, fmt.Errorf("missing permission name in --permission %q", raw)
	}
	if !hasEq || permDesc == "" {
		permDesc = permName
	}
	return map[string]any{
		"permissions": []map[string]string{
			{
				"permissionName": permName,
				"permissionDesc": permDesc,
			},
		},
		"reason": reason,
	}, nil
}

// ParsePrivacySDK parses "name|provider|version|privacyUrl|purpose[|scene|collectType|dataDesc]"
// into Huawei's SdkInfo map (including the required privacyLabels SceneItem).
func ParsePrivacySDK(raw string) (map[string]any, error) {
	parts := strings.Split(raw, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 5 {
		return nil, fmt.Errorf("invalid --sdk %q (expected 'name|provider|version|privacyUrl|purpose[|scene|collectType|dataDesc]')", raw)
	}
	name, provider, version, privacyURL, purpose := parts[0], parts[1], parts[2], parts[3], parts[4]
	if name == "" || provider == "" || version == "" || privacyURL == "" || purpose == "" {
		return nil, fmt.Errorf("invalid --sdk %q: name, provider, version, privacyUrl, and purpose are all required", raw)
	}
	scene := "使用相关功能时"
	if len(parts) >= 6 && parts[5] != "" {
		scene = parts[5]
	}
	collectType := "SDK本机采集"
	if len(parts) >= 7 && parts[6] != "" {
		collectType = parts[6]
	}
	dataDesc := "功能必需的设备或账号信息"
	if len(parts) >= 8 && parts[7] != "" {
		dataDesc = parts[7]
	}
	return map[string]any{
		"name":           name,
		"providerName":   provider,
		"version":        version,
		"privacyDeclare": privacyURL,
		"scene":          scene,
		"collectType":    collectType,
		"purpose":        purpose,
		"privacyLabels": []map[string]any{
			{
				"dataItems": []map[string]any{
					{
						"itemId":        "D001007",
						"itemDesc":      dataDesc,
						"sensitiveData": 0,
					},
				},
				"sceneId":       "1001",
				"sceneReason":   purpose,
				"collectModeId": "1201",
				"collectMode":   collectType,
				"legalBasisId":  "1101",
				"legalBasis":    "在获取您的同意后",
				"remark":        "",
			},
		},
	}, nil
}

// BuildPrivacyCreateRequest validates options and builds a live-verified Huawei hosted
// privacy policy creation payload for POST /api/publish/v2/agreement (type=1).
func BuildPrivacyCreateRequest(opts PrivacyOptions) (BuiltPrivacyCreate, error) {
	appName := strings.TrimSpace(opts.AppName)
	agrName := strings.TrimSpace(opts.Name)
	if appName == "" {
		appName = agrName
	}
	if agrName == "" {
		agrName = appName
	}
	if appName == "" {
		return BuiltPrivacyCreate{}, errors.New("provide --app-name or --name")
	}
	company := strings.TrimSpace(opts.CompanyName)
	if company == "" {
		return BuiltPrivacyCreate{}, errors.New("--company is required (Huawei privacy-submit rejects empty companyName)")
	}
	brief := strings.TrimSpace(opts.BriefDesc)
	if brief == "" {
		return BuiltPrivacyCreate{}, errors.New("--brief is required (short product description)")
	}

	lang, err := NormalizePrivacyLang(opts.Lang)
	if err != nil {
		return BuiltPrivacyCreate{}, err
	}

	var collectType string
	switch strings.ToLower(strings.TrimSpace(opts.CollectMode)) {
	case "", "none", "1":
		collectType = "1"
	case "necessary", "2":
		collectType = "2"
	default:
		return BuiltPrivacyCreate{}, fmt.Errorf("invalid --collect-mode %q (use none or necessary)", opts.CollectMode)
	}

	selectPath := strings.TrimSpace(opts.SelectPath)
	if selectPath == "" {
		selectPath = "设置 > 隐私设置"
	}
	basicService := strings.TrimSpace(opts.BasicService)
	if basicService == "" {
		basicService = "基础功能服务"
	}
	extraService := strings.TrimSpace(opts.ExtraService)
	if extraService == "" {
		extraService = "扩展功能服务"
	}

	emails := cleanStringSlice(opts.Emails)
	phones := cleanStringSlice(opts.Phones)
	address := strings.TrimSpace(opts.CompanyAddress)
	customContact := strings.TrimSpace(opts.CustomContact)
	if len(emails) == 0 && len(phones) == 0 && address == "" {
		return BuiltPrivacyCreate{}, errors.New("provide at least one business contact via --email, --phone, or --address")
	}
	contactInfo := map[string]any{
		"customContactInfo": customContact,
	}
	if len(emails) > 0 {
		contactInfo["email"] = emails
	}
	if len(phones) > 0 {
		contactInfo["phoneNum"] = phones
	}
	if address != "" {
		contactInfo["companyAddress"] = address
	}

	storagePeriod := strings.TrimSpace(opts.StoragePeriod)
	if storagePeriod == "" {
		storagePeriod = "-1"
	}
	country := strings.TrimSpace(opts.Country)
	if country == "" {
		country = "中国境内"
	}
	storageInfo := map[string]any{
		"storagePeriod": storagePeriod,
		"country":       country,
		"isCrossBorder": opts.CrossBorder,
	}
	if opts.CrossBorder {
		cbCountry := strings.TrimSpace(opts.CrossBorderCountry)
		cbReceiver := strings.TrimSpace(opts.CrossBorderReceiver)
		cbReason := strings.TrimSpace(opts.CrossBorderReason)
		if cbCountry == "" || cbReceiver == "" || cbReason == "" {
			return BuiltPrivacyCreate{}, errors.New("--cross-border requires --cross-border-country, --cross-border-receiver, and --cross-border-reason")
		}
		storageInfo["crossBorderCountry"] = cbCountry
		storageInfo["crossBorderReceiveName"] = cbReceiver
		storageInfo["crossBorderReason"] = cbReason
		storageInfo["crossBorderDeclarations"] = []map[string]any{
			{
				"dataItems": []map[string]any{
					{"itemId": "D001007", "itemDesc": "服务所需信息", "sensitiveData": 0},
				},
				"sceneId":       "1001",
				"sceneReason":   cbReason,
				"collectModeId": "1201",
				"collectMode":   "网络传输",
				"legalBasisId":  "1101",
				"legalBasis":    "在获取您的同意后",
				"remark":        "",
			},
		}
	}

	devicePermissions := make([]map[string]any, 0, len(opts.Permissions))
	for _, rawPerm := range opts.Permissions {
		perm, permErr := ParsePrivacyPermission(rawPerm)
		if permErr != nil {
			return BuiltPrivacyCreate{}, permErr
		}
		devicePermissions = append(devicePermissions, perm)
	}

	sdkInfos := make([]map[string]any, 0, len(opts.SDKs))
	for _, rawSDK := range opts.SDKs {
		sdk, sdkErr := ParsePrivacySDK(rawSDK)
		if sdkErr != nil {
			return BuiltPrivacyCreate{}, sdkErr
		}
		sdkInfos = append(sdkInfos, sdk)
	}

	effectiveTime := opts.EffectiveTime
	if effectiveTime.IsZero() {
		effectiveTime = time.Now().UTC()
	}

	agreementInfo := map[string]any{
		"lang": lang,
		"baseInfo": map[string]any{
			"name":          agrName,
			"appName":       appName,
			"companyName":   company,
			"briefDesc":     brief,
			"effectiveTime": effectiveTime.UTC().UnixMilli(),
		},
		"personalInfo": map[string]any{
			"fullServiceMode": map[string]any{
				"selectPath":          selectPath,
				"personalCollectType": collectType,
				"basicServiceType":    basicService,
				"extraServiceType":    extraService,
			},
		},
		"thirdSdkInfo": map[string]any{
			"sdkInfos": sdkInfos,
		},
		"thirdSharedInfos": []any{},
		"extInfo": map[string]any{
			"contactInfo":        contactInfo,
			"storageInfo":        storageInfo,
			"childPrivacyUrl":    strings.TrimSpace(opts.ChildPrivacyURL),
			"versionChangeDescs": []any{},
			"abstracts":          strings.TrimSpace(opts.Abstracts),
			"managePersonalInfo": map[string]any{
				"infoAccess":  map[string]any{},
				"infoModify":  map[string]any{},
				"infoDelete":  map[string]any{},
				"infoCancel":  map[string]any{},
				"serviceStop": map[string]any{},
			},
			"customInfo": map[string]any{
				"customInfos": []any{},
			},
			"extFieldCustomInfo": map[string]any{
				"childPrivacyTitle":          "",
				"childPrivacyCustomInfoDesc": "",
			},
		},
	}
	if len(devicePermissions) > 0 {
		agreementInfo["devicePermissions"] = devicePermissions
	}

	req := map[string]any{
		"type":           1,
		"defaultLang":    lang,
		"agreementInfos": []map[string]any{agreementInfo},
	}
	body, err := json.Marshal(req)
	if err != nil {
		return BuiltPrivacyCreate{}, err
	}

	return BuiltPrivacyCreate{
		AgreementName:   agrName,
		AppName:         appName,
		CompanyName:     company,
		Lang:            lang,
		CollectType:     collectType,
		StoragePeriod:   storagePeriod,
		Country:         country,
		IsCrossBorder:   opts.CrossBorder,
		PermissionCount: len(devicePermissions),
		SDKCount:        len(sdkInfos),
		RequestBody:     body,
	}, nil
}

func cleanStringSlice(in []string) []string {
	var out []string
	for _, item := range in {
		for _, part := range strings.Split(item, ",") {
			if v := strings.TrimSpace(part); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}
