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
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/config"
	"harmony-ops/internal/operations"
	"harmony-ops/internal/project"
	"harmony-ops/internal/provisioning"
)

func profileCreateCommand(op operations.Operation) *cobra.Command {
	var appID, name, kind, certID, input, output string
	var deviceIDs, acls, values []string
	cmd := &cobra.Command{
		Use:   op.Name,
		Short: "Apply for a Debug, Release, In-House, Specific-Device, or Developer ID Profile",
		Long: fmt.Sprintf("%s\n%s %s\n\n"+
			"Recommended shortcut flags (or pass raw JSON via --body):\n"+
			"  --name NAME       Profile name (provisionName!, 1-100 chars)\n"+
			"  --type TYPE       debug (1) | release (2) | in-house (3) | specific-device (6) | developer-id (9)\n"+
			"  --cert-id ID      Matching certificate ID (certType=6 required for developer-id)\n"+
			"  --app-id ID       Application ID (defaults to .harmony-ops/project.json app-id)\n"+
			"  --device-id ID    Repeatable device ID for debug (1) or specific-device (6) Profiles\n"+
			"  --acl PERMISSION  Repeatable approved restricted ACL permission name\n\n"+
			"Developer ID Profile (provisionType=9) Whitelist Notice:\n"+
			"  Developer ID Profiles are used for HarmonyOS PC local installation (not AppGallery submission)\n"+
			"  and are whitelisted per APP ID. Before calling with --type developer-id, send an application\n"+
			"  email to %s following:\n"+
			"  %s\n"+
			"  Profile guide: %s\n\n"+
			"Examples:\n"+
			"  harmony-ops provision profile-create --name \"MyPC_DevID\" --type developer-id --cert-id 2108331216351588160\n"+
			"  harmony-ops provision profile-create --name \"MyApp_Release\" --type release --cert-id 1979680135317616000\n\n"+
			"Authentication: %s\n%s\nJSON body fields (! required by the reference): %s",
			op.Title, op.Method, op.Path,
			provisioning.DeveloperIDWhitelistEmail, provisioning.DeveloperIDWhitelistDoc, provisioning.DeveloperIDProfileDoc,
			op.Auth, op.Doc, strings.Join(op.BodyFields, ", ")),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params := url.Values{}
			for _, pair := range values {
				k, v, ok := strings.Cut(pair, "=")
				if !ok || k == "" {
					return errors.New("--param requires key=value")
				}
				params.Add(k, v)
			}
			usingShortcuts := name != "" || kind != "" || certID != "" || len(deviceIDs) > 0 || len(acls) > 0
			if input != "" && usingShortcuts {
				return errors.New("cannot combine --body with shortcut flags (--name/--type/--cert-id/--device-id/--acl)")
			}
			var body []byte
			var err error
			if usingShortcuts {
				if strings.TrimSpace(name) == "" || strings.TrimSpace(kind) == "" || strings.TrimSpace(certID) == "" {
					return errors.New("shortcut flags require --name, --type and --cert-id")
				}
				pt, err := provisioning.ParseProvisionKind(kind)
				if err != nil {
					return err
				}
				payload := map[string]any{
					"provisionName": strings.TrimSpace(name),
					"provisionType": pt,
					"certId":        strings.TrimSpace(certID),
				}
				if len(deviceIDs) > 0 {
					payload["deviceIdList"] = deviceIDs
				}
				if len(acls) > 0 {
					payload["aclPermissionList"] = acls
				}
				body, err = json.Marshal(payload)
				if err != nil {
					return err
				}
			} else if strings.HasPrefix(input, "@") {
				body, err = os.ReadFile(input[1:])
			} else {
				body = []byte(input)
			}
			if err != nil {
				return err
			}
			effectiveAppID := appID
			if effectiveAppID == "" && !hasExplicitAppID(op, params, body) {
				effectiveAppID = defaultProjectAppID()
			}
			if effectiveAppID != "" {
				body, err = applyAppID(op, params, body, effectiveAppID)
				if err != nil {
					return err
				}
			}
			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}
			if err = provisioning.CheckProfileRequest(cmd.Context(), client, body); err != nil {
				return err
			}
			var reqMeta struct {
				ProvisionType int `json:"provisionType"`
			}
			_ = json.Unmarshal(body, &reqMeta)
			var receipt *os.File
			if output != "" {
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}
			raw, err := op.Call(cmd.Context(), client, params, body)
			if err != nil && reqMeta.ProvisionType == provisioning.ProvisionTypeDeveloperID {
				err = provisioning.FormatDeveloperIDError(err, "profile")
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
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().StringVar(&name, "name", "", "Profile name (provisionName)")
	cmd.Flags().StringVar(&kind, "type", "", "Profile type: debug (1), release (2), in-house (3), specific-device (6), or developer-id (9)")
	cmd.Flags().StringVar(&certID, "cert-id", "", "certificate ID matching the Profile type")
	cmd.Flags().StringArrayVar(&deviceIDs, "device-id", nil, "device ID for debug or specific-device Profiles (repeatable)")
	cmd.Flags().StringArrayVar(&acls, "acl", nil, "approved restricted ACL permission name (repeatable)")
	cmd.Flags().StringVar(&input, "body", "", "JSON or @file.json (alternative to shortcut flags)")
	cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
	cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	return cmd
}

func profileFetch() *cobra.Command {
	var app, id, certificate, scope, product string
	cmd := &cobra.Command{
		Use:   "profile-fetch",
		Short: "Verify a signed Profile (including Developer ID) against the project bundle and save build files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
		appID, err := resolveAppID(app)
		if err != nil {
			return err
		}
		s, err := config.Current()
		if err != nil {
			return err
		}
		ps, _ := s.LoadProjectSettings()
		info, err := project.Detect(filepath.Dir(s.ProjectDir), ps.HarmonyDir)
		if err != nil {
			return err
		}
		var products project.Products
		if info.Detected && len(info.Products) > 0 {
			products = info.Products
		} else {
			products, err = project.ReadProducts(filepath.Dir(s.ProjectDir))
			if err != nil {
				return err
			}
		}
		c, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		result, err := provisioning.FetchProfile(cmd.Context(), c, appID, id, products, product)
		if err != nil {
			return err
		}
		files, err := provisioning.SaveProfileFiles(s, config.Scope(scope), result, certificate)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			provisioning.ProfileArtifact
			provisioning.ProfileFiles
		}{result, files})
	}}
	cmd.Flags().StringVar(&app, "app-id", "", "application ID (defaults to project config app-id)")
	cmd.Flags().StringVar(&id, "profile-id", "", "exact Profile ID")
	cmd.MarkFlagRequired("profile-id")
	cmd.Flags().StringVar(&scope, "scope", "project", "project or global")
	cmd.Flags().StringVar(&product, "product", "", "HarmonyOS product (automatic: release for release Profiles, default for debug Profiles)")
	cmd.Flags().StringVar(&certificate, "certificate", "", "configured certificate to pin for builds (release uses the production default when configured)")
	return cmd
}
