// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"harmony-ops/internal/config"
	"harmony-ops/internal/provisioning"
)

func ensureCommand() *cobra.Command {
	var csrFile, storedCert, name, id, scope string
	cmd := &cobra.Command{Use: "ensure", Short: "Reuse a matching release certificate or request the first one", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if scope != "project" && scope != "global" {
			return errors.New("scope must be project or global")
		}
		store, err := config.Current()
		if err != nil {
			return err
		}
		client, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		opts := provisioning.EnsureOptions{Name: name, ID: id}
		if csrFile != "" {
			opts.CSR, err = os.ReadFile(csrFile)
		} else {
			var loc config.Location
			loc, err = store.Resolve("certificate", storedCert)
			if err == nil {
				opts.LocalCertificate, err = os.ReadFile(loc.Path)
			}
		}
		if err != nil {
			return err
		}
		dir, err := store.Init(config.Global)
		if err != nil {
			return err
		}
		opts.StateBase = filepath.Join(dir, "release-cert-"+client.AccountRef())
		result, err := provisioning.EnsureReleaseCertificate(cmd.Context(), client, opts)
		if err != nil {
			return err
		}
		loc, err := store.SaveCertificate(config.Scope(scope), result.Certificate.ID, result.Artifact)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			provisioning.EnsuredCertificate
			File config.Location `json:"file"`
		}{result, loc})
	}}
	cmd.Flags().StringVar(&csrFile, "csr", "", "PEM signing CSR used to match a key or request the first certificate")
	cmd.Flags().StringVar(&storedCert, "certificate", "", "configured certificate filename to match exactly (default: production.cer, reuse only)")
	cmd.MarkFlagsMutuallyExclusive("certificate", "csr")
	cmd.Flags().StringVar(&id, "cert-id", "", "select a specific existing certificate; prevents creation")
	cmd.Flags().StringVar(&name, "name", "Harmony Ops Release", "name used only for a new certificate")
	cmd.Flags().StringVar(&scope, "scope", "project", "destination for the verified certificate: project or global")
	return cmd
}

func setDefaultCertificateCommand() *cobra.Command {
	var id, scope string
	cmd := &cobra.Command{Use: "set-default", Short: "Use an existing release certificate as the production default", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		store, err := config.Current()
		if err != nil {
			return err
		}
		client, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		selected, err := provisioning.SelectReleaseCertificate(cmd.Context(), client, id)
		if err != nil {
			return err
		}
		loc, err := store.Import(config.Scope(scope), "certificate", config.ProductionCertificate, selected.Artifact, true)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			provisioning.EnsuredCertificate
			File config.Location `json:"file"`
		}{selected, loc})
	}}
	cmd.Flags().StringVar(&id, "cert-id", "", "ID of an existing release certificate from cert list")
	cmd.MarkFlagRequired("cert-id")
	cmd.Flags().StringVar(&scope, "scope", "project", "where to set the default: project or global")
	return cmd
}
