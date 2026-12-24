// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHostedSelectors(t *testing.T) {
	for mode, server := range map[string]*mcp.Server{"full": NewPlatformServer(false, "test"), "standard": NewNamedPlatformServer("test"), "read": NewPlatformServer(true, "test"), "standard-read": NewReadOnlyNamedPlatformServer("test")} {
		t.Run(mode, func(t *testing.T) {
			client := runtimeTestClient(t, server)
			tools := map[string]*mcp.Tool{}
			for tool, err := range client.Tools(t.Context(), nil) {
				if err != nil {
					t.Fatal(err)
				}
				tools[tool.Name] = tool
			}
			for suffix, want := range map[string]string{
				"workspace_summary": "fields goal omit_files omit_lineage view workspace",
				"app_views":         "app env workspace", "app_files": "env fields id page workspace", "app_view": "env fields id page version workspace",
				"app_components": "name workspace", "app_sdks": "name workspace",
				"transform_runs": "fields limit run_id transform_id workspace", "edge_runs": "fields function_id limit run_id workspace",
				"object_versions": "active_only fields id object_type workspace", "ontology_fast_lookups": "fields id suggestions workspace",
				"resource_shares": "direction fields workspace", "org_backup_status": "org workspace", "project_active_versions": "fields workspace", "org_members": "fields workspace",
			} {
				tool := tools["whodb_platform_"+suffix]
				if tool == nil {
					t.Errorf("missing %s", suffix)
					continue
				}
				data, err := json.Marshal(tool.InputSchema)
				if err != nil {
					t.Fatal(err)
				}
				var s struct {
					Properties map[string]json.RawMessage
					Required   []string
				}
				if err := json.Unmarshal(data, &s); err != nil {
					t.Fatal(err)
				}
				if got := strings.Join(slices.Sorted(maps.Keys(s.Properties)), " "); got != want {
					t.Errorf("%s fields = %s, want %s", suffix, got, want)
				}
				for _, k := range s.Required {
					if s.Properties[k] == nil {
						t.Errorf("%s requires missing %s", suffix, k)
					}
				}
			}
			for name, tool := range tools {
				for _, ref := range platformToolMention.FindAllString(tool.Description, -1) {
					if tools[ref] == nil {
						t.Errorf("%s suggests unavailable %s", name, ref)
					}
				}
			}
			for _, suffix := range strings.Fields("create update delete restore action hosts workspace_resolve gap_analysis next_actions app_component app_sdk app_page_files app_version_view transform_run edge_run active_version ontology_fast_lookup_suggestions shared_by_me shared_with_me") {
				if tools["whodb_platform_"+suffix] != nil {
					t.Errorf("retired %s is still advertised", suffix)
				}
			}
		})
	}
}

