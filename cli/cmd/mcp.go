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
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/clidey/whodb/cli/internal/config"
	platformapi "github.com/clidey/whodb/cli/internal/platform"
	whodbmcp "github.com/clidey/whodb/cli/pkg/mcp"
	"github.com/clidey/whodb/cli/pkg/version"
	"github.com/clidey/whodb/core/src/auditlog"
)

// security flags
var (
	mcpAllowDrop           bool
	mcpSecurity            string
	mcpTimeout             time.Duration
	mcpMaxRows             int
	mcpAllowMultiStatement bool
	mcpSafeMode            bool
)

// transport flags
var (
	mcpTransport string
	mcpHost      string
	mcpPort      int
	mcpAuthToken string
)

// platform flags
var (
	mcpPlatform        bool
	mcpDatabase        bool
	mcpPlatformHost    string
	mcpPlatformOrg     string
	mcpPlatformProject string
)

// tool enablement flags
var (
	mcpToolProfile   string
	mcpEnabledTools  []string
	mcpDisabledTools []string
)

// connection scoping flags
var mcpConnection string
var mcpAllowedConnections []string

// analytics flags
var mcpNoAnalytics bool
var mcpPlatformPolicy string

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Model Context Protocol server",
	Long: `Run WhoDB as an MCP (Model Context Protocol) server.

MCP enables AI assistants like Claude to interact with your databases
through a standardized protocol.`,
}

var mcpServeCmd = &cobra.Command{
	Use:           "serve",
	Short:         "Start the MCP server",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.NoArgs,
	Long: `Serve the modules and access settings saved by whodb mcp setup.
Use the same launcher for platform workspaces, direct databases, or both.

The default transport is stdio. HTTP serves /mcp and /health on the listener
address. Use WHODB_MCP_AUTH_TOKEN to require a bearer token for HTTP requests.

Writes require confirmation by default. Use --write-mode to override the saved
mode for this process. --safe-mode combines read-only access and strict SQL
validation. Use --platform-host for a platform URL and --listen for an HTTP
bind address. Run whodb mcp setup inspect for saved targets and restrictions.`,
	Example: `  whodb mcp serve
  whodb mcp serve --database --write-mode read-only --allowed-connections reporting
  whodb mcp serve --transport http --listen localhost --port 3000`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Create context with signal handling
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		settings, err := configureMCPMode(cmd)
		if err != nil {
			return err
		}
		if err := configureMCPPlatformScope(settings.DefaultWorkspace); err != nil {
			return err
		}

		// Handle shutdown signals
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sigChan
			cancel()
		}()

		// Initialise optional analytics only after MCP flags have been parsed.
		_ = whodbmcp.InitializeAnalytics(&whodbmcp.AnalyticsConfig{
			Enabled:    !mcpNoAnalytics,
			AppVersion: version.Version,
		})
		defer whodbmcp.ShutdownAnalytics()
		platformapi.SetClientName("whodb-cli-mcp/" + version.Version)
		// Local NDJSON audit trail for database-mode statements when
		// WHODB_AUDIT_LOG_FILE is set; a no-op otherwise.
		defer auditlog.Initialize()()

		// Determine mode based on flags
		// Default: confirm-writes (human-in-the-loop)
		readOnly := settings.WriteMode == "read-only"
		confirmWrites := settings.WriteMode == "confirm" // Default: confirm-writes enabled
		securityLevel := mcpSecurity

		if mcpSafeMode {
			// Safe mode: read-only + strict security
			readOnly = true
			confirmWrites = false
			securityLevel = "strict"
		}

		policy := (*whodbmcp.PlatformPolicy)(settings.PlatformPolicy)
		// Build server options from flags
		opts := &whodbmcp.ServerOptions{
			ReadOnly:            readOnly,
			ConfirmWrites:       confirmWrites,
			AllowWrite:          settings.WriteMode == "allow",
			SecurityLevel:       whodbmcp.SecurityLevel(securityLevel),
			QueryTimeout:        mcpTimeout,
			MaxRows:             mcpMaxRows,
			AllowMultiStatement: mcpAllowMultiStatement,
			AllowDrop:           mcpAllowDrop,
			ToolProfile:         settings.ToolProfile,
			EnabledTools:        settings.EnabledTools,
			DisabledTools:       settings.DisabledTools,
			DefaultConnection:   settings.DefaultConnection,
			AllowedConnections:  settings.AllowedConnections,
			PlatformEnabled:     mcpPlatform,
			DatabaseEnabled:     settings.HasModule("database"),
			PlatformPolicy:      policy,
		}

		opts.SetupHandler = mcpSetupHandler(settings)
		server := whodbmcp.NewServer(opts)

		// Determine security mode name for tracking
		securityModeName := "confirm-writes"
		if mcpSafeMode {
			securityModeName = "safe-mode"
		} else if settings.WriteMode == "read-only" {
			securityModeName = "read-only"
		} else if settings.WriteMode == "allow" {
			securityModeName = "allow-write"
		}

		// Track server start
		whodbmcp.TrackServerStart(ctx, mcpTransport, securityModeName, map[string]any{
			"enabled_tools":  mcpEnabledTools,
			"disabled_tools": mcpDisabledTools,
			"security_level": securityLevel,
			"platform":       mcpPlatform,
		})

		// Run with selected transport
		switch whodbmcp.TransportType(mcpTransport) {
		case whodbmcp.TransportHTTP:
			authToken := mcpAuthToken
			if authToken == "" {
				authToken = os.Getenv("WHODB_MCP_AUTH_TOKEN")
			}
			return whodbmcp.RunHTTP(ctx, server, &whodbmcp.HTTPOptions{
				Host:      mcpHost,
				Port:      mcpPort,
				AuthToken: authToken,
			}, opts.Logger)
		default:
			return whodbmcp.Run(ctx, server)
		}
	},
}

