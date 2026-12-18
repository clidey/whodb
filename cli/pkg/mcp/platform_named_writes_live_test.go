//go:build e2e_platform

// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// liveNamedCall goes through the CLI MCP server's published schema and dispatcher.
// Its platform session uses the real local OAuth and GraphQL services.
func liveNamedCall(t *testing.T, ctx context.Context, name string, args any, out any) {
	t.Helper()
	result, err := livePlatformCoverage.client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s transport: %v", name, err)
	}
	if result.IsError {
		for _, part := range result.Content {
			if msg, ok := part.(*mcp.TextContent); ok {
				t.Fatalf("%s: %s", name, msg.Text)
			}
		}
		t.Fatalf("%s failed without an error message", name)
	}
	body, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(body, out); err != nil {
		t.Fatalf("%s structured output: %v", name, err)
	}
}

func liveNamedPreview(t *testing.T, ctx context.Context, name, mutation string, args any) PlatformGenericWriteOutput {
	t.Helper()
	var out PlatformGenericWriteOutput
	liveNamedCall(t, ctx, name, args, &out)
	preview := out.ConfirmationPreview
	if out.Error != "" || !out.ConfirmationRequired || out.ConfirmationToken == "" || preview == nil || preview.Operation != mutation || out.ConfirmationAction != mutation || preview.OrgID == "" || preview.ProjectID == "" {
		t.Fatalf("%s did not prepare scoped %s confirmation: %s", name, mutation, out.Error)
	}
	liveCoverTool(name)
	return out
}

// Exercise the named tools with the lifecycle's seeded targets and check their
// actual results through the existing caller assertions. Keep one execution per
// compatibility entry point in the same lifecycle.
func liveConfirmLifecycleWrite(t *testing.T, ctx context.Context, legacy, kind string, input PlatformGenericWriteInput) ConfirmOutput {
	t.Helper()
	liveCoverGenericWrite(kind, input)
	legacyName := "whodb_" + legacy
	if livePlatformCoverage != nil && livePlatformCoverage.tools[legacyName] {
		for _, w := range platformapi.NamedWrites() {
			if w.Existing || w.Kind != kind || w.Spec.Resource != input.Resource || kind == "action" && w.Spec.Action != input.Action {
				continue
			}
			payload, err := parsePlatformWritePayload(input.Payload, input.PayloadJSON)
			if err != nil {
				t.Fatal(err)
			}
			args := struct {
				namedWriteInput
				Workspace *PlatformWorkspaceTarget `json:"workspace,omitempty"`
			}{namedWriteInput: namedWriteInput{ID: input.ID, Payload: payload, IdempotencyKey: input.IdempotencyKey}}
			if request := platformRequestFromContext(ctx); request != nil {
				args.Workspace = request.Target
			}
			out := liveNamedPreview(t, ctx, w.Name, w.Spec.Mutation, args)
			finish := map[string]any{"confirmation_token": out.ConfirmationToken}
			if args.Workspace != nil {
				finish["workspace"] = args.Workspace
			}
			liveMustReadPending(t, ctx)
			var confirmed ConfirmOutput
			liveDecodeData(t, scopeCall(t, livePlatformCoverage.client, w.Name, finish), &confirmed)
			return confirmed
		}
	}
	_, out, err := handlePlatformGenericWrite(ctx, legacy, input, kind, true)
	if err != nil || out.Error != "" || !out.ConfirmationRequired || out.ConfirmationToken == "" {
		t.Fatalf("%s %s/%s preview: %v %s", legacy, input.Resource, input.Action, err, out.Error)
	}
	liveCoverTool(legacyName)
	liveMustReadPending(t, ctx)
	_, confirmed, err := HandlePlatformConfirm(ctx, nil, ConfirmInput{Token: out.ConfirmationToken})
	if err != nil {
		t.Fatalf("%s confirmation: %v", legacy, err)
	}
	liveCoverTool("whodb_platform_confirm")
	return confirmed
}

// Create one lifecycle fixture through MCP and verify the committed row after
// retrying through both the named and compatibility interfaces.
func liveCreateNamedFolder(t *testing.T, ctx context.Context, name string) string {
	t.Helper()
	const create = "whodb_platform_create_folder"
	args := map[string]any{"payload": map[string]any{"name": name}, "idempotency_key": name}
	pending := liveNamedPreview(t, ctx, create, "CreateProjectFolder", args)
	finish := map[string]any{"confirmation_token": pending.ConfirmationToken}
	denied := scopeCall(t, livePlatformCoverage.client, "whodb_platform_delete_folder", finish)
	if message, _ := denied["error"].(string); !strings.Contains(message, "another operation") {
		t.Fatal("delete_folder did not reject the create_folder token")
	}
	var confirmed ConfirmOutput
	liveNamedCall(t, ctx, create, finish, &confirmed)
	id := liveConfirmResultID(t, confirmed, "named folder")
	for _, tool := range []string{create, "whodb_platform_create"} {
		if tool == "whodb_platform_create" {
			args["resource"] = "folder"
		}
		var replay PlatformGenericWriteOutput
		liveNamedCall(t, ctx, tool, args, &replay)
		var stored struct{ ID string }
		if !replay.IdempotencyReplayed || json.Unmarshal([]byte(replay.ResultJSON), &stored) != nil || stored.ID != id {
			t.Fatalf("%s did not replay the same folder ID", tool)
		}
	}
	var root struct{ Data platformapi.FolderContents }
	liveNamedCall(t, ctx, "whodb_platform_files", map[string]any{"kind": "folder", "name": name}, &root)
	if len(root.Data.Folders) != 1 || root.Data.Folders[0].ID != id || root.Data.Folders[0].Name != name {
		t.Fatalf("expected one folder named %q with ID %s in the root", name, id)
	}
	return id
}

// The catalog includes org administration, purge and integrations that need
// external accounts. Prepare each concrete mutation through MCP and leave
// its preview unconfirmed in the isolated test session.
func liveVerifyNamedWritePreviews(t *testing.T, ctx context.Context) {
	t.Helper()
	var fixtures map[string]struct {
		Mutation string         `json:"mutation"`
		Args     map[string]any `json:"args"`
	}
	data, err := os.ReadFile("testdata/named-write-previews.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	// Exercise the same registry through the individual-operation catalog.
	// Credential setup is covered with the authenticated browser links in
	// the hosted integration suite. It never prepares an MCP write here.
	individual := runtimeTestClient(t, NewNamedPlatformServer("test"))
	for _, w := range platformapi.NamedWrites() {
		fixture, ok := fixtures[w.Name]
		if !ok {
			t.Fatalf("missing named-write fixture: %s", w.Name)
		}
		delete(fixtures, w.Name)
		liveNamedPreview(t, ctx, w.Name, fixture.Mutation, fixture.Args)
		name := w.Name
		switch name {
		case "whodb_platform_create_ai_provider", "whodb_platform_create_secret", "whodb_platform_create_service_account_key_organization":
			continue
		case "whodb_platform_delete_source_object":
			name = "whodb_platform_delete_source_row"
		}
		result := scopeCall(t, individual, name, fixture.Args)
		token, _ := result["confirmation_token"].(string)
		if result["confirmation_required"] != true || result["confirmation_action"] != fixture.Mutation || token == "" {
			t.Fatalf("%s did not prepare %s: %v", name, fixture.Mutation, result["error"])
		}
	}
	if len(fixtures) > 0 {
		for name := range fixtures {
			t.Errorf("obsolete named-write fixture: %s", name)
		}
	}
}
