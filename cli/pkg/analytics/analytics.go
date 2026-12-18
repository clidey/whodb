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

// Package analytics provides PostHog analytics for the WhoDB CLI.
// Optional product reporting requires explicit permission before client or ID creation.
package analytics

import (
	"context"
	"os"
	"sync"
	"time"

	cliconfig "github.com/clidey/whodb/cli/internal/config"
	"github.com/clidey/whodb/cli/pkg/identity"
	"github.com/clidey/whodb/core/src/analytics"
	"github.com/clidey/whodb/core/src/env"
)

var (
	initialized bool
	initMu      sync.Mutex
	cliVersion  string
)

// Initialize sets up reporting only for CLI installations that opted in.
func Initialize(version string) error {
	return initialize(version, os.Getenv(identity.Current().ViperEnvPrefix+"_ANALYTICS_ENABLED") == "true")
}

// InitializeMCP applies the MCP-specific opt-in separately from CLI usage.
func InitializeMCP(version string) error {
	return initialize(version, os.Getenv("WHODB_MCP_ANALYTICS_ENABLED") == "true")
}

func initialize(version string, optedIn bool) error {
	initMu.Lock()
	defer initMu.Unlock()

	if initialized {
		return nil
	}

	cliVersion = version

	// Check if disabled via environment variable
	if !optedIn || os.Getenv(identity.Current().AnalyticsDisabledEnv) == "true" {
		return nil
	}

	if err := analytics.Initialize(analytics.Config{
		APIKey:             env.PosthogAPIKey,
		Host:               env.PosthogHost,
		Environment:        "cli",
		AppVersion:         version,
		Edition:            identity.Current().Edition,
		Source:             "cli",
		SuppressClientLogs: true,
	}); err != nil {
		return err
	}

	// The pseudonymous installation ID is created only after explicit opt-in.
	installID := cliconfig.InstallID()
	if installID == "" {
		analytics.Shutdown()
		return nil
	}
	analytics.SetDistinctIDResolver(func(context.Context) string { return installID })
	analytics.SetEnabled(true)
	initialized = true
	return nil
}

// Shutdown flushes pending events and closes the analytics client.
func Shutdown() {
	initMu.Lock()
	defer initMu.Unlock()
	initialized = false
	analytics.Shutdown()
}

// SetEnabled enables or disables analytics at runtime.
func SetEnabled(enabled bool) {
	analytics.SetEnabled(enabled)
}

// IsEnabled returns whether analytics are currently active.
func IsEnabled() bool {
	return analytics.Enabled()
}

// baseProps returns common properties included in all events. Source and
// edition are stamped centrally by the core analytics package.
func baseProps() map[string]any {
	return map[string]any{
		"cli_version":    cliVersion,
		"client_type":    "cli",
		"execution_mode": "command",
	}
}

// mergeProps merges additional properties with base props.
func mergeProps(additional map[string]any) map[string]any {
	props := baseProps()
	for k, v := range additional {
		props[k] = v
	}
	if durationMs, ok := props["duration_ms"].(int64); ok && durationMs >= 0 {
		duration := time.Duration(durationMs) * time.Millisecond
		props["duration_bucket"] = analytics.DurationBucket(duration)
		props["slow"] = duration >= 3*time.Second
	}
	for _, key := range []string{"row_count", "column_count", "schema_count", "table_count", "query_count"} {
		if count, ok := props[key].(int); ok && count >= 0 {
			props[key+"_bucket"] = analytics.CountBucket(int64(count))
		}
	}
	if success, ok := props["success"].(bool); ok {
		props["outcome"] = "failure"
		if success {
			props["outcome"] = "success"
			if props["confirmation_required"] == true {
				props["outcome"] = "confirmation_required"
			}
		}
	}
	// Keep command outcomes independent of operational logs and person profiles.
	delete(props, "request_id")
	delete(props, "timestamp")
	props["$geoip_disable"] = true
	props["$process_person_profile"] = false
	return props
}

// ─────────────────────────────────────────────────────────────────────────────
// CLI Startup & Session Events
// ─────────────────────────────────────────────────────────────────────────────

