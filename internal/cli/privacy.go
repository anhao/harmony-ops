// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"harmony-ops/internal/apps"
	"harmony-ops/internal/operations"
)

var privacyNow = func() time.Time { return time.Now().UTC() }

type privacyCreateResult struct {
	AppID       string   `json:"appId"`
	AgreementID string   `json:"agreementId"`
	Status      string   `json:"status"`
	StatusCode  int      `json:"statusCode,omitempty"`
	Submitted   bool     `json:"submitted"`
	Bound       bool     `json:"bound"`
	URLs        []string `json:"urls,omitempty"`
}

func appPrivacyCreateCommand() *cobra.Command {
	var appID, name, appName, company, brief, lang string
	var collectMode, selectPath, basicService, extraService string
	var emails, phones, permissions, sdks []string
	var address, customContact string
	var storagePeriod, country string
	var crossBorder bool
	var crossBorderCountry, crossBorderReceiver, crossBorderReason string
	var abstracts, childPrivacyURL string
	var draft, bind, dryRun bool
	var publishCountry string
	var encrypted int
	var input, output string

	longHelp := "Create, submit (generate hosted URL), and optionally bind a Huawei AGC hosted privacy policy without a browser.\n" +
		"Workflow:\n" +
		"  1. POST /api/publish/v2/agreement (type=1)        Create hosted privacy policy draft\n" +
		"  2. PUT  /api/publish/v2/agreement/submit          Submit & generate hosted URL (skipped with --draft)\n" +
		"  3. POST /api/publish/v2/agreement/list            Read back hosted URLs and status\n" +
		"  4. PUT  /api/publish/v3/app-info                  Bind privacyAgreementId to the app (when --bind is set)\n\n" +
		"Defaults (verified live on Huawei AGC):\n" +
		"  --lang zh | --collect-mode none (1: 不收集个人信息) | --storage-period -1 (最短必要期限) | --country 中国境内 | --cross-border=false\n" +
		"  Required inputs (unless --body is provided): --app-name (or --name), --company, --brief, and at least one of --email/--phone/--address.\n\n" +
		"Examples:\n" +
		"  harmony-ops app privacy-create --app-name \"我的应用\" --company \"示例科技有限公司\" --brief \"提供日常效率工具服务\" --email support@example.com --bind\n" +
		"  harmony-ops app privacy-create --app-name \"我的应用\" --company \"示例科技\" --brief \"效率工具\" --email support@example.com \\\n" +
		"    --collect-mode necessary \\\n" +
		"    --permission \"ohos.permission.CAMERA=相机权限:用于扫描二维码\" \\\n" +
		"    --sdk \"演示SDK|示例服务商|1.0.0|https://example.com/sdk-privacy|提供扫码能力\" --dry-run\n" +
		"  harmony-ops app privacy-create --body @privacy.json --bind"

	cmd := &cobra.Command{
		Use:   "privacy-create",
		Short: "Create, submit, and optionally bind a Huawei hosted privacy policy without a browser",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if draft && bind {
				return errors.New("cannot combine --draft with --bind (submit the agreement before binding it to the app)")
			}
			if encrypted != 0 && encrypted != 1 {
				return errors.New("invalid --encrypted (use 0 or 1)")
			}
			publishCountry = strings.TrimSpace(publishCountry)
			if publishCountry == "" {
				publishCountry = "CN"
			}

			shortcutFlags := []string{
				"name", "app-name", "company", "brief", "lang",
				"collect-mode", "select-path", "basic-service", "extra-service",
				"email", "phone", "address", "custom-contact",
				"storage-period", "country",
				"cross-border", "cross-border-country", "cross-border-receiver", "cross-border-reason",
				"permission", "sdk", "abstract", "child-privacy-url",
			}
			hasShortcut := false
			for _, flagName := range shortcutFlags {
				if cmd.Flags().Changed(flagName) {
					hasShortcut = true
					break
				}
			}
			if input != "" && hasShortcut {
				return errors.New("cannot combine --body with privacy-create shortcut flags")
			}

			var body []byte
			var built *apps.BuiltPrivacyCreate
			effectiveLang := lang
			var err error
			if input != "" {
				if strings.HasPrefix(input, "@") {
					body, err = os.ReadFile(input[1:])
				} else {
					body = []byte(input)
				}
				if err != nil {
					return err
				}
				if !json.Valid(body) {
					return errors.New("invalid JSON request body")
				}
				var rawMeta struct {
					DefaultLang string `json:"defaultLang"`
				}
				if json.Unmarshal(body, &rawMeta) == nil && strings.TrimSpace(rawMeta.DefaultLang) != "" {
					effectiveLang = strings.TrimSpace(rawMeta.DefaultLang)
				}
			} else {
				b, buildErr := apps.BuildPrivacyCreateRequest(apps.PrivacyOptions{
					Name:                name,
					AppName:             appName,
					CompanyName:         company,
					BriefDesc:           brief,
					Lang:                lang,
					CollectMode:         collectMode,
					SelectPath:          selectPath,
					BasicService:        basicService,
					ExtraService:        extraService,
					Emails:              emails,
					Phones:              phones,
					CompanyAddress:      address,
					CustomContact:       customContact,
					StoragePeriod:       storagePeriod,
					Country:             country,
					CrossBorder:         crossBorder,
					CrossBorderCountry:  crossBorderCountry,
					CrossBorderReceiver: crossBorderReceiver,
					CrossBorderReason:   crossBorderReason,
					Permissions:         permissions,
					SDKs:                sdks,
					Abstracts:           abstracts,
					ChildPrivacyURL:     childPrivacyURL,
					EffectiveTime:       privacyNow(),
				})
				if buildErr != nil {
					return buildErr
				}
				built = &b
				effectiveLang = b.Lang
				body = b.RequestBody
			}

			if dryRun {
				preview := map[string]any{
					"dryRun":      true,
					"draft":       draft,
					"bind":        bind,
					"requestBody": json.RawMessage(body),
				}
				if built != nil {
					preview["agreementName"] = built.AgreementName
					preview["appName"] = built.AppName
					preview["companyName"] = built.CompanyName
					preview["lang"] = built.Lang
					preview["personalCollectType"] = built.CollectType
					preview["storagePeriod"] = built.StoragePeriod
					preview["country"] = built.Country
					preview["isCrossBorder"] = built.IsCrossBorder
					preview["permissionCount"] = built.PermissionCount
					preview["sdkCount"] = built.SDKCount
				}
				if bind {
					preview["bindPayload"] = map[string]any{
						"defaultLang":        bindDefaultLang(effectiveLang),
						"publishCountry":     publishCountry,
						"encrypted":          encrypted,
						"privacyAgreementId": "<created-agreement-id>",
					}
				}
				rawPreview, marshalErr := marshalNoEscape(preview)
				if marshalErr != nil {
					return marshalErr
				}
				if output != "" {
					if saveErr := saveOutput(output, rawPreview); saveErr != nil {
						return saveErr
					}
					return encodeNoEscape(cmd, map[string]any{"path": output, "bytes": len(rawPreview)})
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(rawPreview)))
				return err
			}

			createOp, ok := operations.Find("app", "agreement-create")
			if !ok {
				return errors.New("missing catalog operation app agreement-create")
			}
			submitOp, ok := operations.Find("app", "privacy-submit")
			if !ok {
				return errors.New("missing catalog operation app privacy-submit")
			}
			listOp, ok := operations.Find("app", "privacy-list")
			if !ok {
				return errors.New("missing catalog operation app privacy-list")
			}
			updateOp, ok := operations.Find("app", "update")
			if !ok {
				return errors.New("missing catalog operation app update")
			}

			resolvedAppID, err := resolveAppID(appID)
			if err != nil {
				return err
			}

			var receipt *os.File
			if output != "" {
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}

			client, err := clientFor(cmd, createOp.Auth)
			if err != nil {
				if receipt != nil {
					_ = receipt.Close()
					_ = os.Remove(output)
				}
				return err
			}

			appParams := url.Values{"appId": {resolvedAppID}}
			createRaw, err := createOp.Call(cmd.Context(), client, appParams, body)
			if err != nil {
				if receipt != nil {
					_ = receipt.Close()
					_ = os.Remove(output)
				}
				return fmt.Errorf("create privacy agreement failed: %w", err)
			}
			agreementID, err := extractAgreementID(createRaw)
			if err != nil {
				if receipt != nil {
					_ = finishOutput(receipt, createRaw)
				}
				return err
			}

			result := privacyCreateResult{
				AppID:       resolvedAppID,
				AgreementID: agreementID,
				Status:      "draft",
				StatusCode:  1,
				Submitted:   false,
				Bound:       false,
			}

			if !draft {
				submitBody, marshalErr := json.Marshal(map[string]any{
					"id":             agreementID,
					"requireConfirm": 1,
				})
				if marshalErr != nil {
					return marshalErr
				}
				if _, submitErr := submitOp.Call(cmd.Context(), client, appParams, submitBody); submitErr != nil {
					if receipt != nil {
						if partial, mErr := marshalNoEscape(result); mErr == nil {
							_ = finishOutput(receipt, partial)
						} else {
							_ = receipt.Close()
							_ = os.Remove(output)
						}
					}
					return fmt.Errorf("privacy agreement created (agreementId=%s, status=draft), but privacy-submit failed: %w; retry with: harmony-ops app privacy-submit --app-id %s --body '{\"id\":%q,\"requireConfirm\":1}'",
						agreementID, submitErr, resolvedAppID, agreementID)
				}
				result.Submitted = true
				result.Status = "submitted"
				result.StatusCode = 2

				listBody, marshalErr := json.Marshal(map[string]any{
					"agreementIdList": []string{agreementID},
					"name":            "",
					"fromRecCount":    1,
					"maxReqCount":     5,
				})
				if marshalErr == nil {
					if listRaw, listErr := listOp.Call(cmd.Context(), client, appParams, listBody); listErr != nil {
						emitWarning(cmd.ErrOrStderr(), fmt.Sprintf("privacy agreement %s submitted, but failed to query hosted URLs via privacy-list: %v", agreementID, listErr))
					} else if statusCode, urls, found := parsePrivacyListItem(listRaw, agreementID); found {
						if statusCode != 0 {
							result.StatusCode = statusCode
							if statusCode == 2 {
								result.Status = "effective"
							}
						}
						result.URLs = urls
					}
				}
			}

			if bind {
				bindBody, marshalErr := json.Marshal(map[string]any{
					"defaultLang":        bindDefaultLang(effectiveLang),
					"publishCountry":     publishCountry,
					"encrypted":          encrypted,
					"privacyAgreementId": agreementID,
				})
				if marshalErr != nil {
					return marshalErr
				}
				if _, bindErr := updateOp.Call(cmd.Context(), client, url.Values{"appId": {resolvedAppID}}, bindBody); bindErr != nil {
					if receipt != nil {
						if partial, mErr := marshalNoEscape(result); mErr == nil {
							_ = finishOutput(receipt, partial)
						} else {
							_ = receipt.Close()
							_ = os.Remove(output)
						}
					}
					return fmt.Errorf("privacy agreement %s submitted (urls=%s), but binding privacyAgreementId via app update failed: %w; retry with: harmony-ops app update --app-id %s --body '%s'",
						agreementID, strings.Join(result.URLs, ","), bindErr, resolvedAppID, string(bindBody))
				}
				result.Bound = true
			}

			rawResult, err := marshalNoEscape(result)
			if err != nil {
				if receipt != nil {
					_ = receipt.Close()
					_ = os.Remove(output)
				}
				return err
			}
			if receipt != nil {
				if writeErr := finishOutput(receipt, rawResult); writeErr != nil {
					return fmt.Errorf("could not save privacy-create receipt (agreementId=%s): %w", agreementID, writeErr)
				}
				return encodeNoEscape(cmd, map[string]any{"path": output, "bytes": len(rawResult), "agreementId": agreementID})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(rawResult)))
			return err
		},
	}

	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&name, "name", "", "agreement display name (defaults to --app-name)")
	f.StringVar(&appName, "app-name", "", "application name inside the privacy policy (defaults to --name)")
	f.StringVar(&company, "company", "", "developer or company legal name (required unless --body is used)")
	f.StringVar(&brief, "brief", "", "short product/service description (required unless --body is used)")
	f.StringVar(&lang, "lang", "zh", "agreement language: zh, en, ug, bo, zh-Hant-HK, zh-Hant-TW (auto-normalizes zh-CN/en-US)")
	f.StringVar(&collectMode, "collect-mode", "none", "personal info collection mode: none (1: 不收集个人信息) or necessary (2: 仅收集必要的个人信息)")
	f.StringVar(&selectPath, "select-path", "设置 > 隐私设置", "in-app path to manage/switch full service mode")
	f.StringVar(&basicService, "basic-service", "基础功能服务", "basic service description")
	f.StringVar(&extraService, "extra-service", "扩展功能服务", "extended service description")
	f.StringArrayVar(&emails, "email", nil, "developer contact email (repeatable or comma-separated)")
	f.StringArrayVar(&phones, "phone", nil, "developer contact phone number (repeatable or comma-separated)")
	f.StringVar(&address, "address", "", "developer company address")
	f.StringVar(&customContact, "custom-contact", "", "optional custom contact wording")
	f.StringVar(&storagePeriod, "storage-period", "-1", "retention period: -1 (shortest necessary period) or custom fixed description")
	f.StringVar(&country, "country", "中国境内", "data storage location")
	f.BoolVar(&crossBorder, "cross-border", false, "whether personal data is transferred cross-border")
	f.StringVar(&crossBorderCountry, "cross-border-country", "", "destination country/region (required with --cross-border)")
	f.StringVar(&crossBorderReceiver, "cross-border-receiver", "", "overseas recipient name (required with --cross-border)")
	f.StringVar(&crossBorderReason, "cross-border-reason", "", "cross-border transfer reason (required with --cross-border)")
	f.StringArrayVar(&permissions, "permission", nil, "device permission as 'name=desc:reason' or 'name:reason' (repeatable)")
	f.StringArrayVar(&sdks, "sdk", nil, "third-party SDK as 'name|provider|version|privacyUrl|purpose[|scene|collectType|dataDesc]' (repeatable)")
	f.StringVar(&abstracts, "abstract", "", "optional privacy policy summary/abstract")
	f.StringVar(&childPrivacyURL, "child-privacy-url", "", "optional children's privacy policy URL")
	f.BoolVar(&draft, "draft", false, "create draft only without calling privacy-submit")
	f.BoolVar(&bind, "bind", false, "bind the submitted privacyAgreementId to the app via app update")
	f.StringVar(&publishCountry, "publish-country", "CN", "publishCountry used when --bind updates app info")
	f.IntVar(&encrypted, "encrypted", 0, "encrypted flag (0 or 1) used when --bind updates app info")
	f.BoolVar(&dryRun, "dry-run", false, "preview validated payload offline without calling Huawei APIs")
	f.StringVar(&input, "body", "", "raw JSON or @file.json for POST /api/publish/v2/agreement (alternative to shortcut flags)")
	f.StringVar(&output, "out", "", "save response in a new private file")
	return cmd
}

