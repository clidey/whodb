// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"regexp"
	"strings"
	"testing"
)

func TestDataProfileDatasetJourney(t *testing.T) {
	fixture := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) { return testPlatformSession(fixture), nil })
	client := scopeTestClient(t, &ServerOptions{PlatformEnabled: true, ToolProfile: "data", ReadOnly: true, MaxRows: 1})
	datasets := scopeCall(t, client, "whodb_platform_datasets", map[string]any{})
	if datasets["count"] != float64(1) {
		t.Fatal(datasets)
	}
	id := datasets["items"].([]any)[0].(map[string]any)["id"]
	details := scopeCall(t, client, "whodb_platform_dataset", map[string]any{"id": id})
	if details["count"] != float64(1) {
		t.Fatal(details)
	}
	rows := scopeCall(t, client, "whodb_platform_dataset_rows", map[string]any{"id": id, "limit": 10, "offset": 1})
	if rows["truncated"] != true || rows["count"] != float64(1) || fixture.rowsLimit != 1 || fixture.rowsOffset != 1 {
		t.Fatal(rows)
	}
}

func TestFunctionsProfileRunJourney(t *testing.T) {
	clearPendingPlatformActions(t)
	fixture := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) { return testPlatformSession(fixture), nil })
	client := scopeTestClient(t, &ServerOptions{PlatformEnabled: true, ToolProfile: "functions", ConfirmWrites: true})
	preview := scopeCall(t, client, "whodb_platform_action", map[string]any{"action": "start_run", "resource": "function", "payload": map[string]any{"functionId": "fn-1", "input": "{}"}})
	token, ok := preview["confirmation_token"].(string)
	if !ok || token == "" || fixture.mutationName != "" {
		t.Fatal(preview)
	}
	pending := scopeCall(t, client, "whodb_platform_pending", map[string]any{})
	encoded, _ := json.Marshal(pending["pending"])
	if !strings.Contains(string(encoded), token) {
		t.Fatal(pending)
	}
	applied := scopeCall(t, client, "whodb_platform_confirm", map[string]any{"token": token})
	encoded, _ = json.Marshal(applied["rows"])
	if fixture.mutationName != "StartFunctionRun" || !strings.Contains(string(encoded), "result-1") {
		t.Fatal(applied)
	}
	run := scopeCall(t, client, "whodb_platform_function_runs", map[string]any{"run_id": "result-1"})
	encoded, _ = json.Marshal(run["data"])
	if !strings.Contains(string(encoded), "completed") || !strings.Contains(string(encoded), "result-1") {
		t.Fatal(run)
	}
}

func TestScopedDiscoveryGuidance(t *testing.T) {
	setupTestEnv(t)
	for _, tc := range []struct {
		name    string
		options *ServerOptions
	}{
		{"database", &ServerOptions{DatabaseEnabled: true, EnabledTools: []string{"query"}}},
		{"data", &ServerOptions{PlatformEnabled: true, ReadOnly: true, ToolProfile: "data"}},
		{"mixed", &ServerOptions{PlatformEnabled: true, DatabaseEnabled: true, ToolProfile: "functions"}},
		{"filtered", &ServerOptions{PlatformEnabled: true, EnabledTools: []string{"whodb_platform_workflow_recipe", "whodb_platform_sources"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := scopeTestClient(t, tc.options)
			names := map[string]bool{}
			for tool, err := range cs.Tools(t.Context(), nil) {
				if err != nil {
					t.Fatal(err)
				}
				names[tool.Name] = true
			}
			check := func(text string) {
				t.Helper()
				for _, name := range regexp.MustCompile(`\bwhodb_[a-z0-9_]+`).FindAllString(text, -1) {
					if !names[name] {
						t.Errorf("unavailable %s in %s", name, text)
					}
				}
			}
			check(cs.InitializeResult().Instructions)
			res, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "whodb://mcp/configuration"})
			if err != nil {
				t.Fatal(err)
			}
			var cfg map[string]any
			if err := json.Unmarshal([]byte(res.Contents[0].Text), &cfg); err != nil {
				t.Fatal(err)
			}
			if _, ok := cfg["setup_tool"]; ok != names["whodb_mcp_setup"] {
				t.Fatal("setup tool availability mismatch")
			}
			check(cfg["guidance"].(string))
			if names["whodb_platform_workflow_recipe"] {
				result := scopeCall(t, cs, "whodb_platform_workflow_recipe", map[string]any{"goal": "bulk import"})
				raw, _ := json.Marshal(result)
				check(string(raw))
				if tc.options.ReadOnly && !strings.Contains(string(raw), "cannot perform the insert step") {
					t.Fatalf("no read-only recovery: %s", raw)
				}
			}
			if tc.name == "filtered" {
				result := scopeCall(t, cs, "whodb_platform_sources", map[string]any{})
				if result["error_code"] == nil || result["recovery"] == nil {
					t.Fatalf("missing error details: %v", result)
				}
				raw, _ := json.Marshal(result["recovery"])
				check(string(raw))
				raw, _ = json.Marshal(result["suggested_tools"])
				check(string(raw))
			}
		})
	}
}