// TrackCLIStartup captures CLI invocation (called once at startup).
func TrackCLIStartup(ctx context.Context, command string) {
	analytics.Capture(ctx, "cli.startup", mergeProps(map[string]any{
		"command":   command,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}))
}

// TrackSessionStart captures interactive TUI session start.
func TrackSessionStart(ctx context.Context, dbType string) {
	analytics.Capture(ctx, "cli.session.start", mergeProps(map[string]any{
		"db_type":   dbType,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}))
}

// TrackSessionEnd captures interactive TUI session end.
func TrackSessionEnd(ctx context.Context, dbType string, durationSec int64, queryCount int) {
	analytics.Capture(ctx, "cli.session.end", mergeProps(map[string]any{
		"db_type":      dbType,
		"duration_sec": durationSec,
		"query_count":  queryCount,
	}))
}

// ─────────────────────────────────────────────────────────────────────────────
// Connection Events
// ─────────────────────────────────────────────────────────────────────────────

// TrackConnectAttempt captures a connection attempt.
func TrackConnectAttempt(ctx context.Context, dbType string) {
	analytics.Capture(ctx, "cli.connect.attempt", mergeProps(map[string]any{
		"db_type": dbType,
	}))
}

// TrackConnectSuccess captures a successful connection.
func TrackConnectSuccess(ctx context.Context, dbType string, durationMs int64) {
	analytics.Capture(ctx, "cli.connect.success", mergeProps(map[string]any{
		"db_type":     dbType,
		"success":     true,
		"duration_ms": durationMs,
	}))
}

// TrackConnectError captures a connection failure.
func TrackConnectError(ctx context.Context, dbType string, errorType string, durationMs int64) {
	analytics.Capture(ctx, "cli.connect.error", mergeProps(map[string]any{
		"db_type":     dbType,
		"success":     false,
		"error_type":  errorType,
		"error_code":  errorType,
		"duration_ms": durationMs,
	}))
}

// TrackConnectionAdd captures adding a saved connection.
func TrackConnectionAdd(ctx context.Context, dbType string) {
	analytics.Capture(ctx, "cli.connections.add", mergeProps(map[string]any{
		"db_type": dbType,
	}))
}

// TrackConnectionRemove captures removing a saved connection.
func TrackConnectionRemove(ctx context.Context) {
	analytics.Capture(ctx, "cli.connections.remove", mergeProps(nil))
}

// TrackConnectionTest captures testing a connection.
func TrackConnectionTest(ctx context.Context, dbType string, success bool, durationMs int64) {
	analytics.Capture(ctx, "cli.connections.test", mergeProps(map[string]any{
		"db_type":     dbType,
		"success":     success,
		"duration_ms": durationMs,
	}))
}

// ─────────────────────────────────────────────────────────────────────────────
// Query Events
// ─────────────────────────────────────────────────────────────────────────────

// TrackQueryExecute captures query execution.
func TrackQueryExecute(ctx context.Context, dbType string, statementType string, success bool, durationMs int64, rowCount int, props map[string]any) {
	eventProps := map[string]any{
		"db_type":        dbType,
		"statement_type": statementType,
		"success":        success,
		"duration_ms":    durationMs,
		"row_count":      rowCount,
	}
	for k, v := range props {
		eventProps[k] = v
	}
	analytics.Capture(ctx, "cli.query.execute", mergeProps(eventProps))
}

// TrackQueryError captures query failure with optional execution context.
func TrackQueryError(ctx context.Context, dbType string, errorType string, durationMs int64, properties ...map[string]any) {
	eventProps := map[string]any{
		"db_type":     dbType,
		"success":     false,
		"error_type":  errorType,
		"error_code":  errorType,
		"duration_ms": durationMs,
	}
	for _, props := range properties {
		for key, value := range props {
			eventProps[key] = value
		}
	}
	analytics.Capture(ctx, "cli.query.error", mergeProps(eventProps))
}

// ─────────────────────────────────────────────────────────────────────────────
// Schema Exploration Events
// ─────────────────────────────────────────────────────────────────────────────

