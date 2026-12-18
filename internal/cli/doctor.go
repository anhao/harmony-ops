// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"harmony-ops/internal/channels/hmapp"
	"harmony-ops/internal/config"
	"harmony-ops/internal/doctor"
	"harmony-ops/internal/provisioning"
	"harmony-ops/internal/release"
	"harmony-ops/internal/skill"
)

func doctorCommand() *cobra.Command {
	var verify bool
	var explicitAppID string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Inspect project framework, credentials, signing expiry, and AI Skill status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := config.Current()
			if err != nil {
				return err
			}
			exe, _ := os.Executable()
			if resolved, err := filepath.EvalSymlinks(exe); err == nil {
				exe = resolved
			}

			creds := make([]doctor.CredentialCheck, 0, len(credentialFlags))
			for _, cr := range credentialFlags {
				_, loc, cerr := credentialLocation(cmd, cr.kind)
				if errors.Is(cerr, fs.ErrNotExist) {
					creds = append(creds, doctor.CredentialCheck{Kind: cr.kind, Configured: false})
					continue
				}
				if cerr != nil {
					creds = append(creds, doctor.CredentialCheck{Kind: cr.kind, Configured: false, Error: cerr.Error()})
					continue
				}
				valErr := doctor.ValidateCredentialFile(cr.kind, loc.Path)
				item := doctor.CredentialCheck{
					Kind:       cr.kind,
					Configured: true,
					Source:     loc.Source,
					Path:       loc.Path,
				}
				if valErr != nil {
					item.Error = valErr.Error()
				}
				creds = append(creds, item)
			}

			var skillMgr *skill.Manager
			if mgr, err := skill.Default(); err == nil {
				skillMgr = &mgr
			}

			report := doctor.Run(doctor.Options{
				Root:       filepath.Dir(store.ProjectDir),
				Store:      store,
				SkillMgr:   skillMgr,
				Executable: exe,
				Creds:      creds,
			})

			// Optional third-party community channel check (silent when unused).
			hmStore := hmapp.TokenStore{ProjectDir: store.ProjectDir, GlobalDir: store.GlobalDir}
			if hmLoc, hmErr := hmStore.Resolve(); hmErr == nil {
				exp := hmLoc.Session.ExpiresAt
				refExp := hmLoc.Session.RefreshExpiresAt
				status := "ok"
				if !refExp.IsZero() && refExp.Before(time.Now().UTC()) {
					status = "expired"
				}
				ch := doctor.ChannelCheck{
					Channel:          "hmapp",
					Configured:       true,
					Scope:            string(hmLoc.Scope),
					Path:             hmLoc.Path,
					BaseURL:          hmLoc.Session.BaseURL,
					Username:         hmLoc.Session.User.Username,
					ExpiresAt:        &exp,
					RefreshExpiresAt: &refExp,
					Status:           status,
				}
				report.Channels = append(report.Channels, ch)
				if verify {
					hmClient := hmapp.NewClient("", hmStore)
					if me, meErr := hmClient.Me(cmd.Context()); meErr != nil {
						report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "hmapp", Check: "hmapp whoami", Status: "error", Detail: meErr.Error()})
					} else {
						report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "hmapp", Check: "hmapp whoami", Status: "ok", Detail: "user " + me.User.Username})
					}
				}
			} else if !errors.Is(hmErr, fs.ErrNotExist) {
				report.Channels = append(report.Channels, doctor.ChannelCheck{
					Channel:    "hmapp",
					Configured: false,
					Status:     "error",
					Error:      hmErr.Error(),
				})
				report.Warnings = append(report.Warnings, "hmapp token error: "+hmErr.Error())
			}

			if verify {
				appID := explicitAppID
				if appID == "" {
					appID = report.Project.Settings.AppID
				}
				for _, c := range creds {
					if !c.Configured || c.Error != "" {
						continue
					}
					switch c.Kind {
					case "service-account":
						client, err := clientFor(cmd, "service-account")
						if err != nil {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "service-account", Check: "cert list", Status: "error", Detail: err.Error()})
							continue
						}
						certs, err := provisioning.ListReleaseCertificates(cmd.Context(), client)
						if err != nil {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "service-account", Check: "cert list", Status: "error", Detail: err.Error()})
						} else {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "service-account", Check: "cert list", Status: "ok", Detail: fmt.Sprintf("%d release certificate(s)", len(certs))})
						}
					case "api-client":
						if appID == "" {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "api-client", Check: "release status", Status: "skipped", Detail: "pass --app-id or set project app-id to verify api-client"})
							continue
						}
						client, err := clientFor(cmd, "api-client")
						if err != nil {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "api-client", Check: "release status", Status: "error", Detail: err.Error()})
							continue
						}
						if _, err := release.Read(cmd.Context(), client, appID); err != nil {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "api-client", Check: "release status", Status: "error", Detail: err.Error()})
						} else {
							report.Verify = append(report.Verify, doctor.VerifyCheck{Credential: "api-client", Check: "release status", Status: "ok", Detail: "appId " + appID + " accessible"})
						}
					}
				}
			}

			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	cmd.Flags().BoolVar(&verify, "verify", false, "Run read-only Huawei Connect API probes with configured credentials")
	cmd.Flags().StringVar(&explicitAppID, "app-id", "", "Application ID for online --verify checks (defaults to project config app-id)")
	return cmd
}
