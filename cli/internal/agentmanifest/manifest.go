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

// Package agentmanifest builds the machine-readable WhoDB capability manifest
// used by agent-facing CLI and MCP surfaces.
package agentmanifest

import (
	"slices"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/clidey/whodb/cli/internal/sourcetypes"
	"github.com/clidey/whodb/cli/pkg/version"
	"github.com/clidey/whodb/core/src/source"
)

// Manifest describes WhoDB's agent-facing command, source, and MCP surface.
type Manifest struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	SourceTypes []SourceType      `json:"source_types"`
	Commands    []Command         `json:"commands"`
	MCPTools    []MCPTool         `json:"mcp_tools"`
	PlatformMCP PlatformMCP       `json:"platform_mcp"`
	SafetyModes []SafetyMode      `json:"safety_modes"`
	Workflows   []WorkflowSummary `json:"workflows"`
}

// SourceType describes one source type in a compact agent-readable form.
type SourceType struct {
	ID               string            `json:"id"`
	Label            string            `json:"label"`
	Category         string            `json:"category"`
	Model            string            `json:"model"`
	Transport        string            `json:"transport"`
	SchemaFidelity   string            `json:"schema_fidelity,omitempty"`
	Surfaces         []string          `json:"surfaces"`
	BrowsePath       []string          `json:"browse_path"`
	ConnectionFields []ConnectionField `json:"connection_fields"`
	ExplainMode      string            `json:"explain_mode,omitempty"`
	SupportsAnalyze  bool              `json:"supports_analyze,omitempty"`
}

// ConnectionField describes one connection field without exposing values.
type ConnectionField struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Section  string `json:"section"`
	Required bool   `json:"required"`
}

// Command describes a programmatic CLI command that agents can call.
type Command struct {
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	Formats             []string `json:"formats"`
	RequiresConnection  bool     `json:"requires_connection,omitempty"`
	RequiresConnections int      `json:"requires_connections,omitempty"`
}