// TrackSchemasListed captures schema listing.
func TrackSchemasListed(ctx context.Context, dbType string, schemaCount int, durationMs int64) {
	analytics.Capture(ctx, "cli.schemas.list", mergeProps(map[string]any{
		"db_type":      dbType,
		"schema_count": schemaCount,
		"duration_ms":  durationMs,
	}))
}

// TrackTablesListed captures table listing.
func TrackTablesListed(ctx context.Context, dbType string, tableCount int, durationMs int64) {
	analytics.Capture(ctx, "cli.tables.list", mergeProps(map[string]any{
		"db_type":     dbType,
		"table_count": tableCount,
		"duration_ms": durationMs,
	}))
}

// TrackColumnsListed captures column listing.
func TrackColumnsListed(ctx context.Context, dbType string, columnCount int, durationMs int64) {
	analytics.Capture(ctx, "cli.columns.list", mergeProps(map[string]any{
		"db_type":      dbType,
		"column_count": columnCount,
		"duration_ms":  durationMs,
	}))
}

// ─────────────────────────────────────────────────────────────────────────────
// Export Events
// ─────────────────────────────────────────────────────────────────────────────

// TrackExport captures data export.
func TrackExport(ctx context.Context, dbType string, format string, rowCount int, durationMs int64) {
	analytics.Capture(ctx, "cli.export.execute", mergeProps(map[string]any{
		"db_type":     dbType,
		"format":      format,
		"row_count":   rowCount,
		"duration_ms": durationMs,
	}))
}

// ─────────────────────────────────────────────────────────────────────────────
// MCP Events (re-exported for convenience)
// ─────────────────────────────────────────────────────────────────────────────

// TrackMCPServerStart captures MCP server start.
func TrackMCPServerStart(ctx context.Context, transport string, securityMode string, props map[string]any) {
	eventProps := map[string]any{
		"client_type":    "mcp",
		"execution_mode": "mcp",
		"transport":      transport,
		"security_mode":  securityMode,
		"timestamp":      time.Now().UTC().Format(time.RFC3339),
	}
	for k, v := range props {
		eventProps[k] = v
	}
	analytics.Capture(ctx, "mcp.server.start", mergeProps(eventProps))
}

// TrackMCPToolCall captures MCP tool invocation.
func TrackMCPToolCall(ctx context.Context, toolName string, requestID string, success bool, durationMs int64, props map[string]any) {
	analytics.Capture(ctx, "mcp.tool.call", mcpToolCallProperties(toolName, requestID, success, durationMs, props))
}

func mcpToolCallProperties(toolName string, _ string, success bool, durationMs int64, props map[string]any) map[string]any {
	eventProps := map[string]any{
		"client_type":    "mcp",
		"execution_mode": "mcp",
		"tool_name":      toolName,
		"success":        success,
		"duration_ms":    durationMs,
	}
	for k, v := range props {
		eventProps[k] = v
	}
	if !success {
		code := mcpErrorCode(eventProps["error_type"])
		eventProps["error_type"] = code
		eventProps["error_code"] = code
		if code == "security" || code == "connection_not_allowed" {
			eventProps["denied"] = true
		}
	}
	merged := mergeProps(eventProps)
	if merged["denied"] == true {
		merged["outcome"] = "denied"
	}
	return merged
}

func mcpErrorCode(value any) string {
	code, _ := value.(string)
	switch code {
	case "audit", "columns", "compare", "connection", "connection_not_allowed", "connection_resolve",
		"execution", "fetch", "graph", "manager_init", "schema", "security", "suggestions",
		"timeout", "token_invalid", "validation", "platform_action", "platform_capability",
		"platform_manifest", "platform_org", "platform_query", "platform_session", "platform_source",
		"platform_user", "source_type":
		return code
	default:
		return "internal_error"
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Error Tracking
// ─────────────────────────────────────────────────────────────────────────────

// TrackError captures a generic error event.
func TrackError(ctx context.Context, operation string, err error, props map[string]any) {
	analytics.CaptureError(ctx, operation, err, mergeProps(props))
}
