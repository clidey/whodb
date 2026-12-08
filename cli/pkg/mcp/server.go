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

package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clidey/whodb/cli/internal/agentmanifest"
	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/clidey/whodb/cli/pkg/version"
)

// ServerOptions configures the MCP server.
type ServerOptions struct {
	// ToolProfile narrows discovery to a task; it does not grant permissions.
	ToolProfile string
	// SetupHandler runs credential-free setup actions supplied by the CLI.
	// validate receives a patch; apply receives the complete validated preview.
	SetupHandler func(context.Context, string, json.RawMessage) (json.RawMessage, error)
	// Logger for server messages (defaults to stderr).
	Logger *slog.Logger
	// Instructions provides guidance to LLMs on how to use this server.
	Instructions string
	// ReadOnly prevents INSERT, UPDATE, DELETE, DROP, CREATE, ALTER, TRUNCATE operations.
	// Default: true
	ReadOnly bool
	// ConfirmWrites enables human-in-the-loop confirmation for write operations.
	// When enabled, write operations return a confirmation token that must be approved.
	// Default: false
	ConfirmWrites bool
	// AllowWrite permits write operations without confirmation.
	// Default: false
	AllowWrite bool
	// SecurityLevel controls the strictness of query validation.
	// Options: "strict", "standard", "minimal". Default: "standard"
	SecurityLevel SecurityLevel
	// QueryTimeout is the maximum time a query can run before being cancelled.
	// Default: 30 seconds
	QueryTimeout time.Duration
	// MaxRows limits the number of rows returned by queries.
	// Default: 0 (unlimited). Set via --max-rows to enable truncation.
	MaxRows int
	// AllowMultiStatement permits multiple SQL statements in one query (separated by semicolons).
	// WARNING: Enabling this increases SQL injection risk.
	// Default: false
	AllowMultiStatement bool
	// AllowDrop permits DROP/TRUNCATE operations even in allow-write mode.
	// Without this, DROP is blocked unless --confirm-writes is used
	// Default: false
	AllowDrop bool
	// EnabledTools specifies which tools to enable. If empty, all tools are enabled.
	// Platform mode uses full whodb_platform_* names. Database-only values: "query", "schemas", "tables", "columns", "connections", "confirm",
	// "pending", "explain", "diff", "erd", "audit", "suggestions"
	EnabledTools []string
	// DisabledTools specifies which tools to disable. Takes precedence over EnabledTools.
	// Platform mode uses full whodb_platform_* names. Database-only values: "query", "schemas", "tables", "columns", "connections", "confirm",
	// "pending", "explain", "diff", "erd", "audit", "suggestions"
	DisabledTools []string
	// DefaultConnection is the connection to use when none is specified.
	// This simplifies AI interaction when working with a single database.
	DefaultConnection string
	// AllowedConnections restricts which connections can be used.
	// When set, only these connections are visible and accessible.
	// If DefaultConnection is not set, the first allowed connection becomes the default.
	AllowedConnections []string
	// PlatformEnabled runs hosted WhoDB platform mode.
	// When enabled, only hosted platform tools are registered.
	PlatformEnabled bool
	// DatabaseEnabled enables database-only tools alongside platform tools.
	DatabaseEnabled bool
	// PlatformPolicy restricts accessible platform targets and writes.
	PlatformPolicy *PlatformPolicy
}

// SecurityOptions contains runtime security settings for query execution
type SecurityOptions struct {
	PlatformPolicy      *PlatformPolicy
	ToolEnablement      *ToolEnablement
	ReadOnly            bool
	ConfirmWrites       bool
	AllowWrite          bool
	SecurityLevel       SecurityLevel
	QueryTimeout        time.Duration
	MaxRows             int
	AllowMultiStatement bool
	AllowDrop           bool
	DefaultConnection   string   // Injected connection when not specified
	AllowedConnections  []string // If set, only these connections are accessible
}

// mapWhoDBLogLevel maps WHODB_LOG_LEVEL to slog.Level for the MCP server's default logger.
func mapWhoDBLogLevel() slog.Level {
	switch strings.ToLower(os.Getenv("WHODB_LOG_LEVEL")) {
	case "debug":
		return slog.LevelDebug
	case "warning", "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	case "none", "off", "disabled":
		// slog doesn't have "off" — use a level higher than any real level
		return slog.Level(12)
	default:
		return slog.LevelInfo
	}
}

// NewServer creates a new WhoDB MCP server with all tools registered.
func NewServer(opts *ServerOptions) *mcp.Server {
	if opts == nil {
		opts = &ServerOptions{ConfirmWrites: true} // Safe default
	}

	// Fill in zero-value defaults
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
			Level: mapWhoDBLogLevel(),
		}))
	}
	if !opts.ReadOnly && !opts.ConfirmWrites && !opts.AllowWrite {
		opts.ConfirmWrites = true
	}
	if opts.Instructions == "" && opts.PlatformEnabled {
		opts.Instructions = platformInstructions
		if opts.DatabaseEnabled {
			opts.Instructions += "\n\nDatabase-only tools are also enabled. Use whodb_connections to discover database connections, then pass connection on database tool calls. Platform workspace arguments do not select database-only connections.\n\n" + defaultInstructions
		}
	} else if opts.Instructions == "" {
		opts.Instructions = defaultInstructions
	}
	if opts.SecurityLevel == "" {
		opts.SecurityLevel = SecurityLevelStandard
	}
	if opts.QueryTimeout == 0 {
		opts.QueryTimeout = 30 * time.Second
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "whodb",
		Version: version.Version,
	}, &mcp.ServerOptions{
		Instructions: mcpUsageInstructions + "\n\n" + opts.Instructions,
		Logger:       opts.Logger,
	})

	// Determine default connection: explicit flag takes precedence, then first allowed connection
	defaultConn := opts.DefaultConnection
	if defaultConn == "" && len(opts.AllowedConnections) > 0 {
		defaultConn = opts.AllowedConnections[0]
	}

	server.AddReceivingMiddleware(toolErrorMiddleware)
	opts.DefaultConnection = defaultConn
	registerMCPConfigurationResource(server, opts)
	registerMCPSetupTool(server, opts)

	// Create security options from server options
	secOpts := &SecurityOptions{
		ReadOnly:            opts.ReadOnly,
		ConfirmWrites:       opts.ConfirmWrites,
		AllowWrite:          opts.AllowWrite,
		SecurityLevel:       opts.SecurityLevel,
		QueryTimeout:        opts.QueryTimeout,
		MaxRows:             opts.MaxRows,
		AllowMultiStatement: opts.AllowMultiStatement,
		AllowDrop:           opts.AllowDrop,
		DefaultConnection:   defaultConn,
		AllowedConnections:  opts.AllowedConnections,
	}

	// Create tool enablement from server options
	toolEnablement := &ToolEnablement{
		ToolProfile:   opts.ToolProfile,
		EnabledTools:  opts.EnabledTools,
		DisabledTools: opts.DisabledTools,
	}

	if opts.PlatformEnabled {
		secOpts.ToolEnablement = toolEnablement
		secOpts.PlatformPolicy = opts.PlatformPolicy
		registerPlatformSurface(server, secOpts)
		if !opts.DatabaseEnabled {
			return server
		}
	}

	// Register tools with security options and enablement
	registerTools(server, secOpts, toolEnablement)

	// Register prompts for AI assistant guidance
	registerPrompts(server)

	// Register resources
	registerResources(server, secOpts)

	return server
}

// ToolEnablement tracks which tools should be registered.
type ToolEnablement struct {
	ToolProfile   string
	EnabledTools  []string
	DisabledTools []string
}

// isToolEnabled checks if a tool should be registered based on enabled/disabled lists.
func (te *ToolEnablement) isToolEnabled(toolName string) bool {
	// If disabled list contains this tool, it's disabled
	for _, t := range te.DisabledTools {
		if t == toolName || (!strings.HasPrefix(toolName, "whodb_") && t == "whodb_"+toolName) {
			return false
		}
	}
	if !profileAllowsTool(te.ToolProfile, toolName) {
		return false
	}
	// If enabled list is empty, all tools are enabled by default
	if len(te.EnabledTools) == 0 {
		return true
	}
	// If enabled list is specified, only those tools are enabled
	for _, t := range te.EnabledTools {
		if t == toolName || (!strings.HasPrefix(toolName, "whodb_") && t == "whodb_"+toolName) {
			return true
		}
	}
	return false
}

// isConnectionAllowed checks if a connection name is in the allowed list.
// Returns true if AllowedConnections is empty (no restrictions) or if the connection is in the list.
func (so *SecurityOptions) isConnectionAllowed(connection string) bool {
	if len(so.AllowedConnections) == 0 {
		return true // No restrictions
	}
	for _, allowed := range so.AllowedConnections {
		if allowed == connection {
			return true
		}
	}
	return false
}

// registerTools registers all database tools with the server.
func registerTools(server *mcp.Server, secOpts *SecurityOptions, toolEnablement *ToolEnablement) {
	if toolEnablement == nil {
		toolEnablement = &ToolEnablement{}
	}

	// Build query tool description based on security settings
	queryDesc := buildQueryDescription(secOpts)

	// whodb_query - Execute SQL queries (with security validation)
	// Hints: Can modify data (not read-only), potentially destructive (DELETE/DROP),
	// not idempotent (same INSERT twice = duplicates), closed world (database only)
	if toolEnablement.isToolEnabled("query") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_query",
			Description: queryDesc,
			Annotations: &mcp.ToolAnnotations{
				Title:           "Execute SQL Query",
				ReadOnlyHint:    secOpts.ReadOnly,                                 // If server is read-only, this tool is read-only
				DestructiveHint: new(!secOpts.ReadOnly && !secOpts.ConfirmWrites), // Destructive only if writes allowed without confirmation
				IdempotentHint:  false,                                            // Queries can have side effects
				OpenWorldHint:   new(false),                                       // Closed world (database only)
			},
		}, createQueryHandler(secOpts))
	}

	// whodb_schemas - List database schemas
	// Hints: Read-only, idempotent, closed world
	if toolEnablement.isToolEnabled("schemas") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_schemas",
			Description: descSchemas,
			Annotations: &mcp.ToolAnnotations{
				Title:          "List Database Schemas",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createSchemasHandler(secOpts))
	}

	// whodb_tables - List tables in a schema
	// Hints: Read-only, idempotent, closed world
	if toolEnablement.isToolEnabled("tables") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_tables",
			Description: descTables,
			Annotations: &mcp.ToolAnnotations{
				Title:          "List Database Tables",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createTablesHandler(secOpts))
	}

	// whodb_columns - Describe table columns
	// Hints: Read-only, idempotent, closed world
	if toolEnablement.isToolEnabled("columns") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_columns",
			Description: descColumns,
			Annotations: &mcp.ToolAnnotations{
				Title:          "Describe Table Columns",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createColumnsHandler(secOpts))
	}

	// whodb_connections - List available connections
	// Hints: Read-only, idempotent, closed world
	if toolEnablement.isToolEnabled("connections") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_connections",
			Description: descConnections,
			Annotations: &mcp.ToolAnnotations{
				Title:          "List Database Connections",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createConnectionsHandler(secOpts))
	}

	// whodb_confirm - Confirm pending write operations (only registered if confirm-writes is enabled)
	// Hints: Not read-only (executes writes), potentially destructive, not idempotent (tokens are single-use)
	if secOpts.ConfirmWrites && toolEnablement.isToolEnabled("confirm") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_confirm",
			Description: descConfirm,
			Annotations: &mcp.ToolAnnotations{
				Title:           "Confirm Write Operation",
				ReadOnlyHint:    false,
				DestructiveHint: new(true), // Can execute destructive operations
				IdempotentHint:  false,     // Tokens are single-use
				OpenWorldHint:   new(false),
			},
		}, createConfirmHandler(secOpts))
	}

	// whodb_pending - List pending confirmations (only registered if confirm-writes is enabled)
	// Hints: Read-only, idempotent, closed world
	if secOpts.ConfirmWrites && toolEnablement.isToolEnabled("pending") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_pending",
			Description: descPending,
			Annotations: &mcp.ToolAnnotations{
				Title:          "List Pending Confirmations",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createPendingHandler(secOpts))
	}

	// whodb_explain - Run EXPLAIN for a SQL query.
	if toolEnablement.isToolEnabled("explain") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_explain",
			Description: descExplain,
			Annotations: &mcp.ToolAnnotations{
				Title:          "Explain SQL Query",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createExplainHandler(secOpts))
	}

	// whodb_diff - Compare schema metadata between two connections.
	if toolEnablement.isToolEnabled("diff") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_diff",
			Description: descDiff,
			Annotations: &mcp.ToolAnnotations{
				Title:          "Compare Schemas",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createSchemaDiffHandler(secOpts))
	}

	// whodb_erd - Load backend graph metadata.
	if toolEnablement.isToolEnabled("erd") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_erd",
			Description: descERD,
			Annotations: &mcp.ToolAnnotations{
				Title:          "Load ER Diagram Metadata",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createERDHandler(secOpts))
	}

	// whodb_audit - Run data quality audits.
	if toolEnablement.isToolEnabled("audit") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_audit",
			Description: descAudit,
			Annotations: &mcp.ToolAnnotations{
				Title:          "Run Data Quality Audit",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createAuditHandler(secOpts))
	}

	// whodb_suggestions - Load backend-generated query suggestions.
	if toolEnablement.isToolEnabled("suggestions") {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whodb_suggestions",
			Description: descSuggestions,
			Annotations: &mcp.ToolAnnotations{
				Title:          "Load Query Suggestions",
				ReadOnlyHint:   true,
				IdempotentHint: true,
				OpenWorldHint:  new(false),
			},
		}, createSuggestionsHandler(secOpts))
	}
}

// buildQueryDescription creates the tool description based on security settings
func buildQueryDescription(secOpts *SecurityOptions) string {
	base := `Execute a SQL query against a database connection.

**Best for:** Running SQL SELECT, INSERT, UPDATE, DELETE statements when you need to query or modify data.
**Not recommended for:** Schema exploration (use whodb_schemas, whodb_tables, whodb_columns instead for faster, structured results).
**Common mistakes:** Running queries without specifying connection when multiple exist; using SELECT * instead of specific columns; forgetting LIMIT on large tables.

**Usage Example (simple query):**
` + "```json" + `
{
  "name": "whodb_query",
  "arguments": {
    "connection": "mydb",
    "query": "SELECT id, name, email FROM users WHERE active = true LIMIT 10"
  }
}
` + "```" + `

**Usage Example (parameterized query - RECOMMENDED for user input):**
` + "```json" + `
{
  "name": "whodb_query",
  "arguments": {
    "connection": "mydb",
    "query": "SELECT * FROM users WHERE id = $1 AND status = $2",
    "parameters": [123, "active"]
  }
}
` + "```" + `
**Placeholder syntax by database:** PostgreSQL uses $1, $2, $3; MySQL/SQLite/DuckDB/ClickHouse use ?

**Best practices:**
- **Use parameterized queries** when incorporating user-provided values - this prevents SQL injection
- Always use LIMIT for exploratory queries to avoid overwhelming results
- Prefer specific column selection over SELECT *
- Check schema structure with whodb_columns before writing complex queries`

	if secOpts.ReadOnly {
		return base + `

**Security Mode: READ-ONLY**
Only SELECT, SHOW, DESCRIBE, and EXPLAIN queries are allowed. Write operations (INSERT, UPDATE, DELETE, DROP, etc.) are blocked.`
	}
	if secOpts.ConfirmWrites {
		return base + `

**Security Mode: CONFIRM-WRITES (Default)**
Write operations (INSERT, UPDATE, DELETE, etc.) require user confirmation. When you submit a write query:
1. The query is validated but NOT executed
2. You receive a confirmation_token
3. Explain to the user what the query will do
4. Call whodb_confirm with the token after user approves
5. The query executes and returns results`
	}
	return base + `

**Security Mode: ALLOW-WRITE**
Full write access enabled. All queries execute immediately. Use with caution in production.`
}

// createQueryHandler creates a query handler with security options
func createQueryHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input QueryInput) (*mcp.CallToolResult, QueryOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input QueryInput) (*mcp.CallToolResult, QueryOutput, error) {
		return HandleQuery(ctx, req, input, secOpts)
	}
}