// MCPTool describes one MCP tool exposed by the WhoDB MCP server.
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"read_only"`
}

// MCPPrompt describes one MCP prompt exposed by the WhoDB MCP server.
type MCPPrompt struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// MCPResource describes one MCP resource exposed by the WhoDB MCP server.
type MCPResource struct {
	URI         string `json:"uri"`
	Description string `json:"description"`
	MIMEType    string `json:"mime_type"`
}

// MCPResourceTemplate describes one MCP resource template exposed by the WhoDB MCP server.
type MCPResourceTemplate struct {
	URITemplate string `json:"uri_template"`
	Description string `json:"description"`
	MIMEType    string `json:"mime_type"`
}

// PlatformMCP describes hosted-platform MCP mode for agent consumers.
type PlatformMCP struct {
	EnabledByDefault        bool                  `json:"enabled_by_default"`
	DatabaseModeFlag        string                `json:"database_mode_flag"`
	WorkspaceInput          string                `json:"workspace_input"`
	EnabledByFlag           string                `json:"enabled_by_flag"`
	RequiresLogin           bool                  `json:"requires_login"`
	RequiresWorkspace       bool                  `json:"requires_workspace"`
	DefaultHost             string                `json:"default_host"`
	ToolPrefix              string                `json:"tool_prefix"`
	LocalToolsExposed       bool                  `json:"local_tools_exposed"`
	SupportsFields          bool                  `json:"supports_fields_projection"`
	LocalToolSelectionFlags []string              `json:"local_tool_selection_flags"`
	SetupCommands           []string              `json:"setup_commands"`
	WriteModes              PlatformMCPModes      `json:"write_modes"`
	Prompts                 []MCPPrompt           `json:"prompts"`
	Resources               []MCPResource         `json:"resources"`
	ResourceTemplates       []MCPResourceTemplate `json:"resource_templates"`
}

// PlatformMCPModes describes hosted-platform write behavior by MCP mode.
type PlatformMCPModes struct {
	Default    string `json:"default"`
	ReadOnly   string `json:"read_only"`
	SafeMode   string `json:"safe_mode"`
	AllowWrite string `json:"allow_write"`
}

// SafetyMode describes an MCP query-execution safety mode.
type SafetyMode struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// WorkflowSummary describes an agent-friendly workflow exposed by the CLI.
type WorkflowSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Build returns the current WhoDB capability manifest.
func Build() Manifest {
	return Manifest{
		Name:        "whodb",
		Version:     version.Version,
		SourceTypes: buildSourceTypes(),
		Commands:    buildCommands(),
		MCPTools:    buildMCPTools(),
		PlatformMCP: buildPlatformMCP(),
		SafetyModes: buildSafetyModes(),
		Workflows:   buildWorkflows(),
	}
}

func buildSourceTypes() []SourceType {
	ids := sourcetypes.IDs()
	result := make([]SourceType, 0, len(ids))
	for _, id := range ids {
		spec, ok := sourcetypes.Find(id)
		if !ok {
			continue
		}
		result = append(result, SourceType{
			ID:               spec.ID,
			Label:            spec.Label,
			Category:         string(spec.Category),
			Model:            string(spec.Contract.Model),
			Transport:        string(spec.Traits.Connection.Transport),
			SchemaFidelity:   string(spec.Traits.Presentation.SchemaFidelity),
			Surfaces:         surfaces(spec.Contract.Surfaces),
			BrowsePath:       browsePath(spec.Contract.BrowsePath),
			ConnectionFields: connectionFields(spec.ConnectionFields),
			ExplainMode:      string(spec.Traits.Query.ExplainMode),
			SupportsAnalyze:  spec.Traits.Query.SupportsAnalyze,
		})
	}
	return result
}

func connectionFields(fields []source.ConnectionField) []ConnectionField {
	result := make([]ConnectionField, 0, len(fields))
	for _, field := range fields {
		result = append(result, ConnectionField{
			Key:      field.Key,
			Kind:     string(field.Kind),
			Section:  string(field.Section),
			Required: field.Required,
		})
	}
	return result
}

func surfaces(values []source.Surface) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, string(value))
	}
	return result
}

func browsePath(values []source.ObjectKind) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, string(value))
	}
	return result
}

func buildCommands() []Command {
	commands := []Command{
		{Name: "mcp setup inspect", Description: "Inspect saved MCP settings, available targets and configuration schema as JSON. Never returns credentials.", Formats: []string{"json"}},
		{Name: "mcp setup validate", Description: "Preview and validate a JSON settings patch without saving. Use --file <path> or --file -.", Formats: []string{"json"}},
		{Name: "mcp setup apply", Description: "Apply a validated settings patch with --file <path> --yes after user approval. Reports restart requirements.", Formats: []string{"json"}},
		{Name: "mcp setup verify", Description: "Check enabled platform logins and database connections and return JSON readiness results.", Formats: []string{"json"}},
		{Name: "agent schema", Description: "Emit WhoDB's machine-readable agent capability manifest.", Formats: []string{"json"}},

		{Name: "ontologies behaviors pull", Description: "Export portable behavior definitions for Git using --output <new-file>.", Formats: []string{"plain"}},
		{Name: "ontologies behaviors diff", Description: "Show changed behavior paths and dependency-ordered activations without saving a --manifest.", Formats: []string{"plain", "json"}},
		{Name: "ontologies behaviors plan", Description: "Validate a --manifest without activation and show dependency-ordered changes.", Formats: []string{"plain", "json"}},
		{Name: "ontologies behaviors validate", Description: "Compile and run embedded tests for a --manifest without persisting writes. Preparation and related-call workflows additionally require native integration tests.", Formats: []string{"plain", "json"}},
		{Name: "ontologies behaviors apply", Description: "Atomically activate a --manifest with --yes; without --yes only validate/preview. Missing ontologies, stale revisions or invalid definitions fail the entire apply.", Formats: []string{"plain", "json"}},
		{Name: "apps init", Description: "Create a local app folder, or import an existing hosted app with --from <app-id-or-name>.", Formats: []string{"plain"}},
		{Name: "apps check", Description: "Validate local app files, pages, event handlers, and scripts.", Formats: []string{"plain", "json"}},
		{Name: "apps dev", Description: "Preview local app files in the hosted runtime with reload on edits.", Formats: []string{"plain"}},
		{Name: "apps verify", Description: "Replay app actions and capture a screenshot, diagnostics, and a flow trace.", Formats: []string{"plain", "json"}},
		{Name: "apps publish", Description: "Compare and sync local app files to a hosted draft, then optionally promote a version.", Formats: []string{"plain", "json"}},
		{Name: "doctor", Description: "Run connection, schema, and metadata diagnostics for one database connection.", Formats: []string{"table", "json"}, RequiresConnection: true},
		{Name: "runbooks list", Description: "List built-in database workflows.", Formats: []string{"table", "json"}},
		{Name: "runbooks describe", Description: "Describe one built-in database workflow.", Formats: []string{"table", "json"}},
		{Name: "runbooks run", Description: "Run one built-in database workflow.", Formats: []string{"table", "json"}},
		{Name: "skills list", Description: "List bundled WhoDB skills and agents.", Formats: []string{"table", "json"}},
		{Name: "skills install", Description: "Install bundled WhoDB skills or MCP integrations into local assistant configuration.", Formats: []string{"table", "json"}},
		{Name: "query", Description: "Execute a SQL query.", Formats: []string{"plain", "json", "ndjson", "csv"}, RequiresConnection: true},
		{Name: "schemas", Description: "List schemas for a connection.", Formats: []string{"plain", "json", "csv"}, RequiresConnection: true},
		{Name: "tables", Description: "List tables or storage units in a schema.", Formats: []string{"plain", "json", "csv"}, RequiresConnection: true},
		{Name: "columns", Description: "Describe columns for one table or storage unit.", Formats: []string{"plain", "json", "csv"}, RequiresConnection: true},
		{Name: "connections list", Description: "List saved and environment-defined connections.", Formats: []string{"table", "plain", "json", "csv"}},
		{Name: "connections test", Description: "Test one connection.", Formats: []string{"table", "json"}, RequiresConnection: true},
		{Name: "diff", Description: "Compare schema metadata between two connections.", Formats: []string{"table", "json"}, RequiresConnections: 2},
		{Name: "erd", Description: "Render graph metadata used by the ERD view.", Formats: []string{"text", "json"}, RequiresConnection: true},
		{Name: "audit", Description: "Run data-quality checks on one schema or table.", Formats: []string{"table", "json"}, RequiresConnection: true},
		{Name: "explain", Description: "Run database-native EXPLAIN for a query.", Formats: []string{"table", "plain", "json", "ndjson", "csv"}, RequiresConnection: true},
		{Name: "suggestions", Description: "Load backend-generated starter queries.", Formats: []string{"table", "json"}, RequiresConnection: true},
		{Name: "export", Description: "Export table or query data.", Formats: []string{"csv"}, RequiresConnection: true},
	}
	commands = append(commands, []Command{
		{Name: "edge runners", Description: "Inspect devices, runs and interval schedules; execution requires explicit device access and a promoted function.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "edge start", Description: "Inspect devices, runs and interval schedules; execution requires explicit device access and a promoted function.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "edge runs get", Description: "Get an edge function run by ID.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "edge runs list", Description: "List runs for an edge function.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "edge schedule", Description: "Inspect devices, runs and interval schedules; execution requires explicit device access and a promoted function.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "edge schedules", Description: "Inspect devices, runs and interval schedules; execution requires explicit device access and a promoted function.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "edge stop-schedule", Description: "Inspect devices, runs and interval schedules; execution requires explicit device access and a promoted function.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "apps access", Description: "Inspect paged effective app users and direct team grants.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "transforms runs get", Description: "Inspect one transform run independent of recent history.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "scripts packages", Description: "List curated script dependencies without installing packages.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "scripts search", Description: "Search curated script dependencies by language, query and runtime.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "scripts package", Description: "Inspect one curated script package.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "scripts run", Description: "Run a confirmed isolated script preview with a source file and optional sample data.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage subscription", Description: "Inspect the selected organization's subscription.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage plans", Description: "Inspect configured plan prices and entitlements.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage plan-features", Description: "Inspect feature grants for a plan key.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage preview-plan", Description: "Preview plan eligibility without changing billing.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "transforms history", Description: "Inspect recent project-wide transform history.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "agent-sessions list", Description: "Inspect and cancel the signed-in user's platform AI sessions.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "agent-sessions get", Description: "Inspect and cancel the signed-in user's platform AI sessions.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "agent-sessions cancel", Description: "Inspect and cancel the signed-in user's platform AI sessions.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "analysis get", Description: "Inspect analysis artifact provenance and bounded result pages.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "analysis rows", Description: "Inspect analysis artifact provenance and bounded result pages.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage current", Description: "Inspect current organization usage and effective feature entitlements.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage entitlements", Description: "Inspect current organization usage and effective feature entitlements.", Formats: []string{"table", "json", "ndjson", "csv"}},
		{Name: "usage feature", Description: "Inspect current organization usage and effective feature entitlements.", Formats: []string{"table", "json", "ndjson", "csv"}},
	}...)
	return commands
}

func buildMCPTools() []MCPTool {
	tools := []MCPTool{
		{Name: "whodb_mcp_setup", Description: "Inspect MCP settings and guidance, preview configuration changes, apply an approved preview, or verify active targets. Skills and shell access are optional.", ReadOnly: false},
		{Name: "whodb_connections", Description: "List available database connections.", ReadOnly: true},
		{Name: "whodb_schemas", Description: "List database schemas.", ReadOnly: true},
		{Name: "whodb_tables", Description: "List tables in a schema.", ReadOnly: true},
		{Name: "whodb_columns", Description: "Describe table columns.", ReadOnly: true},
		{Name: "whodb_query", Description: "Execute security-validated SQL queries.", ReadOnly: false},
		{Name: "whodb_confirm", Description: "Confirm pending write operations.", ReadOnly: false},
		{Name: "whodb_pending", Description: "List pending write confirmations.", ReadOnly: true},
		{Name: "whodb_explain", Description: "Run EXPLAIN for a query.", ReadOnly: true},
		{Name: "whodb_diff", Description: "Compare schema metadata between two connections.", ReadOnly: true},
		{Name: "whodb_erd", Description: "Load graph and relationship metadata.", ReadOnly: true},
		{Name: "whodb_audit", Description: "Run data-quality audits.", ReadOnly: true},
		{Name: "whodb_suggestions", Description: "Load backend query suggestions.", ReadOnly: true},
		{Name: "whodb_platform_hosts", Description: "List saved hosts and login metadata without secrets or network requests.", ReadOnly: true},
		{Name: "whodb_platform_workspace_resolve", Description: "Resolve an explicit workspace target and verify its login without changing defaults.", ReadOnly: true},
		{Name: "whodb_platform_session_use", Description: "Set the default host, organization, and project for this MCP session only; verified, resolved to canonical IDs, and never saved to disk.", ReadOnly: true},
		{Name: "whodb_platform_session_clear", Description: "Clear the session default set by whodb_platform_session_use so calls fall back to process and saved defaults.", ReadOnly: true},
		{Name: "whodb_platform_ontology_query", Description: "Query ontology rows with filters, search, joins, grouping and metrics. Inspect completeness metadata and warnings: bounded scans can produce partial counts or filtered results.", ReadOnly: true},
		{Name: "whodb_platform_ontology_aggregate", Description: "Compute exact SQL aggregates (COUNT, SUM, AVG, MIN, MAX) over one ontology, grouped and filtered.", ReadOnly: true},
		{Name: "whodb_platform_ontology_stats", Description: "Return min, max, total and non-null counts for one ontology property.", ReadOnly: true},
		{Name: "whodb_platform_ontology_describe", Description: "Describe ontologies in plain text plus structured entities, fields and relationships.", ReadOnly: true},
		{Name: "whodb_platform_ontology_similar", Description: "Find rows similar to one row using ontology embeddings.", ReadOnly: true},

		{Name: "whodb_platform_ontology_behavior", Description: "Read an ontology behavior definition and revision before editing. SaveBehavior activates immediately; use behaviors validation before atomic apply.", ReadOnly: true},
		{Name: "whodb_platform_ontology_behaviors_validate", Description: "Validate, compile and test a version 1 behavior manifest in dependency order without activation. All temporary versions and changes roll back. Activate with ontology action apply_behaviors, supplying reviewed expected_revision values.", ReadOnly: true},
		{Name: "whodb_platform_ontology_record_capabilities", Description: "Report readable and writable properties and allowed behavior actions for an ontology record.", ReadOnly: true},
		{Name: "whodb_platform_ontology_action_preview", Description: "Execute guarded behavior effects in a rollback-only preview; no business rows, receipts or events commit.", ReadOnly: true},
		{Name: "whodb_platform_ontology_action_executions", Description: "List recorded behavior action executions for one record.", ReadOnly: true},
		{Name: "whodb_platform_ontology_embedding_jobs", Description: "List embedding backfill jobs for one ontology.", ReadOnly: true},
		{Name: "whodb_platform_transform_preview", Description: "Run a transform graph without saving it and return the resulting rows. Executes the graph's script, AI and function nodes, so it is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_service_accounts", Description: "List service accounts and key metadata in the selected organization.", ReadOnly: true},
		{Name: "whodb_platform_org_backup_status", Description: "List organization backup jobs and permitted settings; opens no recovery material.", ReadOnly: true},
		{Name: "whodb_platform_org_backup_scope", Description: "Preview the content and automatic dependencies an organization backup selection covers. Owner only.", ReadOnly: true},
		{Name: "whodb_platform_org_backup_notifications", Description: "List organization backup failure notices addressed to the caller.", ReadOnly: true},
		{Name: "whodb_platform_org_backup_create", Description: "Request a manual encrypted organization backup with write confirmation.", ReadOnly: false},
		{Name: "whodb_platform_org_backup_policy_set", Description: "Set an organization backup schedule, retention, scope and notification recipients. Owner only; requires write confirmation.", ReadOnly: false},
		{Name: "whodb_platform_lineage_providers", Description: "List OpenLineage providers configured for the selected project.", ReadOnly: true},
		{Name: "whodb_platform_shared_ontologies", Description: "List ontologies the selected project shares with other projects.", ReadOnly: true},
		{Name: "whodb_platform_discover_shared_ontologies", Description: "List ontologies other projects share that the selected project may reference.", ReadOnly: true},
		{Name: "whodb_platform_ontology_references", Description: "List shared ontologies referenced by the selected project.", ReadOnly: true},
		{Name: "whodb_platform_ontology_reference_impact", Description: "Count dependents of one ontology reference before removing it.", ReadOnly: true},
		{Name: "whodb_platform_user_owned_resources", Description: "List resources owned by one organization member.", ReadOnly: true},
		{Name: "whodb_platform_user_resource_access", Description: "List resources one organization member can access and how access was granted.", ReadOnly: true},
		{Name: "whodb_platform_share_dependents", Description: "List resources that must be shared alongside a resource for it to work.", ReadOnly: true},
		{Name: "whodb_platform_org_package_installations", Description: "List package installations across the selected organization.", ReadOnly: true},
		{Name: "whodb_platform_app_page_files", Description: "Read the generated files for one page of a hosted app.", ReadOnly: true},
		{Name: "whodb_platform_add_ontology_records", Description: "Add many rows to a hosted ontology in one call with an idempotency key.", ReadOnly: false},
		{Name: "whodb_platform_setup_status", Description: "Diagnose hosted WhoDB local MCP setup before login or workspace selection in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_status", Description: "Show hosted WhoDB login and selected workspace in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_orgs", Description: "List hosted WhoDB organizations visible to the signed-in user in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_projects", Description: "List hosted WhoDB projects for an organization in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_workspace_map", Description: "Summarize the selected hosted project across sources, secrets, providers, datasets, ontologies, transforms, functions, files, storage, and lineage.", ReadOnly: true},
		{Name: "whodb_platform_resource_graph", Description: "Return a normalized relationship graph for selected hosted project resources.", ReadOnly: true},
		{Name: "whodb_platform_next_actions", Description: "Return deterministic suggested next platform steps based on selected project state.", ReadOnly: true},
		{Name: "whodb_platform_workspace_summary", Description: "Return a compact goal-aware summary of selected hosted project scope, counts, highlights, gaps, next actions, and recommended tools.", ReadOnly: true},
		{Name: "whodb_platform_build_plan", Description: "Return an end-to-end hosted platform build plan for a user goal without mutating state or creating confirmation tokens.", ReadOnly: true},
		{Name: "whodb_platform_gap_analysis", Description: "Return goal-aware ready areas, missing platform capabilities, suggested tools, and next actions for the selected hosted project.", ReadOnly: true},
		{Name: "whodb_platform_project_health", Description: "Summarize selected hosted project health, readiness checks, warnings, scope, and next steps.", ReadOnly: true},
		{Name: "whodb_platform_data_model_summary", Description: "Summarize selected hosted project sources, datasets, ontologies, relationships, modeling gaps, and suggested reads.", ReadOnly: true},
		{Name: "whodb_platform_security_audit", Description: "Search organization security events with cursor pagination, inspect export backlog and process-local exporter observations, or verify retained chains against the stored tip. Organization management required; not database data-quality auditing or an independent integrity anchor.", ReadOnly: true},
		{Name: "whodb_platform_runtime_readiness", Description: "Inspect project configuration and timestamped runtime evidence across AI providers, secrets, functions, and transforms. Unknown does not mean absent; optional function_id checks a persisted run, not current worker capacity.", ReadOnly: true},
		{Name: "whodb_platform_change_impact", Description: "Analyze direct graph impact for a planned hosted resource change without mutating state.", ReadOnly: true},
		{Name: "whodb_platform_write_plan", Description: "Validate and preview a hosted platform write without executing it or creating a confirmation token.", ReadOnly: true},
		{Name: "whodb_platform_resolve_resource", Description: "Resolve a hosted resource name or id to an exact resource in the selected project.", ReadOnly: true},
		{Name: "whodb_platform_sources", Description: "List visible database connections in the selected project. Accepts fields for projection. On success, count 0 means no visible connections.", ReadOnly: true},
		{Name: "whodb_platform_source_types", Description: "List hosted source types available for creation in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_source_fields", Description: "List connection fields for one hosted source type in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_source_objects", Description: "Browse hosted source objects in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_source_columns", Description: "Inspect hosted source object columns in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_source_rows", Description: "Preview hosted source object rows in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_source_constraints", Description: "Inspect editable hosted source field constraints in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_source_content", Description: "Read hosted source object content when supported in platform MCP mode; request content fields only when needed.", ReadOnly: true},
		{Name: "whodb_platform_source_config", Description: "Inspect redacted hosted source config in default platform MCP mode; secrets are masked.", ReadOnly: true},
		{Name: "whodb_platform_source_test", Description: "Probe a saved source or request approval to test a draft connection in hosted MCP.", ReadOnly: false},
		{Name: "whodb_platform_secrets", Description: "List hosted secret metadata without secret values in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_ai_providers", Description: "List hosted AI provider metadata without API keys in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_ai_provider_models", Description: "List models for one hosted AI provider in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_ontologies", Description: "List hosted ontology object types in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_ontology", Description: "Inspect one hosted ontology object type in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_ontology_fast_lookups", Description: "List saved fast lookups for one ontology in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_ontology_fast_lookup_suggestions", Description: "List suggested fast lookups for one ontology in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_ontology_rows", Description: "Preview rows for one hosted ontology in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_ontology_follow_link", Description: "Follow one hosted ontology link from a row in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_datasets", Description: "List hosted datasets in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_dataset", Description: "Inspect one hosted dataset in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_dataset_rows", Description: "Preview hosted dataset rows in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_lineage", Description: "Inspect hosted lineage around one root node in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_lineage_neighbors", Description: "Inspect immediate hosted lineage neighbors in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_project_lineage", Description: "Inspect hosted project-level lineage in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_transforms", Description: "List hosted transforms in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_transform", Description: "Inspect one hosted transform in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_transform_runs", Description: "List recent runs for one hosted transform in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_functions", Description: "List hosted ontology functions in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_function", Description: "Inspect one hosted ontology function in default platform MCP mode; request file content fields only when needed.", ReadOnly: true},
		{Name: "whodb_platform_function_runs", Description: "Return one persisted hosted function run, or list recent runs of one function, in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_files", Description: "List hosted project folders and files in default platform MCP mode; accepts fields for projection.", ReadOnly: true},
		{Name: "whodb_platform_file_preview", Description: "Preview one hosted project file in default platform MCP mode; request text or tabular payload fields only when needed.", ReadOnly: true},
		{Name: "whodb_platform_file_inspect", Description: "Inspect hosted tabular file columns and inferred promote-to-dataset mappings in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_file_search", Description: "Search hosted project files in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_tabular_files", Description: "List tabular hosted project files in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_storage_usage", Description: "Show hosted project storage usage in bytes in default platform MCP mode.", ReadOnly: true},
		{Name: "whodb_platform_project_create", Description: "Create hosted projects in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_project_rename", Description: "Rename hosted projects in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_project_delete", Description: "Delete hosted projects in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_source_create", Description: "Create hosted sources in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_source_update", Description: "Update hosted sources in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_source_delete", Description: "Delete hosted sources in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_create", Description: "Create hosted resources in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_update", Description: "Update hosted resources in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_delete", Description: "Delete hosted resources in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_action", Description: "Run hosted actions such as upload, move, run, or deploy in default platform MCP mode; returns a confirmation token by default, executes immediately with --write-mode allow, and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_create_dataset", Description: "Create hosted datasets with typed input in default platform MCP mode; uses the same confirmation behavior as generic writes.", ReadOnly: false},
		{Name: "whodb_platform_promote_file_to_dataset", Description: "Promote hosted files to datasets with typed input in default platform MCP mode; use file inspection first for column mappings.", ReadOnly: false},
		{Name: "whodb_platform_add_ontology_record", Description: "Add hosted ontology records with typed input in default platform MCP mode; uses the same confirmation behavior as generic writes.", ReadOnly: false},
		{Name: "whodb_platform_update_ontology_record", Description: "Update hosted ontology records with typed input in default platform MCP mode; uses the same confirmation behavior as generic writes.", ReadOnly: false},
		{Name: "whodb_platform_delete_ontology_record", Description: "Delete hosted ontology records with typed input in default platform MCP mode; uses the same confirmation behavior as generic writes.", ReadOnly: false},
		{Name: "whodb_platform_create_ontology_fast_lookup", Description: "Create hosted ontology fast lookups with typed input in default platform MCP mode; uses the same confirmation behavior as generic writes.", ReadOnly: false},
		{Name: "whodb_platform_delete_ontology_fast_lookup", Description: "Delete hosted ontology fast lookups with typed input in default platform MCP mode; uses the same confirmation behavior as generic writes.", ReadOnly: false},
		{Name: "whodb_platform_pending", Description: "List pending hosted platform confirmations in default platform MCP mode; preview metadata never includes credential or secret values, and the tool is not exposed with --write-mode allow, --write-mode read-only, or --safe-mode.", ReadOnly: true},
		{Name: "whodb_platform_confirm", Description: "Confirm pending hosted platform writes in default platform MCP mode after user approval; not exposed with --write-mode allow, --write-mode read-only, or --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_doctor", Description: "Check hosted platform MCP readiness, including login, selected workspace, and manifest availability.", ReadOnly: true},
		{Name: "whodb_platform_bundle_export", Description: "Export selected hosted project metadata as a portable bundle without secret values; uploaded file content is opt-in and capped.", ReadOnly: true},
		{Name: "whodb_platform_bundle_import_plan", Description: "Plan a bundle import into the selected hosted project without executing writes.", ReadOnly: true},
		{Name: "whodb_platform_bundle_import", Description: "Import a project bundle into the selected hosted project; returns a confirmation token by default and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
		{Name: "whodb_platform_workflow_plan", Description: "Validate and persist a multi-step hosted platform workflow without executing its steps.", ReadOnly: false},
		{Name: "whodb_platform_workflow_recipe", Description: "Return a goal-oriented read-first recipe for ETL, ontology, application, or general platform workflows.", ReadOnly: true},
		{Name: "whodb_platform_workflow_get", Description: "Read one persisted hosted platform workflow plan and step status without payload values.", ReadOnly: true},
		{Name: "whodb_platform_workflow_list", Description: "List persisted hosted platform workflow plans for the selected workspace.", ReadOnly: true},
		{Name: "whodb_platform_workflow_apply", Description: "Apply or resume a hosted platform workflow plan; completed steps are skipped on retry.", ReadOnly: false},
		{Name: "whodb_platform_transform_wait", Description: "Wait for a real hosted transform run. If the wait budget expires, returns the latest observed status and a warning; continue waiting with the same run ID.", ReadOnly: true},
		{Name: "whodb_platform_function_wait", Description: "Wait for a persisted hosted function run started with start_run. If the wait budget expires, returns the latest observed status and a warning; continue with the same run ID instead of starting another run.", ReadOnly: true},
		{Name: "whodb_platform_restore", Description: "Restore a soft-deleted hosted resource through the platform restore path; requires confirmation.", ReadOnly: false},
		{Name: "whodb_platform_clone", Description: "Clone a hosted dataset, ontology, transform, or function; returns a confirmation token by default and is hidden in --write-mode read-only and --safe-mode.", ReadOnly: false},
	}
	tools = append(tools,
		MCPTool{Name: "whodb_platform_app_components", Description: "List exact app component documentation categories from the hosted builder.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_component", Description: "Look up exact usage for one hosted app component category.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_sdks", Description: "List exact app SDK documentation categories from the hosted builder.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_sdk", Description: "Look up exact usage for one hosted app SDK category.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_apps", Description: "List hosted ontology-powered apps in the selected project.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app", Description: "Inspect one hosted app, including its generated definition.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_views", Description: "List pages available in one rendered hosted app.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_screenshot", Description: "Capture a rendered hosted app page after optional browser actions or JavaScript, with diagnostics and an optional runtime interaction trace.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_files", Description: "List the draft files of one hosted app, read one page per request so large apps fit.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_logic_graph", Description: "Map a hosted draft's page events, scripts, bindings, navigation, overlays, and function contract issues using the in-app builder audit.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_view", Description: "Read the current hosted app view and generated files.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_app_version_view", Description: "Read a promoted hosted app version.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_packages", Description: "List hosted package versions available in the selected project.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_package", Description: "Inspect one hosted package and its requirements.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_package_installations", Description: "List hosted package installations in the selected project.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_package_installation_update", Description: "Check whether a package installation has an update.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_package_library", Description: "Search the hosted package library.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_shared_package", Description: "Inspect a package shared through a hosted package share token.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_preview_create_package", Description: "Preview package contents and validation issues before creating a package.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_preview_install_package", Description: "Preview package installation contents, requirements, and conflicts.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_preview_import_package", Description: "Preview package import contents, requirements, and conflicts.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_preview_shared_install", Description: "Preview installation of a shared package.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_preview_shared_import", Description: "Preview import of a shared package.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_object_versions", Description: "List promoted versions for a hosted object.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_active_version", Description: "Read the active production version for a hosted object.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_project_active_versions", Description: "List active production versions in the selected project.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_resource_access", Description: "List subjects with access to a hosted resource.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_resource_permissions", Description: "List the signed-in user's permissions for a hosted resource.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_resource_types_access", Description: "List hosted resource ids the signed-in user can access for a resource type.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_deletion_impact", Description: "Inspect hosted dependents, references, and shared resources before deletion.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_deleted_resources", Description: "List restorable hosted resources visible to the signed-in user.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_project_access", Description: "Read the selected project's resource access matrix.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_project_resources", Description: "Summarize resources in the selected project for governance and deletion planning.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_org_resources", Description: "List resources visible in the selected organization.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_org_members", Description: "List members of the selected organization.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_org_domains", Description: "List domains configured for the selected organization.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_org_sso", Description: "List SSO providers configured for the selected organization without client secrets.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_shared_with_me", Description: "List resources shared with the signed-in user.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_shared_by_me", Description: "List resources shared by the signed-in user.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_my_grants", Description: "List the signed-in user's hosted resource grants.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_teams", Description: "List organization teams.", ReadOnly: true},
		MCPTool{Name: "whodb_platform_team_members", Description: "List members of one organization team.", ReadOnly: true},
	)
	for _, w := range platformapi.NamedWrites() {
		if !w.Existing {
			tools = append(tools, MCPTool{Name: w.Name, Description: w.Description})
		}
	}
	for _, capability := range platformapi.CapabilityReads {
		tools = append(tools, MCPTool{Name: "whodb_platform_" + capability.Tool, Description: capability.Description, ReadOnly: true})
	}
	return tools
}

func buildPlatformMCP() PlatformMCP {
	return PlatformMCP{
		EnabledByFlag:           "--platform",
		EnabledByDefault:        true,
		DatabaseModeFlag:        "--database",
		WorkspaceInput:          "Optional workspace {host, org, project} on each hosted tool; explicit targets override process/saved defaults without changing them. Host-only discovery is supported; project requires org. Confirmations execute the target recorded in their preview.",
		RequiresLogin:           true,
		RequiresWorkspace:       true,
		DefaultHost:             platformapi.DefaultHost,
		ToolPrefix:              "whodb_platform_",
		LocalToolsExposed:       false,
		SupportsFields:          true,
		LocalToolSelectionFlags: []string{"--tools", "--disable-tools"},
		SetupCommands: []string{
			"whodb login",
			"whodb use --org <org> --project <project>",
			"whodb mcp serve",
		},
		WriteModes: PlatformMCPModes{
			Default:    "confirmation_required",
			ReadOnly:   "write_tools_hidden",
			SafeMode:   "write_tools_hidden",
			AllowWrite: "executes_immediately",
		},
		Prompts: []MCPPrompt{
			{Name: "whodb_platform_overview", Description: "Understand hosted WhoDB platform MCP mode, workspace selection, permissions, and field projection."},
			{Name: "whodb_platform_read_workflow", Description: "Use hosted WhoDB platform read tools safely and efficiently."},
			{Name: "whodb_platform_write_safety", Description: "Handle hosted WhoDB platform write confirmations and destructive actions safely."},
			{Name: "whodb_platform_source_workflow", Description: "Manage hosted WhoDB platform sources from discovery through create, update, and delete."},
			{Name: "whodb_platform_analyze_project", Description: "Analyze a selected hosted project as a whole before choosing per-resource tools."},
			{Name: "whodb_platform_prepare_safe_write", Description: "Plan and explain hosted platform writes before using mutating tools."},
			{Name: "whodb_platform_debug_missing_data", Description: "Trace missing or unexpected hosted project data across sources, files, datasets, ontologies, transforms, and lineage."},
			{Name: "whodb_platform_build_ontology_workflow", Description: "Create or improve ontology workflows from hosted sources, files, datasets, and relationships."},
			{Name: "whodb_platform_import_export_workflow", Description: "Prepare bundle export, diff, import planning, and import confirmation workflows."},
			{Name: "whodb_platform_build_app_workflow", Description: "Design a distinctive app from its brief and real project data, build working flows, and critique screenshots before promotion. Includes hosted MCP and local folder paths."},
		},
		Resources: []MCPResource{
			{URI: "whodb://mcp/configuration", Description: "Active tool modules, access restrictions and setup instructions; contains no credentials", MIMEType: "application/json"},
			{URI: "whodb://platform/schema", Description: "Machine-readable hosted WhoDB platform MCP contract and enabled platform tools", MIMEType: "application/json"},
			{URI: "whodb://platform/workspace", Description: "Current hosted WhoDB login and selected workspace metadata", MIMEType: "application/json"},
			{URI: "whodb://platform/tool-guide", Description: "Hosted WhoDB platform MCP tool categories, read/write behavior, and field projection guidance", MIMEType: "application/json"},
			{URI: "whodb://platform/concepts", Description: "WhoDB EE hosted platform concepts, lifecycle, and agent operating model", MIMEType: "application/json"},
			{URI: "whodb://platform/app-workflow", Description: "App folder format and supported hosted and local build, preview, verification, and publish paths", MIMEType: "application/json"},
		},
		ResourceTemplates: []MCPResourceTemplate{
			{URITemplate: "whodb://platform/datasets/{id}", Description: "Read one hosted dataset from the selected project", MIMEType: "application/json"},
			{URITemplate: "whodb://platform/ontologies/{id}", Description: "Read one hosted ontology from the selected project", MIMEType: "application/json"},
			{URITemplate: "whodb://platform/transforms/{id}", Description: "Read one hosted transform from the selected project", MIMEType: "application/json"},
			{URITemplate: "whodb://platform/functions/{id}", Description: "Read one hosted function from the selected project", MIMEType: "application/json"},
			{URITemplate: "whodb://platform/files/{id}/preview", Description: "Preview one hosted project file from the selected project", MIMEType: "application/json"},
		},
	}
}

func buildSafetyModes() []SafetyMode {
	return []SafetyMode{
		{Name: "confirm-writes", Description: "Write operations require confirmation before execution."},
		{Name: "safe-mode", Description: "Read-only mode with strict validation."},
		{Name: "read-only", Description: "Blocks all write operations."},
		{Name: "allow-write", Description: "Allows write operations without confirmation."},
	}
}

func buildWorkflows() []WorkflowSummary {
	workflows := []WorkflowSummary{
		{Name: "connection-doctor", Description: "Resolve and test one connection, then inspect basic metadata."},
		{Name: "schema-audit", Description: "Inspect storage units and run data-quality checks for one schema."},
		{Name: "schema-diff", Description: "Compare schema metadata between two connections."},
	}
	slices.SortFunc(workflows, func(a, b WorkflowSummary) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return workflows
}
