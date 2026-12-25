// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"harmony-ops/internal/operations"
	"harmony-ops/internal/upload"
)

const maxPermissionVideoBytes int64 = 500 * 1024 * 1024

type permissionIntroVideoItem struct {
	Lang           string `json:"lang"`
	PermissionName string `json:"permissionName"`
	DeviceType     int    `json:"deviceType"`
	ObjectID       string `json:"objectId"`
}

type appShowPermissionItem struct {
	ID            string `json:"id"`
	ACLType       *int   `json:"aclType,omitempty"`
	Restricted    bool   `json:"restricted"`
	Reason        string `json:"reason,omitempty"`
	VideoObjectID string `json:"videoObjectId,omitempty"`
}

type appShowDeviceTypeItem struct {
	DeviceType int    `json:"deviceType"`
	Name       string `json:"name,omitempty"`
}

func appPermissionVideoCommand() *cobra.Command {
	var appID, permission, filePath, objectID, lang string
	var devices []string
	var releaseType, releasePhase int
	var timeout time.Duration
	var listOnly, dryRun bool

	longHelp := "Upload and bind a HarmonyOS restricted-permission usage scenario video to the current AppGallery version\n" +
		"(PUT /api/publish/v3/app-file-info, field packagePermissionIntroVideoList), or list the permissions detected\n" +
		"on the current version with --list.\n\n" +
		"Huawei rules & verified behavior:\n" +
		"  - Format/size: .mp4 or .mov, max 500 MB (1 video per permission).\n" +
		"  - Device types: phone(4), tablet(5), tv(8), watch(12), sport-watch(14), pc/2in1(19). Defaults to phone(4).\n" +
		"  - Permission description, device scope, and reason text are parsed from module.json5 in the uploaded .app\n" +
		"    (restricted ACL reason text can also be edited in AGC console).\n" +
		"  - Note: after binding succeeds (ret.code=0) and takes effect in AGC console, 'app show' aclPermission[].videoObjectId\n" +
		"    may continue showing the previous objectId.\n\n" +
		"Examples:\n" +
		"  harmony-ops app permission-video --list\n" +
		"  harmony-ops app permission-video --permission ohos.permission.USE_FLOAT_BALL --file demo.mp4\n" +
		"  harmony-ops app permission-video --permission ohos.permission.USE_FLOAT_BALL --file demo.mp4 --device phone,tablet,pc\n" +
		"  harmony-ops app permission-video --permission ohos.permission.USE_FLOAT_BALL --object-id CN/2026.../demo.mp4\n" +
		"  harmony-ops app permission-video --permission ohos.permission.USE_FLOAT_BALL --file demo.mp4 --dry-run"

	cmd := &cobra.Command{
		Use:   "permission-video",
		Short: "Upload and bind a restricted-permission usage scenario video (or --list version permissions)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if listOnly {
				if strings.TrimSpace(filePath) != "" || strings.TrimSpace(objectID) != "" || strings.TrimSpace(permission) != "" || dryRun {
					return errors.New("--list cannot be combined with --permission, --file, --object-id, or --dry-run")
				}
				return runPermissionVideoList(cmd, appID, releaseType, cmd.Flags().Changed("release-type"))
			}

			perm := strings.TrimSpace(permission)
			if perm == "" {
				return errors.New("--permission is required (e.g. ohos.permission.USE_FLOAT_BALL); use --list to inspect permissions on the current version")
			}
			trimmedFile := strings.TrimSpace(filePath)
			trimmedObjectID := strings.TrimSpace(objectID)
			if trimmedFile == "" && trimmedObjectID == "" {
				return errors.New("provide either --file <video.mp4|.mov> or --object-id <OBS_OBJECT_ID>")
			}
			if trimmedFile != "" && trimmedObjectID != "" {
				return errors.New("cannot combine --file and --object-id")
			}
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}

			normLang := normalizePermissionVideoLang(lang)
			deviceIDs, err := parsePermissionVideoDevices(devices)
			if err != nil {
				return err
			}

			var localFileInfo os.FileInfo
			if trimmedFile != "" {
				localFileInfo, err = validatePermissionVideoFile(trimmedFile)
				if err != nil {
					return err
				}
			}

			if dryRun {
				effectiveID := strings.TrimSpace(appID)
				if effectiveID == "" {
					effectiveID = defaultProjectAppID()
				}
				previewObjID := trimmedObjectID
				if previewObjID == "" {
					previewObjID = "<uploaded-object-id>"
				}
				items := buildPermissionVideoItems(normLang, perm, deviceIDs, previewObjID)
				out := map[string]any{
					"dryRun":         true,
					"bound":          false,
					"appId":          effectiveID,
					"lang":           normLang,
					"permissionName": perm,
					"deviceTypes":    deviceIDs,
					"objectId":       previewObjID,
					"requestBody": map[string]any{
						"packagePermissionIntroVideoList": items,
					},
				}
				if localFileInfo != nil {
					out["file"] = map[string]any{
						"path":     trimmedFile,
						"fileName": localFileInfo.Name(),
						"size":     localFileInfo.Size(),
					}
				}
				return encodeNoEscape(cmd, out)
			}

			resolvedID, err := resolveAppID(appID)
			if err != nil {
				return err
			}
			fileUpdateOp, ok := operations.Find("app", "file-update")
			if !ok {
				return errors.New("app file-update operation not found in catalog")
			}
			client, err := clientFor(cmd, fileUpdateOp.Auth)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()

			finalObjectID := trimmedObjectID
			var uploadedReceipt *upload.Result
			if trimmedFile != "" {
				receipt, uploadErr := upload.New(client).Upload(ctx, upload.Options{
					AppID: resolvedID,
					File:  trimmedFile,
				})
				if uploadErr != nil {
					return uploadErr
				}
				finalObjectID = receipt.ObjectID
				uploadedReceipt = &receipt
			}

			items := buildPermissionVideoItems(normLang, perm, deviceIDs, finalObjectID)
			payloadBytes, err := json.Marshal(map[string]any{
				"packagePermissionIntroVideoList": items,
			})
			if err != nil {
				return err
			}

			params := url.Values{"appId": {resolvedID}}
			if cmd.Flags().Changed("release-type") {
				params.Set("releaseType", strconv.Itoa(releaseType))
			}
			if cmd.Flags().Changed("release-phase") {
				params.Set("releasePhase", strconv.Itoa(releasePhase))
			}

			raw, err := fileUpdateOp.Call(ctx, client, params, payloadBytes)
			if err != nil {
				if uploadedReceipt != nil {
					return fmt.Errorf("video uploaded (objectId=%s) but binding via app file-update failed (reuse with --object-id %s): %w", finalObjectID, finalObjectID, err)
				}
				return err
			}

			var retResp struct {
				Ret any `json:"ret"`
			}
			_ = json.Unmarshal(raw, &retResp)

			result := map[string]any{
				"appId":          resolvedID,
				"bound":          true,
				"uploaded":       uploadedReceipt != nil,
				"lang":           normLang,
				"permissionName": perm,
				"deviceTypes":    deviceIDs,
				"objectId":       finalObjectID,
				"items":          items,
				"ret":            retResp.Ret,
				"note":           "Bound via PUT /api/publish/v3/app-file-info (packagePermissionIntroVideoList). Note: 'app show' aclPermission[].videoObjectId may continue displaying the previous value even after AGC console updates; permission reason text comes from module.json5 in the uploaded .app package.",
			}
			if uploadedReceipt != nil {
				result["file"] = uploadedReceipt
			}
			return encodeNoEscape(cmd, result)
		},
	}

	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&permission, "permission", "", "permission name (e.g. ohos.permission.USE_FLOAT_BALL)")
	f.StringVar(&filePath, "file", "", "local usage scenario video file (.mp4 or .mov, max 500 MB)")
	f.StringVar(&objectID, "object-id", "", "existing OBS objectId from 'harmony-ops upload file' (alternative to --file)")
	f.StringArrayVar(&devices, "device", nil, "target device type: phone(4), tablet(5), tv(8), watch(12), sport-watch(14), pc/2in1(19); repeatable or comma-separated (default: phone)")
	f.StringVar(&lang, "lang", "zh-CN", "language code (e.g. zh-CN, en-US)")
	f.IntVar(&releaseType, "release-type", 1, "release type: 1=public, 7=enterprise")
	f.IntVar(&releasePhase, "release-phase", 0, "release phase: 0=full, 3=phased")
	f.DurationVar(&timeout, "timeout", 15*time.Minute, "upload and bind timeout")
	f.BoolVar(&listOnly, "list", false, "list permissions detected on the current version from 'app show' (read-only)")
	f.BoolVar(&dryRun, "dry-run", false, "validate inputs and print the packagePermissionIntroVideoList payload without uploading or updating AGC")
	return cmd
}