// createConfirmHandler creates a confirmation handler with security options
func createConfirmHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input ConfirmInput) (*mcp.CallToolResult, ConfirmOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input ConfirmInput) (*mcp.CallToolResult, ConfirmOutput, error) {
		return HandleConfirm(ctx, req, input, secOpts)
	}
}

// createPendingHandler creates a handler for listing pending confirmations
func createPendingHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input PendingInput) (*mcp.CallToolResult, PendingOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input PendingInput) (*mcp.CallToolResult, PendingOutput, error) {
		return HandlePending(ctx, req, input, secOpts)
	}
}

// createSchemasHandler creates a schemas handler with connection injection and validation
func createSchemasHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input SchemasInput) (*mcp.CallToolResult, SchemasOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input SchemasInput) (*mcp.CallToolResult, SchemasOutput, error) {
		// Inject default connection if not specified
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		// Validate connection is allowed
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, SchemasOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleSchemas(ctx, req, input)
	}
}

// createTablesHandler creates a tables handler with connection injection and validation
func createTablesHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input TablesInput) (*mcp.CallToolResult, TablesOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input TablesInput) (*mcp.CallToolResult, TablesOutput, error) {
		// Inject default connection if not specified
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		// Validate connection is allowed
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, TablesOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleTables(ctx, req, input)
	}
}

// createColumnsHandler creates a columns handler with connection injection and validation
func createColumnsHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input ColumnsInput) (*mcp.CallToolResult, ColumnsOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input ColumnsInput) (*mcp.CallToolResult, ColumnsOutput, error) {
		// Inject default connection if not specified
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		// Validate connection is allowed
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, ColumnsOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleColumns(ctx, req, input)
	}
}

// createConnectionsHandler creates a connections handler that filters by allowed connections
func createConnectionsHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input ConnectionsInput) (*mcp.CallToolResult, ConnectionsOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input ConnectionsInput) (*mcp.CallToolResult, ConnectionsOutput, error) {
		result, output, err := HandleConnections(ctx, req, input)
		if err != nil || output.Error != "" {
			return result, output, err
		}
		// Filter connections if AllowedConnections is set
		if len(secOpts.AllowedConnections) > 0 {
			filtered := make([]ConnectionInfo, 0)
			for _, conn := range output.Connections {
				if secOpts.isConnectionAllowed(conn.Name) {
					filtered = append(filtered, conn)
				}
			}
			output.Connections = filtered
		}
		return result, output, err
	}
}

// createExplainHandler creates an explain handler with connection injection and validation.
func createExplainHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input ExplainInput) (*mcp.CallToolResult, ExplainOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input ExplainInput) (*mcp.CallToolResult, ExplainOutput, error) {
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, ExplainOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleExplain(ctx, req, input)
	}
}

// createSchemaDiffHandler creates a diff handler with dual-connection validation.
func createSchemaDiffHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input SchemaDiffInput) (*mcp.CallToolResult, SchemaDiffOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input SchemaDiffInput) (*mcp.CallToolResult, SchemaDiffOutput, error) {
		if input.FromConnection == "" && secOpts.DefaultConnection != "" {
			input.FromConnection = secOpts.DefaultConnection
		}
		if input.ToConnection == "" && secOpts.DefaultConnection != "" {
			input.ToConnection = secOpts.DefaultConnection
		}
		if !secOpts.isConnectionAllowed(input.FromConnection) {
			return nil, SchemaDiffOutput{Error: fmt.Sprintf("connection %q is not allowed", input.FromConnection)}, nil
		}
		if !secOpts.isConnectionAllowed(input.ToConnection) {
			return nil, SchemaDiffOutput{Error: fmt.Sprintf("connection %q is not allowed", input.ToConnection)}, nil
		}
		return HandleSchemaDiff(ctx, req, input)
	}
}

// createERDHandler creates an ERD handler with connection injection and validation.
func createERDHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input ERDInput) (*mcp.CallToolResult, ERDOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input ERDInput) (*mcp.CallToolResult, ERDOutput, error) {
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, ERDOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleERD(ctx, req, input)
	}
}

// createAuditHandler creates an audit handler with connection injection and validation.
func createAuditHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input AuditInput) (*mcp.CallToolResult, AuditOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input AuditInput) (*mcp.CallToolResult, AuditOutput, error) {
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, AuditOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleAudit(ctx, req, input)
	}
}

// createSuggestionsHandler creates a suggestions handler with connection injection and validation.
func createSuggestionsHandler(secOpts *SecurityOptions) func(ctx context.Context, req *mcp.CallToolRequest, input SuggestionsInput) (*mcp.CallToolResult, SuggestionsOutput, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, input SuggestionsInput) (*mcp.CallToolResult, SuggestionsOutput, error) {
		if input.Connection == "" && secOpts.DefaultConnection != "" {
			input.Connection = secOpts.DefaultConnection
		}
		if !secOpts.isConnectionAllowed(input.Connection) {
			return nil, SuggestionsOutput{Error: fmt.Sprintf("connection %q is not allowed", input.Connection)}, nil
		}
		return HandleSuggestions(ctx, req, input)
	}
}

// registerResources registers MCP resources for the server.
func registerResources(server *mcp.Server, secOpts *SecurityOptions) {
	// Resource: Available connections
	server.AddResource(&mcp.Resource{
		Name:        "connections",
		URI:         "whodb://connections",
		Description: "List of available database connections",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		conns, err := ListAvailableConnections()
		if err != nil {
			return nil, err
		}

		filtered := conns[:0]
		for _, conn := range conns {
			if secOpts.isConnectionAllowed(conn) {
				filtered = append(filtered, conn)
			}
		}
		data, _ := json.MarshalIndent(filtered, "", "  ")
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{Text: string(data)},
			},
		}, nil
	})

	server.AddResource(&mcp.Resource{
		Name:        "agent-schema",
		URI:         "whodb://agent/schema",
		Description: "Machine-readable WhoDB agent capability manifest",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		data, err := json.MarshalIndent(agentmanifest.Build(), "", "  ")
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{Text: string(data)},
			},
		}, nil
	})
}

func registerPlatformResources(server *mcp.Server, secOpts *SecurityOptions) {
	server.AddResource(&mcp.Resource{
		Name:        "platform-schema",
		URI:         "whodb://platform/schema",
		Description: "Machine-readable hosted WhoDB platform MCP contract and enabled platform tools",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		manifest := agentmanifest.Build()
		tools := make([]agentmanifest.MCPTool, 0)
		for _, tool := range manifest.MCPTools {
			if strings.HasPrefix(tool.Name, manifest.PlatformMCP.ToolPrefix) && platformToolEnabledForMode(tool.Name, secOpts) {
				tools = append(tools, tool)
			}
		}
		return jsonResource("whodb://platform/schema", platformSchemaResource{
			AccessPolicy:      secOpts.PlatformPolicy,
			Name:              manifest.Name,
			Version:           manifest.Version,
			PlatformMCP:       manifest.PlatformMCP,
			ProductModel:      buildPlatformProductModel(),
			Concepts:          buildPlatformConcepts(),
			Lifecycle:         buildPlatformLifecycle(),
			Recipes:           buildPlatformToolGuide(secOpts).Recipes,
			Tools:             tools,
			Resources:         manifest.PlatformMCP.Resources,
			ResourceTemplates: manifest.PlatformMCP.ResourceTemplates,
			Prompts:           manifest.PlatformMCP.Prompts,
			WriteSpecs:        buildPlatformWriteSpecResources(),
			PayloadShapes:     buildPlatformPayloadShapeResources(),
		})
	})

	server.AddResource(&mcp.Resource{
		Name:        "platform-workspace",
		URI:         "whodb://platform/workspace",
		Description: "Current hosted WhoDB login and selected workspace metadata",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		ctx, _ = platformRequestContext(ctx, req.Session, nil)
		_, output, err := HandlePlatformStatus(ctx, nil, PlatformStatusInput{})
		if err != nil {
			return nil, err
		}
		return jsonResource("whodb://platform/workspace", output)
	})

	server.AddResource(&mcp.Resource{
		Name:        "platform-tool-guide",
		URI:         "whodb://platform/tool-guide",
		Description: "Hosted WhoDB platform MCP tool categories, read/write behavior, and field projection guidance",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource("whodb://platform/tool-guide", buildPlatformToolGuide(secOpts))
	})

	server.AddResource(&mcp.Resource{
		Name:        "platform-concepts",
		URI:         "whodb://platform/concepts",
		Description: "WhoDB EE hosted platform concepts, lifecycle, and agent operating model",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource("whodb://platform/concepts", platformConceptsResource{
			ProductModel: buildPlatformProductModel(),
			Lifecycle:    buildPlatformLifecycle(),
			Concepts:     buildPlatformConcepts(),
			Recipes:      buildPlatformWorkflowRecipes(),
			Rules:        buildPlatformOperatingRules(),
		})
	})

	server.AddResource(&mcp.Resource{
		Name:        "platform-app-workflow",
		URI:         "whodb://platform/app-workflow",
		Description: "App folder format and supported hosted and local build, preview, verification, and publish paths",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource("whodb://platform/app-workflow", buildPlatformAppWorkflow())
	})

	for _, template := range platformResourceTemplates() {
		server.AddResourceTemplate(template, readPlatformTemplatedResource)
	}
}

func platformResourceTemplates() []*mcp.ResourceTemplate {
	return []*mcp.ResourceTemplate{
		{Name: "platform-dataset", URITemplate: "whodb://platform/datasets/{id}", Description: "Read one hosted dataset from the selected project", MIMEType: "application/json"},
		{Name: "platform-ontology", URITemplate: "whodb://platform/ontologies/{id}", Description: "Read one hosted ontology from the selected project", MIMEType: "application/json"},
		{Name: "platform-transform", URITemplate: "whodb://platform/transforms/{id}", Description: "Read one hosted transform from the selected project", MIMEType: "application/json"},
		{Name: "platform-function", URITemplate: "whodb://platform/functions/{id}", Description: "Read one hosted function from the selected project", MIMEType: "application/json"},
		{Name: "platform-file-preview", URITemplate: "whodb://platform/files/{id}/preview", Description: "Preview one hosted project file from the selected project", MIMEType: "application/json"},
	}
}

func readPlatformTemplatedResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	uri := req.Params.URI
	kind, id, ok := parsePlatformResourceTemplateURI(uri)
	if !ok {
		return jsonResource(uri, PlatformReadOutput{Error: "unsupported platform resource URI"})
	}
	var output PlatformReadOutput
	var err error
	switch kind {
	case "datasets":
		_, output, err = HandlePlatformDataset(ctx, nil, PlatformEntityInput{ID: id})
	case "ontologies":
		_, output, err = HandlePlatformOntology(ctx, nil, PlatformEntityInput{ID: id})
	case "transforms":
		_, output, err = HandlePlatformTransform(ctx, nil, PlatformEntityInput{ID: id})
	case "functions":
		_, output, err = HandlePlatformFunction(ctx, nil, PlatformEntityInput{ID: id})
	case "files":
		_, output, err = HandlePlatformFilePreview(ctx, nil, PlatformFilePreviewInput{FileID: id})
	default:
		return jsonResource(uri, PlatformReadOutput{Error: "unsupported platform resource kind"})
	}
	if err != nil {
		return nil, err
	}
	return jsonResource(uri, output)
}

func parsePlatformResourceTemplateURI(uri string) (string, string, bool) {
	rest := strings.TrimPrefix(uri, "whodb://platform/")
	if rest == uri {
		return "", "", false
	}
	parts := strings.Split(rest, "/")
	if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		switch parts[0] {
		case "datasets", "ontologies", "transforms", "functions":
			return parts[0], parts[1], true
		}
	}
	if len(parts) == 3 && parts[0] == "files" && parts[2] == "preview" && strings.TrimSpace(parts[1]) != "" {
		return parts[0], parts[1], true
	}
	return "", "", false
}

type platformSchemaResource struct {
	AccessPolicy      *PlatformPolicy                     `json:"access_policy,omitempty"`
	Name              string                              `json:"name"`
	Version           string                              `json:"version"`
	PlatformMCP       agentmanifest.PlatformMCP           `json:"platform_mcp"`
	ProductModel      string                              `json:"product_model"`
	Concepts          []platformConceptResource           `json:"concepts"`
	Lifecycle         []platformLifecycleStep             `json:"lifecycle"`
	Recipes           []platformWorkflowRecipe            `json:"recipes"`
	Tools             []agentmanifest.MCPTool             `json:"tools"`
	Resources         []agentmanifest.MCPResource         `json:"resources"`
	ResourceTemplates []agentmanifest.MCPResourceTemplate `json:"resource_templates"`
	Prompts           []agentmanifest.MCPPrompt           `json:"prompts"`
	WriteSpecs        []platformWriteSpecResource         `json:"write_specs"`
	PayloadShapes     []platformPayloadShapeResource      `json:"payload_shapes"`
}

type platformConceptsResource struct {
	ProductModel string                    `json:"product_model"`
	Lifecycle    []platformLifecycleStep   `json:"lifecycle"`
	Concepts     []platformConceptResource `json:"concepts"`
	Recipes      []platformWorkflowRecipe  `json:"recipes"`
	Rules        []string                  `json:"rules"`
}

type platformLifecycleStep struct {
	Stage       string   `json:"stage"`
	Description string   `json:"description"`
	Concepts    []string `json:"concepts"`
	Tools       []string `json:"tools"`
}

type platformConceptResource struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Role        string   `json:"role"`
	Tools       []string `json:"tools"`
}

type platformWorkflowRecipe struct {
	Name        string                       `json:"name"`
	Description string                       `json:"description"`
	Goal        string                       `json:"goal"`
	Stages      []string                     `json:"stages"`
	Steps       []platformWorkflowRecipeStep `json:"steps"`
}

type platformWorkflowRecipeStep struct {
	Phase       string   `json:"phase"`
	Description string   `json:"description"`
	Tools       []string `json:"tools,omitempty"`
	WriteTools  []string `json:"write_tools,omitempty"`
	VerifyTools []string `json:"verify_tools,omitempty"`
	Notes       []string `json:"notes,omitempty"`
}

type platformWriteSpecResource struct {
	Key             string `json:"key"`
	Resource        string `json:"resource"`
	Action          string `json:"action"`
	Mutation        string `json:"mutation"`
	Mode            string `json:"mode"`
	NeedsID         bool   `json:"needs_id"`
	InjectProjectID bool   `json:"inject_project_id"`
}

type platformPayloadShapeResource struct {
	Key         string                         `json:"key"`
	Resource    string                         `json:"resource"`
	Action      string                         `json:"action"`
	Description string                         `json:"description"`
	Fields      []platformPayloadFieldResource `json:"fields,omitempty"`
	Examples    []string                       `json:"examples,omitempty"`
}

type platformPayloadFieldResource struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret,omitempty"`
	Description string `json:"description"`
}

func buildPlatformWriteSpecResources() []platformWriteSpecResource {
	keys := make([]string, 0, len(platformapi.GenericWriteSpecs))
	for key := range platformapi.GenericWriteSpecs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	specs := make([]platformWriteSpecResource, 0, len(keys))
	for _, key := range keys {
		spec := platformapi.GenericWriteSpecs[key]
		specs = append(specs, platformWriteSpecResource{
			Key:             key,
			Resource:        spec.Resource,
			Action:          spec.Action,
			Mutation:        spec.Mutation,
			Mode:            string(spec.Mode),
			NeedsID:         spec.NeedsID,
			InjectProjectID: spec.InjectProjectID,
		})
	}
	return specs
}

func buildPlatformPayloadShapeResources() []platformPayloadShapeResource {
	keys := make([]string, 0, len(platformapi.PayloadShapes))
	for key := range platformapi.PayloadShapes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	shapes := make([]platformPayloadShapeResource, 0, len(keys))
	for _, key := range keys {
		shape := platformapi.PayloadShapes[key]
		fields := make([]platformPayloadFieldResource, 0, len(shape.Fields))
		for _, field := range shape.Fields {
			fields = append(fields, platformPayloadFieldResource{
				Name:        field.Name,
				Type:        field.Type,
				Required:    field.Required,
				Secret:      field.Secret,
				Description: field.Description,
			})
		}
		shapes = append(shapes, platformPayloadShapeResource{
			Key:         shape.Key,
			Resource:    shape.Resource,
			Action:      shape.Action,
			Description: shape.Description,
			Fields:      fields,
			Examples:    shape.Examples,
		})
	}
	return shapes
}

