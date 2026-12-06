package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"harmony-ops/internal/config"
	"harmony-ops/internal/connect"
)

func configCommand() *cobra.Command {
	var scope, name string
	var replace bool
	group := &cobra.Command{Use: "config", Short: "Store and locate credentials and signing assets"}
	init := &cobra.Command{Use: "init", Short: "Initialize a local configuration directory", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		store, err := config.Current()
		if err != nil {
			return err
		}
		path, err := store.Init(config.Scope(scope))
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(config.Location{Source: scope, Path: path})
	}}
	imp := &cobra.Command{Use: "import <service-account|api-client|oauth-client|certificate|profile|keystore> <file>", Short: "Copy an asset into private storage", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		store, err := config.Current()
		if err != nil {
			return err
		}
		kind, file := args[0], args[1]
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return errors.New("asset file is empty")
		}
		assetName := name
		if kind == "service-account" {
			if _, err = connect.FromCredentials(data); err != nil {
				return err
			}
		} else if kind == "api-client" || kind == "oauth-client" {
			var fields struct {
				ID     string `json:"client_id"`
				Secret string `json:"client_secret"`
				Token  string `json:"access_token"`
			}
			if json.Unmarshal(data, &fields) != nil || (kind == "api-client" && (fields.ID == "" || fields.Secret == "")) || (kind == "oauth-client" && fields.Token == "") {
				if kind == "api-client" {
					return errors.New("API Client JSON needs client_id and client_secret; download the developer-level API client credential from Huawei")
				}
				return errors.New("OAuth client JSON needs access_token")
			}
		} else if assetName == "" {
			assetName = filepath.Base(file)
		}
		loc, err := store.Import(config.Scope(scope), kind, assetName, data, replace)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(loc)
	}}
	for _, cmd := range []*cobra.Command{init, imp} {
		cmd.Flags().StringVar(&scope, "scope", "project", "storage scope: project or global")
	}
	imp.Flags().StringVar(&name, "name", "", "filename to store (certificate, profile or keystore)")
	imp.Flags().BoolVar(&replace, "replace", false, "replace an existing asset")
	resolve := &cobra.Command{Use: "resolve <service-account|api-client|oauth-client|certificate|profile|keystore> [name]", Short: "Show the selected source and path as JSON", Args: cobra.RangeArgs(1, 2), RunE: func(cmd *cobra.Command, args []string) error {
		var loc config.Location
		var err error
		if args[0] == "service-account" || args[0] == "api-client" || args[0] == "oauth-client" {
			if len(args) != 1 {
				return errors.New("credential kinds take no filename")
			}
			_, loc, err = credentialLocation(cmd, args[0])
		} else {
			store, e := config.Current()
			if e != nil {
				return e
			}
			assetName := ""
			if len(args) == 2 {
				assetName = args[1]
			}
			loc, err = store.Resolve(args[0], assetName)
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(loc)
	}}
	group.AddCommand(init, imp, resolve)
	return group
}