func bindDefaultLang(privacyLang string) string {
	switch strings.TrimSpace(privacyLang) {
	case "", "zh":
		return "zh-CN"
	case "en":
		return "en-US"
	case "zh-Hant-HK":
		return "zh-HK"
	case "zh-Hant-TW":
		return "zh-TW"
	default:
		return strings.TrimSpace(privacyLang)
	}
}

func extractAgreementID(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var resp map[string]any
	if err := dec.Decode(&resp); err != nil {
		return "", fmt.Errorf("parse agreement-create response: %w", err)
	}
	v, ok := resp["id"]
	if !ok || v == nil {
		return "", errors.New("agreement-create response missing id")
	}
	switch id := v.(type) {
	case string:
		if strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id), nil
		}
	case json.Number:
		if strings.TrimSpace(id.String()) != "" {
			return strings.TrimSpace(id.String()), nil
		}
	}
	return "", errors.New("agreement-create response has empty id")
}

func parsePrivacyListItem(raw []byte, targetID string) (int, []string, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var resp struct {
		Agreements []struct {
			ID     any      `json:"id"`
			Status int      `json:"status"`
			URLs   []string `json:"urls"`
		} `json:"agreements"`
	}
	if err := dec.Decode(&resp); err != nil {
		return 0, nil, false
	}
	for _, item := range resp.Agreements {
		var idStr string
		switch v := item.ID.(type) {
		case string:
			idStr = strings.TrimSpace(v)
		case json.Number:
			idStr = strings.TrimSpace(v.String())
		}
		if idStr == targetID || (targetID == "" && idStr != "") {
			return item.Status, item.URLs, true
		}
	}
	return 0, nil, false
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeNoEscape(cmd *cobra.Command, v any) error {
	raw, err := marshalNoEscape(v)
	if err != nil {
		return err
	}
	_, err = cmd.OutOrStdout().Write(raw)
	return err
}