func TestHostedSelectorDispatch(t *testing.T) {
	fake := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) { return testPlatformSession(fake), nil })
	for mode, server := range map[string]*mcp.Server{"full": NewPlatformServer(false, "test"), "standard": NewReadOnlyNamedPlatformServer("test")} {
		t.Run(mode, func(t *testing.T) {
			client := runtimeTestClient(t, server)
			for _, tc := range []struct {
				name  string
				input map[string]any
				op    string
				key   string
				value any
			}{
				{"app_components", map[string]any{"name": "charts"}, "AppBuilderReference", "kind", "lookup_component"},
				{"app_sdks", map[string]any{}, "AppBuilderReference", "kind", "list_sdk"},
				{"app_files", map[string]any{"id": "app", "page": "home"}, "AppPageFiles", "page", "home"},
				{"app_view", map[string]any{"id": "app", "version": 3}, "AppVersionView", "version", 3},
				{"app_view", map[string]any{"id": "app", "page": "home"}, "AppView", "id", "app"},
				{"object_versions", map[string]any{"id": "obj", "object_type": "app", "active_only": true}, "ActiveProdVersion", "objectId", "obj"},
				{"resource_shares", map[string]any{"direction": "sent"}, "SharedByMe", "", nil},
				{"resource_shares", map[string]any{"direction": "received"}, "SharedWithMe", "", nil},
				{"edge_runs", map[string]any{"run_id": "run"}, "EdgeFunctionRun", "id", "run"},
				{"transform_runs", map[string]any{"transform_id": "t", "run_id": "run"}, "TransformRun", "id", "run"},
				{"app_view", map[string]any{"id": "app", "version": 0}, "", "", nil},
				{"app_view", map[string]any{"id": "app", "version": 3, "page": "home"}, "", "", nil},
				{"app_files", map[string]any{"id": "app", "env": "dev"}, "", "", nil},
				{"edge_runs", map[string]any{"function_id": "f", "run_id": "run"}, "", "", nil},
				{"transform_runs", map[string]any{"transform_id": "t", "run_id": "run", "limit": 2}, "", "", nil},
				{"resource_shares", map[string]any{"direction": "both"}, "", "", nil},
				{"workspace_summary", map[string]any{"view": "other"}, "", "", nil},
			} {
				fake.platformQueryCalls = nil
				out, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "whodb_platform_" + tc.name, Arguments: tc.input})
				if tc.op == "" {
					if len(fake.platformQueryCalls) > 0 || (err == nil && !out.IsError) {
						t.Errorf("%s accepted invalid selector %v", tc.name, tc.input)
					}
					continue
				}
				if err != nil || out.IsError || len(fake.platformQueryCalls) != 1 || fake.platformQueryOperation != tc.op || fake.platformQueryVariables[tc.key] != tc.value {
					t.Errorf("%s %v: queries=%v result=%+v err=%v", tc.name, tc.input, fake.platformQueryCalls, out, err)
				}
			}
		})
	}
}

func TestHostedSchemaMatchesDiscovery(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		server := NewPlatformServer(readOnly, "test")
		raw := resourceText(t, readServerResource(t, server, "whodb://platform/schema"))
		var schema platformSchemaResource
		if err := json.Unmarshal([]byte(raw), &schema); err != nil {
			t.Fatal(err)
		}
		tools := map[string]bool{}
		for tool, err := range runtimeTestClient(t, server).Tools(t.Context(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			tools[tool.Name] = tool.Annotations.ReadOnlyHint
		}
		for _, w := range schema.WriteSpecs {
			if ro, ok := tools[w.Tool]; !ok || ro {
				t.Errorf("unavailable write %q (%s)", w.Tool, w.Key)
			}
		}
		if readOnly && (len(schema.PayloadShapes) > 0 || len(schema.WriteSpecs) > 0) {
			t.Error("read token received write schemas")
		}
		for _, tool := range schema.Tools {
			if ro, ok := tools[tool.Name]; !ok || ro != tool.ReadOnly {
				t.Errorf("schema disagrees about %s", tool.Name)
			}
			delete(tools, tool.Name)
		}
		if len(tools) != 0 {
			t.Errorf("missing in schema: %v", tools)
		}
	}
}

func TestHostedPolicyAliases(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"edge_runs", `{"run_id":"r"}`, "edge_run"},
		{"edge_runs", `{"function_id":"f"}`, ""},
		{"object_versions", `{"active_only":true}`, "active_version"},
		{"app_sdks", `{"name":"sdk"}`, "app_sdk"},
		{"app_components", `{"name":"component"}`, "app_component"},
		{"app_files", `{"page":"home"}`, "app_page_files"},
		{"app_view", `{"version":1}`, "app_version_view"},
		{"workspace_summary", `{"view":"gaps"}`, "gap_analysis"},
		{"workspace_summary", `{"view":"actions"}`, "next_actions"},
		{"ontology_fast_lookups", `{"suggestions":true}`, "ontology_fast_lookup_suggestions"},
		{"resource_shares", `{"direction":"sent"}`, "shared_by_me"},
		{"resource_shares", `{"direction":"received"}`, "shared_with_me"},
		{"create_folder", "{}", "create"},
		{"restore_app", "{}", "restore"},
		{"delete_source_row", "{}", "delete"},
	} {
		got := HostedPolicyAliases("whodb_platform_"+tc.name, json.RawMessage(tc.input))
		if (tc.want == "" && len(got) > 0) || (tc.want != "" && !slices.Contains(got, "whodb_platform_"+tc.want)) {
			t.Errorf("%s %s aliases %v", tc.name, tc.input, got)
		}
	}
}
