// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Listing app pages needs no browser actions or script execution.
type appViewsInput struct {
	App string `json:"app" jsonschema:"App ID or exact name in the selected project"`
	Env string `json:"env,omitempty" jsonschema:"published (default) or dev"`
}

// platformCatalogDefinitions is shared by registration and recovery guidance.
// Exclude dispatchers before registration so direct calls cannot reach them.
func platformCatalogDefinitions(opts *SecurityOptions) []*mcp.Tool {
	tools := platformToolDefinitions()
	if opts == nil || !opts.namedOnly {
		return tools
	}
	result := tools[:0]
	for _, tool := range tools {
		switch tool.Name {
		case "whodb_platform_create", "whodb_platform_update", "whodb_platform_delete",
			"whodb_platform_restore", "whodb_platform_action", "whodb_platform_confirm",
			"whodb_platform_bundle_import", "whodb_platform_clone", "whodb_platform_bundle_import_plan",
			"whodb_platform_workflow_plan", "whodb_platform_workflow_apply",
			"whodb_platform_workflow_get", "whodb_platform_workflow_list", "whodb_platform_workflow_recipe",
			"whodb_platform_write_plan":
			continue
		case "whodb_platform_delete_source_object":
			tool.Name = "whodb_platform_delete_source_row"
			tool.Annotations.Title = "Delete a source row"
		case "whodb_platform_app_views":
			tool.Annotations.OpenWorldHint = new(false)
			tool.Annotations.Title = "List app pages"
		case "whodb_platform_create_secret", "whodb_platform_create_ai_provider", "whodb_platform_create_service_account_key_organization":
			tool.Annotations = platformReadOnlyAnnotations("Show WhoDB setup page")
			tool.Annotations.OpenWorldHint = new(false)
		case "whodb_platform_source_test":
			tool.Annotations = platformReadOnlyAnnotations("Test saved source connection")
		case "whodb_platform_create_lineage_provider",
			"whodb_platform_source_create", "whodb_platform_generate_test_input_function":
			tool.Annotations.DestructiveHint = new(false)
		}
		if description, ok := operationDescriptions[tool.Name]; ok {
			tool.Description = description
		}
		if strings.Contains(tool.Description, "whodb_platform_confirm") {
			// Typed tools describe the shared server's separate confirmation call.
			tool.Description, _, _ = strings.Cut(tool.Description, "\n\n")
		}
		if !tool.Annotations.ReadOnlyHint && tool.Name != "whodb_platform_pending" && tool.Name != "whodb_platform_transform_preview" && !strings.Contains(tool.Description, "confirmation_token") {
			tool.Description += " If pending, call this same tool with only confirmation_token and workspace after user approval."
		}
		result = append(result, tool)
	}
	return result
}

var operationDescriptions = map[string]string{
	"whodb_platform_app_views":                               "List page names and URLs for an accessible WhoDB app by ID or exact name in its published or development version. Reads app metadata without rendering pages or executing scripts.",
	"whodb_platform_create_edge_schedule":                    "Schedule a function to run repeatedly on its assigned edge runner with the supplied JSON input every 10 to 3600 seconds. Offline mode allows supported devices to continue for up to 24 hours while disconnected.",
	"whodb_platform_delete_source_row":                       "Delete a single row from the connected data source using the object reference and identifying column values. The table or collection remains in place.",
	"whodb_platform_create_ai_provider":                      "Start AI provider setup by returning the selected project's Providers page. The user enters the endpoint, model settings and credentials and saves the provider in WhoDB. This call makes no changes.",
	"whodb_platform_update_ai_provider":                      "Edit the name or model list of an existing AI provider by ID. Make endpoint and credential changes in WhoDB under Providers.",
	"whodb_platform_create_lineage_provider":                 "Register an OpenLineage integration without authentication in the selected project. Enabling it allows lineage events to be sent to the specified service. Configure authenticated integrations in WhoDB.",
	"whodb_platform_update_lineage_provider":                 "Change the selected project's OpenLineage integration by ID. Endpoints and enabled status determine where future events are sent. Manage credentials in WhoDB.",
	"whodb_platform_create_secret":                           "Start secret creation by returning the selected project's Secrets page. The user enters the value and saves the secret in WhoDB. This call makes no changes.",
	"whodb_platform_create_service_account_key_organization": "Return the organization's API Keys page so the user can create and retrieve a service account key in WhoDB. This call makes no changes.",
	"whodb_platform_update_secret":                           "Rename a project secret or change its description by ID. Rotate its value in WhoDB under Secrets.",
	"whodb_platform_generate_app":                            "Send the generation request and app context to the selected AI model. Replace the existing app's draft HTML with the generated HTML. This may consume AI quota. Use a configured provider.",
	"whodb_platform_generate_test_input_function":            "Send function source code and the entry point to a configured AI model to generate a sample JSON input. May consume AI quota. The function is neither run nor modified.",
	"whodb_platform_source_create":                           "Save a data source connection that requires no credentials in the selected project. For authenticated connections, use Sources in WhoDB.",
	"whodb_platform_source_update":                           "Rename a saved source by ID or name. Edit its connection settings and credentials in WhoDB under Sources.",
	"whodb_platform_source_test":                             "Contact the selected saved data source using its existing WhoDB connection settings. Return connectivity status without changing the source. Test draft settings in WhoDB.",
}

