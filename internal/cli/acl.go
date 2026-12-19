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

// aclCall executes an ACL catalog operation with the default app-id resolved
// and printed as public JSON.
func aclCall(cmd *cobra.Command, op operations.Operation, appID string, params url.Values, body []byte) ([]byte, error) {
	effective := appID
	if effective == "" {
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
	raw, err := op.Call(cmd.Context(), client, params, body)
	if err != nil {
		return nil, err
	}
	return publicJSON(raw)
}

func aclParam(appID string) url.Values {
	params := url.Values{}
	if appID != "" {
		params.Set("appId", appID)
	}
	return params
}

func aclEligibleCommand(op operations.Operation) *cobra.Command {
	var appID string
	var start, pageSize int
	var lang string
	cmd := &cobra.Command{
		Use:   "acl-eligible",
		Short: "List restricted ACL permissions that can be applied for an app (paged)",
		Long: "List restricted ACL permissions available for application (Connect API: provision acl-eligible).\n\n" +
			"Use the returned names with 'provision acl-apply --acl NAME' and track approval\n" +
			"with 'provision acl-status --wait'. Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := json.Marshal(map[string]any{
				"start":    start,
				"pageSize": pageSize,
				"lang":     lang,
			})
			if err != nil {
				return err
			}
			raw, err := aclCall(cmd, op, appID, aclParam(appID), body)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().IntVar(&start, "start", 0, "pagination start index")
	cmd.Flags().IntVar(&pageSize, "page-size", 100, "page size (max 100)")
	cmd.Flags().StringVar(&lang, "lang", "zh-CN", "response language, e.g. zh-CN or en-US")
	return cmd
}

func aclApplyCommand(op operations.Operation) *cobra.Command {
	var appID, attachment string
	var acls []string
	cmd := &cobra.Command{
		Use:   "acl-apply",
		Short: "Apply for restricted ACL permissions (requires justification and review)",
		Long: "Apply for restricted ACL permissions via the Connect API (provision acl-apply).\n\n" +
			"Pass one or more permission names from 'provision acl-eligible'.\n" +
			"Attachment accepts inline JSON or an @file with the application scenario\n" +
			"and justification expected by Huawei review. After applying, track approval\n" +
			"with 'provision acl-status --wait', then create the Profile with\n" +
			"'provision profile-create --acl NAME'.\n\n" +
			"Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(acls) == 0 {
				return errors.New("at least one --acl permission name is required (see 'provision acl-eligible')")
			}
			payload := map[string]any{"aclPermissionList": acls}
			if attachment != "" {
				data := attachment
				if strings.HasPrefix(data, "@") {
					file, err := os.ReadFile(data[1:])
					if err != nil {
						return err
					}
					data = string(file)
				}
				var parsed any
				if err := json.Unmarshal([]byte(data), &parsed); err != nil {
					return fmt.Errorf("--attachment must be JSON or @file: %w", err)
				}
				payload["attachment"] = parsed
			}
			body, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			raw, err := aclCall(cmd, op, appID, aclParam(appID), body)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().StringArrayVar(&acls, "acl", nil, "restricted ACL permission name to apply for (repeatable)")
	cmd.Flags().StringVar(&attachment, "attachment", "", "application attachment as JSON or @file.json (scenario and justification)")
	return cmd
}

func aclStatusCommand(op operations.Operation) *cobra.Command {
	var appID string
	var wait time.Duration
	cmd := &cobra.Command{
		Use:   "acl-status",
		Short: "Check restricted ACL application status, optionally polling until reviewed",
		Long: "Check the application status of restricted ACL permissions (provision acl-status).\n\n" +
			"By default it performs a single read-only query. Pass --wait (e.g. --wait 30m)\n" +
			"to poll every 30 seconds until every applied permission has been reviewed or\n" +
			"the timeout is reached. Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params := aclParam(appID)
			call := func() (json.RawMessage, error) {
				raw, err := aclCall(cmd, op, appID, params, nil)
				if err != nil {
					return nil, err
				}
				return json.RawMessage(raw), nil
			}
			raw, err := call()
			if err != nil {
				return err
			}
			if wait <= 0 {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
				return err
			}
			deadline := time.Now().Add(wait)
			for {
				pending, parseErr := aclPending(raw)
				if parseErr == nil && len(pending) == 0 {
					break
				}
				if time.Now().After(deadline) || cmd.Context().Err() != nil {
					break
				}
				select {
				case <-cmd.Context().Done():
				case <-time.After(30 * time.Second):
				}
				raw, err = call()
				if err != nil {
					return err
				}
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().DurationVar(&wait, "wait", 0, "poll every 30s until all applications are reviewed or --wait elapses (e.g. 30m)")
	return cmd
}

func aclApprovedCommand(op operations.Operation) *cobra.Command {
	var appID string
	cmd := &cobra.Command{
		Use:   "acl-approved",
		Short: "List restricted ACL permissions already approved for an app",
		Long: "List restricted ACL permissions already granted to the app (provision acl-approved).\n\n" +
			"Approved names can be attached when creating a Profile:\n" +
			"  provision profile-create --acl NAME ...\n\n" +
			"Reference: " + op.Doc,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := aclCall(cmd, op, appID, aclParam(appID), nil)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	return cmd
}

// aclPending reports ACL permission names whose review has not concluded
// (status 1 marks an approved permission, as in provisioning.CheckProfileRequest).
func aclPending(raw json.RawMessage) ([]string, error) {
	var report struct {
		ACLPermissionList []struct {
			Name   string `json:"name"`
			Status int    `json:"status"`
		} `json:"aclPermissionList"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, err
	}
	var pending []string
	for _, item := range report.ACLPermissionList {
		if item.Status != 1 {
			pending = append(pending, item.Name)
		}
	}
	return pending, nil
}
