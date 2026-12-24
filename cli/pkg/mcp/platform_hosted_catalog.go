// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only the remote servers use this catalogue. Stdio has local host switching,
// file uploads and explicit tool allowlists that must keep their own meanings.
func hostedDefinitions(tools []*mcp.Tool, readOnly bool) []*mcp.Tool {
	out := tools[:0]
	for _, t := range tools {
		switch strings.TrimPrefix(t.Name, "whodb_platform_") {
		case "create", "update", "delete", "restore", "action",
			"hosts", "workspace_resolve", "gap_analysis", "next_actions",
			"app_component", "app_sdk", "app_page_files", "app_version_view",
			"transform_run", "edge_run", "active_version", "ontology_fast_lookup_suggestions", "shared_by_me":
			continue
		case "shared_with_me":
			t.Name = "whodb_platform_resource_shares"
			t.Description = "List resources shared with you or by you. Choose one direction."
			t.Annotations = platformReadOnlyAnnotations("List resource shares")
		case "status":
			t.Description = "Check the signed-in account and host. Supply workspace to resolve the organization and project to canonical IDs."
		case "setup_status":
			t.Description = "Check the authenticated connection and whether a workspace is selected."
		case "workspace_summary":
			t.Description = "Summarize the project, or request a detailed gap analysis or next actions for a goal."
		case "app_components":
			t.Description = "List app component categories or supply name for one category's usage."
		case "app_sdks":
			t.Description = "List app SDK categories or supply name for one category's usage."
		case "app_files":
			t.Description = "Read draft app files. For one page supply page and optionally env."
		case "app_view":
			t.Description = "Read the app view for an environment and optional page, or supply version alone for a promoted version."
		case "app_views":
			t.Description = operationDescriptions[t.Name]
			t.Annotations = platformReadOnlyAnnotations("List app pages")
			t.Annotations.OpenWorldHint = new(false)
		case "transform_runs":
			t.Description = "List recent runs of a transform or supply run_id to inspect one run, including older runs."
		case "edge_runs":
			t.Description = "List recent runs by function_id or inspect status, logs and output by run_id. Check the run before retrying."
		case "object_versions":
			t.Description = "List promoted versions of one object or request only its active production version."
		case "ontology_fast_lookups":
			t.Description = "List saved fast lookups for an ontology, or request suggested lookups."
		case "source_test":
			if readOnly {
				t.Annotations = platformReadOnlyAnnotations("Test saved source connection")
				t.Description = operationDescriptions[t.Name]
			}
		}
		if readOnly {
			switch t.Name {
			case "whodb_platform_source_types":
				t.Description = "List supported source types and their identifiers."
			case "whodb_platform_transform_wait":
				t.Description = "Wait for an existing transform run to finish. Use a bounded timeout."
			case "whodb_platform_ontology_action_preview":
				t.Description = "Preview whether an ontology action is allowed, its proposed changes and emitted events, without executing it."
			case "whodb_platform_file_inspect":
				t.Description = "Inspect file columns and suggested mappings. Set include_rows only when sample values are needed."
			case "whodb_platform_ontology_embedding_jobs":
				t.Description = "List embedding backfill jobs, progress and errors for an ontology."
			case "whodb_platform_ontology_similar":
				t.Description = "Find similar rows using the ontology's embeddings. Requires embeddingEnabled and a completed embedding job."
			case "whodb_platform_bundle_import_plan":
				t.Description = "Preview proposed bundle import actions without writing."
			}
		}
		out = append(out, t)
	}
	return out
}

