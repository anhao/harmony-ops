// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"harmony-ops/internal/config"
	"harmony-ops/internal/connect"
)

const connectMethods = "service-account/api-client"

var credentialFlags = []struct{ kind, flag, env string }{
	{"service-account", "credentials", "HARMONY_OPS_CREDENTIALS"},
	{"api-client", "api-client", "HARMONY_OPS_API_CLIENT"},
	{"oauth-client", "oauth-client", "HARMONY_OPS_OAUTH_CLIENT"},
}

func credentialLocation(cmd *cobra.Command, methods string) (string, config.Location, error) {
	kinds := strings.Split(methods, "/")
	for i, k := range kinds {
		if k == "oauth" {
			kinds[i] = "oauth-client"
		}
	}
	for _, cr := range credentialFlags {
		value, err := cmd.Root().PersistentFlags().GetString(cr.flag)
		if err != nil {
			return "", config.Location{}, err
		}
		if value == "" {
			continue
		}
		if !slices.Contains(kinds, cr.kind) {
			return "", config.Location{}, fmt.Errorf("--%s cannot authenticate this command; supported credentials: %s", cr.flag, strings.Join(kinds, ", "))
		}
		return cr.kind, config.Location{Source: "flag", Path: value}, nil
	}
	for _, cr := range credentialFlags {
		if slices.Contains(kinds, cr.kind) {
			if value := os.Getenv(cr.env); value != "" {
				return cr.kind, config.Location{Source: "environment", Path: value}, nil
			}
		}
	}
	store, err := config.Current()
	if err != nil {
		return "", config.Location{}, err
	}
	loc, err := store.ResolveCredentials(kinds)
	if errors.Is(err, os.ErrNotExist) {
		return "", config.Location{}, fmt.Errorf("%w; import a supported credential with harmony-ops config import %s FILE", err, kinds[0])
	}
	if err != nil {
		return "", config.Location{}, err
	}
	return strings.TrimSuffix(filepath.Base(loc.Path), ".json"), loc, nil
}

func clientFor(cmd *cobra.Command, methods string) (*connect.Client, error) {
	kind, loc, err := credentialLocation(cmd, methods)
	if err != nil {
		return nil, err
	}
	if kind == "service-account" {
		return connect.New(loc.Path)
	}
	return connect.NewAPIClient(cmd.Context(), loc.Path, kind == "oauth-client")
}
