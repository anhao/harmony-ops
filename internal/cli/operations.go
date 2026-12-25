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
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/operations"
	"harmony-ops/internal/provisioning"
)

const (
	subGroupWorkflow = "workflows"
	subGroupAPI      = "api"
)

var groupMeta = map[string]struct {
	short   string
	groupID string
}{
	"app":       {short: "App discovery, store copy/media, qualifications, privacy, issues, and takedown", groupID: groupCore},
	"provision": {short: "Signing Profiles, verified profile-fetch, devices, ACLs, and cert fingerprints", groupID: groupCore},
	"reports":   {short: "Download/user/atomic-service analytics, quality trends, and APMS symbols", groupID: groupCore},
	"upload":    {short: "Upload commercial packages or media assets, manage staged uploads, and verify compilation", groupID: groupCore},
	"testing":   {short: "Open/closed test versions, test groups, invitations, self-check, and feedback", groupID: groupDomain},
	"comments":  {short: "App user reviews, ratings, and review replies", groupID: groupDomain},
	"domain":    {short: "Atomic service server/business domains and verification files", groupID: groupDomain},
	"products":  {short: "In-app products, subscriptions, promotions, and product images", groupID: groupDomain},
	"assets":    {short: "Background game/app resource packages and versions", groupID: groupDomain},
}