func init() {
	rootCmd.AddCommand(mcpCmd)
	mcpCmd.AddCommand(mcpServeCmd)

	// Security flags
	mcpServeCmd.Flags().BoolVar(&mcpSafeMode, "safe-mode", false,
		"Enable safe mode (read-only + strict security) for demos and playgrounds")
	mcpServeCmd.Flags().BoolVar(&mcpAllowDrop, "allow-drop", false,
		"Allow DROP/TRUNCATE when writes are enabled")
	mcpServeCmd.Flags().StringVar(&mcpSecurity, "security", "standard",
		"Security level: strict, standard, or minimal")

	// Query limits
	mcpServeCmd.Flags().DurationVar(&mcpTimeout, "timeout", 30*time.Second,
		"Query timeout duration")
	mcpServeCmd.Flags().IntVar(&mcpMaxRows, "max-rows", 0,
		"Limit rows returned per query (0 = unlimited, default)")
	mcpServeCmd.Flags().BoolVar(&mcpAllowMultiStatement, "allow-multi-statement", false,
		"Allow multiple SQL statements in one query (security risk)")

	// Transport flags
	mcpServeCmd.Flags().StringVar(&mcpTransport, "transport", "stdio",
		"Transport type: stdio (default) or http")
	mcpServeCmd.Flags().String("write-mode", "", "write access: confirm, read-only or allow")
	mcpServeCmd.Flags().StringVar(&mcpHost, "listen", "localhost", "HTTP listener bind address")

	mcpServeCmd.Flags().IntVar(&mcpPort, "port", 3000,
		"Port to listen on (only used with --transport=http)")
	mcpServeCmd.Flags().StringVar(&mcpAuthToken, "auth-token", "",
		"Require this bearer token on HTTP requests (can also set WHODB_MCP_AUTH_TOKEN); required when binding outside localhost")

	// Platform flags
	mcpServeCmd.Flags().StringVar(&mcpPlatformPolicy, "platform-policy", "", "JSON file restricting platform hosts/workspaces and read-only targets")
	mcpServeCmd.Flags().BoolVar(&mcpPlatform, "platform", true,
		"Compatibility alias: platform MCP is now the default")
	mcpServeCmd.Flags().BoolVar(&mcpDatabase, "database", false, "connect directly to databases without a WhoDB platform server")
	mcpServeCmd.Flags().StringVar(&mcpPlatformHost, "platform-host", "",
		"Hosted platform URL for this MCP process (or WHODB_PLATFORM_SESSION_HOST)")
	mcpServeCmd.Flags().StringVar(&mcpPlatformOrg, "platform-org", "",
		"Hosted organization id, slug, or name for this MCP process (or WHODB_PLATFORM_SESSION_ORG)")
	mcpServeCmd.Flags().StringVar(&mcpPlatformProject, "platform-project", "",
		"Hosted project id, slug, or name for this MCP process (or WHODB_PLATFORM_SESSION_PROJECT)")

	// Tool enablement flags
	mcpServeCmd.Flags().StringVar(&mcpToolProfile, "tool-profile", "", "Focus discovery: all, data, functions, workspace (permissions unchanged)")
	mcpServeCmd.Flags().StringSliceVar(&mcpEnabledTools, "tools", nil,
		"Comma-separated tool names to enable (default: all); platform uses full whodb_platform_* names, database-only uses names such as query, schemas")
	mcpServeCmd.Flags().StringSliceVar(&mcpDisabledTools, "disable-tools", nil,
		"Comma-separated tool names to disable (takes precedence over --tools)")

	// Connection scoping
	mcpServeCmd.Flags().StringVar(&mcpConnection, "default-connection", "",
		"Default connection to use when not specified (does not restrict access)")
	mcpServeCmd.Flags().StringSliceVar(&mcpAllowedConnections, "allowed-connections", nil,
		"Comma-separated list of connections to allow (restricts access, first one becomes default)")

	// Analytics flags
	mcpServeCmd.Flags().BoolVar(&mcpNoAnalytics, "no-analytics", false,
		"Disable optional usage analytics (can also set WHODB_MCP_ANALYTICS_DISABLED=true)")

	_ = mcpServeCmd.RegisterFlagCompletionFunc("write-mode", cobra.FixedCompletions([]string{"confirm", "read-only", "allow"}, cobra.ShellCompDirectiveNoFileComp))
	mcpServeCmd.MarkFlagsMutuallyExclusive("write-mode", "safe-mode")
	mcpServeCmd.RegisterFlagCompletionFunc("default-connection", completeConnectionNames)
	mcpServeCmd.RegisterFlagCompletionFunc("allowed-connections", completeConnectionNames)
	mcpServeCmd.RegisterFlagCompletionFunc("transport", completeMCPTransports)
	mcpServeCmd.RegisterFlagCompletionFunc("security", completeMCPSecurityLevels)
}

