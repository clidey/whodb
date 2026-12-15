/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/clidey/whodb/cli/internal/config"
	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/clidey/whodb/cli/internal/tui"
	"github.com/clidey/whodb/cli/pkg/analytics"
	"github.com/clidey/whodb/cli/pkg/identity"
	"github.com/clidey/whodb/cli/pkg/output"
	"github.com/clidey/whodb/cli/pkg/styles"
	"github.com/clidey/whodb/cli/pkg/updatecheck"
	"github.com/clidey/whodb/cli/pkg/version"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/term"
)

var cfgFile string
var startTUI bool

var rootCmd = &cobra.Command{
	Use:           "whodb",
	Short:         "WhoDB platform and database command-line interface",
	SilenceErrors: true,
	Long: `Sign in with whodb login. List your saved hosts with whodb status --all,
switch with whodb use, and sign out with whodb logout.

Run whodb for your current target, whodb --tui for the database terminal,
or whodb mcp setup to connect an assistant. See whodb guide for TUI shortcuts.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		profileName := viper.GetString("profile")
		if profileName != "" {
			return runWithProfile(profileName)
		}
		if !startTUI {
			return showPlatformLanding(cmd)
		}
		// Start the explicitly requested database TUI
		m := tui.NewMainModel()
		p := tea.NewProgram(m)
		finalModel, err := p.Run()
		if err != nil {
			return fmt.Errorf("error running interactive mode: %w", err)
		}
		if err := persistWorkspace(finalModel); err != nil {
			return err
		}
		return nil
	},
	PersistentPostRun: func(cmd *cobra.Command, args []string) {
		if shouldSkipStartupSideEffects() || viper.GetBool("no-update-check") || version.Version == "dev" || !term.IsTerminal(int(os.Stdout.Fd())) {
			return
		}
		if f := cmd.Flags().Lookup("format"); f != nil {
			if parsed, err := output.ParseFormat(f.Value.String()); err == nil && parsed != output.FormatTable && parsed != output.FormatAuto {
				return
			}
		}
		if result := updatecheck.Check(version.Version); result != nil {
			fmt.Fprintf(os.Stderr, "\nA new version of %s is available: %s → %s\nUpgrade URL: %s\n",
				identity.Current().CommandName,
				version.Version,
				result.LatestVersion,
				identity.Current().UpdateCheckPageURL)
		}
	},
}

func Execute() {
	defer analytics.Shutdown()
	configureRuntime()
	warnIfInvokedAsLegacyName()
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// legacyCommandName is the CLI's previous command/binary name, kept around as
// a deprecated alias so existing installs and scripts keep working.
const legacyCommandName = "whodb-cli"

// warnIfInvokedAsLegacyName prints a one-time deprecation notice to stderr
// when the binary is run under its old name (e.g. via a symlink, a stale
// install, or an npm/Docker/Homebrew alias), pointing users at the new name.
func warnIfInvokedAsLegacyName() {
	if len(os.Args) == 0 {
		return
	}
	invokedName := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if invokedName != legacyCommandName {
		return
	}
	fmt.Fprintf(os.Stderr, "Warning: %q is deprecated; use %q instead. %q will be removed in a future release.\n",
		legacyCommandName, identity.Current().CommandName, legacyCommandName)
}

// runWithProfile loads a named profile, applies its settings, and connects.
func runWithProfile(name string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("error loading config: %w", err)
	}

	profile := cfg.GetProfile(name)
	if profile == nil {
		return fmt.Errorf("profile %q not found", name)
	}

	conn, err := cfg.GetConnection(profile.Connection)
	if err != nil {
		return fmt.Errorf("profile %q references missing connection %q", name, profile.Connection)
	}

	// Apply display/query settings from the profile
	if profile.Theme != "" {
		if t := styles.GetThemeByName(profile.Theme); t != nil {
			styles.SetTheme(t)
			cfg.SetThemeName(profile.Theme)
		}
	}
	if profile.PageSize > 0 {
		cfg.SetPageSize(profile.PageSize)
	}
	if profile.TimeoutSeconds > 0 {
		cfg.Query.TimeoutSeconds = profile.TimeoutSeconds
	}

	m := tui.NewMainModelWithProfile(conn, cfg, name)
	p := tea.NewProgram(m)
	finalModel, err := p.Run()
	if err != nil {
		return fmt.Errorf("error running interactive mode: %w", err)
	}
	if err := persistWorkspace(finalModel); err != nil {
		return err
	}
	return nil
}

func persistWorkspace(model tea.Model) error {
	finalModel, ok := model.(*tui.MainModel)
	if !ok || finalModel == nil {
		return nil
	}
	if err := finalModel.PersistWorkspace(); err != nil {
		return fmt.Errorf("error saving workspace: %w", err)
	}
	return nil
}

func init() {
	cobra.OnInitialize(initConfig, initColorMode, initClientName)
	rootCmd.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		if cmd.Name() == "validate" && cmd.Parent() != nil && cmd.Parent().Name() == "setup" {
			return
		}
		if cmd == appsSyncPlanCmd && !appSyncApply {
			return
		}
		for _, name := range []string{"dry-run", "preview"} {
			if f := cmd.Flags().Lookup(name); f != nil && f.Value.String() == "true" {
				return
			}
		}
		if cmd.Name() == "__complete" {
			return
		}
		// MCP has its own opt-in and flags. Do not create a CLI identity first.
		if cmd == mcpServeCmd {
			return
		}
		initAnalytics(cmd)
	}

	// Disable Cobra's default completion command; we provide our own with install support
	rootCmd.CompletionOptions.DisableDefaultCmd = true

	rootCmd.Flags().BoolVar(&startTUI, "tui", false, "open the interactive database terminal UI")
	rootCmd.Flags().String("profile", "", "load a named connection profile")
	rootCmd.PersistentFlags().Bool("debug", false, "enable debug mode")
	rootCmd.PersistentFlags().Bool("no-color", false, "disable colored output")
	rootCmd.PersistentFlags().Bool("no-analytics", false, "disable optional usage analytics")
	rootCmd.PersistentFlags().Bool("no-update-check", false, "disable update check notifications")

	viper.BindPFlag("profile", rootCmd.Flags().Lookup("profile"))
	viper.BindPFlag("debug", rootCmd.PersistentFlags().Lookup("debug"))
	viper.BindPFlag("no-color", rootCmd.PersistentFlags().Lookup("no-color"))
	viper.BindPFlag("no-analytics", rootCmd.PersistentFlags().Lookup("no-analytics"))
	viper.BindPFlag("no-update-check", rootCmd.PersistentFlags().Lookup("no-update-check"))

	rootCmd.RegisterFlagCompletionFunc("profile", completeProfileNames)
}

// initClientName labels this process's platform requests so the hosted audit
// ledger and analytics can tell CLI traffic from browser and MCP traffic.
func initClientName() {
	platformapi.SetClientName("whodb-cli/" + version.Version)
}

func initAnalytics(cmd *cobra.Command) {
	// Skip analytics if disabled via flag or env
	if shouldSkipStartupSideEffects() || viper.GetBool("no-analytics") || os.Getenv(identity.Current().AnalyticsDisabledEnv) == "true" {
		return
	}

	// Initialize analytics (errors are silently ignored - analytics should never block CLI)
	_ = analytics.Initialize(version.Version)

	// Track CLI startup with the command being run
	analytics.TrackCLIStartup(context.Background(), startupCommandName(cmd))
}

func shouldSkipStartupSideEffects() bool {
	return isTrivialInvocation(os.Args[1:])
}

// Use the registered command name. Positional arguments and flag values can contain user data.
func startupCommandName(cmd *cobra.Command) string {
	for cmd.Parent() != nil && cmd.Parent() != rootCmd {
		cmd = cmd.Parent()
	}
	if cmd != rootCmd {
		return cmd.Name()
	}
	if startTUI || viper.GetString("profile") != "" {
		return "tui"
	}
	return "platform"
}

func isTrivialInvocation(args []string) bool {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return true
		}
	}

	switch firstNonFlagArg(args) {
	case "help", "version", "completion", "__complete", "__completeNoDesc":
		return true
	default:
		return false
	}
}

func firstNonFlagArg(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if arg == "--profile" {
			i++
			continue
		}
		if strings.HasPrefix(arg, "--profile=") {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg
	}
	return ""
}

func initColorMode() {
	if viper.GetBool("no-color") {
		styles.DisableColor()
	}
}

func initConfig() {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		configDir, err := identity.HomePath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting config directory: %v\n", err)
			os.Exit(1)
		}

		if err := os.MkdirAll(configDir, 0700); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating config directory: %v\n", err)
			os.Exit(1)
		}
		// Enforce strict permissions
		_ = os.Chmod(configDir, 0700)

		viper.AddConfigPath(configDir)
		viper.SetConfigType("yaml")
		viper.SetConfigName("config")
	}

	viper.SetEnvPrefix(identity.Current().ViperEnvPrefix)
	viper.AutomaticEnv()

	if err := viper.ReadInConfig(); err == nil {
		if viper.GetBool("debug") {
			fmt.Fprintln(os.Stderr, "Using config file:", viper.ConfigFileUsed())
		}
	}
}
