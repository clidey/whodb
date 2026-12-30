// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHostedWriteCatalogCoversRegistry(t *testing.T) {
	counts := map[string]int{}
	for _, tool := range platformToolDefinitions() {
		counts[tool.Name]++
	}
	covered := map[string]bool{}
	for _, w := range platformapi.NamedWrites() {
		if counts[w.Name] != 1 || !PlatformToolRequiresWrite(w.Name) || len(w.Name) > 64 {
			t.Errorf("invalid registration for %s: %s", w.Key, w.Name)
		}
		covered[w.Key] = true
	}
	for key, spec := range platformapi.GenericWriteSpecs {
		remote := spec.Mode != platformapi.GenericWriteModeFileUpload && spec.Mutation != "CreateOAuthSecret"
		if covered[key] != remote {
			t.Errorf("coverage for %s = %v; want %v", key, covered[key], remote)
		}
	}
}

func TestNamedWriteInputRejectsRedirectedAndMixedCalls(t *testing.T) {
	w := namedWriteByName()["whodb_platform_create_folder"]
	for _, tc := range []struct {
		args  map[string]any
		valid bool
	}{
		{map[string]any{"payload": map[string]any{"name": "Review Draft", "parentId": nil}}, true},
		{map[string]any{"confirmation_token": "prepared"}, true},
		{map[string]any{"payload": map[string]any{}}, false},
		{map[string]any{"payload": map[string]any{"name": 123}}, false},
		{map[string]any{"confirmation_token": "prepared", "payload": map[string]any{"name": "replacement"}}, false},
		{map[string]any{"resource": "secret", "payload": map[string]any{"name": "Review Draft"}}, false},
		{map[string]any{"payload": map[string]any{"projectId": "other", "name": "Review Draft"}}, false},
	} {
		schema, err := namedWriteSchema(w, true).Resolve(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = schema.Validate(tc.args); (err == nil) != tc.valid {
			t.Errorf("validate %#v: %v", tc.args, err)
		}
	}
	sec := &SecurityOptions{ToolEnablement: &ToolEnablement{DisabledTools: []string{"whodb_platform_create"}}}
	if platformDefinitionEnabled(namedWriteDefinition(w), sec) {
		t.Fatal("disabled write family was advertised by alias")
	}
}

func TestNamedWriteIdempotencyIsClientBound(t *testing.T) {
	state := NewPlatformState()
	ctxFor := func(client string) context.Context {
		return WithPlatformRuntime(t.Context(), &PlatformRuntime{State: state, UserID: "user", ClientID: client})
	}
	action := func() *PendingPlatformAction {
		return &PendingPlatformAction{AccountID: "user", Mutation: "CreateProjectFolder", Resource: "folder", Action: "create", IdempotencyKey: "fixture"}
	}
	owner, other := ctxFor("owner"), ctxFor("other")
	pending := action()
	if _, err := reservePlatformIdempotency(owner, pending, true, "request"); err != nil {
		t.Fatal(err)
	}
	if pending.ClientID != "owner" || pending.ApprovalMode != PlatformApprovalBrowser {
		t.Fatal("reservation lost its approval owner or mode")
	}
	if _, err := reservePlatformIdempotency(other, action(), true, "request"); err == nil {
		t.Fatal("other client accessed pending replay")
	}
	if _, err := claimPendingPlatformAction("whodb_platform_delete_folder", pending.Token, owner); err == nil || pending.InFlight {
		t.Fatal("wrong tool claimed folder creation")
	}
	if _, err := claimPendingPlatformAction("whodb_platform_create_folder", pending.Token, other); err == nil {
		t.Fatal("other client claimed folder creation")
	}
	if _, err := claimPendingPlatformAction("whodb_platform_create_folder", pending.Token, owner); err != nil {
		t.Fatal(err)
	}
	consumePendingPlatformActionResult(pending.Token, `{"id":"folder"}`, owner)
	if _, err := reservePlatformIdempotency(other, action(), true, "request"); err == nil {
		t.Fatal("other client accessed completed replay")
	}
	out, err := reservePlatformIdempotency(owner, action(), true, "request")
	if err != nil || out == nil || !out.IdempotencyReplayed {
		t.Fatalf("owner replay failed: %v", err)
	}
}

func TestNamedWriteRejectsRoutingArgumentsOverMCP(t *testing.T) {
	session := runtimeTestClient(t, NewPlatformServer(false, "test"))
	for _, name := range []string{"whodb_platform_create_folder", "whodb_platform_delete_folder"} {
		args := map[string]any{"action": "override"}
		if name == "whodb_platform_create_folder" {
			args["payload"] = map[string]any{"name": "Test"}
		} else {
			args["id"] = "fixture"
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError || len(result.Content) == 0 {
			t.Fatalf("%s accepted an operation selector", name)
		}
		message, ok := result.Content[0].(*mcp.TextContent)
		if !ok || !strings.Contains(message.Text, "action") {
			t.Fatalf("%s returned %v", name, message)
		}
	}
}

func TestSourceProbeWriteScope(t *testing.T) {
	for _, tc := range []struct {
		args, state string
		want        bool
	}{
		{`{"source":"saved"}`, "", false},
		{`{"source_type":"Postgres"}`, "", true},
		{`{"source":"  "}`, "", true},
		{`{}`, "", true},
		{`{"source":"saved"}`, "pending", true},
	} {
		if got := PlatformToolCallRequiresWrite("whodb_platform_source_test", []byte(tc.args), tc.state); got != tc.want {
			t.Errorf("source probe %s, state %q: write=%t", tc.args, tc.state, got)
		}
	}
}

func TestPackageAccessIsExcludedFromMCP(t *testing.T) {
	for _, server := range []*mcp.Server{
		NewServer(&ServerOptions{PlatformEnabled: true, ConfirmWrites: true}),
		NewNamedPlatformServer("test"),
	} {
		session := runtimeTestClient(t, server)
		for tool, err := range session.Tools(t.Context(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			switch tool.Name {
			case "whodb_platform_package_access", "whodb_platform_set_access_package":
				t.Errorf("organization-wide package access tool is exposed: %s", tool.Name)
			}
		}
	}
	for key, spec := range platformapi.GenericWriteSpecs {
		if spec.Mutation == "SetPackageAccess" {
			t.Errorf("organization-wide package access is registered as generic write %s", key)
		}
	}
}