func buildPlatformProductModel() string {
	return "WhoDB EE is a hosted data workspace and semantic application platform. Sources and files bring data into a project; datasets make project data durable; ontologies model business objects and relationships; transforms move and shape data; functions add executable behavior; apps turn ontologies and functions into user-facing experiences; packages and versions promote or move project capabilities; secrets and AI providers support runtime execution; lineage and access controls show dependencies and governance. Agents should operate on the whole project lifecycle, not treat WhoDB as only a source browser."
}

func buildPlatformLifecycle() []platformLifecycleStep {
	return []platformLifecycleStep{
		{
			Stage:       "workspace_scope",
			Description: "Select and confirm the signed-in user's hosted organization and project. All later reads and writes are scoped here, while backend permissions remain authoritative.",
			Concepts:    []string{"organization", "project", "permissions"},
			Tools:       []string{"whodb_platform_setup_status", "whodb_platform_status", "whodb_platform_orgs", "whodb_platform_projects", "whodb_platform_workspace_summary"},
		},
		{
			Stage:       "ingest",
			Description: "Bring data into the project through hosted sources or uploaded files. Sources expose external systems; files are project assets that can be inspected or promoted.",
			Concepts:    []string{"source", "file"},
			Tools:       []string{"whodb_platform_sources", "whodb_platform_source_objects", "whodb_platform_source_columns", "whodb_platform_files", "whodb_platform_file_inspect", "whodb_platform_promote_file_to_dataset"},
		},
		{
			Stage:       "persist",
			Description: "Create durable project-level datasets from source data, manual schemas, transforms, or promoted files.",
			Concepts:    []string{"dataset"},
			Tools:       []string{"whodb_platform_datasets", "whodb_platform_dataset", "whodb_platform_dataset_rows", "whodb_platform_create_dataset"},
		},
		{
			Stage:       "model",
			Description: "Represent business objects, properties, links, records, and lookup patterns with ontologies.",
			Concepts:    []string{"ontology", "ontology_record", "fast_lookup"},
			Tools:       []string{"whodb_platform_ontologies", "whodb_platform_ontology", "whodb_platform_ontology_describe", "whodb_platform_ontology_rows", "whodb_platform_ontology_query", "whodb_platform_ontology_aggregate", "whodb_platform_ontology_follow_link", "whodb_platform_ontology_fast_lookup_suggestions"},
		},
		{
			Stage:       "automate",
			Description: "Use transforms for repeatable pipelines and functions for executable behavior around the semantic model.",
			Concepts:    []string{"transform", "function"},
			Tools:       []string{"whodb_platform_transforms", "whodb_platform_transform", "whodb_platform_transform_runs", "whodb_platform_functions", "whodb_platform_function"},
		},
		{
			Stage:       "compose",
			Description: "Use ontologies and functions to build hosted applications, inspect generated files, and promote stable versions.",
			Concepts:    []string{"app", "app_file", "version"},
			Tools:       []string{"whodb_platform_apps", "whodb_platform_app", "whodb_platform_app_files", "whodb_platform_app_view", "whodb_platform_object_versions", "whodb_platform_active_version"},
		},
		{
			Stage:       "govern",
			Description: "Inspect effective access, grants, teams, and resource ownership before sharing, transferring, deleting, or packaging capabilities.",
			Concepts:    []string{"permissions", "sharing", "teams", "packages"},
			Tools:       []string{"whodb_platform_resource_permissions", "whodb_platform_resource_access", "whodb_platform_project_access", "whodb_platform_project_resources", "whodb_platform_packages", "whodb_platform_package_installations"},
		},
		{
			Stage:       "runtime_support",
			Description: "Configure secret metadata and AI provider metadata that runtime resources can reference without exposing credential values.",
			Concepts:    []string{"secret", "ai_provider"},
			Tools:       []string{"whodb_platform_secrets", "whodb_platform_ai_providers", "whodb_platform_ai_provider_models", "whodb_platform_runtime_readiness"},
		},
		{
			Stage:       "govern_and_change",
			Description: "Use lineage, resource graphs, change impact, and write plans before modifying connected platform assets.",
			Concepts:    []string{"lineage", "resource_graph", "write_plan"},
			Tools:       []string{"whodb_platform_workspace_summary", "whodb_platform_gap_analysis", "whodb_platform_build_plan", "whodb_platform_resource_graph", "whodb_platform_change_impact", "whodb_platform_write_plan"},
		},
		{
			Stage:       "package",
			Description: "Export, diff, import, or clone selected project metadata when moving or reproducing workspace shape.",
			Concepts:    []string{"bundle", "clone"},
			Tools:       []string{"whodb_platform_bundle_export", "whodb_platform_bundle_diff", "whodb_platform_bundle_import_plan", "whodb_platform_bundle_import", "whodb_platform_clone"},
		},
	}
}

func buildPlatformConcepts() []platformConceptResource {
	return []platformConceptResource{
		{Name: "organization", Description: "Tenant boundary containing hosted WhoDB projects.", Role: "scope", Tools: []string{"whodb_platform_setup_status", "whodb_platform_orgs"}},
		{Name: "project", Description: "Workspace containing sources, files, datasets, ontologies, transforms, functions, secrets, providers, lineage, and bundles.", Role: "scope", Tools: []string{"whodb_platform_setup_status", "whodb_platform_projects", "whodb_platform_workspace_summary", "whodb_platform_gap_analysis", "whodb_platform_build_plan"}},
		{Name: "source", Description: "Connection to an external data system. It is an input layer, not the whole platform.", Role: "ingest", Tools: []string{"whodb_platform_sources", "whodb_platform_source_objects", "whodb_platform_source_columns", "whodb_platform_source_rows"}},
		{Name: "file", Description: "Uploaded project asset that can be browsed, previewed, inspected, moved, deleted, or promoted into a dataset.", Role: "ingest", Tools: []string{"whodb_platform_files", "whodb_platform_file_preview", "whodb_platform_file_inspect", "whodb_platform_tabular_files"}},
		{Name: "dataset", Description: "Durable project data asset used for previews, modeling, transforms, ontology backing data, and downstream workflows.", Role: "persist", Tools: []string{"whodb_platform_datasets", "whodb_platform_dataset", "whodb_platform_dataset_rows"}},
		{Name: "ontology", Description: "Semantic/business object model with properties, links, records, fast lookups, and relationships over project data.", Role: "model", Tools: []string{"whodb_platform_ontologies", "whodb_platform_ontology", "whodb_platform_ontology_describe", "whodb_platform_ontology_query", "whodb_platform_ontology_aggregate", "whodb_platform_ontology_rows", "whodb_platform_ontology_follow_link"}},
		{Name: "transform", Description: "Repeatable pipeline that reads, writes, or moves data between files, datasets, ontologies, sources, and functions.", Role: "automate", Tools: []string{"whodb_platform_transforms", "whodb_platform_transform", "whodb_platform_transform_runs"}},
		{Name: "function", Description: "Executable behavior around ontology/data workflows, optionally using AI providers, secrets, and deployment actions.", Role: "automate", Tools: []string{"whodb_platform_functions", "whodb_platform_function", "whodb_platform_function_runs"}},
		{Name: "secret", Description: "Runtime secret metadata for bindings and execution. Values are not exposed through MCP.", Role: "runtime_support", Tools: []string{"whodb_platform_secrets"}},
		{Name: "ai_provider", Description: "AI provider metadata and model discovery for AI-backed functions and workflows. API keys are not exposed.", Role: "runtime_support", Tools: []string{"whodb_platform_ai_providers", "whodb_platform_ai_provider_models"}},
		{Name: "lineage", Description: "Relationship and dependency evidence across project resources.", Role: "govern", Tools: []string{"whodb_platform_project_lineage", "whodb_platform_lineage", "whodb_platform_lineage_neighbors", "whodb_platform_resource_graph"}},
		{Name: "bundle", Description: "Portable metadata package for project export, diff, import planning, and import.", Role: "package", Tools: []string{"whodb_platform_bundle_export", "whodb_platform_bundle_diff", "whodb_platform_bundle_import_plan", "whodb_platform_bundle_import"}},
	}
}

func buildPlatformWorkflowRecipes() []platformWorkflowRecipe {
	return []platformWorkflowRecipe{
		{
			Name:        "zero_to_app",
			Description: "End-to-end WhoDB EE path from an empty or unknown project to a modeled, automated, runtime-ready application workspace.",
			Goal:        "Create a project-level semantic app from source/file data with datasets, ontologies, transforms, functions, runtime support, lineage checks, and safe write confirmation.",
			Stages:      []string{"workspace_scope", "ingest", "persist", "model", "automate", "runtime_support", "compose", "govern_and_change", "package"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "scope", Description: "Confirm setup, login, organization, project, high-level summary, gaps, and the build path before drilling into resources.", Tools: []string{"whodb_platform_setup_status", "whodb_platform_status", "whodb_platform_workspace_summary", "whodb_platform_gap_analysis", "whodb_platform_build_plan"}},
				{Phase: "ingest", Description: "Choose whether data starts from a hosted source or uploaded files; inspect shape before creating durable assets.", Tools: []string{"whodb_platform_sources", "whodb_platform_source_objects", "whodb_platform_source_columns", "whodb_platform_files", "whodb_platform_file_inspect"}, WriteTools: []string{"whodb_platform_source_create", "whodb_platform_action", "whodb_platform_promote_file_to_dataset"}, Notes: []string{"Use file upload or source creation only after user supplies required connection/file details."}},
				{Phase: "persist", Description: "Create or verify datasets that represent durable project data.", Tools: []string{"whodb_platform_data_model_summary", "whodb_platform_datasets", "whodb_platform_dataset", "whodb_platform_dataset_rows"}, WriteTools: []string{"whodb_platform_create_dataset", "whodb_platform_create", "whodb_platform_update"}, VerifyTools: []string{"whodb_platform_dataset", "whodb_platform_dataset_rows"}},
				{Phase: "model", Description: "Create or refine ontologies, properties, links, records, and fast lookups over datasets.", Tools: []string{"whodb_platform_ontologies", "whodb_platform_ontology", "whodb_platform_ontology_fast_lookup_suggestions"}, WriteTools: []string{"whodb_platform_create", "whodb_platform_update", "whodb_platform_create_ontology_fast_lookup", "whodb_platform_add_ontology_record"}, VerifyTools: []string{"whodb_platform_ontology", "whodb_platform_ontology_rows", "whodb_platform_ontology_fast_lookups"}},
				{Phase: "automate", Description: "Add transforms and functions only after the data model is understood.", Tools: []string{"whodb_platform_runtime_readiness", "whodb_platform_transforms", "whodb_platform_functions"}, WriteTools: []string{"whodb_platform_create", "whodb_platform_update", "whodb_platform_action"}, VerifyTools: []string{"whodb_platform_transform_runs", "whodb_platform_function"}},
				{Phase: "runtime_support", Description: "Configure secret metadata and AI provider metadata for runtime behavior without exposing values.", Tools: []string{"whodb_platform_secrets", "whodb_platform_ai_providers", "whodb_platform_ai_provider_models"}, WriteTools: []string{"whodb_platform_create", "whodb_platform_update"}, VerifyTools: []string{"whodb_platform_runtime_readiness"}},
				{Phase: "compose", Description: "Build editable app pages and scripts from real bindings, verify interactions and responsive views, then review the draft for promotion.", Tools: []string{"whodb_platform_apps", "whodb_platform_app_files", "whodb_platform_app_view"}, WriteTools: []string{"whodb_platform_create", "whodb_platform_update", "whodb_platform_action"}, VerifyTools: []string{"whodb_platform_app_logic_graph", "whodb_platform_app_screenshot", "whodb_platform_object_versions"}, Notes: []string{"Read whodb://platform/app-workflow for the hosted MCP path and the local version-controlled CLI path."}},
				{Phase: "govern_change", Description: "Before any mutating operation, understand relationships, plan the write, then use confirmation flow.", Tools: []string{"whodb_platform_resource_graph", "whodb_platform_change_impact", "whodb_platform_write_plan"}, WriteTools: []string{"whodb_platform_create", "whodb_platform_update", "whodb_platform_delete", "whodb_platform_action"}, VerifyTools: []string{"whodb_platform_workspace_summary", "whodb_platform_resource_graph"}, Notes: []string{"Never call whodb_platform_confirm without explicit user approval of the exact preview."}},
				{Phase: "package", Description: "Optionally export, diff, import, or clone project metadata for reuse.", Tools: []string{"whodb_platform_bundle_export", "whodb_platform_bundle_diff", "whodb_platform_bundle_import_plan"}, WriteTools: []string{"whodb_platform_bundle_import", "whodb_platform_clone"}, VerifyTools: []string{"whodb_platform_workspace_summary", "whodb_platform_resource_graph"}},
			},
		},
		{
			Name:        "connect_source_to_dataset",
			Description: "Connect a hosted source, inspect source shape, and create or update a durable dataset.",
			Goal:        "Move from an external source connection to a project dataset without treating source preview as durable app state.",
			Stages:      []string{"workspace_scope", "ingest", "persist", "govern_and_change"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "discover", Description: "Check project context and available source types/fields.", Tools: []string{"whodb_platform_setup_status", "whodb_platform_status", "whodb_platform_source_types", "whodb_platform_source_fields"}},
				{Phase: "connect", Description: "Create or update the source using supplied connection fields, then test it.", Tools: []string{"whodb_platform_source_test"}, WriteTools: []string{"whodb_platform_source_create", "whodb_platform_source_update"}, VerifyTools: []string{"whodb_platform_sources", "whodb_platform_source_config"}},
				{Phase: "inspect", Description: "Browse objects and columns before creating datasets.", Tools: []string{"whodb_platform_source_objects", "whodb_platform_source_columns", "whodb_platform_source_rows"}},
				{Phase: "persist", Description: "Create or update dataset metadata/schema after inspection.", Tools: []string{"whodb_platform_write_plan"}, WriteTools: []string{"whodb_platform_create_dataset", "whodb_platform_create", "whodb_platform_update"}, VerifyTools: []string{"whodb_platform_dataset", "whodb_platform_dataset_rows"}},
			},
		},
		{
			Name:        "file_to_dataset_to_ontology",
			Description: "Inspect uploaded tabular files, promote one to a dataset, then model it as ontology objects.",
			Goal:        "Turn a project file into durable data and semantic object model.",
			Stages:      []string{"ingest", "persist", "model", "govern_and_change"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "inspect_file", Description: "List/search files and inspect tabular shape before requesting file contents.", Tools: []string{"whodb_platform_files", "whodb_platform_tabular_files", "whodb_platform_file_inspect"}},
				{Phase: "promote", Description: "Plan and promote the file to a dataset with explicit column mappings.", Tools: []string{"whodb_platform_write_plan"}, WriteTools: []string{"whodb_platform_promote_file_to_dataset", "whodb_platform_action"}, VerifyTools: []string{"whodb_platform_dataset", "whodb_platform_dataset_rows"}},
				{Phase: "model", Description: "Create or update ontology and fast lookup definitions based on the dataset shape.", Tools: []string{"whodb_platform_data_model_summary", "whodb_platform_ontology_fast_lookup_suggestions"}, WriteTools: []string{"whodb_platform_create", "whodb_platform_update", "whodb_platform_create_ontology_fast_lookup"}, VerifyTools: []string{"whodb_platform_ontology", "whodb_platform_ontology_rows"}},
			},
		},
		{
			Name:        "debug_transform",
			Description: "Understand and debug a transform using runtime readiness, graph relationships, and run history.",
			Goal:        "Find why a transform is missing data, failing, or not updating downstream assets.",
			Stages:      []string{"automate", "runtime_support", "govern_and_change"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "orient", Description: "Check runtime readiness and selected transform metadata.", Tools: []string{"whodb_platform_runtime_readiness", "whodb_platform_transforms", "whodb_platform_transform"}},
				{Phase: "trace", Description: "Inspect resource graph and lineage around transform inputs/outputs.", Tools: []string{"whodb_platform_resource_graph", "whodb_platform_project_lineage", "whodb_platform_lineage_neighbors"}},
				{Phase: "runs", Description: "Inspect recent runs before rerunning or editing.", Tools: []string{"whodb_platform_transform_runs"}},
				{Phase: "change", Description: "Plan updates or reruns only after impact analysis.", Tools: []string{"whodb_platform_change_impact", "whodb_platform_write_plan"}, WriteTools: []string{"whodb_platform_update", "whodb_platform_action"}, VerifyTools: []string{"whodb_platform_transform_runs", "whodb_platform_resource_graph"}},
			},
		},
		{
			Name:        "prepare_function_deploy",
			Description: "Review function dependencies, runtime support, and impact before deploy or redeploy.",
			Goal:        "Deploy function behavior safely with provider/secret/ontology context.",
			Stages:      []string{"automate", "runtime_support", "govern_and_change"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "inspect", Description: "Read function metadata narrowly first; request files/content only when required.", Tools: []string{"whodb_platform_functions", "whodb_platform_function"}},
				{Phase: "dependencies", Description: "Check providers, secrets, ontologies, runtime readiness, and graph links.", Tools: []string{"whodb_platform_runtime_readiness", "whodb_platform_ai_providers", "whodb_platform_secrets", "whodb_platform_resource_graph"}},
				{Phase: "plan_deploy", Description: "Analyze impact and dry-run the deploy/redeploy action.", Tools: []string{"whodb_platform_change_impact", "whodb_platform_write_plan"}, WriteTools: []string{"whodb_platform_action"}, VerifyTools: []string{"whodb_platform_function", "whodb_platform_runtime_readiness"}},
				{Phase: "run", Description: "Start long work with the start_run action instead of execute, then wait on the returned run id.", WriteTools: []string{"whodb_platform_action"}, VerifyTools: []string{"whodb_platform_function_wait", "whodb_platform_function_runs"}},
			},
		},
		{
			Name:        "safe_delete_resource",
			Description: "Safely delete a resource only after graph/lineage impact and explicit confirmation.",
			Goal:        "Avoid deleting connected platform assets blindly.",
			Stages:      []string{"govern_and_change"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "identify", Description: "Resolve the exact resource id/name in the selected project.", Tools: []string{"whodb_platform_workspace_summary", "whodb_platform_resource_graph"}},
				{Phase: "impact", Description: "Read direct impact and lineage before delete.", Tools: []string{"whodb_platform_change_impact", "whodb_platform_project_lineage", "whodb_platform_lineage_neighbors"}},
				{Phase: "plan", Description: "Use write_plan with operation delete before calling the real delete tool.", Tools: []string{"whodb_platform_write_plan"}, WriteTools: []string{"whodb_platform_delete", "whodb_platform_source_delete"}, VerifyTools: []string{"whodb_platform_workspace_summary", "whodb_platform_resource_graph"}, Notes: []string{"Explain affected resources and ask for explicit approval before confirmation."}},
			},
		},
		{
			Name:        "project_import_export",
			Description: "Export, diff, plan, import, and verify project metadata bundles.",
			Goal:        "Move or reproduce project shape while keeping import writes reviewable.",
			Stages:      []string{"package", "govern_and_change"},
			Steps: []platformWorkflowRecipeStep{
				{Phase: "snapshot", Description: "Export project metadata; include file content only when explicitly needed.", Tools: []string{"whodb_platform_workspace_summary", "whodb_platform_bundle_export"}},
				{Phase: "compare", Description: "Diff bundle against selected project and build a dry-run import plan.", Tools: []string{"whodb_platform_bundle_diff", "whodb_platform_bundle_import_plan"}},
				{Phase: "import", Description: "Import only after user approval of the plan.", WriteTools: []string{"whodb_platform_bundle_import"}, VerifyTools: []string{"whodb_platform_workspace_summary", "whodb_platform_resource_graph"}},
			},
		},
	}
}