// Shared input structs can contain options for unrelated operations. Trim
// before SDK validation, including before constructing confirmation branches.
func narrowPlatformInput(name string, schema *jsonschema.Schema) {
	var keep string
	switch strings.TrimPrefix(name, "whodb_platform_") {
	case "org_backup_status", "org_backup_notifications":
		keep = "org"
	case "org_backup_scope":
		keep = "org selection"
	case "org_backup_create":
		keep = "org selection request_id"
	case "org_backup_policy_set":
		keep = "org policy"
	case "deleted_resources", "project_access", "project_resources", "org_resources", "org_members", "org_domains", "org_sso", "shared_with_me", "shared_by_me", "my_grants", "teams",
		"project_active_versions", "packages", "package_installations", "service_accounts", "lineage_providers", "shared_ontologies", "discover_shared_ontologies", "ontology_references", "storage_usage", "project_lineage":
		keep = "fields"
	case "team_members":
		keep = "team_id fields"
	case "resource_access", "resource_permissions", "deletion_impact", "share_dependents":
		keep = "resource_id resource_type fields"
	case "resource_types_access":
		keep = "resource_type fields"
	case "app", "package", "shared_package", "package_installation_update", "org_package_installations":
		keep = "id fields"
	case "package_library":
		keep = "search fields"
	case "project_health":
		keep = "omit_files omit_lineage fields"
	case "runtime_readiness":
		keep = "function_id fields"
	default:
		return
	}
	allowed := strings.Fields(keep)
	for k := range schema.Properties {
		if !slices.Contains(allowed, k) {
			delete(schema.Properties, k)
		}
	}
	required := schema.Required[:0]
	for _, k := range schema.Required {
		if schema.Properties[k] != nil {
			required = append(required, k)
		}
	}
	schema.Required = required
}

type hostedSummary struct {
	PlatformWorkspaceSummaryInput
	View string `json:"view,omitempty" jsonschema:"summary (default), gaps or actions"`
}
type hostedRuns struct {
	FunctionID string   `json:"function_id,omitempty" jsonschema:"Function ID for recent edge runs"`
	RunID      string   `json:"run_id,omitempty" jsonschema:"Exact run ID instead of listing runs"`
	Limit      int      `json:"limit,omitempty" jsonschema:"Maximum recent runs"`
	Fields     []string `json:"fields,omitempty" jsonschema:"Output fields"`
}
type hostedTransformRuns struct {
	PlatformTransformRunsInput
	RunID string `json:"run_id,omitempty" jsonschema:"Exact run ID instead of listing runs"`
}
type hostedVersions struct {
	PlatformVersionInput
	ActiveOnly bool `json:"active_only,omitempty" jsonschema:"Return the active production version only"`
}
type hostedLookups struct {
	PlatformEntityInput
	Suggestions bool `json:"suggestions,omitempty" jsonschema:"Return suggestions instead of saved lookups"`
}
type hostedShares struct {
	Direction string   `json:"direction" jsonschema:"received or sent"`
	Fields    []string `json:"fields,omitempty" jsonschema:"Output fields"`
}

func hostedRun(ctx context.Context, op string, input PlatformCapabilityReadInput, opts *SecurityOptions) (*mcp.CallToolResult, any, error) {
	for _, c := range platformapi.CapabilityReads {
		if c.Operation == op {
			return handlePlatformCapabilityRead(ctx, c, input, opts)
		}
	}
	return nil, nil, fmt.Errorf("unknown run query %s", op)
}