func runPermissionVideoList(cmd *cobra.Command, appID string, releaseType int, hasReleaseType bool) error {
	resolvedID, err := resolveAppID(appID)
	if err != nil {
		return err
	}
	showOp, ok := operations.Find("app", "show")
	if !ok {
		return errors.New("app show operation not found in catalog")
	}
	client, err := clientFor(cmd, showOp.Auth)
	if err != nil {
		return err
	}
	params := url.Values{"appId": {resolvedID}}
	if hasReleaseType {
		params.Set("releaseType", strconv.Itoa(releaseType))
	}
	raw, err := showOp.Call(cmd.Context(), client, params, nil)
	if err != nil {
		return err
	}
	var resp struct {
		AppInfo struct {
			VersionID     string `json:"versionId"`
			VersionNumber string `json:"versionNumber"`
			DefaultLang   string `json:"defaultLang"`
			DeviceTypes   []struct {
				DeviceType int `json:"deviceType"`
			} `json:"deviceTypes"`
			ACLPermission []struct {
				ID            string `json:"id"`
				ACLType       *int   `json:"aclType"`
				Reason        string `json:"reason"`
				VideoObjectID string `json:"videoObjectId"`
			} `json:"aclPermission"`
		} `json:"appInfo"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("parse app-info response: %w", err)
	}

	devItems := make([]appShowDeviceTypeItem, 0, len(resp.AppInfo.DeviceTypes))
	for _, dt := range resp.AppInfo.DeviceTypes {
		devItems = append(devItems, appShowDeviceTypeItem{
			DeviceType: dt.DeviceType,
			Name:       permissionVideoDeviceName(dt.DeviceType),
		})
	}
	sort.Slice(devItems, func(i, j int) bool { return devItems[i].DeviceType < devItems[j].DeviceType })

	perms := make([]appShowPermissionItem, 0, len(resp.AppInfo.ACLPermission))
	restrictedCount := 0
	for _, p := range resp.AppInfo.ACLPermission {
		restricted := p.ACLType != nil || strings.TrimSpace(p.VideoObjectID) != ""
		if restricted {
			restrictedCount++
		}
		perms = append(perms, appShowPermissionItem{
			ID:            p.ID,
			ACLType:       p.ACLType,
			Restricted:    restricted,
			Reason:        p.Reason,
			VideoObjectID: p.VideoObjectID,
		})
	}
	sort.Slice(perms, func(i, j int) bool {
		if perms[i].Restricted != perms[j].Restricted {
			return perms[i].Restricted
		}
		return perms[i].ID < perms[j].ID
	})

	return encodeNoEscape(cmd, map[string]any{
		"appId":           resolvedID,
		"versionId":       resp.AppInfo.VersionID,
		"versionNumber":   resp.AppInfo.VersionNumber,
		"defaultLang":     resp.AppInfo.DefaultLang,
		"deviceTypes":     devItems,
		"restrictedCount": restrictedCount,
		"totalCount":      len(perms),
		"permissions":     perms,
		"note":            "Restricted permissions (restricted=true) require a usage scenario video via 'harmony-ops app permission-video --permission <ID> --file <video.mp4>'. Note: 'app show' aclPermission[].videoObjectId may lag behind newly bound videos.",
	})
}

func buildPermissionVideoItems(lang, permission string, deviceIDs []int, objectID string) []permissionIntroVideoItem {
	items := make([]permissionIntroVideoItem, 0, len(deviceIDs))
	for _, dt := range deviceIDs {
		items = append(items, permissionIntroVideoItem{
			Lang:           lang,
			PermissionName: permission,
			DeviceType:     dt,
			ObjectID:       objectID,
		})
	}
	return items
}

func normalizePermissionVideoLang(lang string) string {
	v := strings.TrimSpace(lang)
	if v == "" {
		return "zh-CN"
	}
	return strings.ReplaceAll(v, "_", "-")
}

func parsePermissionVideoDevices(rawValues []string) ([]int, error) {
	if len(rawValues) == 0 {
		return []int{4}, nil
	}
	var out []int
	seen := map[int]bool{}
	for _, raw := range rawValues {
		for _, part := range strings.Split(raw, ",") {
			token := strings.ToLower(strings.TrimSpace(part))
			if token == "" {
				continue
			}
			var id int
			switch token {
			case "4", "phone", "mobile", "手机":
				id = 4
			case "5", "tablet", "pad", "平板":
				id = 5
			case "8", "tv", "smart-tv", "智慧屏":
				id = 8
			case "12", "watch", "smartwatch", "智能手表":
				id = 12
			case "14", "sport-watch", "sportwatch", "运动手表":
				id = 14
			case "19", "pc", "2in1", "pc/2in1", "电脑":
				id = 19
			default:
				return nil, fmt.Errorf("unsupported --device %q (supported: phone/4, tablet/5, tv/8, watch/12, sport-watch/14, pc/2in1/19)", part)
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	if len(out) == 0 {
		return []int{4}, nil
	}
	return out, nil
}

func permissionVideoDeviceName(deviceType int) string {
	switch deviceType {
	case 4:
		return "phone"
	case 5:
		return "tablet"
	case 8:
		return "tv"
	case 12:
		return "watch"
	case 14:
		return "sport-watch"
	case 19:
		return "pc"
	default:
		return ""
	}
}

func validatePermissionVideoFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("video file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("video file %s must be a regular file", path)
	}
	ext := strings.ToLower(filepath.Ext(info.Name()))
	if ext != ".mp4" && ext != ".mov" {
		return nil, fmt.Errorf("unsupported video format %q (Huawei requires .mp4 or .mov)", ext)
	}
	if info.Size() <= 0 {
		return nil, fmt.Errorf("video file %s is empty", path)
	}
	if info.Size() > maxPermissionVideoBytes {
		return nil, fmt.Errorf("video file %s is %d bytes, exceeding Huawei's 500 MB limit", path, info.Size())
	}
	return info, nil
}
