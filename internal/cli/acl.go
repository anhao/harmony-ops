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

	"harmony-ops/internal/operations"
)

var aclPollInterval = 30 * time.Second

func parseOperationParams(values []string) (url.Values, error) {
	params := url.Values{}
	for _, pair := range values {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || k == "" {
			return nil, errors.New("--param requires key=value")
		}
		params.Add(k, v)
	}
	return params, nil
}

func readJSONInput(input string) ([]byte, error) {
	if strings.HasPrefix(input, "@") {
		return os.ReadFile(input[1:])
	}
	return []byte(input), nil
}

// aclCall executes an ACL catalog operation with default app-id resolution and
// optional --out private receipt saving, matching generic Connect API commands.
func aclCall(cmd *cobra.Command, op operations.Operation, appID string, params url.Values, body []byte, output string) ([]byte, error) {
	effective := appID
	if effective == "" && !hasExplicitAppID(op, params, body) {
		effective = defaultProjectAppID()
	}
	if effective != "" {
		var err error
		body, err = applyAppID(op, params, body, effective)
		if err != nil {
			return nil, err
		}
	}
	client, err := clientFor(cmd, op.Auth)
	if err != nil {
		return nil, err
	}
	var receipt *os.File
	if output != "" {
		receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
	}
	raw, err := op.Call(cmd.Context(), client, params, body)
	if receipt != nil {
		if len(raw) == 0 && err != nil {
			closeErr := receipt.Close()
			return nil, errors.Join(err, closeErr, os.Remove(output))
		}
		if writeErr := finishOutput(receipt, raw); writeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("could not save API receipt; check the remote state before retrying: %w", writeErr))
		}
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"path": output, "bytes": len(raw)})
	}
	if err != nil {
		return nil, err
	}
	return publicJSON(raw)
}

func normalizeACLLang(lang string) (string, error) {
	v := strings.TrimSpace(lang)
	switch strings.ToLower(strings.ReplaceAll(v, "_", "-")) {
	case "", "zh", "zh-cn", "zh-hans":
		return "zh", nil
	case "en", "en-us", "en-gb":
		return "en", nil
	case "ru", "ru-ru":
		return "ru", nil
	default:
		return "", fmt.Errorf("unsupported --lang %q (supported: zh, en, ru)", lang)
	}
}