// Each selector invokes one existing read, without fetching a list to find a
// detail, fetching every page, or making the caller choose a tool profile.
func registerHostedRead(server *mcp.Server, tool *mcp.Tool, opts *SecurityOptions) bool {
	switch tool.Name {
	case "whodb_platform_app_views":
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in appViewsInput) (*mcp.CallToolResult, PlatformAppViewsOutput, error) {
			return handlePlatformAppViews(ctx, PlatformAppCaptureInput{App: in.App, Env: in.Env})
		})
	case "whodb_platform_workspace_summary":
		addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in hostedSummary) (*mcp.CallToolResult, any, error) {
			switch in.View {
			case "", "summary":
				return HandlePlatformWorkspaceSummary(ctx, req, in.PlatformWorkspaceSummaryInput)
			case "gaps":
				return HandlePlatformGapAnalysis(ctx, req, PlatformGapAnalysisInput(in.PlatformWorkspaceSummaryInput))
			case "actions":
				return HandlePlatformNextActions(ctx, req, PlatformNextActionsInput{Goal: in.Goal, OmitFiles: in.OmitFiles, OmitLineage: in.OmitLineage, Fields: in.Fields})
			default:
				return nil, nil, fmt.Errorf("view must be summary, gaps or actions")
			}
		})
	case "whodb_platform_app_components", "whodb_platform_app_sdks":
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in PlatformAppReferenceInput) (*mcp.CallToolResult, any, error) {
			list, lookup := "list_components", "lookup_component"
			if tool.Name == "whodb_platform_app_sdks" {
				list, lookup = "list_sdk", "lookup_sdk"
			}
			name := strings.TrimSpace(in.Name)
			if name != "" {
				list = lookup
			}
			return handlePlatformExtendedQuery(ctx, tool.Name, "AppBuilderReference", map[string]any{"kind": list, "name": optionalPlatformString(name)}, nil)
		})
	case "whodb_platform_app_files":
		type files struct {
			ID     string   `json:"id" jsonschema:"App ID"`
			Page   string   `json:"page,omitempty" jsonschema:"Read just this page"`
			Env    string   `json:"env,omitempty" jsonschema:"Environment for a single page"`
			Fields []string `json:"fields,omitempty" jsonschema:"Output fields"`
		}
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in files) (*mcp.CallToolResult, any, error) {
			if in.Page != "" {
				if strings.TrimSpace(in.Page) == "" {
					return nil, nil, fmt.Errorf("page cannot be blank")
				}
				return handlePlatformExtendedQuery(ctx, tool.Name, "AppPageFiles", map[string]any{"id": strings.TrimSpace(in.ID), "page": strings.TrimSpace(in.Page), "env": optionalPlatformString(in.Env)}, in.Fields)
			}
			if in.Env != "" {
				return nil, nil, fmt.Errorf("env requires page")
			}
			return handlePlatformAppFiles(ctx, PlatformAppInput{ID: in.ID, Fields: in.Fields})
		})
	case "whodb_platform_app_view":
		type view struct {
			ID      string   `json:"id" jsonschema:"App ID"`
			Version *int     `json:"version,omitempty" jsonschema:"Positive promoted version instead of env and page"`
			Env     string   `json:"env,omitempty" jsonschema:"Environment for the current view"`
			Page    string   `json:"page,omitempty" jsonschema:"Page for the current view"`
			Fields  []string `json:"fields,omitempty" jsonschema:"Output fields"`
		}
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in view) (*mcp.CallToolResult, any, error) {
			if in.Version != nil {
				if *in.Version <= 0 || in.Env != "" || in.Page != "" {
					return nil, nil, fmt.Errorf("use a positive version without env or page")
				}
				return handlePlatformExtendedQuery(ctx, tool.Name, "AppVersionView", map[string]any{"appId": strings.TrimSpace(in.ID), "version": *in.Version}, in.Fields)
			}
			return handlePlatformExtendedQuery(ctx, tool.Name, "AppView", map[string]any{"id": strings.TrimSpace(in.ID), "env": optionalPlatformString(in.Env), "page": optionalPlatformString(in.Page)}, in.Fields)
		})
	case "whodb_platform_transform_runs":
		addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in hostedTransformRuns) (*mcp.CallToolResult, any, error) {
			if in.RunID == "" {
				return HandlePlatformTransformRuns(ctx, req, in.PlatformTransformRunsInput)
			}
			if in.Limit != 0 {
				return nil, nil, fmt.Errorf("limit is only for listing runs")
			}
			return hostedRun(ctx, "TransformRun", PlatformCapabilityReadInput{TransformID: in.TransformID, ID: in.RunID, Fields: in.Fields}, opts)
		})
	case "whodb_platform_edge_runs":
		tool.InputSchema = nil
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in hostedRuns) (*mcp.CallToolResult, any, error) {
			if in.RunID != "" {
				if in.FunctionID != "" || in.Limit != 0 {
					return nil, nil, fmt.Errorf("supply run_id without function_id or limit")
				}
				return hostedRun(ctx, "EdgeFunctionRun", PlatformCapabilityReadInput{ID: in.RunID, Fields: in.Fields}, opts)
			}
			return hostedRun(ctx, "EdgeFunctionRuns", PlatformCapabilityReadInput{FunctionID: in.FunctionID, Limit: in.Limit, Fields: in.Fields}, opts)
		})
	case "whodb_platform_object_versions":
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in hostedVersions) (*mcp.CallToolResult, any, error) {
			op := "ObjectVersions"
			if in.ActiveOnly {
				op = "ActiveProdVersion"
			}
			return handlePlatformExtendedQuery(ctx, tool.Name, op, map[string]any{"objectId": strings.TrimSpace(in.ID), "objectType": strings.TrimSpace(in.ObjectType)}, in.Fields)
		})
	case "whodb_platform_ontology_fast_lookups":
		addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in hostedLookups) (*mcp.CallToolResult, any, error) {
			if in.Suggestions {
				return HandlePlatformOntologyFastLookupSuggestions(ctx, req, in.PlatformEntityInput)
			}
			return HandlePlatformOntologyFastLookups(ctx, req, in.PlatformEntityInput)
		})
	case "whodb_platform_resource_shares":
		addPlatformTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in hostedShares) (*mcp.CallToolResult, any, error) {
			op := map[string]string{"received": "SharedWithMe", "sent": "SharedByMe"}[in.Direction]
			if op == "" {
				return nil, nil, fmt.Errorf("direction must be received or sent")
			}
			return handlePlatformExtendedQuery(ctx, tool.Name, op, map[string]any{}, in.Fields)
		})
	default:
		return false
	}
	return true
}