func addOperations(root *cobra.Command) {
	groups := map[string]*cobra.Command{}
	workflowGroups := map[string]bool{
		"app":       true,
		"provision": true,
		"upload":    true,
		"reports":   true,
		"products":  true,
		"assets":    true,
	}

	for _, op := range operations.Catalog {
		group := groups[op.Group]
		if group == nil {
			meta, ok := groupMeta[op.Group]
			short := "Huawei " + op.Group + " operations"
			gid := groupDomain
			if ok {
				short = meta.short
				gid = meta.groupID
			}
			group = &cobra.Command{Use: op.Group, Short: short, GroupID: gid}
			if workflowGroups[op.Group] {
				group.AddGroup(
					&cobra.Group{ID: subGroupWorkflow, Title: "Recommended Workflows:"},
					&cobra.Group{ID: subGroupAPI, Title: "Connect API Operations:"},
				)
			}
			groups[op.Group] = group
			root.AddCommand(group)
		}
		if op.Group == "app" && op.Name == "submit" {
			var id string
			verified := releaseAction("submit", &id)
			verified.Short = "Alias of 'release submit': verify version/package and submit once"
			verified.Flags().StringVar(&id, "app-id", "", "application ID (defaults to project config app-id)")
			verified.GroupID = subGroupWorkflow
			group.AddCommand(verified)
			continue
		}
		if op.Group == "app" && op.Name == "show" {
			// Register a compact, read-only store-copy view alongside the raw
			// app-info command so developers/AI can see the exact release notes.
			cmd := appStoreCopyCommand(op)
			cmd.GroupID = subGroupWorkflow
			group.AddCommand(cmd)
		}
		if op.Group == "app" && op.Name == "create" {
			cmd := appCreateCommand(op)
			cmd.GroupID = subGroupWorkflow
			group.AddCommand(cmd)
			continue
		}
		if op.Group == "app" && op.Name == "age-rating" {
			cmd := appAgeRatingCommand(op)
			cmd.GroupID = subGroupWorkflow
			group.AddCommand(cmd)
			continue
		}
		if op.Group == "app" && op.Name == "required-qualifications" {
			cmd := appRequiredQualificationsCommand(op)
			cmd.GroupID = subGroupAPI
			group.AddCommand(cmd)
			continue
		}
		if op.Group == "provision" && op.Name == "profile-create" {
			cmd := profileCreateCommand(op)
			cmd.GroupID = subGroupWorkflow
			group.AddCommand(cmd)
			continue
		}
		if op.Group == "provision" {
			var aclCmd *cobra.Command
			switch op.Name {
			case "acl-eligible":
				aclCmd = aclEligibleCommand(op)
			case "acl-apply":
				aclCmd = aclApplyCommand(op)
			case "acl-status":
				aclCmd = aclStatusCommand(op)
			case "acl-approved":
				aclCmd = aclApprovedCommand(op)
			}
			if aclCmd != nil {
				aclCmd.GroupID = subGroupWorkflow
				group.AddCommand(aclCmd)
				continue
			}
		}
		if op.Group == "comments" {
			switch op.Name {
			case "list", "ratings":
				group.AddCommand(commentsQueryCommand(op))
				continue
			case "reply":
				group.AddCommand(commentsReplyCommand(op))
				continue
			}
		}
		var values []string
		var appID, input, output string
		cmd := &cobra.Command{Use: op.Name, Short: op.Title, Args: cobra.NoArgs, Long: fmt.Sprintf("%s\n%s %s\nParameters (! required): %s\nAuthentication: %s\n%s", op.Title, op.Method, op.Path, strings.Join(op.Parameters(), ", "), op.Auth, op.Doc), RunE: func(cmd *cobra.Command, _ []string) error {
			params := url.Values{}
			for _, pair := range values {
				k, v, ok := strings.Cut(pair, "=")
				if !ok || k == "" {
					return errors.New("--param requires key=value")
				}
				params.Add(k, v)
			}
			var body []byte
			var err error
			if strings.HasPrefix(input, "@") {
				body, err = os.ReadFile(input[1:])
			} else {
				body = []byte(input)
			}
			if err != nil {
				return err
			}
			effectiveAppID := appID
			if effectiveAppID == "" && requiresAppID(op) && !hasExplicitAppID(op, params, body) {
				effectiveAppID = defaultProjectAppID()
			}
			if effectiveAppID != "" {
				body, err = applyAppID(op, params, body, effectiveAppID)
				if err != nil {
					return err
				}
			}
			if op.Result == "file" && output == "" {
				return errors.New("this operation requires --out for the downloaded file")
			}
			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}
			var reqCertType int
			if op.Group == "provision" && op.Name == "cert-create" {
				var b struct{ CertType int }
				if json.Unmarshal(body, &b) != nil || b.CertType == 0 {
					return errors.New("provide a valid certType (1=debug, 3=in-house, 4=binary, 6=developer-id; use 'cert ensure' for release=2 or recommended reuse)")
				}
				if b.CertType == provisioning.CertTypeRelease {
					return errors.New("use cert ensure to reuse or create the first release certificate")
				}
				reqCertType = b.CertType
			}
			if op.Group == "provision" && op.Name == "cert-list" {
				var b struct{ CertType int }
				_ = json.Unmarshal(body, &b)
				reqCertType = b.CertType
			}
			if op.Group == "provision" && op.Name == "profile-create" {
				if err = provisioning.CheckProfileRequest(cmd.Context(), client, body); err != nil {
					return err
				}
			}
			var receipt *os.File
			if output != "" {
				// Claim the receipt path before the API can change remote state.
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}
			raw, err := op.Call(cmd.Context(), client, params, body)
			if err != nil && op.Group == "provision" && (op.Name == "cert-create" || op.Name == "cert-list") && reqCertType == provisioning.CertTypeDeveloperID {
				err = provisioning.FormatDeveloperIDError(err, "certificate")
			}
			if receipt != nil {
				if len(raw) == 0 && err != nil {
					closeErr := receipt.Close()
					return errors.Join(err, closeErr, os.Remove(output))
				}
				if writeErr := finishOutput(receipt, raw); writeErr != nil {
					return errors.Join(err, fmt.Errorf("could not save API receipt; check the remote state before retrying: %w", writeErr))
				}
				if err != nil {
					return err
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"path": output, "bytes": len(raw)})
			}
			if err != nil {
				return err
			}
			raw, err = publicJSON(raw)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		}}
		if workflowGroups[op.Group] {
			cmd.GroupID = subGroupAPI
		}
		cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
		if appParameter(op) != "" || bodyContainsAppID(op) {
			cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id when required)")
		}
		if len(op.BodyFields) > 0 {
			cmd.Long += "\nJSON body fields (! required by the reference): " + strings.Join(op.BodyFields, ", ")
		}
		if op.Group == "provision" && (op.Name == "cert-create" || op.Name == "cert-list") {
			cmd.Long += "\n\ncertType enum values:\n" +
				"  1 : Debug certificate (调试证书)\n" +
				"  2 : Release certificate (发布证书; use 'harmony-ops cert ensure' for creation/reuse)\n" +
				"  3 : In-House release certificate (企业内部发布证书)\n" +
				"  4 : Binary certificate (二进制证书)\n" +
				"  6 : Developer ID certificate (鸿蒙 PC 本地安装证书; recommended: 'harmony-ops cert ensure --type developer-id')\n" +
				"      Note: Developer ID currently requires email whitelist approval via " + provisioning.DeveloperIDWhitelistEmail + ":\n" +
				"      " + provisioning.DeveloperIDWhitelistDoc
		}
		if op.Group == "app" && op.Name == "update" {
			cmd.Long += "\n\nCommon field enums (use 'harmony-ops app categories --query <keyword>' to look up official category & tag IDs):\n" +
				"  harmonyChildType   : secondary category ID (e.g. 10000000 工具, 10000002 效率, 10000004 教育)\n" +
				"  kindMainTag        : primary tag ID (e.g. 15000005 工具, 15000007 AI, 15000039 日程清单)\n" +
				"  kindSubTags        : array of tag IDs (usually includes kindMainTag, e.g. [15000005, 15000007])\n" +
				"  publishCountry!    : comma-separated ISO country codes (e.g. \"CN\", \"CN,HK,SG\", or include \"OTHER\")\n" +
				"  encrypted!         : 0 (not encrypted) or 1 (encrypted)\n" +
				"  appNetType         : 0 (network required), 1 (offline), 2 (optional)\n" +
				"  deviceTypes        : [{\"deviceType\":4,\"appAdapters\":\"\"}] (4=phone, 5=tablet, 19=PC/2in1, 7=watch, 2=TV)\n" +
				"  appTariffType      : optional comma-separated in-app tariff codes (1=激活, 2=道具, 3=关卡, 4=虚拟币, 5=章节, 6=其他, 7=课程, 8=会员)\n" +
				"  isAiGenerate       : 0 (no AI generative service) or 1 (yes; requires aiTypes)\n" +
				"  aiTypes            : array when isAiGenerate=1 (1=text, 2=image, 3=audio, 4=video, 5=virtual scene, -1=other)\n" +
				"  registeredDclType  : ICP filing server type (-1=clear, 0=Chinese Mainland server, 1=non-Mainland server, 2=standalone/offline)\n" +
				"  registeredEntity   : sponsor match when registeredDclType=0 (1=matches developer account, 2=different)\n" +
				"  registeredIdType   : sponsor ID type (-1=clear, 1=enterprise USCC, 2=individual ID card, 3=org code)\n" +
				"  registeredIdNumber : sponsor certificate number matching registeredIdType\n" +
				"  defaultLang        : e.g. \"zh-CN\""
		}
		if op.Group == "app" && op.Name == "file-update" {
			cmd.Long += "\n\nCommon file objectId fields (upload files first via 'harmony-ops upload file --file <path>'):\n" +
				"  appIconList                     : localized app icons by lang/deviceType\n" +
				"  screenShotList                  : localized store screenshots by lang/deviceType (order preserved)\n" +
				"  introVideoList                  : intro video + poster objectId pairs\n" +
				"  rcmdVideoList                   : promo video + poster objectId pairs\n" +
				"  rcmdPicList                     : promo graphics\n" +
				"  packagePermissionIntroVideoList : restricted-permission usage scenario videos (prefer 'harmony-ops app permission-video')\n" +
				"  elecCertificate                 : electronic copyright certificate PDF objectId\n" +
				"  certificateList                 : copyright or agency authorization certificate objectId array (max 10)\n" +
				"  publicationList                 : publication/ISBN proof objectId array (max 10)\n" +
				"  otherCertificatesURL            : zip archive objectId of other authorization materials (max 200MB)"
		}
		cmd.Flags().StringVar(&input, "body", "", "JSON or @file.json")
		cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
		group.AddCommand(cmd)
	}
	additionalTransfers(groups)

	addWorkflow := func(group string, cmd *cobra.Command) {
		cmd.GroupID = subGroupWorkflow
		groups[group].AddCommand(cmd)
	}
	addWorkflow("app", appList())
	addWorkflow("app", appCategoriesCommand())
	addWorkflow("app", appPrivacyCreateCommand())
	addWorkflow("app", appPermissionVideoCommand())
	addWorkflow("app", appPacInitCommand())
	addWorkflow("app", appPacCheckCommand())
	addWorkflow("provision", profileFetch())
	addWorkflow("upload", uploadFile())
	addWorkflow("upload", uploadList())
	addWorkflow("upload", uploadBind())
	addWorkflow("upload", uploadPrune())
	addWorkflow("reports", reportRead())
}

