// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
)

func TestNamedPlatformCatalog(t *testing.T) {
	client := runtimeTestClient(t, NewNamedPlatformServer("test"))
	seen := map[string]bool{}
	legacy := regexp.MustCompile(`\bwhodb_platform_(create|update|delete|action|confirm|restore|workflow_plan|workflow_apply|delete_source_object)\b`)
	credentialField := regexp.MustCompile(`(?i)"(password|api_key|apiKey|token|client_secret|privateKey)"\s*:`)
	for tool, err := range client.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if seen[tool.Name] || legacy.MatchString(tool.Name) || legacy.MatchString(tool.Description) {
			t.Errorf("duplicate or legacy tool reference: %s: %s", tool.Name, tool.Description)
		}
		seen[tool.Name] = true
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if credentialField.Match(raw) {
			t.Errorf("%s accepts a credential field: %s", tool.Name, credentialField.Find(raw))
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		if tool.Name == "whodb_platform_app_views" && (len(schema.Properties) != 3 || schema.Properties["app"] == nil || schema.Properties["env"] == nil) {
			t.Errorf("unexpected app page inputs: %s", raw)
		}
		if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || tool.Annotations.OpenWorldHint == nil {
			t.Errorf("incomplete annotations on %s", tool.Name)
		}
		if desc, ok := operationDescriptions[tool.Name]; ok && !strings.HasPrefix(tool.Description, desc) {
			t.Errorf("unexpected %s description", tool.Name)
		}
		if !tool.Annotations.ReadOnlyHint && tool.Name != "whodb_platform_pending" && tool.Name != "whodb_platform_transform_preview" && schema.Properties["confirmation_token"] == nil {
			t.Errorf("%s has no approval path", tool.Name)
		}
	}
	for name := range operationDescriptions {
		if !seen[name] {
			t.Errorf("missing %s", name)
		}
	}
	for _, write := range platformapi.NamedWrites() {
		if write.Name != "whodb_platform_delete_source_object" && !seen[write.Name] {
			t.Errorf("missing %s", write.Name)
		}
	}
	t.Logf("verified %d individual tools", len(seen))
}

func TestStandardToolMetadata(t *testing.T) {
	writes := map[string][]string{
		"whodb_platform_create_service_account_organization": {"name", "description"},
		"whodb_platform_run_edge_function":                   {"runnerId", "input"},
		"whodb_platform_stop_edge_schedule":                  nil,
		"whodb_platform_create_edge_schedule":                {"functionId", "input", "runnerId", "intervalSeconds", "offline"},
		"whodb_platform_execute_function":                    {"functionId", "input", "inputFileIds"},
		"whodb_platform_execute_behavior_ontology":           {"action", "recordKey", "values", "expectedVersion"},
	}
	standard := runtimeTestClient(t, NewNamedPlatformServer("test"))
	titles := map[string]string{}
	for tool, err := range standard.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		title, changed := operationTitles[tool.Name]
		if !changed {
			continue
		}
		if title == "" || tool.Title != title || tool.Annotations.Title != title {
			t.Errorf("%s has inconsistent display titles", tool.Name)
		}
		if other := titles[title]; other != "" {
			t.Errorf("%s and %s share title %q", other, tool.Name, title)
		}
		titles[title] = tool.Name
		fields, write := writes[tool.Name]
		if tool.Annotations.ReadOnlyHint == write {
			t.Errorf("incorrect read-only annotation for %s", tool.Name)
		}
		if !write {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Description string
				Properties  map[string]struct{ Description string }
			}
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		if idKind := map[string]string{
			"whodb_platform_run_edge_function":  "promoted function",
			"whodb_platform_stop_edge_schedule": "recurring edge schedule",
		}[tool.Name]; idKind != "" && !strings.Contains(schema.Properties["id"].Description, idKind) {
			t.Errorf("%s missing target ID description", tool.Name)
		}
		for _, field := range fields {
			if schema.Properties["payload"].Properties[field].Description == "" {
				t.Errorf("%s missing payload description for %s", tool.Name, field)
			}
		}
		if !strings.Contains(tool.Description, "confirmation_token") {
			t.Errorf("%s missing approval instructions", tool.Name)
		}
	}
	if len(titles) != len(operationTitles) {
		t.Fatal("missing standard tool titles")
	}

	full := runtimeTestClient(t, NewPlatformServer(false, "test"))
	for tool, err := range full.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if title, ok := operationTitles[tool.Name]; ok && (tool.Title == title || tool.Annotations.Title == title || strings.HasPrefix(tool.Description, operationDescriptions[tool.Name])) {
			t.Errorf("standard metadata leaked into full catalog for %s", tool.Name)
		}
	}
}

// The plugin uses the same named operations as the full server. Keep the
// deliberate route differences explicit so a consolidation cannot quietly
// replace an individual plugin tool with a generic dispatcher.
func TestStandardNamedOperationParity(t *testing.T) {
	full := runtimeTestClient(t, NewPlatformServer(false, "test"))
	standard := runtimeTestClient(t, NewNamedPlatformServer("test"))
	expected := map[string]bool{}
	for tool, err := range full.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		expected[tool.Name] = true
	}
	for _, op := range strings.Fields("confirm bundle_import clone bundle_import_plan workflow_plan workflow_apply workflow_get workflow_list workflow_recipe write_plan delete_source_object") {
		name := "whodb_platform_" + op
		if !expected[name] {
			t.Errorf("full catalogue lost %s", name)
		}
		delete(expected, name)
	}
	expected["whodb_platform_delete_source_row"] = true
	for tool, err := range standard.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if !expected[tool.Name] {
			t.Errorf("unexpected or repeated plugin tool %s", tool.Name)
		}
		delete(expected, tool.Name)
	}
	for name := range expected {
		t.Errorf("plugin lost named tool %s", name)
	}
}