// HostedPolicyAliases keeps published restrictions effective when an operation
// moves under a selector. These names are never registered or dispatched.
func HostedPolicyAliases(name string, args json.RawMessage) []string {
	const prefix = "whodb_platform_"
	switch name {
	case prefix + "status":
		return []string{prefix + "hosts", prefix + "workspace_resolve"}
	case prefix + "workspace_summary", prefix + "app_components", prefix + "app_sdks", prefix + "app_files", prefix + "app_view", prefix + "edge_runs", prefix + "transform_runs", prefix + "object_versions", prefix + "ontology_fast_lookups", prefix + "resource_shares":
	default:
		return slices.Clone(hostedWriteFamilies()[name])
	}
	var s struct {
		View, Name, Page, Direction string
		Version                     *int
		RunID                       string `json:"run_id"`
		ActiveOnly                  bool   `json:"active_only"`
		Suggestions                 bool
	}
	// Invalid inputs are rejected by the tool schema before dispatch.
	if json.Unmarshal(args, &s) != nil {
		return nil
	}
	switch {
	case name == prefix+"workspace_summary" && s.View == "gaps":
		return []string{prefix + "gap_analysis"}
	case name == prefix+"workspace_summary" && s.View == "actions":
		return []string{prefix + "next_actions"}
	case (name == prefix+"app_components" || name == prefix+"app_sdks") && strings.TrimSpace(s.Name) != "":
		return []string{strings.TrimSuffix(name, "s")}
	case name == prefix+"app_files" && s.Page != "":
		return []string{prefix + "app_page_files"}
	case name == prefix+"app_view" && s.Version != nil:
		return []string{prefix + "app_version_view"}
	case (name == prefix+"edge_runs" || name == prefix+"transform_runs") && s.RunID != "":
		return []string{strings.TrimSuffix(name, "s")}
	case name == prefix+"object_versions" && s.ActiveOnly:
		return []string{prefix + "active_version"}
	case name == prefix+"ontology_fast_lookups" && s.Suggestions:
		return []string{prefix + "ontology_fast_lookup_suggestions"}
	case name == prefix+"resource_shares" && s.Direction == "sent":
		return []string{prefix + "shared_by_me"}
	case name == prefix+"resource_shares" && s.Direction == "received":
		return []string{prefix + "shared_with_me"}
	}
	return nil
}

var hostedWriteFamilies = sync.OnceValue(func() map[string][]string {
	m := make(map[string][]string)
	for _, op := range platformapi.NamedWrites() {
		m[op.Name] = []string{"whodb_platform_" + op.Kind}
		if op.Spec.Action == "restore" {
			m[op.Name] = append(m[op.Name], "whodb_platform_restore")
		}
	}
	m["whodb_platform_delete_source_row"] = m["whodb_platform_delete_source_object"]
	return m
})