func buildPlatformOperatingRules() []string {
	return []string{
		"Treat sources as ingestion endpoints, not as the whole product.",
		"Start broad with workspace summary for unknown project questions, build plan for user goals, and gap analysis for missing pieces before drilling into individual resources.",
		"Use project health, workspace map, next actions, data model summary, runtime readiness, and resource graph as deeper diagnostics after the first-pass tools.",
		"Use datasets and ontologies to understand durable and semantic project state.",
		"Use transforms and functions to understand automation and executable behavior.",
		"Use secrets and AI providers as runtime metadata only; never expect credential values.",
		"Use lineage, change impact, and write plan before mutating connected resources.",
		"Do not infer authorization from MCP output; hosted backend permissions are authoritative for every operation.",
		"Default writes require user approval through the confirmation flow.",
	}
}

type platformToolGuideResource struct {
	ProductModel      string                      `json:"product_model"`
	Lifecycle         []platformLifecycleStep     `json:"lifecycle"`
	Recipes           []platformWorkflowRecipe    `json:"recipes"`
	Mode              string                      `json:"mode"`
	FieldProjection   string                      `json:"field_projection"`
	WriteBehavior     string                      `json:"write_behavior"`
	PermissionModel   string                      `json:"permission_model"`
	WorkspaceBehavior string                      `json:"workspace_behavior"`
	Categories        []platformToolGuideCategory `json:"categories"`
}

type platformToolGuideCategory struct {
	Name            string                      `json:"name"`
	Description     string                      `json:"description"`
	RecommendedUse  string                      `json:"recommended_use"`
	DefaultFields   []string                    `json:"default_fields,omitempty"`
	Tools           []platformToolGuideTool     `json:"tools"`
	SupportedWrites []platformToolGuideMutation `json:"supported_writes,omitempty"`
}

type platformToolGuideTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"read_only"`
}

type platformToolGuideMutation struct {
	Tool      string   `json:"tool"`
	Resources []string `json:"resources,omitempty"`
	Actions   []string `json:"actions,omitempty"`
}

func jsonResource(uri string, value any) (*mcp.ReadResourceResult, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{URI: uri, MIMEType: "application/json", Text: string(data)},
		},
	}, nil
}

func buildPlatformToolGuide(secOpts *SecurityOptions) platformToolGuideResource {
	toolByName := map[string]platformToolGuideTool{}
	for _, tool := range platformToolDefinitions() {
		if !platformToolEnabledForMode(tool.Name, secOpts) {
			continue
		}
		readOnly := true
		if tool.Annotations != nil {
			readOnly = tool.Annotations.ReadOnlyHint
		}
		toolByName[tool.Name] = platformToolGuideTool{
			Name:        tool.Name,
			Description: tool.Description,
			ReadOnly:    readOnly,
		}
	}

	categories := []platformToolGuideCategory{
		platformToolCategory(toolByName, "workspace", "Login, organization, and project discovery.", "Start here before any project-scoped read or write. Use setup_status first when the MCP client may not be logged in or may not have a selected workspace.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_project_create", Resources: []string{"project"}},
			{Tool: "whodb_platform_project_rename", Resources: []string{"project"}},
			{Tool: "whodb_platform_project_delete", Resources: []string{"project"}},
		},
			"whodb_platform_hosts", "whodb_platform_workspace_resolve", "whodb_platform_session_use", "whodb_platform_session_clear", "whodb_platform_setup_status", "whodb_platform_status", "whodb_platform_orgs", "whodb_platform_projects", "whodb_platform_project_create", "whodb_platform_project_rename", "whodb_platform_project_delete"),
		platformToolCategory(toolByName, "workspace_intelligence", "Workspace-level maps, relationship graph, and suggested next actions.", "Use these before per-resource reads when the user asks what exists, what is connected, or what should happen next.", []string{"counts", "warnings"}, nil,
			"whodb_platform_workspace_summary", "whodb_platform_build_plan", "whodb_platform_gap_analysis", "whodb_platform_workspace_map", "whodb_platform_resource_graph", "whodb_platform_next_actions", "whodb_platform_project_health", "whodb_platform_data_model_summary", "whodb_platform_runtime_readiness", "whodb_platform_change_impact", "whodb_platform_write_plan"),
		platformToolCategory(toolByName, "sources", "Hosted source discovery, connection metadata, data previews, and source writes.", "List sources with id/name/type first; inspect config only when needed because secrets are redacted.", []string{"id", "name", "type"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_source_create", Resources: []string{"source"}},
			{Tool: "whodb_platform_source_update", Resources: []string{"source"}},
			{Tool: "whodb_platform_source_delete", Resources: []string{"source"}},
		},
			"whodb_platform_sources", "whodb_platform_source_types", "whodb_platform_source_fields", "whodb_platform_source_objects", "whodb_platform_source_columns", "whodb_platform_source_rows", "whodb_platform_source_constraints", "whodb_platform_source_content", "whodb_platform_source_config", "whodb_platform_source_test", "whodb_platform_source_create", "whodb_platform_source_update", "whodb_platform_source_delete"),
		platformToolCategory(toolByName, "secrets", "Secret metadata only. Secret values are not returned.", "Use for secret names, ids, provider references, and configuration shape; never expect secret values.", []string{"id", "name", "type"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"secret"}},
			{Tool: "whodb_platform_update", Resources: []string{"secret"}},
			{Tool: "whodb_platform_delete", Resources: []string{"secret"}},
		},
			"whodb_platform_secrets"),
		platformToolCategory(toolByName, "ai_providers", "AI provider metadata and provider model discovery. API keys are not returned.", "Use provider lists before selecting models or making provider changes.", []string{"id", "name", "providerType"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"ai_provider"}},
			{Tool: "whodb_platform_update", Resources: []string{"ai_provider"}},
			{Tool: "whodb_platform_delete", Resources: []string{"ai_provider"}},
		},
			"whodb_platform_ai_providers", "whodb_platform_ai_provider_models"),
		platformToolCategory(toolByName, "ontology", "Ontology object types, fast lookups, rows, and linked records.", "List ontologies first, then inspect one ontology or preview rows only when needed.", []string{"id", "apiName", "displayName"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"ontology", "ontology_fast_lookup"}},
			{Tool: "whodb_platform_update", Resources: []string{"ontology"}},
			{Tool: "whodb_platform_delete", Resources: []string{"ontology", "ontology_fast_lookup"}},
			{Tool: "whodb_platform_create_ontology_fast_lookup", Resources: []string{"ontology_fast_lookup"}},
			{Tool: "whodb_platform_delete_ontology_fast_lookup", Resources: []string{"ontology_fast_lookup"}},
			{Tool: "whodb_platform_add_ontology_record", Resources: []string{"ontology"}},
			{Tool: "whodb_platform_add_ontology_records", Resources: []string{"ontology"}},
			{Tool: "whodb_platform_update_ontology_record", Resources: []string{"ontology"}},
			{Tool: "whodb_platform_delete_ontology_record", Resources: []string{"ontology"}},
			{Tool: "whodb_platform_action", Resources: []string{"ontology"}, Actions: []string{"add_records", "execute_behavior", "purge_data"}},
		},
			"whodb_platform_ontologies", "whodb_platform_ontology", "whodb_platform_ontology_fast_lookups", "whodb_platform_ontology_fast_lookup_suggestions", "whodb_platform_ontology_rows", "whodb_platform_ontology_follow_link", "whodb_platform_create_ontology_fast_lookup", "whodb_platform_delete_ontology_fast_lookup", "whodb_platform_add_ontology_record", "whodb_platform_update_ontology_record", "whodb_platform_delete_ontology_record"),
		platformToolCategory(toolByName, "ontology_analytics", "Answer data questions over ontology records: describe the model, then query, aggregate, profile, or find similar rows.", "Call whodb_platform_ontology_describe first so property names are known. Use ontology_query for filtered or grouped reads and ontology_aggregate for exact totals on large entities. Preview behavior actions before executing them.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"ontology"}, Actions: []string{"reembed"}},
		},
			"whodb_platform_ontology_describe", "whodb_platform_ontology_query", "whodb_platform_ontology_aggregate", "whodb_platform_ontology_stats", "whodb_platform_ontology_similar", "whodb_platform_ontology_embedding_jobs", "whodb_platform_ontology_behavior", "whodb_platform_ontology_behaviors_validate", "whodb_platform_ontology_record_capabilities", "whodb_platform_ontology_action_preview", "whodb_platform_ontology_action_executions"),
		platformToolCategory(toolByName, "ontology_sharing", "Share ontologies across projects in the organization and reference shared ontologies locally.", "Discover the owner ontology and create a reference first. A cross-project link needs targetKind=reference, targetReferenceId=<returned reference id>, and targetOntologyApiName=<owner apiName>; the local alias is not the link target. Verify with ontology_follow_link. Check reference impact before removing one.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"ontology"}, Actions: []string{"share", "unshare"}},
			{Tool: "whodb_platform_create", Resources: []string{"ontology_reference"}},
			{Tool: "whodb_platform_delete", Resources: []string{"ontology_reference"}},
		},
			"whodb_platform_shared_ontologies", "whodb_platform_discover_shared_ontologies", "whodb_platform_ontology_references", "whodb_platform_ontology_reference_impact", "whodb_platform_ontology_follow_link"),
		platformToolCategory(toolByName, "datasets", "Dataset metadata and dataset row previews.", "List datasets first; preview rows only when needed for the user request.", []string{"id", "name"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"dataset"}},
			{Tool: "whodb_platform_update", Resources: []string{"dataset"}},
			{Tool: "whodb_platform_delete", Resources: []string{"dataset"}},
			{Tool: "whodb_platform_create_dataset", Resources: []string{"dataset"}},
			{Tool: "whodb_platform_action", Resources: []string{"dataset"}, Actions: []string{"purge_data"}},
		},
			"whodb_platform_datasets", "whodb_platform_dataset", "whodb_platform_dataset_rows", "whodb_platform_create_dataset"),
		platformToolCategory(toolByName, "lineage", "Project and node lineage graph inspection.", "Use project lineage for broad context and neighbor/root lineage for focused graph expansion.", nil, nil,
			"whodb_platform_lineage", "whodb_platform_lineage_neighbors", "whodb_platform_project_lineage"),
		platformToolCategory(toolByName, "transforms", "Transform metadata, runs, and run actions.", "List transforms before run history; run transforms only after explicit user approval.", []string{"id", "name"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"transform"}},
			{Tool: "whodb_platform_update", Resources: []string{"transform"}},
			{Tool: "whodb_platform_delete", Resources: []string{"transform"}},
			{Tool: "whodb_platform_action", Resources: []string{"transform"}, Actions: []string{"run", "cancel_run"}},
		},
			"whodb_platform_transforms", "whodb_platform_transform", "whodb_platform_transform_runs", "whodb_platform_transform_preview", "whodb_platform_transform_wait"),
		platformToolCategory(toolByName, "functions", "Function metadata, function files, deploy and redeploy actions, and persisted runs.", "List functions with narrow fields; request files/content only when needed. Use start_run plus function_wait for work that may outlast one request.", []string{"id", "name"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"function"}},
			{Tool: "whodb_platform_update", Resources: []string{"function"}},
			{Tool: "whodb_platform_delete", Resources: []string{"function"}},
			{Tool: "whodb_platform_action", Resources: []string{"function"}, Actions: []string{"deploy", "redeploy", "execute", "start_run", "generate_test_input"}},
			{Tool: "whodb_platform_action", Resources: []string{"function_run"}, Actions: []string{"cancel"}},
		},
			"whodb_platform_functions", "whodb_platform_function", "whodb_platform_function_runs", "whodb_platform_function_wait"),
		platformToolCategory(toolByName, "files", "Project file browsing, previews, column inspection, search, tabular file discovery, and storage usage.", "Search or list files first; inspect tabular columns before promotion; preview file contents only when required.", []string{"id", "name", "isTabular"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"folder"}},
			{Tool: "whodb_platform_delete", Resources: []string{"file", "folder"}},
			{Tool: "whodb_platform_action", Resources: []string{"file", "folder"}, Actions: []string{"upload", "rename", "move", "promote_to_dataset", "restore", "purge"}},
			{Tool: "whodb_platform_restore", Resources: []string{"file", "folder"}},
			{Tool: "whodb_platform_promote_file_to_dataset", Resources: []string{"file"}},
		},
			"whodb_platform_files", "whodb_platform_file_preview", "whodb_platform_file_inspect", "whodb_platform_file_search", "whodb_platform_tabular_files", "whodb_platform_storage_usage", "whodb_platform_promote_file_to_dataset"),
		platformToolCategory(toolByName, "apps", "Ontology-powered application definitions, generated files, views, and promoted versions.", "Inspect the app and its ontology/function dependencies. Look up exact component and SDK contracts before editing files. App HTML and file content can be large, so request them only when needed.", []string{"id", "name", "description"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"app"}},
			{Tool: "whodb_platform_update", Resources: []string{"app"}},
			{Tool: "whodb_platform_delete", Resources: []string{"app"}},
			{Tool: "whodb_platform_action", Resources: []string{"app"}, Actions: []string{"restore", "purge", "generate", "upsert_file", "delete_file", "restore_version_to_draft"}},
		},
			"whodb_platform_app_components", "whodb_platform_app_component", "whodb_platform_app_sdks", "whodb_platform_app_sdk", "whodb_platform_apps", "whodb_platform_app", "whodb_platform_app_files", "whodb_platform_app_logic_graph", "whodb_platform_app_view", "whodb_platform_app_version_view"),
		platformToolCategory(toolByName, "versions_and_packages", "Promoted versions, active production state, package creation, installation, sharing, and updates.", "Preview package operations and inspect requirements before installing or importing. Use object version reads before promote or rollback actions.", []string{"id", "name", "version", "status"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"package"}},
			{Tool: "whodb_platform_action", Resources: []string{"package"}, Actions: []string{"install", "install_shared", "update_installation", "uninstall", "import", "import_shared", "create_share"}},
		},
			"whodb_platform_object_versions", "whodb_platform_active_version", "whodb_platform_project_active_versions", "whodb_platform_packages", "whodb_platform_package", "whodb_platform_package_installations", "whodb_platform_package_installation_update", "whodb_platform_package_library", "whodb_platform_shared_package", "whodb_platform_preview_create_package", "whodb_platform_preview_install_package", "whodb_platform_preview_import_package", "whodb_platform_preview_shared_install", "whodb_platform_preview_shared_import"),
		platformToolCategory(toolByName, "project_lifecycle", "Restore or permanently purge soft-deleted projects.", "List candidates with whodb_platform_deleted_resources, restore when in doubt, and purge only after the user confirms data loss is intended.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_restore", Resources: []string{"project"}},
			{Tool: "whodb_platform_action", Resources: []string{"project"}, Actions: []string{"restore", "purge"}},
			{Tool: "whodb_platform_action", Resources: []string{"app"}, Actions: []string{"cancel_generation"}},
		}),
		platformToolCategory(toolByName, "service_accounts", "Service accounts and API keys for automation and SDK access.", "Create the account, then issue a key. The rawKey is shown once; relay it to the user and never log it.", []string{"id", "name"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"organization"}, Actions: []string{"create_service_account", "delete_service_account", "create_service_account_key", "revoke_service_account_key"}},
		},
			"whodb_platform_service_accounts"),
		platformToolCategory(toolByName, "lineage_providers", "External OpenLineage providers feeding project lineage.", "List providers before saving; apiKey is write-only.", []string{"id", "name"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"lineage_provider"}},
			{Tool: "whodb_platform_update", Resources: []string{"lineage_provider"}},
			{Tool: "whodb_platform_delete", Resources: []string{"lineage_provider"}},
		},
			"whodb_platform_lineage_providers"),
		platformToolCategory(toolByName, "member_administration", "Per-member ownership and access views for offboarding and sharing decisions.", "Check owned resources and share dependents before removing a member or sharing a resource.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"organization"}, Actions: []string{"rename_team"}},
		},
			"whodb_platform_user_owned_resources", "whodb_platform_user_resource_access", "whodb_platform_share_dependents"),
		platformToolCategory(toolByName, "package_publishing", "Changelogs, media and reviews for packages, plus organization-wide installation visibility.", "Add a changelog entry when publishing a new package version.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"package"}, Actions: []string{"add_changelog", "add_media", "review"}},
		},
			"whodb_platform_org_package_installations", "whodb_platform_app_page_files"),
		platformToolCategory(toolByName, "governance", "Organization resources, teams, sharing, grants, and project access visibility.", "Use these reads to understand the signed-in user's effective permissions and current access before sharing or administrative writes.", []string{"id", "resourceType", "role"}, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"organization", "resource"}, Actions: []string{"rename", "delete", "invite_user", "grant_access", "revoke_access", "create_team", "delete_team", "add_team_member", "remove_team_member", "share_by_email", "transfer_ownership"}},
		},
			"whodb_platform_resource_access", "whodb_platform_resource_permissions", "whodb_platform_resource_types_access", "whodb_platform_deletion_impact", "whodb_platform_deleted_resources", "whodb_platform_project_access", "whodb_platform_project_resources", "whodb_platform_org_resources", "whodb_platform_org_members", "whodb_platform_org_domains", "whodb_platform_org_sso", "whodb_platform_shared_with_me", "whodb_platform_shared_by_me", "whodb_platform_my_grants", "whodb_platform_teams", "whodb_platform_team_members"),

		platformToolCategory(toolByName, "edge_operations", "Inspect edge devices, runs and schedules.", "Requires explicit device execution access, a matching function assignment, and a promoted asynchronous Python function or live Python service. Inspect the same run after a timeout; keep a stable idempotency key for retries. Enrollment and downloads remain in the browser/device workflow.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"edge_function"}, Actions: []string{"run"}},
			{Tool: "whodb_platform_create", Resources: []string{"edge_schedule"}},
			{Tool: "whodb_platform_action", Resources: []string{"edge_schedule"}, Actions: []string{"stop"}},
		}, "whodb_platform_edge_runners", "whodb_platform_edge_run", "whodb_platform_edge_runs", "whodb_platform_edge_schedules"),
		platformToolCategory(toolByName, "script_previews", "Curated script dependencies and confirmed isolated previews.", "Inspect curated packages, then request action resource=script action=execute. sampleData is JSON {columns, rows}; omitted input uses built-in sample rows. Check success/runtime/error; missing runtimes fail.", nil, []platformToolGuideMutation{{Tool: "whodb_platform_action", Resources: []string{"script"}, Actions: []string{"execute"}}}, "whodb_platform_script_packages", "whodb_platform_script_package_search", "whodb_platform_script_package"),
		platformToolCategory(toolByName, "billing_inspection", "Read-only subscription, plan catalog and change eligibility.", "Use organization scope. Preview reports blockers without changing billing. A missing billing configuration is an explicit error.", nil, nil, "whodb_platform_subscription", "whodb_platform_plans", "whodb_platform_plan_features", "whodb_platform_subscription_preview"),
		platformToolCategory(toolByName, "platform_observability", "Inspect access, AI results, usage and recent pipeline history.", "AI sessions are scoped to the signed-in user. Follow analysis nextCursor and app access offsets; preserve warnings and execution completeness. These tools do not resume AI work or change billing.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_action", Resources: []string{"agent_session"}, Actions: []string{"cancel"}},
		}, "whodb_platform_transform_run", "whodb_platform_app_access", "whodb_platform_project_transform_runs", "whodb_platform_agent_sessions", "whodb_platform_agent_session", "whodb_platform_analysis_artifact", "whodb_platform_analysis_artifact_page", "whodb_platform_usage", "whodb_platform_entitlements", "whodb_platform_feature_access"),
		platformToolCategory(toolByName, "generic_writes", "Generic hosted create, update, delete, and action tools for supported platform resources.", "Use only after reading current state and obtaining user approval for the exact confirmation preview.", nil, []platformToolGuideMutation{
			{Tool: "whodb_platform_create", Resources: []string{"secret", "ai_provider", "ontology", "ontology_fast_lookup", "dataset", "transform", "folder", "function", "app", "package", "source_object"}},
			{Tool: "whodb_platform_update", Resources: []string{"secret", "ai_provider", "ontology", "dataset", "transform", "function", "app", "source_object"}},
			{Tool: "whodb_platform_delete", Resources: []string{"secret", "ai_provider", "ontology", "ontology_fast_lookup", "dataset", "transform", "file", "folder", "function", "app", "source_object"}},
			{Tool: "whodb_platform_action", Resources: []string{"transform", "file", "folder", "function", "app", "package", "object", "organization", "resource"}, Actions: []string{"run", "upload", "rename", "move", "promote_to_dataset", "deploy", "redeploy", "test", "preview", "execute", "start_run", "promote", "rollback", "restore", "purge", "generate", "install", "import", "share_by_email"}},
		},
			"whodb_platform_write_plan", "whodb_platform_create", "whodb_platform_update", "whodb_platform_delete", "whodb_platform_action", "whodb_platform_pending", "whodb_platform_confirm"),
	}

	return platformToolGuideResource{
		ProductModel:      buildPlatformProductModel(),
		Lifecycle:         buildPlatformLifecycle(),
		Recipes:           filterPlatformWorkflowRecipes(buildPlatformWorkflowRecipes(), toolByName),
		Mode:              platformResourceMode(secOpts),
		FieldProjection:   "Use fields on supported read tools to request only the top-level fields needed, then call again with more fields if needed.",
		WriteBehavior:     platformResourceWriteBehavior(secOpts) + " Read whodb://platform/schema payload_shapes before using generic write tools.",
		PermissionModel:   "The hosted platform is authoritative for permissions. Workspace selection only scopes requests after token-backed authorization.",
		WorkspaceBehavior: "Use whodb_platform_hosts to discover saved logins. For a chat that stays on one host, call whodb_platform_session_use with workspace {host, org, project} once; later calls without workspace use that session default and nothing is saved to disk. Pass workspace {host, org, project} on individual calls to target other hosts/projects, including in parallel. Resolution order: explicit workspace, then session default, then process overrides, then saved CLI defaults.",
		Categories:        filterPlatformToolGuideCategories(categories),
	}
}

func filterPlatformWorkflowRecipes(recipes []platformWorkflowRecipe, toolByName map[string]platformToolGuideTool) []platformWorkflowRecipe {
	filtered := make([]platformWorkflowRecipe, 0, len(recipes))
	for _, recipe := range recipes {
		recipe.Steps = filterPlatformWorkflowRecipeSteps(recipe.Steps, toolByName)
		filtered = append(filtered, recipe)
	}
	return filtered
}

func filterPlatformWorkflowRecipeSteps(steps []platformWorkflowRecipeStep, toolByName map[string]platformToolGuideTool) []platformWorkflowRecipeStep {
	filtered := make([]platformWorkflowRecipeStep, 0, len(steps))
	for _, step := range steps {
		step.Tools = filterPlatformToolNames(step.Tools, toolByName)
		step.WriteTools = filterPlatformToolNames(step.WriteTools, toolByName)
		step.VerifyTools = filterPlatformToolNames(step.VerifyTools, toolByName)
		filtered = append(filtered, step)
	}
	return filtered
}

func filterPlatformToolNames(toolNames []string, toolByName map[string]platformToolGuideTool) []string {
	filtered := make([]string, 0, len(toolNames))
	for _, toolName := range toolNames {
		if _, ok := toolByName[toolName]; ok {
			filtered = append(filtered, toolName)
		}
	}
	return filtered
}

func filterPlatformToolGuideCategories(categories []platformToolGuideCategory) []platformToolGuideCategory {
	result := make([]platformToolGuideCategory, 0, len(categories))
	for _, category := range categories {
		if len(category.Tools) > 0 || len(category.SupportedWrites) > 0 {
			result = append(result, category)
		}
	}
	return result
}

func platformToolCategory(toolByName map[string]platformToolGuideTool, name, description, recommendedUse string, defaultFields []string, writes []platformToolGuideMutation, toolNames ...string) platformToolGuideCategory {
	tools := make([]platformToolGuideTool, 0, len(toolNames))
	for _, toolName := range toolNames {
		if tool, ok := toolByName[toolName]; ok {
			tools = append(tools, tool)
		}
	}
	return platformToolGuideCategory{
		Name:            name,
		Description:     description,
		RecommendedUse:  recommendedUse,
		DefaultFields:   defaultFields,
		Tools:           tools,
		SupportedWrites: filterPlatformGuideWrites(toolByName, writes),
	}
}

func filterPlatformGuideWrites(toolByName map[string]platformToolGuideTool, writes []platformToolGuideMutation) []platformToolGuideMutation {
	result := make([]platformToolGuideMutation, 0, len(writes))
	for _, write := range writes {
		if _, ok := toolByName[write.Tool]; ok {
			result = append(result, write)
		}
	}
	return result
}

func platformToolEnabledForMode(name string, secOpts *SecurityOptions) bool {
	if secOpts == nil {
		secOpts = &SecurityOptions{ConfirmWrites: true}
	}
	if secOpts.ToolEnablement != nil && !secOpts.ToolEnablement.isToolEnabled(name) {
		return false
	}
	if name == "whodb_platform_pending" || name == "whodb_platform_confirm" {
		return secOpts.ConfirmWrites && !secOpts.ReadOnly
	}
	if secOpts.ReadOnly {
		for _, tool := range platformToolDefinitions() {
			if tool.Name == name {
				return tool.Annotations != nil && tool.Annotations.ReadOnlyHint
			}
		}
	}
	return true
}

func platformResourceMode(secOpts *SecurityOptions) string {
	switch {
	case secOpts != nil && secOpts.ReadOnly:
		return "read_only"
	case secOpts != nil && secOpts.AllowWrite:
		return "allow_write"
	case secOpts != nil && secOpts.ConfirmWrites:
		return "confirm_writes"
	default:
		return "confirm_writes"
	}
}

func platformResourceWriteBehavior(secOpts *SecurityOptions) string {
	switch platformResourceMode(secOpts) {
	case "read_only":
		return "Write tools are hidden."
	case "allow_write":
		return "Write tools execute immediately. Ask the user for confirmation before calling a mutating tool."
	default:
		return "Write tools return confirmation_required, confirmation_token, confirmation_preview, and confirmation_expiry. Call whodb_platform_confirm only after explicit user approval."
	}
}

// registerPrompts registers MCP prompts for AI assistant guidance.
func registerPrompts(server *mcp.Server) {
	// query_help - Guidance on writing SQL queries
	server.AddPrompt(&mcp.Prompt{
		Name:        "query_help",
		Title:       "SQL Query Help",
		Description: "Get guidance on writing SQL queries with WhoDB, including best practices and examples.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "database_type",
				Title:       "Database Type",
				Description: "The type of database (postgres, mysql, sqlite, duckdb, etc.) for dialect-specific help.",
				Required:    false,
			},
			{
				Name:        "query_type",
				Title:       "Query Type",
				Description: "The type of query you need help with (select, insert, update, delete, join, aggregate).",
				Required:    false,
			},
		},
	}, handleQueryHelpPrompt)

	// schema_exploration_help - Guidance on exploring database structure
	server.AddPrompt(&mcp.Prompt{
		Name:        "schema_exploration_help",
		Title:       "Schema Exploration Help",
		Description: "Learn how to effectively explore database schemas, tables, and relationships using WhoDB tools.",
	}, handleSchemaExplorationHelpPrompt)

	// workflow_help - Common database workflows
	server.AddPrompt(&mcp.Prompt{
		Name:        "workflow_help",
		Title:       "Database Workflow Help",
		Description: "Get guidance on common database workflows like data analysis, debugging queries, or understanding table relationships.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "workflow",
				Title:       "Workflow Type",
				Description: "The workflow you need help with (analysis, debugging, relationships, migration).",
				Required:    false,
			},
		},
	}, handleWorkflowHelpPrompt)
}

func registerPlatformPrompts(server *mcp.Server) {
	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_build_app_workflow",
		Title:       "Design, Build, and Verify a WhoDB App",
		Description: "Design a distinctive app from its brief and real project data, build working flows, and critique screenshots before promotion. Includes hosted MCP and local folder paths.",
	}, handlePlatformBuildAppWorkflowPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_overview",
		Title:       "WhoDB Platform Overview",
		Description: "Understand hosted WhoDB platform MCP mode, workspace selection, permissions, and field projection.",
	}, handlePlatformOverviewPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_read_workflow",
		Title:       "WhoDB Platform Read Workflow",
		Description: "Use hosted WhoDB platform read tools safely and efficiently.",
	}, handlePlatformReadWorkflowPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_write_safety",
		Title:       "WhoDB Platform Write Safety",
		Description: "Handle hosted WhoDB platform write confirmations and destructive actions safely.",
	}, handlePlatformWriteSafetyPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_source_workflow",
		Title:       "WhoDB Platform Source Workflow",
		Description: "Manage hosted WhoDB platform sources from discovery through create, update, and delete.",
	}, handlePlatformSourceWorkflowPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_analyze_project",
		Title:       "Analyze WhoDB Platform Project",
		Description: "Analyze a selected hosted project as a whole before choosing per-resource tools.",
	}, handlePlatformAnalyzeProjectPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_prepare_safe_write",
		Title:       "Prepare Safe WhoDB Platform Write",
		Description: "Plan and explain hosted platform writes before using mutating tools.",
	}, handlePlatformPrepareSafeWritePrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_debug_missing_data",
		Title:       "Debug Missing WhoDB Platform Data",
		Description: "Trace missing or unexpected hosted project data across sources, files, datasets, ontologies, transforms, and lineage.",
	}, handlePlatformDebugMissingDataPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_build_ontology_workflow",
		Title:       "Build WhoDB Platform Ontology Workflow",
		Description: "Create or improve ontology workflows from hosted sources, files, datasets, and relationships.",
	}, handlePlatformBuildOntologyWorkflowPrompt)

	server.AddPrompt(&mcp.Prompt{
		Name:        "whodb_platform_import_export_workflow",
		Title:       "WhoDB Platform Import Export Workflow",
		Description: "Prepare bundle export, diff, import planning, and import confirmation workflows.",
	}, handlePlatformImportExportWorkflowPrompt)
}

func handlePlatformBuildAppWorkflowPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	return platformPromptResult("Design, build, and verify a WhoDB app", `Build the app the user actually described. Treat visual quality and working behavior as equal requirements. Read whodb://platform/app-workflow for the complete hosted MCP and local CLI paths; read whodb://platform/schema for exact hosted write payloads. Check tools/list and filesystem access before choosing a path. Do not claim local file access or in-app builder node tools that are unavailable in this session.

