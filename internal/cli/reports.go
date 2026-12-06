// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/reports"
)

func reportRead() *cobra.Command {
	var opts reports.Options
	var from, to, dir string
	var days int
	var compare bool
	var filters []string
	cmd := &cobra.Command{Use: "read", Short: "Download and parse UTC CSV/Excel reports and compare the preceding period", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		var err error
		opts.AppID, err = resolveAppID(opts.AppID)
		if err != nil {
			return err
		}
		if days < 1 {
			return errors.New("--days must be positive")
		}
		opts.To = time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
		if to != "" {
			opts.To, err = time.Parse(reports.Date, to)
			if err != nil {
				return err
			}
		}
		opts.From = opts.To.AddDate(0, 0, 1-days)
		if from != "" {
			opts.From, err = time.Parse(reports.Date, from)
			if err != nil {
				return err
			}
		}
		if opts.To.Before(opts.From) {
			return errors.New("start date after end date")
		}
		opts.Filters = url.Values{}
		for _, filter := range filters {
			k, v, ok := strings.Cut(filter, "=")
			if !ok || k == "" || v == "" {
				return errors.New("filter requires field=value")
			}
			opts.Filters.Add("filterCondition", k)
			opts.Filters.Add("filterConditionValue", v)
		}
		opts.Format = strings.ToUpper(opts.Format)
		client, err := clientFor(cmd, connectMethods)
		if err != nil {
			return err
		}
		result := map[string]any{"appId": opts.AppID, "kind": opts.Kind, "timezone": "UTC", "language": opts.Language}
		if opts.Kind == "users" {
			result["dimension"] = opts.Dimension
		}
		if dir != "" {
			if err = os.MkdirAll(dir, 0700); err != nil {
				return err
			}
		}
		var current map[string]int64
		for _, period := range []string{"current", "previous"} {
			if period == "previous" {
				if !compare {
					break
				}
				duration := opts.To.Sub(opts.From)
				opts.To = opts.From.AddDate(0, 0, -1)
				opts.From = opts.To.Add(-duration)
			}
			windows, err := reports.Read(cmd.Context(), client, opts)
			if err != nil {
				return err
			}
			totals := reports.Totals(windows)
			periodResult := map[string]any{"windows": windows, "totals": totals}
			result[period] = periodResult
			if dir != "" {
				var files []string
				for _, w := range windows {
					ext := "csv"
					if opts.Format == "EXCEL" {
						ext = "xlsx"
					}
					path := filepath.Join(dir, fmt.Sprintf("%s-%s-%s.%s", opts.Kind, w.From, w.To, ext))
					if err := saveOutput(path, w.Raw); err != nil {
						return err
					}
					files = append(files, path)
				}
				periodResult["files"] = files
			}
			if period == "current" {
				current = totals
			} else {
				changes := map[string]int64{}
				for k, v := range current {
					if prior, ok := totals[k]; ok {
						changes[k] = v - prior
					}
				}
				result["change"] = changes
			}
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	f := cmd.Flags()
	f.StringVar(&opts.AppID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&opts.Kind, "kind", "downloads", "downloads, users, failures or fa")
	f.StringVar(&opts.Dimension, "dimension", "account", "account or device for user analysis")
	f.StringVar(&opts.Group, "group-by", "", "Huawei report grouping")
	f.StringVar(&opts.Format, "format", "CSV", "CSV or EXCEL")
	f.StringVar(&opts.Language, "language", "zh-CN", "export language; named totals use Chinese field definitions")
	f.StringArrayVar(&filters, "filter", nil, "filter field=value, repeatable")
	f.StringVar(&from, "from", "", "first UTC date YYYYMMDD")
	f.StringVar(&to, "to", "", "last UTC date YYYYMMDD; default yesterday")
	f.IntVar(&days, "days", 7, "number of complete UTC days")
	cmd.MarkFlagsMutuallyExclusive("from", "days")
	f.BoolVar(&compare, "compare", false, "compare with preceding equally long period")
	f.StringVar(&dir, "out-dir", "", "save original exports into this directory")
	return cmd
}
