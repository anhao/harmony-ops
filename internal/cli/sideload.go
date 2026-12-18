// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"harmony-ops/internal/config"
	"harmony-ops/internal/project"
	"harmony-ops/internal/sideload"
)

func signToolFlag(cmd *cobra.Command, jar *string) {
	cmd.Flags().StringVar(jar, "sign-tool", "", "path to SDK hap-sign-tool.jar (defaults to DEVECO_SDK_HOME/default/openharmony/toolchains/lib)")
}

func sideloadGroup() *cobra.Command {
	group := &cobra.Command{
		Use: "sideload", GroupID: groupCore,
		Short: "Build and prepare Developer ID installers for HarmonyOS PC (2in1)",
		Long: "Local installation on HarmonyOS PC (API 26.0.1+). No AGC credentials or uploads.\n" +
			"After verification, open the .app on the PC and confirm in the system installer.\n" +
			"For optional open-source distribution, see hmapp submit --sideload --help.",
	}
	var product, hvigor, output, buildJar string
	plan := func() (sideload.Plan, error) {
		s, err := config.Current()
		if err != nil {
			return sideload.Plan{}, err
		}
		settings, err := s.LoadProjectSettings()
		if err != nil {
			return sideload.Plan{}, err
		}
		info, err := project.Detect(filepath.Dir(s.ProjectDir), settings.HarmonyDir)
		if err != nil {
			return sideload.Plan{}, err
		}
		return sideload.Check(info, product)
	}
	check := &cobra.Command{
		Use: "check", Short: "Check 2in1, installerMode and Developer ID signing materials offline", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := plan()
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, p)
		},
	}
	build := &cobra.Command{
		Use: "build", Short: "Run Hvigor assembleApp in a trusted project and verify the new release .app", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := plan()
			if err != nil {
				return err
			}
			pkg, err := p.Build(cmd.Context(), hvigor, output, buildJar)
			if err != nil {
				return err
			}
			return encodeNoEscape(cmd, pkg)
		},
	}
	for _, cmd := range []*cobra.Command{check, build} {
		cmd.Flags().StringVar(&product, "product", "default", "product in build-profile.json5")
	}
	build.Flags().StringVar(&hvigor, "hvigorw", "hvigorw", "Hvigor executable on PATH or path to a trusted wrapper")
	build.Flags().StringVar(&output, "file", "", "expected .app output path (default: detect in build/outputs/<product>)")
	signToolFlag(build, &buildJar)

	var file, to, jar string
	install := &cobra.Command{
		Use: "install", Short: "Verify a PC installer, optionally copy it and return on-device installation steps", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pkg, err := sideload.Verify(cmd.Context(), file, jar)
			if err != nil {
				return err
			}
			if to != "" {
				pkg.File, err = pkg.CopyTo(to)
				if err != nil {
					return err
				}
			}
			return encodeNoEscape(cmd, struct {
				sideload.Package
				Status string   `json:"status"`
				Steps  []string `json:"steps"`
			}{pkg, "awaiting_user_install", []string{
				"将 .app 传至鸿蒙 PC（2in1，API 26.0.1 或更高版本）。",
				"首次安装时，在设置 → 隐私和安全 → 高级中允许来自非应用市场的应用。",
				"双击 .app，核对开发者、包名和版本，按系统安装器提示确认，完成后启动应用验证。",
			}})
		},
	}
	install.Flags().StringVar(&file, "file", "", "signed local installer .app")
	install.MarkFlagRequired("file")
	install.Flags().StringVar(&to, "to", "", "copy verified installer to an existing directory without overwriting")
	signToolFlag(install, &jar)
	group.AddCommand(check, build, install)
	return group
}
