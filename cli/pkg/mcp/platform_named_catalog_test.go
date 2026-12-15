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