func configureMCPPlatformScope(defaults ...*config.MCPWorkspace) error {
	if !mcpPlatform {
		if mcpPlatformHost != "" || mcpPlatformOrg != "" || mcpPlatformProject != "" {
			return fmt.Errorf("--platform-host, --platform-org, and --platform-project cannot be used with --database")
		}
		return nil
	}
	values := map[string]string{
		platformapi.SessionHostEnv:    mcpPlatformHost,
		platformapi.SessionOrgEnv:     mcpPlatformOrg,
		platformapi.SessionProjectEnv: mcpPlatformProject,
	}
	hasOverride := false
	for key, value := range values {
		if strings.TrimSpace(value) != "" || strings.TrimSpace(os.Getenv(key)) != "" {
			hasOverride = true
		}
	}
	if !hasOverride && len(defaults) > 0 && defaults[0] != nil {
		target := defaults[0]
		values[platformapi.SessionHostEnv] = target.Host
		values[platformapi.SessionOrgEnv] = target.Org
		values[platformapi.SessionProjectEnv] = target.Project
	}
	for key, value := range values {
		if strings.TrimSpace(value) != "" {
			if err := os.Setenv(key, strings.TrimSpace(value)); err != nil {
				return fmt.Errorf("set hosted platform session scope: %w", err)
			}
		}
	}
	return platformapi.SessionScopeFromEnvironment().Validate()
}

func configureMCPMode(cmd *cobra.Command) (config.MCPSettings, error) {
	settings, err := effectiveMCPSettings(cmd)
	if err != nil {
		return settings, err
	}
	mcpPlatform = settings.HasModule("platform")
	if cmd.Flags().Changed("platform") {
		fmt.Fprintln(cmd.ErrOrStderr(), "--platform is no longer necessary on a fresh installation. It selects platform tools only. Use whodb mcp setup to save module choices.")
	}
	return settings, nil
}