// Credential setup runs in the authenticated WhoDB UI. Only the project or
// organization URL crosses the tool boundary.
func setupPage(ctx context.Context, name string) (string, error) {
	session, err := loadPlatformWorkspace(ctx)
	if err != nil {
		return "", err
	}
	host := session.Host
	org, err := cachedOrganizationByID(ctx, session.Client, host.URL, host.AccountID, host.DefaultOrgID)
	if err != nil {
		return "", err
	}
	if org == nil || org.Slug == "" {
		return "", fmt.Errorf("selected organization is unavailable")
	}
	base := host.URL + "/" + url.PathEscape(org.Slug)
	if name == "whodb_platform_create_service_account_key_organization" {
		return base + "/platform/organization?tab=api-keys", nil
	}
	project, err := cachedProjectByID(ctx, session.Client, host.URL, host.AccountID, org.ID, host.DefaultProjectID)
	if err != nil {
		return "", err
	}
	if project == nil || project.Slug == "" {
		return "", fmt.Errorf("selected project is unavailable")
	}
	page := "secrets"
	if name == "whodb_platform_create_ai_provider" {
		page = "providers"
	}
	return base + "/" + url.PathEscape(project.Slug) + "/platform/" + page, nil
}

func registerNamedCatalogTool(server *mcp.Server, tool *mcp.Tool, opts *SecurityOptions) bool {
	switch tool.Name {
	case "whodb_platform_create_secret", "whodb_platform_create_ai_provider", "whodb_platform_create_service_account_key_organization":
		addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, input struct{}) (*mcp.CallToolResult, any, error) {
			link, err := setupPage(ctx, tool.Name)
			if err != nil {
				return nil, map[string]string{"error": err.Error()}, nil
			}
			return nil, map[string]string{"status": "user_action_required", "url": link, "message": tool.Description}, nil
		})
	case "whodb_platform_app_views":
		addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, input appViewsInput) (*mcp.CallToolResult, PlatformAppViewsOutput, error) {
			return handlePlatformAppViews(ctx, PlatformAppCaptureInput{App: input.App, Env: input.Env})
		})
	case "whodb_platform_source_test":
		type savedSource struct {
			Source string `json:"source" jsonschema:"Saved source ID or name"`
		}
		addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, input savedSource) (*mcp.CallToolResult, PlatformSourceTestOutput, error) {
			return createPlatformSourceTestHandler(true)(ctx, req, PlatformSourceTestInput{Source: input.Source})
		})
	case "whodb_platform_source_create":
		type connection struct {
			SourceType string `json:"source_type" jsonschema:"WhoDB source type ID"`
			Name       string `json:"name" jsonschema:"Source display name"`
			Hostname   string `json:"hostname,omitempty" jsonschema:"Host name without credentials"`
			Port       string `json:"port,omitempty"`
			Database   string `json:"database,omitempty"`
		}
		addPlatformOperation(server, tool, opts, func(ctx context.Context, req *mcp.CallToolRequest, in connection) (*mcp.CallToolResult, PlatformSourceWriteOutput, error) {
			return handlePlatformSourceCreate(ctx, req, PlatformSourceCreateInput{SourceType: in.SourceType, Name: in.Name, Hostname: in.Hostname, Port: in.Port, Database: in.Database}, true)
		})
	case "whodb_platform_source_update":
		type rename struct {
			Source string `json:"source" jsonschema:"Saved source ID or name"`
			Name   string `json:"name" jsonschema:"New source display name"`
		}
		addPlatformOperation(server, tool, opts, func(ctx context.Context, req *mcp.CallToolRequest, in rename) (*mcp.CallToolResult, PlatformSourceWriteOutput, error) {
			return handlePlatformSourceUpdate(ctx, req, PlatformSourceUpdateInput{Source: in.Source, Name: in.Name}, true)
		})
	default:
		return false
	}
	return true
}

// The SDK validates the narrowed schema before decoding or staging a write.
func restrictNamedPayload(name string, schema *jsonschema.Schema) {
	payload := schema.Properties["payload"]
	if payload == nil {
		return
	}
	fields := payload.Properties
	switch name {
	case "whodb_platform_update_secret":
		delete(fields, "value")
	case "whodb_platform_update_ai_provider":
		delete(fields, "apiKey")
		delete(fields, "endpoint")
	case "whodb_platform_create_lineage_provider", "whodb_platform_update_lineage_provider":
		delete(fields, "apiKey")
		if name == "whodb_platform_create_lineage_provider" {
			fields["authType"].Enum = []any{"none"}
		}
	case "whodb_platform_generate_app", "whodb_platform_generate_test_input_function":
		delete(fields, "token")
		delete(fields, "Token")
	}
}