1. Ground the brief. Identify the audience, primary job, most important screen, and any brand or reference image. Preserve the user's stated aesthetic. If the subject is missing, propose one concrete subject and get clarification. Inspect an existing app when redesigning. Inspect real ontology schemas, representative rows, functions, and runtime dependencies before designing data views or actions. Use real field names and domain language, not invented data contracts.

2. Set a visual direction before writing files. In a compact plan, choose a context-specific layout concept, type hierarchy, 4-6 named color tokens, spacing/density, and one memorable detail. State how the first screen directs attention to the user's main job. Review the plan against the brief: replace choices that could fit any unrelated app. Use a coherent design system across pages. Let borders, labels, color, and motion communicate information; avoid decorative card grids, generic gradients, repeated all-caps labels, and motion on every element unless the brief calls for them. Keep copy concrete and action labels consistent with what their handlers do. Prefer a strong composition with restrained supporting details over visual noise.

3. Build a complete working draft. Plan pages, shared navigation, state, overlays, loading/empty/error states, and event-to-result flows. Prefer direct named app behavior bindings for native business commands, with role and ownership rules enforced in behaviors. Keep functions for signatures, validated files and integrations. Validate bindings through apps check and test role denials, replay and rollback before promotion. Call whodb_platform_app_components/whodb_platform_app_component and whodb_platform_app_sdks/whodb_platform_app_sdk for exact component and SDK contracts before writing unfamiliar trees or scripts. Use editable component trees and scripts with the real ontology/function bindings. Make controls keyboard reachable with visible focus and readable contrast. Do not leave placeholder actions or fake success states. For a pinned desktop sidebar, make the main pane the scroll container so long pages do not move the sidebar.

4. Critique the rendered app. Use whodb_platform_app_view and whodb_platform_app_screenshot for desktop, mobile, tablet, and landscape views; when working from local files use whodb apps verify and inspect its screenshot and trace. Inspect the image itself for hierarchy, legibility, spacing, clipping, density, and the intended focal point. Check the longest page's scrolling, each page and overlay, and at least one complete user task. Use whodb_platform_app_logic_graph plus interaction traces and console/network diagnostics to follow a button from event through handler, state or SDK call, and visible result. Fix the specific issues found, then capture again. Read back draft files and bindings before promotion; promote only after review.

For local CLI previews, align --host, --org, and --project with the intended MCP workspace: local files are overlaid, but ontology and function calls use the hosted project. Choose an isolated workspace for actions. --allow-writes=false blocks ctx.whodb.call() even for reporting functions because execution uses a GraphQL mutation; it also blocks ctx.whodb.action() commands. Use function calls only where execution is permitted. Follow the active MCP write confirmation mode.`)
}

func platformPromptResult(description, content string) (*mcp.GetPromptResult, error) {
	return &mcp.GetPromptResult{
		Description: description,
		Messages: []*mcp.PromptMessage{
			{
				Role:    "user",
				Content: &mcp.TextContent{Text: content},
			},
		},
	}, nil
}

func handlePlatformOverviewPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `You are using WhoDB hosted platform MCP mode.

WhoDB EE is a hosted data workspace and semantic application platform. Do not treat it as only a data-source browser. Data enters through sources and files, becomes durable datasets, is modeled as ontologies, moves through transforms, gains executable behavior through functions, uses secrets and AI providers at runtime, and is governed by lineage, project scope, and permissions.

Only whodb_platform_* tools are available. Local database tools such as whodb_query and whodb_connections are not exposed in this mode.

Start with whodb_platform_hosts to discover saved hosts. Use whodb_platform_orgs with workspace {host}, then whodb_platform_projects with workspace {host, org}. When the user names a host for the whole conversation (for example UAT or production), call whodb_platform_session_use with workspace {host, org, project} once; later calls that omit workspace use that session default, and it is never saved to disk or shared with other sessions. Pass workspace {host, org, project} on individual calls to target another host or project; one MCP connection supports multiple hosts and projects, including parallel calls. Resolution order for an omitted workspace: session default, then process overrides, then saved CLI defaults. Check returned scope before interpreting results. whodb use only changes saved CLI defaults and affects every session; do not use it to switch hosts for one chat. If a host needs authentication, ask the user to run whodb login --host <host>.

Backend permissions are authoritative. The CLI may select a workspace, but the hosted platform decides what the signed-in user can read or change.

For platform-wide understanding and workflow recipes, read whodb://platform/concepts or call whodb_platform_workspace_summary first. Use whodb_platform_build_plan when the user has a build/workflow/app goal, and whodb_platform_gap_analysis when the user asks what is missing. Use project_health, workspace_map, next_actions, data_model_summary, runtime_readiness, and resource_graph as deeper diagnostics before drilling into a single resource.

For read tools that accept fields, request only fields needed for the current answer, then request more fields only if needed.`

	return platformPromptResult("WhoDB hosted platform MCP mode guidance", content)
}

func handlePlatformReadWorkflowPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Use this read workflow for WhoDB hosted platform data.

1. Call whodb_platform_setup_status if login/workspace setup may be unknown.
2. Call whodb_platform_status.
3. If needed, discover workspace with whodb_platform_orgs and whodb_platform_projects.
4. Use the first-pass project tools before older diagnostic tools:
   - whodb_platform_workspace_summary first when the user asks what exists, where to start, or what the project can support
   - whodb_platform_build_plan when the user asks how to build an app, workflow, data product, ontology flow, transform pipeline, or AI-backed function
   - whodb_platform_gap_analysis when the user asks what is missing, blocked, incomplete, or needed next
5. Use deeper diagnostics only after the first pass or when the task specifically needs them:
   - whodb_platform_project_health for checks, counts, warnings, and next steps
   - whodb_platform_data_model_summary for sources, files, datasets, ontologies, and relationships
   - whodb_platform_runtime_readiness for functions, transforms, secrets, and AI providers
   - whodb_platform_resource_graph for connected project resources
   - whodb_platform_workspace_map for a full resource inventory
   - whodb_platform_next_actions for deterministic action ranking
6. Use narrow list tools when the task is already about one resource family:
   - whodb_platform_sources for sources
   - whodb_platform_datasets for datasets
   - whodb_platform_ontologies for ontology types
   - whodb_platform_transforms for transforms
   - whodb_platform_functions for functions
   - whodb_platform_files for files
   - whodb_platform_ai_providers for AI provider metadata
   - whodb_platform_secrets for secret metadata only
7. Use detail tools only after selecting a specific id/name.
8. Use fields to request only what you need. Avoid file contents, function files, source content, and row previews unless the user asks for them or they are required.
9. Never treat absence of returned data as proof the resource does not exist unless the hosted platform returned a successful response for the selected workspace.`

	return platformPromptResult("WhoDB hosted platform read workflow", content)
}

func handlePlatformWriteSafetyPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Use this safety workflow before hosted platform writes.

Hosted create, update, delete, and action tools are mutating operations. In default mode, they return confirmation_required, confirmation_token, confirmation_preview, and confirmation_expiry. They do not execute until whodb_platform_confirm is called.

Before confirming:
1. Explain the confirmation_preview to the user.
2. Call out destructive or high-impact actions explicitly, including delete, move, deploy, redeploy, run, upload, source changes, source object changes, secret changes, and AI provider changes.
3. Do not call whodb_platform_confirm unless the user clearly approves that exact preview.
4. If the user changes their mind or asks for edits, rerun the write tool to produce a new confirmation token.
5. Use whodb_platform_pending only to recover pending tokens; do not use it as approval.

In --read-only or --safe-mode, hosted write tools are hidden. In --allow-write, writes execute immediately, so ask for user confirmation before calling the mutating tool itself.`

	return platformPromptResult("WhoDB hosted platform write safety workflow", content)
}

func handlePlatformSourceWorkflowPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Use this workflow for hosted source management.

For discovery:
1. Call whodb_platform_sources with fields such as ["id", "name", "type"].
2. Use whodb_platform_source_config only when you need saved connection shape; secrets are redacted.
3. Use whodb_platform_source_objects, whodb_platform_source_columns, and whodb_platform_source_rows to inspect data.

For creating a source:
1. Call whodb_platform_source_types.
2. Call whodb_platform_source_fields for the chosen source_type.
3. Ask the user for required connection fields. Treat password, token, secret, key, and private-key fields as sensitive.
4. Optionally call whodb_platform_source_test with draft config.
5. Call whodb_platform_source_create.
6. Explain the confirmation_preview and call whodb_platform_confirm only after approval.

For updating a source:
1. Call whodb_platform_sources to select the source.
2. Call whodb_platform_source_config if you need to preserve existing redacted fields.
3. Send only changed fields to whodb_platform_source_update.
4. Confirm only after user approval.

For deleting a source:
1. Call whodb_platform_sources to verify id/name.
2. Call whodb_platform_source_delete.
3. Explain that deletion is destructive and confirm only after user approval.`

	return platformPromptResult("WhoDB hosted platform source workflow", content)
}

func handlePlatformAnalyzeProjectPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Analyze the selected WhoDB hosted project as a whole.

Think in WhoDB EE lifecycle terms: scope -> ingest -> persist -> model -> automate -> runtime support -> govern/change -> package. Sources are only ingestion endpoints.

1. Call whodb_platform_setup_status if the MCP session may not be configured yet.
2. Call whodb_platform_status to confirm host, user, organization, and project.
3. Read whodb://platform/concepts if you need the product model or a workflow recipe such as zero_to_app, connect_source_to_dataset, file_to_dataset_to_ontology, debug_transform, prepare_function_deploy, safe_delete_resource, or project_import_export.
4. Call whodb_platform_workspace_summary with fields ["scope","counts","highlights","gaps","next_actions","recommended_tools"].
5. If the user has a build/workflow/app goal, call whodb_platform_build_plan with that goal.
6. If the user asks what is missing or blocked, call whodb_platform_gap_analysis with that goal.
7. Use whodb_platform_project_health, whodb_platform_data_model_summary, whodb_platform_runtime_readiness, whodb_platform_workspace_map, or whodb_platform_next_actions only when the summary/plan/gap output says deeper diagnostics are needed.
8. Use whodb_platform_resource_graph or whodb_platform_change_impact before recommending updates, deletes, deploys, runs, moves, or promotions.
9. Only then use per-resource tools, requesting narrow fields first.`

	return platformPromptResult("WhoDB hosted platform project analysis workflow", content)
}

func handlePlatformPrepareSafeWritePrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Prepare hosted platform writes safely.

1. Read current state with the narrowest relevant read tool.
2. Call whodb_platform_change_impact for existing resources before update, delete, deploy, run, move, or promotion work.
3. Call whodb_platform_write_plan with the same resource, operation, action, id, and payload_json you intend to use for the real write.
4. Explain the returned preview, payload_keys, affected resources, warnings, and suggested_reads to the user.
5. If the user approves, call the real mutating tool. In default mode it returns a confirmation token; do not call whodb_platform_confirm until the user approves that exact confirmation preview.`

	return platformPromptResult("WhoDB hosted platform safe write planning workflow", content)
}

func handlePlatformDebugMissingDataPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Debug missing or unexpected hosted project data.

1. Confirm workspace with whodb_platform_status.
2. Call whodb_platform_workspace_summary and inspect warnings, gaps, and recommended_tools.
3. Call whodb_platform_gap_analysis with the user's missing-data goal.
4. Use whodb_platform_data_model_summary for missing datasets, ontologies, file promotion, or source-to-model relationships only if recommended or needed.
5. Use whodb_platform_resource_graph to find whether the resource exists under another connected node.
6. For source-backed issues, inspect whodb_platform_sources, whodb_platform_source_objects, whodb_platform_source_columns, and row previews only if needed.
7. For transform/function issues, inspect whodb_platform_runtime_readiness, transform runs, function deployment status, and change impact.`

	return platformPromptResult("WhoDB hosted platform missing data debugging workflow", content)
}

func handlePlatformBuildOntologyWorkflowPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Build or improve ontology workflows in WhoDB hosted platform.

1. Start with whodb_platform_workspace_summary using an ontology-specific goal.
2. Use whodb_platform_gap_analysis to identify missing datasets, ontology object types, links, or lookup structure.
3. Use whodb_platform_data_model_summary to inspect existing sources, datasets, ontologies, and relationships.
4. Inspect candidate datasets with whodb_platform_dataset and preview rows only when needed.
5. Inspect existing ontologies with whodb_platform_ontology and whodb_platform_ontology_fast_lookup_suggestions.
6. For a cross-project link, call whodb_platform_discover_shared_ontologies and inspect the owner ontology's actual apiName. Create an ontology_reference in the consumer project, then read its returned id. In OntologyLinkInput set targetKind="reference", targetReferenceId to that id, and targetOntologyApiName to the owner ontology apiName. The local reference alias is not targetOntologyApiName. Preserve the source/target foreign-key properties and compatible storage mode.
7. Use whodb_platform_change_impact before changing ontology definitions or linked resources.
8. Use whodb_platform_write_plan before creating or updating ontology resources, records, or fast lookups.
9. After saving a link, call whodb_platform_ontology_follow_link with a representative source row. A saved definition alone does not prove traversal works.
10. Keep backend permissions authoritative and use confirmation flow for every write.`

	return platformPromptResult("WhoDB hosted platform ontology workflow", content)
}

func handlePlatformImportExportWorkflowPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	const content = `Use this workflow for hosted project import and export.

1. Call whodb_platform_status and whodb_platform_workspace_summary.
2. Use whodb_platform_bundle_export to capture current metadata; include file content only when the user explicitly needs it.
3. Use whodb_platform_bundle_diff before importing into a selected project.
4. Use whodb_platform_bundle_import_plan to review create/skip actions without writing.
5. Explain the plan and ask for user approval before whodb_platform_bundle_import.
6. After import, rerun whodb_platform_workspace_summary and whodb_platform_resource_graph to verify the workspace shape.`

	return platformPromptResult("WhoDB hosted platform import export workflow", content)
}

// handleQueryHelpPrompt returns guidance for writing SQL queries.
func handleQueryHelpPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	dbType := ""
	queryType := ""
	if req.Params.Arguments != nil {
		if v, ok := req.Params.Arguments["database_type"]; ok {
			dbType = v
		}
		if v, ok := req.Params.Arguments["query_type"]; ok {
			queryType = v
		}
	}

	content := buildQueryHelpContent(dbType, queryType)
	return &mcp.GetPromptResult{
		Description: "SQL query guidance for WhoDB",
		Messages: []*mcp.PromptMessage{
			{
				Role:    "user",
				Content: &mcp.TextContent{Text: content},
			},
		},
	}, nil
}

