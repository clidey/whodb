/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 */

package mcp

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerMCPConfigurationResource(server *mcp.Server, opts *ServerOptions) {
	server.AddResource(&mcp.Resource{Name: "mcp-configuration", URI: "whodb://mcp/configuration", Description: "Active tool modules, access restrictions and setup instructions; contains no credentials", MIMEType: "application/json"}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource("whodb://mcp/configuration", mcpConfiguration(opts))
	})
}

func localInstructions(opts *ServerOptions) string {
	filters := ToolEnablement{ToolProfile: opts.ToolProfile, EnabledTools: opts.EnabledTools, DisabledTools: opts.DisabledTools}
	lines := []string{"WhoDB MCP works without installed skills or shell access. Use tools/list for the active catalog and whodb://mcp/configuration for settings."}
	if opts.PlatformEnabled {
		lines = append(lines, "Pass workspace {host, org, project} on platform calls. See whodb://platform/tool-guide for available workflows.")
		if filters.isToolEnabled("whodb_platform_session_use") {
			lines = append(lines, "Select a default workspace for this chat with whodb_platform_session_use. An explicit workspace overrides it for that call.")
		}
		if filters.isToolEnabled("whodb_platform_setup_status") {
			lines = append(lines, "Start with whodb_platform_setup_status to check login and workspace.")
		}
	}
	if opts.DatabaseEnabled || !opts.PlatformEnabled {
		lines = append(lines, "Pass the saved connection name on database calls.")
		if filters.isToolEnabled("connections") {
			lines = append(lines, "List connection names with whodb_connections.")
		}
	}
	switch {
	case opts.ReadOnly:
		lines = append(lines, "Write mode is read-only.")
	case opts.AllowWrite:
		lines = append(lines, "Writes execute immediately. Obtain approval for the exact change before calling a write tool.")
	default:
		lines = append(lines, "Review the exact write preview with the user before confirming it.")
	}
	if opts.SetupHandler != nil && filters.isToolEnabled("whodb_mcp_setup") {
		lines = append(lines, "Use whodb_mcp_setup to inspect settings, preview changes, apply the approved preview, and verify after restarting.")
	}
	lines = append(lines, "If a workflow needs a tool missing from tools/list, inspect modules, tool_profile, enabled_tools, disabled_tools and write_mode in whodb mcp setup. Review changes with the user, then reconnect.", "Never request credentials in chat. Check pagination and completeness before drawing conclusions.")
	if opts.Instructions != "" {
		lines = append(lines, opts.Instructions)
	}
	return strings.Join(lines, "\n")
}

func mcpConfiguration(opts *ServerOptions) map[string]any {
	modules := []string{}
	if opts.PlatformEnabled {
		modules = append(modules, "platform")
	}
	if opts.DatabaseEnabled || !opts.PlatformEnabled {
		modules = append(modules, "database")
	}
	result := map[string]any{
		"modules": modules, "read_only": opts.ReadOnly, "confirm_writes": opts.ConfirmWrites,
		"platform_policy": opts.PlatformPolicy, "allowed_connections": opts.AllowedConnections, "default_connection": opts.DefaultConnection,
		"tool_profile": opts.ToolProfile, "available_tool_profiles": []string{"all", "data", "functions", "workspace"},
		"enabled_tools": opts.EnabledTools, "disabled_tools": opts.DisabledTools,
		"setup_command":                          "whodb mcp setup inspect",
		"restart_required_after_settings_change": true,
		"guidance":                               localInstructions(opts),
		"targeting":                              "Platform tools use workspace {host, org, project}; database-only tools use connection. Targets apply per call, without switching shared state.",
	}
	filters := ToolEnablement{ToolProfile: opts.ToolProfile, EnabledTools: opts.EnabledTools, DisabledTools: opts.DisabledTools}
	if opts.SetupHandler != nil && filters.isToolEnabled("whodb_mcp_setup") {
		result["setup_tool"] = "whodb_mcp_setup"
	}
	return result
}