func saveOutput(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	return finishOutput(f, data)
}

func finishOutput(f *os.File, data []byte) error {
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}

func appParameter(op operations.Operation) string {
	for _, p := range op.Parameters() {
		key := strings.TrimSuffix(p, "!")
		if key == "appId" || key == "x-app-id" {
			return key
		}
	}
	return ""
}

func bodyContainsAppID(op operations.Operation) bool {
	return slices.Contains(op.BodyFields, "appId!") || slices.Contains(op.BodyFields, "appId")
}

func requiresAppID(op operations.Operation) bool {
	for _, p := range op.Parameters() {
		if p == "appId!" || p == "x-app-id!" {
			return true
		}
	}
	return slices.Contains(op.BodyFields, "appId!")
}

func hasExplicitAppID(op operations.Operation, params url.Values, body []byte) bool {
	if key := appParameter(op); key != "" && params.Has(key) {
		return true
	}
	if len(body) > 0 && bodyContainsAppID(op) {
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) == nil {
			if _, ok := fields["appId"]; ok {
				return true
			}
		}
	}
	return false
}

func applyAppID(op operations.Operation, params url.Values, body json.RawMessage, id string) (json.RawMessage, error) {
	if key := appParameter(op); key != "" {
		if params.Has(key) {
			return nil, errors.New("duplicate appId")
		}
		params.Set(key, id)
	}
	if !bodyContainsAppID(op) {
		return body, nil
	}
	fields := map[string]json.RawMessage{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
			return nil, errors.New("expected a JSON object for the application request")
		}
	}
	if value, ok := fields["appId"]; ok {
		var current string
		if json.Unmarshal(value, &current) != nil || current != id {
			return nil, errors.New("request body appId differs from --app-id")
		}
		return body, nil
	}
	value, err := json.Marshal(id)
	if err != nil {
		return nil, err
	}
	fields["appId"] = value
	return json.Marshal(fields)
}