// handleSchemaExplorationHelpPrompt returns guidance for exploring database structure.
func handleSchemaExplorationHelpPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	content := `I need help exploring a database schema. Please guide me through the WhoDB workflow:

## Recommended Exploration Workflow

1. **Start with connections** - Use whodb_connections to see available databases
2. **Get tables with columns** - Use whodb_tables(include_columns=true) to get all tables AND their column details in one call
3. **Query data** - Use whodb_query for actual data exploration (results include column_types)

For multi-schema databases, use whodb_schemas(include_tables=true) first to see all schemas and their tables.

## Tips for Effective Exploration

- Use include_columns=true and include_tables=true to minimize round-trips
- Query results include column_types alongside column names — no separate whodb_columns call needed
- Always check foreign key relationships in column details
- Look for naming patterns (e.g., *_id columns often indicate relationships)
- Check for audit columns (created_at, updated_at) to understand data lifecycle

## Example Exploration Session

` + "```" + `
# Step 1: What databases are available?
whodb_connections → [{name: "mydb", type: "postgres", ...}]

# Step 2: Get all tables and their columns in one call
whodb_tables(connection="mydb", include_columns=true) → [
  {name: "users", columns: [{name: "id", type: "integer", is_primary: true}, ...]},
  {name: "orders", columns: [{name: "user_id", type: "integer", is_foreign_key: true, referenced_table: "users"}, ...]}
]

# Step 3: Query with full type awareness
whodb_query(connection="mydb", query="SELECT * FROM users LIMIT 5")
→ {columns: ["id", "name"], column_types: ["integer", "varchar"], rows: [...]}
` + "```" + `

Please help me explore my database using this workflow.`

	return &mcp.GetPromptResult{
		Description: "Database schema exploration guidance",
		Messages: []*mcp.PromptMessage{
			{
				Role:    "user",
				Content: &mcp.TextContent{Text: content},
			},
		},
	}, nil
}

// handleWorkflowHelpPrompt returns guidance for common database workflows.
func handleWorkflowHelpPrompt(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	workflow := "general"
	if req.Params.Arguments != nil {
		if v, ok := req.Params.Arguments["workflow"]; ok {
			workflow = v
		}
	}

	content := buildWorkflowHelpContent(workflow)
	return &mcp.GetPromptResult{
		Description: "Database workflow guidance",
		Messages: []*mcp.PromptMessage{
			{
				Role:    "user",
				Content: &mcp.TextContent{Text: content},
			},
		},
	}, nil
}

// buildQueryHelpContent builds context-aware query help.
func buildQueryHelpContent(dbType, queryType string) string {
	base := `I need help writing SQL queries with WhoDB. Please provide guidance on:

## Query Best Practices

1. **Always use LIMIT** for exploratory queries to avoid overwhelming results
2. **Select specific columns** instead of SELECT * for better performance
3. **Check schema first** with whodb_columns before writing complex queries
4. **Use parameterized patterns** when constructing dynamic queries

## Security Notes

- WhoDB validates queries before execution
- Multi-statement queries (separated by ;) are blocked by default
- Dangerous functions may be blocked depending on security level
- Write operations may require confirmation depending on server mode

`

	if dbType != "" {
		base += fmt.Sprintf("\n## %s-Specific Tips\n\n", dbType)
		switch dbType {
		case "postgres":
			base += `- Use ILIKE for case-insensitive pattern matching
- Use jsonb operators (->>, @>) for JSON columns
- Use CTEs (WITH clause) for complex queries
- Use EXPLAIN ANALYZE to understand query performance
`
		case "mysql":
			base += `- Use LIKE with BINARY for case-sensitive matching
- Use JSON_EXTRACT() for JSON columns
- Use SHOW CREATE TABLE to see table definitions
- Use EXPLAIN to understand query execution
`
		case "sqlite":
			base += `- SQLite is type-flexible, but be consistent
- Use json_extract() for JSON columns
- Use .schema command equivalent via whodb_columns
- VACUUM periodically for performance
`
		case "duckdb":
			base += `- DuckDB uses ? for query placeholders
- Use information_schema for metadata queries
- DuckDB supports INTERVAL, HUGEINT, and JSON types natively
- Use duckdb_constraints() for constraint introspection
`
		}
	}

	if queryType != "" {
		base += fmt.Sprintf("\n## %s Query Examples\n\n", queryType)
		switch queryType {
		case "select":
			base += "```sql\n-- Basic select with filtering\nSELECT id, name, email FROM users WHERE active = true LIMIT 10;\n\n-- With ordering\nSELECT * FROM orders ORDER BY created_at DESC LIMIT 20;\n```\n"
		case "insert":
			base += "```sql\n-- Single row insert\nINSERT INTO users (name, email) VALUES ('John', 'john@example.com');\n\n-- Multiple rows\nINSERT INTO users (name, email) VALUES ('A', 'a@x.com'), ('B', 'b@x.com');\n```\n"
		case "update":
			base += "```sql\n-- Update with WHERE clause (always use WHERE!)\nUPDATE users SET active = false WHERE last_login < '2024-01-01';\n\n-- Update single row by ID\nUPDATE orders SET status = 'shipped' WHERE id = 123;\n```\n"
		case "delete":
			base += "```sql\n-- Delete with WHERE clause (always use WHERE!)\nDELETE FROM sessions WHERE expires_at < NOW();\n\n-- Delete by ID\nDELETE FROM users WHERE id = 456;\n```\n"
		case "join":
			base += "```sql\n-- Inner join\nSELECT u.name, o.total FROM users u\nJOIN orders o ON u.id = o.user_id\nWHERE o.status = 'completed' LIMIT 10;\n\n-- Left join to include users without orders\nSELECT u.name, COUNT(o.id) as order_count\nFROM users u LEFT JOIN orders o ON u.id = o.user_id\nGROUP BY u.id, u.name;\n```\n"
		case "aggregate":
			base += "```sql\n-- Count with grouping\nSELECT status, COUNT(*) as count FROM orders GROUP BY status;\n\n-- Sum with filtering\nSELECT user_id, SUM(total) as total_spent\nFROM orders WHERE created_at > '2024-01-01'\nGROUP BY user_id HAVING SUM(total) > 100;\n```\n"
		}
	}

	base += "\nPlease help me write effective SQL queries following these guidelines."
	return base
}

// buildWorkflowHelpContent builds workflow-specific guidance.
func buildWorkflowHelpContent(workflow string) string {
	switch workflow {
	case "analysis":
		return `I need help with data analysis using WhoDB. Guide me through:

## Data Analysis Workflow

1. **Understand the data** - Explore schema to find relevant tables
2. **Sample the data** - Run small queries to understand data patterns
3. **Aggregate and summarize** - Use GROUP BY, COUNT, SUM, AVG
4. **Filter and refine** - Add WHERE clauses based on findings
5. **Export or report** - Format results for further use

## Useful Analysis Patterns

` + "```sql" + `
-- Distribution analysis
SELECT column, COUNT(*) as count
FROM table GROUP BY column ORDER BY count DESC;

-- Time-based analysis
SELECT DATE(created_at) as date, COUNT(*) as daily_count
FROM events GROUP BY DATE(created_at) ORDER BY date;

-- Percentile/quantile analysis (PostgreSQL)
SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY value) as median
FROM measurements;
` + "```" + `

Please help me analyze my data using these patterns.`

	case "debugging":
		return `I need help debugging database queries with WhoDB. Guide me through:

## Query Debugging Workflow

1. **Start simple** - Run the simplest version of your query
2. **Add complexity gradually** - Add one clause at a time
3. **Check data types** - Use whodb_columns to verify column types
4. **Verify relationships** - Check foreign keys before JOINs
5. **Inspect intermediate results** - Break complex queries into steps

## Common Issues to Check

- NULL handling (use IS NULL, not = NULL)
- Data type mismatches in comparisons
- Missing indexes causing slow queries
- Incorrect JOIN conditions causing duplicates
- Case sensitivity in string comparisons

## Debugging Steps

` + "```" + `
# Step 1: Check table structure
whodb_columns(table="problematic_table")

# Step 2: Sample raw data
SELECT * FROM table LIMIT 5;

# Step 3: Check for NULLs
SELECT COUNT(*), COUNT(column) FROM table;

# Step 4: Verify JOIN data exists
SELECT COUNT(*) FROM table1 t1
JOIN table2 t2 ON t1.id = t2.foreign_id;
` + "```" + `

Please help me debug my query using this approach.`

	case "relationships":
		return `I need help understanding table relationships with WhoDB.

## Finding Relationships

1. **Check foreign keys** - whodb_columns shows is_foreign_key and referenced_table
2. **Look for naming patterns** - Columns like user_id, order_id suggest relationships
3. **Verify with data** - Query to confirm relationships exist

## Relationship Discovery Workflow

` + "```" + `
# Step 1: Get columns with FK info
whodb_columns(table="orders")
# Look for: is_foreign_key: true, referenced_table: "users"

# Step 2: Verify the relationship
SELECT o.id, u.name
FROM orders o JOIN users u ON o.user_id = u.id LIMIT 5;

# Step 3: Check cardinality
SELECT user_id, COUNT(*) as order_count
FROM orders GROUP BY user_id ORDER BY order_count DESC LIMIT 10;
` + "```" + `

## Common Relationship Types

- **One-to-Many**: user_id in orders (one user has many orders)
- **Many-to-Many**: Usually via junction table (user_roles with user_id and role_id)
- **One-to-One**: Rare, usually same primary key in both tables

Please help me map out the relationships in my database.`

	default:
		return `I need help with database operations using WhoDB.

## Available Workflows

1. **Schema Exploration** - Discover tables, columns, and relationships
2. **Data Analysis** - Aggregate, summarize, and understand data
3. **Query Debugging** - Troubleshoot slow or incorrect queries
4. **Relationship Mapping** - Understand how tables connect

## General Best Practices

- Always start with whodb_connections to see available databases
- Use whodb_tables(include_columns=true) to get tables and columns in one call
- Query results include column_types — no separate whodb_columns call needed
- Always use LIMIT for exploratory queries
- Check column types and relationships before writing JOINs

Please guide me through the appropriate workflow for my task.`
	}
}

// TransportType specifies the transport mechanism for the MCP server.
type TransportType string

const (
	// TransportStdio uses stdin/stdout for communication (default, for CLI integration).
	TransportStdio TransportType = "stdio"
	// TransportHTTP runs as an HTTP server with streaming support.
	TransportHTTP TransportType = "http"
)

// HTTPOptions configures the HTTP transport.
type HTTPOptions struct {
	// Host to bind to (default: "localhost").
	Host string
	// Port to listen on (default: 3000).
	Port int
	// AuthToken, when non-empty, requires every /mcp request to present a matching
	// "Authorization: Bearer <token>" header. Required whenever the server binds
	// to a non-loopback interface.
	AuthToken string
}

// requireBearerToken wraps a handler so that requests must present a matching
// bearer token. The comparison is constant-time to avoid leaking the token via
// timing.
func requireBearerToken(token string, next http.Handler) http.Handler {
	expected := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(provided, expected) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Run starts the MCP server with stdio transport.
func Run(ctx context.Context, server *mcp.Server) error {
	return server.Run(ctx, &mcp.StdioTransport{})
}

func validateHTTPBind(host, token string) error {
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) && strings.TrimSpace(token) == "" {
		return errors.New("authentication is required when binding outside localhost: set --auth-token or WHODB_MCP_AUTH_TOKEN")
	}
	return nil
}

// RunHTTP starts the MCP server as an HTTP service.
func RunHTTP(ctx context.Context, server *mcp.Server, opts *HTTPOptions, logger *slog.Logger) error {
	if opts == nil {
		opts = &HTTPOptions{}
	}
	if opts.Host == "" {
		opts.Host = "localhost"
	}
	if opts.Port == 0 {
		opts.Port = 3000
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}

	opts.Host = strings.Trim(strings.TrimSpace(opts.Host), "[]")
	opts.AuthToken = strings.TrimSpace(opts.AuthToken)
	if err := validateHTTPBind(opts.Host, opts.AuthToken); err != nil {
		return err
	}

	// Create HTTP handler for MCP
	var handler http.Handler = mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return server
	}, nil)
	if opts.AuthToken != "" {
		handler = requireBearerToken(opts.AuthToken, handler)
		logger.Info("MCP HTTP transport requires bearer token authentication")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.Handle("/mcp", handler)

	addr := net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	logger.Info("MCP server listening", "transport", "http", "address", addr, "endpoint", "/mcp", "health", "/health")
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("HTTP server error: %w", err)
	}
	return nil
}

// Tool descriptions with usage guidance

const descSchemas = `List all schemas (namespaces) in a database.

**Best for:** Discovering what schemas exist in a database; understanding database organization before exploring tables.
**Not recommended for:** When you already know the schema name (proceed directly to whodb_tables).
**Common mistakes:** Calling this repeatedly - schema lists rarely change during a session.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_schemas",
  "arguments": {
    "connection": "mydb"
  }
}
` + "```" + `

**Returns:** Array of schema names (e.g., ["public", "analytics", "audit"]).
**Typical workflow:** whodb_schemas → whodb_tables(include_columns=true) → whodb_query

**Optional parameter:** Set "include_tables": true to also return all tables within each schema in a single call. This populates a "details" array with schema names and their tables, saving you a separate whodb_tables call per schema.`

const descTables = `List all tables in a database schema.

**Best for:** Discovering what tables exist in a schema; getting table metadata like row counts.
**Not recommended for:** When you already know the table name (proceed directly to whodb_columns or whodb_query).
**Common mistakes:** Not specifying schema when the database has multiple schemas with same-named tables.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_tables",
  "arguments": {
    "connection": "mydb",
    "schema": "public"
  }
}
` + "```" + `

**Returns:** Array of table objects with name and attributes (row count, size, etc.).
**Note:** If schema is omitted, uses the connection's default schema or the first available schema.

**Optional parameter:** Set "include_columns": true to also return column details (name, type, primary key, foreign keys) for each table. This saves you separate whodb_columns calls and gives you everything needed to write queries in a single round-trip.`

const descColumns = `Describe the columns in a database table.

**Best for:** Understanding table structure before writing queries; discovering primary keys and foreign key relationships.
**Not recommended for:** When you need actual data (use whodb_query with SELECT).
**Common mistakes:** Forgetting to specify the table name; not using this before writing INSERT/UPDATE queries.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_columns",
  "arguments": {
    "connection": "mydb",
    "table": "users",
    "schema": "public"
  }
}
` + "```" + `

**Returns:** Array of column objects with:
- name: Column name
- type: Data type (varchar, integer, timestamp, etc.)
- is_primary: Whether this is a primary key
- is_foreign_key: Whether this references another table
- referenced_table/referenced_column: Foreign key target (if applicable)

**Pro tip:** Always call this before writing INSERT queries to ensure correct column names and types.`

const descConnections = `List all available database connections.

**Best for:** Discovering what databases are configured; choosing which connection to use.
**Not recommended for:** When you already know the connection name.
**Common mistakes:** Not calling this first when connection name is unknown.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_connections",
  "arguments": {}
}
` + "```" + `

**Returns:** Array of connection objects with:
- name: Connection identifier to use in other tools
- type: Database type (postgres, mysql, sqlite, duckdb, etc.)
- host/port/database: Connection details (passwords are never exposed)
- source: "saved" (from CLI config) or "env" (from environment variables)

**Note:** If only one connection exists, other tools will use it automatically when connection is omitted.`

const descConfirm = `Confirm and execute a pending write operation.

**Best for:** Executing write queries after user approval in confirm-writes mode.
**Not recommended for:** Read queries (they execute immediately without confirmation).
**Common mistakes:** Using an expired token (tokens expire after 5 minutes); not explaining the query to the user before confirming.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_confirm",
  "arguments": {
    "token": "550e8400-e29b-41d4-a716-446655440000"
  }
}
` + "```" + `

**Workflow:**
1. Call whodb_query with a write operation (INSERT, UPDATE, DELETE, etc.)
2. Receive confirmation_required=true, a confirmation_token, and confirmation_expiry
3. Explain to the user what the query will do in plain language
4. After user approves, call whodb_confirm with the token
5. Query executes and returns results

**Token behavior:** Tokens are valid for 5 minutes (expiry time is in the response). If confirmation fails due to a connection error or timeout, you can retry with the same token — it is only consumed after successful execution. Use whodb_pending to list active tokens if you lose track.`

const descPending = `List all pending write confirmations that are waiting for approval.

**Best for:** Recovering lost confirmation tokens; checking what operations are pending.
**Not recommended for:** Anything else — this is a utility tool for the confirm-writes workflow.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_pending",
  "arguments": {}
}
` + "```" + `

**Returns:** Array of pending confirmations with token, query, connection, and expiry time.

**Important:** Tokens are single-use and expire after 60 seconds. If expired, re-submit the original query to get a new token.`