func aclEligibleCommand(op operations.Operation) *cobra.Command {
	var appID, lang, input, output string
	var start, pageSize int
	var values []string
	cmd := &cobra.Command{
		Use:   "acl-eligible",
		Short: "List restricted ACL permissions that can be applied for an app (paged)",
		Long: "List restricted ACL permissions available for application (Connect API: provision acl-eligible).\n\n" +
			"Official body fields: lang (zh|en|ru, default zh), start (>=1, default 1), pageSize (1-1000, default 100).\n" +
			"Use the returned permission names with 'provision acl-apply --acl NAME --reason ...'\n" +
			"and track approval with 'provision acl-status --wait'.\n\n" +
			"Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseOperationParams(values)
			if err != nil {
				return err
			}
			usingShortcuts := cmd.Flags().Changed("start") || cmd.Flags().Changed("page-size") || cmd.Flags().Changed("lang")
			if input != "" && usingShortcuts {
				return errors.New("cannot combine --body with shortcut flags (--start/--page-size/--lang)")
			}
			var body []byte
			if input != "" {
				body, err = readJSONInput(input)
				if err != nil {
					return err
				}
			} else {
				if start < 1 {
					return errors.New("--start must be >= 1 (1-based page number)")
				}
				if pageSize < 1 || pageSize > 1000 {
					return errors.New("--page-size must be between 1 and 1000")
				}
				normLang, err := normalizeACLLang(lang)
				if err != nil {
					return err
				}
				body, err = json.Marshal(map[string]any{
					"start":    start,
					"pageSize": pageSize,
					"lang":     normLang,
				})
				if err != nil {
					return err
				}
			}
			raw, err := aclCall(cmd, op, appID, params, body, output)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().IntVar(&start, "start", 1, "1-based page number (min 1)")
	cmd.Flags().IntVar(&pageSize, "page-size", 100, "page size (1-1000)")
	cmd.Flags().StringVar(&lang, "lang", "zh", "response language: zh, en, or ru (zh-CN/en-US auto-normalized)")
	cmd.Flags().StringVar(&input, "body", "", "JSON or @file.json (alternative to shortcut flags)")
	cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
	cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	return cmd
}

type aclApplyEntry struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func buildACLApplyEntries(acls []string, defaultReason string) ([]aclApplyEntry, error) {
	if len(acls) == 0 {
		return nil, errors.New("at least one --acl permission name is required (see 'provision acl-eligible')")
	}
	if len(acls) > 20 {
		return nil, errors.New("at most 20 ACL permissions per application request (Huawei recommendation)")
	}
	shared := strings.TrimSpace(defaultReason)
	entries := make([]aclApplyEntry, 0, len(acls))
	for _, raw := range acls {
		name, reason, hasInline := strings.Cut(raw, "=")
		name = strings.TrimSpace(name)
		if hasInline {
			reason = strings.TrimSpace(reason)
		} else {
			reason = shared
		}
		if name == "" {
			return nil, fmt.Errorf("invalid --acl entry %q: permission name is required", raw)
		}
		if reason == "" {
			return nil, fmt.Errorf("permission %q requires an application reason (pass --reason TEXT or --acl NAME=REASON)", name)
		}
		entries = append(entries, aclApplyEntry{Name: name, Reason: reason})
	}
	return entries, nil
}

func aclApplyCommand(op operations.Operation) *cobra.Command {
	var appID, reason, attachment, input, output string
	var acls, values []string
	cmd := &cobra.Command{
		Use:   "acl-apply",
		Short: "Apply for restricted ACL permissions (requires justification and review)",
		Long: "Apply for restricted ACL permissions via Connect API (POST /api/provision/v1/user/permission/apply).\n\n" +
			"Shortcut flags (or pass raw JSON via --body):\n" +
			"  --acl NAME[=REASON]   Restricted ACL permission name from 'provision acl-eligible' (repeatable, max 20)\n" +
			"  --reason TEXT         Shared application justification for permissions without inline '=REASON'\n" +
			"  --attachment OBJECTID Optional attachment objectId uploaded via 'harmony-ops upload file --file <path>'\n\n" +
			"Examples:\n" +
			"  harmony-ops provision acl-apply --acl ohos.permission.READ_PASTEBOARD --reason \"支持用户一键粘贴内容\"\n" +
			"  harmony-ops provision acl-apply --acl ohos.permission.READ_PASTEBOARD=粘贴导入 --attachment CN/2026.../proof.zip\n\n" +
			"After applying, track review progress with 'provision acl-status --wait 30m', then bind approved\n" +
			"permissions using 'provision profile-create --acl NAME ...'.\n\n" +
			"Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseOperationParams(values)
			if err != nil {
				return err
			}
			usingShortcuts := len(acls) > 0 || reason != "" || attachment != ""
			if input != "" && usingShortcuts {
				return errors.New("cannot combine --body with shortcut flags (--acl/--reason/--attachment)")
			}
			var body []byte
			if input != "" {
				body, err = readJSONInput(input)
				if err != nil {
					return err
				}
			} else {
				entries, err := buildACLApplyEntries(acls, reason)
				if err != nil {
					return err
				}
				payload := map[string]any{"aclPermissionList": entries}
				if att := strings.TrimSpace(attachment); att != "" {
					payload["attachment"] = att
				}
				body, err = json.Marshal(payload)
				if err != nil {
					return err
				}
			}
			raw, err := aclCall(cmd, op, appID, params, body, output)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().StringArrayVar(&acls, "acl", nil, "restricted ACL permission name or NAME=REASON (repeatable, max 20)")
	cmd.Flags().StringVar(&reason, "reason", "", "application justification shared by --acl entries without '=REASON'")
	cmd.Flags().StringVar(&attachment, "attachment", "", "optional attachment objectId from 'harmony-ops upload file'")
	cmd.Flags().StringVar(&input, "body", "", "JSON or @file.json (alternative to shortcut flags)")
	cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
	cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	return cmd
}

func aclStatusCommand(op operations.Operation) *cobra.Command {
	var appID, output string
	var wait time.Duration
	var values []string
	cmd := &cobra.Command{
		Use:   "acl-status",
		Short: "Check restricted ACL application status, optionally polling until reviewed",
		Long: "Check the application status of restricted ACL permissions (provision acl-status).\n\n" +
			"Status values: 0 = pending review (申请中), 1 = approved (审核通过).\n" +
			"By default it performs a single read-only query. Pass --wait (e.g. --wait 30m)\n" +
			"to poll every 30 seconds until no pending (status=0) applications remain or\n" +
			"the timeout is reached. Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			baseParams, err := parseOperationParams(values)
			if err != nil {
				return err
			}
			call := func(outPath string) (json.RawMessage, error) {
				params := baseParams.Clone()
				raw, err := aclCall(cmd, op, appID, params, nil, outPath)
				if err != nil {
					return nil, err
				}
				return json.RawMessage(raw), nil
			}
			if wait <= 0 {
				raw, err := call(output)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
				return err
			}
			raw, err := call("")
			if err != nil {
				return err
			}
			deadline := time.Now().Add(wait)
			for {
				pending, parseErr := aclPending(raw)
				if parseErr == nil && len(pending) == 0 {
					break
				}
				remaining := time.Until(deadline)
				if remaining <= 0 || cmd.Context().Err() != nil {
					break
				}
				sleep := min(aclPollInterval, remaining)
				timer := time.NewTimer(sleep)
				select {
				case <-cmd.Context().Done():
					timer.Stop()
					return cmd.Context().Err()
				case <-timer.C:
				}
				raw, err = call("")
				if err != nil {
					return err
				}
			}
			if output != "" {
				receipt, err := os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
				if err := finishOutput(receipt, raw); err != nil {
					return err
				}
				raw, err = json.Marshal(map[string]any{"path": output, "bytes": len(raw)})
				if err != nil {
					return err
				}
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().DurationVar(&wait, "wait", 0, "poll every 30s until no pending (status=0) applications remain or --wait elapses (e.g. 30m)")
	cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
	cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	return cmd
}

func aclApprovedCommand(op operations.Operation) *cobra.Command {
	var appID, output string
	var values []string
	cmd := &cobra.Command{
		Use:   "acl-approved",
		Short: "List restricted ACL permissions already approved for an app",
		Long: "List restricted ACL permissions already granted to the app (provision acl-approved).\n\n" +
			"Approved names can be attached when creating a Profile:\n" +
			"  provision profile-create --acl NAME ...\n\n" +
			"Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseOperationParams(values)
			if err != nil {
				return err
			}
			raw, err := aclCall(cmd, op, appID, params, nil, output)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
	cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	return cmd
}

// aclPending reports ACL permission names still under review (status == 0).
// Official status enum: 0 = pending review (申请中), 1 = approved (审核通过).
func aclPending(raw json.RawMessage) ([]string, error) {
	var report struct {
		ACLPermissionList []struct {
			Name   string `json:"name"`
			Status *int   `json:"status"`
		} `json:"aclPermissionList"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, err
	}
	var pending []string
	for _, item := range report.ACLPermissionList {
		if item.Status != nil && *item.Status == 0 {
			pending = append(pending, item.Name)
		}
	}
	return pending, nil
}
