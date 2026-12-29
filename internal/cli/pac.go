// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/apps"
	"harmony-ops/internal/config"
	"harmony-ops/internal/project"
)

func appPacInitCommand() *cobra.Command {
	var dataSpecs, specialAPISpecs []string
	var filePath string
	var force, dryRun, showSpec bool

	longHelp := "Generate a validated HarmonyOS pac.json5 privacy manifest file (AppScope/pac.json5 or module pac.json5).\n" +
		"When bundled into a HarmonyOS .app package (DevEco Studio 6.0.0 Beta2+), AppGallery Connect can\n" +
		"use the recommended PAC manifest to populate '隐私标签信息录入' (App Privacy Labels).\n" +
		"Official spec: https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/agc-pac\n\n" +
		"Important rule: Huawei does NOT allow dataProcess and specialAPIs to both be empty.\n" +
		"If your app collects no personal data and uses none of the 5 special APIs, omit pac.json5\n" +
		"and confirm privacy labels in AGC. Review the privacy policy separately.\n\n" +
		"Examples:\n" +
		"  harmony-ops app pac-init --spec\n" +
		"  harmony-ops app pac-init --special-api \"preferences=Access preferences data in-app\" --dry-run\n" +
		"  harmony-ops app pac-init \\\n" +
		"    --data \"Account information=App functionality;userLinked=true;tracking=false\" \\\n" +
		"    --data \"GPS location=App functionality\" \\\n" +
		"    --special-api \"User preferences APIs=Access preferences data in-app\""

	cmd := &cobra.Command{
		Use:   "pac-init",
		Short: "Generate a validated HarmonyOS pac.json5 privacy manifest (for automatic AGC privacy labels)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if showSpec {
				return encodeNoEscape(cmd, apps.PACSpecCatalog())
			}
			manifest, formatted, err := apps.BuildPACManifest(apps.PACInitOptions{
				DataSpecs:       dataSpecs,
				SpecialAPISpecs: specialAPISpecs,
			})
			if err != nil {
				return err
			}

			labelCount := 0
			for _, dp := range manifest.DataProcess {
				labelCount += len(dp.DataLabels)
			}

			targetPath := strings.TrimSpace(filePath)
			if targetPath == "" {
				if detectedPath, detErr := defaultPACPath(); detErr == nil {
					targetPath = detectedPath
				} else if !dryRun {
					return detErr
				}
			}

			if dryRun {
				return encodeNoEscape(cmd, map[string]any{
					"dryRun":           true,
					"written":          false,
					"path":             targetPath,
					"dataProcessCount": len(manifest.DataProcess),
					"dataLabelCount":   labelCount,
					"specialAPICount":  len(manifest.SpecialAPIs),
					"manifest":         manifest,
					"content":          string(formatted),
				})
			}

			if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
				return err
			}
			flags := os.O_CREATE | os.O_WRONLY | os.O_EXCL
			if force {
				flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
			}
			f, err := os.OpenFile(targetPath, flags, 0644)
			if err != nil {
				if errors.Is(err, os.ErrExist) {
					return fmt.Errorf("%s already exists (pass --force to overwrite)", targetPath)
				}
				return err
			}
			if _, writeErr := f.Write(formatted); writeErr != nil {
				_ = f.Close()
				return writeErr
			}
			if closeErr := f.Close(); closeErr != nil {
				return closeErr
			}

			return encodeNoEscape(cmd, map[string]any{
				"written":          true,
				"path":             targetPath,
				"bytes":            len(formatted),
				"dataProcessCount": len(manifest.DataProcess),
				"dataLabelCount":   labelCount,
				"specialAPICount":  len(manifest.SpecialAPIs),
				"manifest":         manifest,
			})
		},
	}

	f := cmd.Flags()
	f.StringArrayVar(&dataSpecs, "data", nil, "personal data item as 'label=purpose1,purpose2[;userLinked=true][;tracking=false]' (auto-resolves dataType; English or Chinese label)")
	f.StringArrayVar(&specialAPISpecs, "special-api", nil, "special API as 'apiType=reason1,reason2' (aliases: preferences, file-timestamp, boot-time, disk-space, keyboard)")
	f.StringVar(&filePath, "file", "", "output file path (defaults to <harmonyRoot>/AppScope/pac.json5)")
	f.BoolVar(&force, "force", false, "overwrite existing pac.json5 file")
	f.BoolVar(&dryRun, "dry-run", false, "preview generated pac.json5 JSON without writing to disk")
	f.BoolVar(&showSpec, "spec", false, "print Huawei's official pac.json5 catalog (12 dataTypes, 90 dataLabels, 7 purposes, 5 specialAPIs)")
	return cmd
}

func appPacCheckCommand() *cobra.Command {
	var filePath string
	var showSpec bool

	longHelp := "Validate a HarmonyOS pac.json5 privacy manifest file offline against Huawei's official agc-pac schema.\n" +
		"Checks JSON5 syntax, top-level keys, non-empty constraint (dataProcess / specialAPIs),\n" +
		"12 official dataTypes, 90 dataLabels (and dataType ownership), 7 purposes, and 5 specialAPIs + reasons.\n" +
		"Official spec: https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/agc-pac\n\n" +
		"Examples:\n" +
		"  harmony-ops app pac-check\n" +
		"  harmony-ops app pac-check --file AppScope/pac.json5\n" +
		"  harmony-ops app pac-check --spec"

	cmd := &cobra.Command{
		Use:   "pac-check",
		Short: "Validate a HarmonyOS pac.json5 privacy manifest offline against Huawei's official spec",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if showSpec {
				return encodeNoEscape(cmd, apps.PACSpecCatalog())
			}
			targetPath := strings.TrimSpace(filePath)
			if targetPath == "" {
				var err error
				targetPath, err = defaultPACPath()
				if err != nil {
					return err
				}
			}
			res, err := apps.ValidatePACFile(targetPath)
			if err != nil {
				return err
			}
			if !res.Valid {
				return fmt.Errorf("invalid pac.json5 (%s): %s", targetPath, strings.Join(res.Errors, "; "))
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(res)
		},
	}

	f := cmd.Flags()
	f.StringVar(&filePath, "file", "", "path to pac.json5 (defaults to <harmonyRoot>/AppScope/pac.json5)")
	f.BoolVar(&showSpec, "spec", false, "print Huawei's official pac.json5 catalog as JSON")
	return cmd
}

func defaultPACPath() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	var customDir string
	if store, storeErr := config.Current(); storeErr == nil {
		if ps, loadErr := store.LoadProjectSettings(); loadErr == nil {
			customDir = ps.HarmonyDir
		}
	}
	info, detErr := project.Detect(cwd, customDir)
	if detErr != nil {
		return "", detErr
	}
	if !info.Detected || info.HarmonyRoot == "" {
		return "", errors.New("no HarmonyOS project detected; pass --file <path/to/pac.json5> or run inside your project root")
	}
	return filepath.Join(info.HarmonyRoot, "AppScope", "pac.json5"), nil
}