const descExplain = `Run EXPLAIN for a SQL query using the database's native explain mode.

**Best for:** Understanding query plans; checking whether a query will scan too much data before you run the real query.
**Not recommended for:** Fetching actual data (use whodb_query for that).
**Common mistakes:** Passing a non-SQL string; forgetting that EXPLAIN output is database-specific.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_explain",
  "arguments": {
    "connection": "mydb",
    "query": "SELECT * FROM users WHERE email LIKE '%@example.com' LIMIT 10"
  }
}
` + "```" + `

**Returns:** The database-native EXPLAIN output with columns and rows, ready for follow-up analysis.`

const descDiff = `Compare schema metadata between two database connections.

**Best for:** Spotting drift between environments; comparing staging vs production; reviewing storage-unit, column, and relationship changes.
**Not recommended for:** Row-level data comparison.
**Common mistakes:** Forgetting to specify both connections; comparing the same connection and schema without overrides.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_diff",
  "arguments": {
    "from_connection": "staging",
    "to_connection": "prod",
    "from_schema": "public",
    "to_schema": "public"
  }
}
` + "```" + `

**Returns:** A structured schema diff with storage-unit, column, and relationship summaries plus per-object changes.`

const descERD = `Load backend graph metadata for a schema or database.

**Best for:** Understanding how tables relate before writing joins; inspecting primary/foreign key relationships programmatically.
**Not recommended for:** Query execution.
**Common mistakes:** Expecting row data instead of metadata.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_erd",
  "arguments": {
    "connection": "mydb",
    "schema": "public"
  }
}
` + "```" + `

**Returns:** Storage units with columns plus normalized relationship edges sourced from backend graph metadata.`

const descAudit = `Run data-quality checks on one schema or table.

**Best for:** Finding null-rate spikes, missing primary keys, low-cardinality issues, duplicate rows, and orphaned foreign keys.
**Not recommended for:** Replacing a full observability or data-governance system.
**Common mistakes:** Forgetting to scope the audit to one table when you only need one table.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_audit",
  "arguments": {
    "connection": "mydb",
    "schema": "public",
    "table": "orders",
    "null_warning": 15,
    "null_error": 60
  }
}
` + "```" + `

**Returns:** Audit results per table, including issue summaries and the underlying table/column findings.`

const descSuggestions = `Load backend-generated starter queries for a schema or database.

**Best for:** Quickly orienting yourself in an unfamiliar database; suggesting first queries for exploration.
**Not recommended for:** Exhaustive SQL tutoring.
**Common mistakes:** Treating the suggestions as guaranteed-valid business logic rather than onboarding hints.

**Usage Example:**
` + "```json" + `
{
  "name": "whodb_suggestions",
  "arguments": {
    "connection": "mydb",
    "schema": "public"
  }
}
` + "```" + `

**Returns:** A short list of backend-generated query suggestions derived from the actual storage units in the resolved schema.`

const defaultInstructions = `WhoDB MCP Server - Database Management Tools

Available tools:
- whodb_query: Execute SQL queries against a database
- whodb_schemas: List database schemas/namespaces
- whodb_tables: List tables in a schema
- whodb_columns: Describe columns in a table
- whodb_connections: List available database connections
- whodb_confirm: Confirm pending write operations (enabled by default)
- whodb_pending: List pending write confirmations awaiting approval
- whodb_explain: Run EXPLAIN for a SQL query
- whodb_diff: Compare schema metadata between two connections
- whodb_erd: Load graph/relationship metadata for a schema
- whodb_audit: Run data quality checks on one schema or table
- whodb_suggestions: Load backend-generated starter queries

Available prompts (for guidance):
- query_help: Get SQL query writing guidance (supports database_type and query_type args)
- schema_exploration_help: Learn how to explore database structure effectively
- workflow_help: Get guidance on common database workflows (analysis, debugging, relationships)

SECURITY MODE:
This server runs with confirm-writes enabled by default. When you execute write operations
(INSERT, UPDATE, DELETE, etc.), the query will be shown to the user for approval before
executing. This keeps the user in control while giving you full database functionality.

IMPORTANT: When a write operation requires confirmation, inform the user clearly:
- Tell them what query you're proposing to run
- Explain what it will do in plain language
- Let them know they'll see a confirmation prompt

Read whodb://mcp/configuration for the actual write mode. Use whodb_mcp_setup
to preview and confirm saved settings changes, then restart the MCP connection.

Connection names reference either:
1. Environment profiles, for example:
   - WHODB_POSTGRES='[{"alias":"prod","host":"localhost","user":"user","password":"pass","database":"db","port":"5432"}]'
   - WHODB_MYSQL_1='{"alias":"staging","host":"localhost","user":"user","password":"pass","database":"db","port":"3306"}'
2. Saved connections from WhoDB CLI configuration
Saved connections take precedence when names collide.

Example workflow:
1. List connections: whodb_connections
2. Get tables with columns: whodb_tables(connection="mydb", include_columns=true)
3. Query data: whodb_query(connection="mydb", query="SELECT * FROM users LIMIT 10")
   → Results include column_types alongside column names
4. Inspect a plan: whodb_explain(connection="mydb", query="SELECT ...")
5. Compare environments: whodb_diff(from_connection="staging", to_connection="prod")
6. Explore relationships: whodb_erd(connection="mydb")
7. Audit one schema: whodb_audit(connection="mydb")
8. Get starter queries: whodb_suggestions(connection="mydb")
9. Write data: whodb_query(connection="mydb", query="INSERT INTO...") -> user confirms -> whodb_confirm(token="...")
   → Tokens are valid for 5 minutes and retryable. Use whodb_pending to recover lost tokens.

Best practices:
- Send ONE query at a time (multi-statement queries are blocked for security)
- Always use LIMIT for exploratory queries
- Check schema structure before writing queries
- Prefer specific column selection over SELECT *
- For writes, explain to the user what will happen before proposing the query
- Use parameterized queries when incorporating user input: whodb_query(query="SELECT * FROM users WHERE id = $1", parameters=[42])
  Placeholders: PostgreSQL uses $1, $2; MySQL/SQLite/DuckDB/ClickHouse use ?
`

const platformInstructions = `WhoDB MCP Server - Hosted Platform Tools

The platform module exposes whodb_platform_* tools
backed by the current hosted WhoDB login and selected organization/project.

WhoDB EE is a hosted data workspace and semantic application platform, not just
a source connector. Agents should understand the project lifecycle:
1. Scope: organizations and projects establish tenancy and workspace context.
2. Ingest: sources connect external systems, and files are uploaded project assets.
3. Persist: datasets are durable project data assets.
4. Model: ontologies define business objects, properties, links, records, and lookups.
5. Automate: transforms define repeatable pipelines, and functions add executable behavior.
6. Support runtime: secrets and AI providers support execution without exposing credentials.
7. Govern change: lineage, resource graphs, change impact, and write plans explain dependencies.
8. Package: bundles and clone workflows move or reproduce project metadata.

Use whodb://platform/concepts for the machine-readable product model. For app
building, request the whodb_platform_build_app_workflow prompt and read
whodb://platform/app-workflow before writing files. The prompt covers visual
direction, real data, interaction design, and screenshot critique; the resource
covers hosted MCP and local folder paths. Prefer
the first-pass project tools before drilling into a single resource unless the
user already named the exact resource:
- whodb_platform_workspace_summary for "what exists", "where should we start",
  and "what can this project support?"
- whodb_platform_build_plan for "how do we build this app/workflow/data product?"
- whodb_platform_gap_analysis for "what is missing, blocked, or needed next?"

Use project_health, workspace_map, next_actions, data_model_summary,
runtime_readiness, and resource_graph as deeper diagnostic tools after the first
pass or when the task specifically asks for those views.

Start with whodb_platform_setup_status when a session may be fresh or when any
platform tool reports login/workspace errors. It does not require a valid hosted
session and returns exact whodb login/use commands for the user.

Read tools return stable metadata such as count, request_id, scope, warnings, and
truncated where applicable. Most read tools accept an optional fields array to
project top-level output fields, for example ["id", "name"]. Prefer fields on
read calls: request only the fields needed for the current answer, then make a
second read with additional fields only if more detail is required. Heavy fields
such as function files, file text, tabular rows, or source content should be
requested only when needed.
When list tools expose filters such as name, type, status, schema_mode, kind,
mime_type, or deployed, pass them instead of listing the whole project.

Available tools:
- whodb_platform_setup_status: Diagnose local hosted MCP setup before auth-dependent tools
- whodb_platform_hosts: List saved hosts and account metadata
- whodb_platform_workspace_resolve: Resolve an explicit workspace target without changing defaults
- whodb_platform_session_use: Set the default host/org/project for this MCP session only (not saved)
- whodb_platform_session_clear: Clear the session default
- whodb_platform_status: Show hosted login and selected workspace
- whodb_platform_orgs: List hosted organizations visible to the user
- whodb_platform_projects: List hosted projects for an organization
- whodb_platform_workspace_summary: Compact goal-aware project overview with highlights, gaps, next actions, and recommended tools
- whodb_platform_build_plan: End-to-end hosted platform build plan for a user goal
- whodb_platform_gap_analysis: Goal-aware ready areas and missing platform capabilities
- whodb_platform_workspace_map: Full selected-project resource inventory
- whodb_platform_resource_graph: Show relationships between hosted resources
- whodb_platform_next_actions: Suggest deterministic next platform steps
- whodb_platform_project_health: Summarize project-wide health, checks, warnings, and next steps
- whodb_platform_data_model_summary: Summarize sources, datasets, ontologies, relationships, and gaps
- whodb_platform_runtime_readiness: Check transforms, functions, AI providers, and secret metadata readiness
- whodb_platform_change_impact: Analyze direct graph impact before changing a resource
- whodb_platform_write_plan: Validate and preview a hosted write without executing it
- whodb_platform_sources: List hosted sources in the selected project
- whodb_platform_source_types: List source types available for creation
- whodb_platform_source_fields: List connection fields for one source type
- whodb_platform_source_objects: Browse hosted source objects
- whodb_platform_source_columns: Inspect hosted source object columns
- whodb_platform_source_rows: Preview hosted source object rows
- whodb_platform_source_constraints: Inspect editable source field constraints
- whodb_platform_source_content: Read hosted source content when supported
- whodb_platform_source_config: Inspect redacted hosted source config
- whodb_platform_source_test: Test saved or draft hosted source connections
- whodb_platform_secrets: List secret metadata without secret values
- whodb_platform_ai_providers: List AI provider metadata without API keys
- whodb_platform_ai_provider_models: List models for one AI provider
- whodb_platform_ontologies / whodb_platform_ontology: List or inspect ontologies
- whodb_platform_ontology_fast_lookups: List saved fast lookups for an ontology
- whodb_platform_ontology_fast_lookup_suggestions: List suggested fast lookups
- whodb_platform_ontology_rows: Preview ontology rows
- whodb_platform_ontology_follow_link: Follow an ontology link from a row
- whodb_platform_ontology_describe: Describe ontologies, fields and relationships before answering data questions
- whodb_platform_ontology_query / whodb_platform_ontology_aggregate / whodb_platform_ontology_stats: Filter, group, aggregate and profile ontology records
- whodb_platform_ontology_similar / whodb_platform_ontology_embedding_jobs: Similarity search and embedding job status
- Ontology data access: use viewer to view rows and data_editor (Editor (Data)) to grant direct ontology row CRUD to a user, team, or service account. The editor role edits the definition where schema changes are allowed. Managed schemas remain package-controlled. Installed ontologies inherit row access from sharing grants and existing app and function bindings. Grant access only when the user authorizes the change.
- whodb_platform_ontology_behavior / whodb_platform_ontology_behaviors_validate: Read current rules and revisions, then validate a version 1 manifest without activation. Use ontology action apply_behaviors with explicit expected_revision values for atomic activation. SaveBehavior activates immediately. Keep authoritative business rules in behaviors; UI scripts orchestrate named actions and functions handle integrations. Apps can declare named behaviors in app.json and invoke ctx.whodb.action(ontology, action, recordKey, values, {idempotencyKey, binding}). Bindings grant no resource rights; native rules enforce business roles. Use server-derived values and policy-filtered output projections. Reuse the request key after lost responses; never fall back to a function on an ambiguous direct-command failure. Signed and file/integration processing must retain its server validation.
- whodb_platform_ontology_record_capabilities / whodb_platform_ontology_action_preview / whodb_platform_ontology_action_executions: Check, preview and audit behavior actions
- whodb_platform_shared_ontologies / whodb_platform_discover_shared_ontologies / whodb_platform_ontology_references / whodb_platform_ontology_reference_impact: Cross-project ontology sharing
- whodb_platform_transform_preview: Run a transform graph without saving it; executes its script, AI and function nodes, so it needs write access
- whodb_platform_service_accounts: List service accounts and key metadata
- whodb_platform_lineage_providers: List OpenLineage providers
- whodb_platform_user_owned_resources / whodb_platform_user_resource_access / whodb_platform_share_dependents: Member ownership, access and sharing dependencies
- whodb_platform_org_package_installations / whodb_platform_app_page_files: Organization package installations and app page files
- whodb_platform_datasets / whodb_platform_dataset: List or inspect datasets
- whodb_platform_dataset_rows: Preview dataset rows
- whodb_platform_lineage / whodb_platform_lineage_neighbors / whodb_platform_project_lineage: Inspect lineage
- whodb_platform_transforms / whodb_platform_transform_runs: List transforms and runs
- whodb_platform_functions / whodb_platform_function: List or inspect ontology functions
- whodb_platform_app_components / whodb_platform_app_component / whodb_platform_app_sdks / whodb_platform_app_sdk: Read exact app component and SDK reference contracts
- whodb_platform_app_logic_graph: Audit component events, scripts, bindings, navigation, overlays, and function contracts in a hosted draft
- whodb_platform_function_runs / whodb_platform_function_wait: Inspect or wait for persisted function runs started with the start_run action
- whodb_platform_files / whodb_platform_file_preview / whodb_platform_file_inspect / whodb_platform_file_search / whodb_platform_tabular_files: Browse project files
- whodb_platform_storage_usage: Inspect project storage usage
- whodb_platform_create_dataset / whodb_platform_promote_file_to_dataset: Typed dataset writes
- whodb_platform_add_ontology_record / whodb_platform_add_ontology_records / whodb_platform_update_ontology_record / whodb_platform_delete_ontology_record: Typed ontology record writes; add_ontology_records takes many rows and an idempotency_key
- whodb_platform_create_ontology_fast_lookup / whodb_platform_delete_ontology_fast_lookup: Typed ontology fast lookup writes
- whodb_platform_source_create: Prepare hosted source creation for confirmation
- whodb_platform_source_update: Prepare hosted source updates for confirmation
- whodb_platform_source_delete: Prepare hosted source deletion for confirmation
- whodb_platform_create: Create hosted resources such as secrets, AI providers, ontology, datasets, transforms, folders, functions, and source objects
- whodb_platform_update: Update hosted resources such as secrets, AI providers, ontology, datasets, transforms, functions, and source objects
- whodb_platform_delete: Delete hosted resources such as secrets, AI providers, ontology, datasets, transforms, files, folders, functions, and source objects
- whodb_platform_action: Run hosted actions such as transform run/cancel_run, function deploy/redeploy/start_run/generate_test_input, function_run cancel, file upload/rename/move/promote_to_dataset/restore/purge, ontology add_records/share/unshare/reembed/purge_data, project restore/purge, organization service account and team actions, and package add_changelog/add_media/review
- whodb_platform_pending: List pending hosted platform confirmations
- whodb_platform_confirm: Confirm pending hosted platform writes

Setup:
1. Run whodb login
2. Discover hosts with whodb_platform_hosts, then either set a session default with whodb_platform_session_use or pass workspace {host, org, project} on tool calls
3. Start this server with whodb mcp serve

Hosted create, update, delete, and action tools follow the same permission mode
as local MCP writes. In default confirm-writes mode, they return confirmation
tokens and do not execute until whodb_platform_confirm is called. The assistant
must explain confirmation_preview and ask the user before confirming destructive
or mutating operations. In --read-only or --safe-mode, hosted platform write tools
are not exposed. In --allow-write, writes execute immediately without confirmation.
`
