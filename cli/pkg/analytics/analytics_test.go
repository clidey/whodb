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

package analytics

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestNoPermissionSkipsClientAndInstallationID(t *testing.T) {
	t.Setenv("WHODB_CLI_ANALYTICS_ENABLED", "")
	t.Setenv("WHODB_MCP_ANALYTICS_ENABLED", "")
	t.Setenv("WHODB_CLI_ANALYTICS_DISABLED", "")
	t.Cleanup(Shutdown)
	for _, start := range []func(string) error{Initialize, InitializeMCP} {
		if err := start("test"); err != nil || initialized || IsEnabled() {
			t.Fatal("unexpected analytics startup without explicit permission")
		}
	}
	t.Setenv("WHODB_CLI_ANALYTICS_ENABLED", "true")
	if err := InitializeMCP("test"); err != nil || initialized {
		t.Fatal("CLI consent must not enable MCP")
	}
}

func TestInitialize_DisabledByEnv(t *testing.T) {
	t.Setenv("WHODB_CLI_ANALYTICS_ENABLED", "true")
	os.Setenv("WHODB_CLI_ANALYTICS_DISABLED", "true")
	defer os.Unsetenv("WHODB_CLI_ANALYTICS_DISABLED")

	err := Initialize("test-version")
	if err != nil {
		t.Errorf("Initialize should not error when disabled: %v", err)
	}

	// Should not be enabled when disabled via env
	if IsEnabled() {
		t.Error("Analytics should be disabled when WHODB_CLI_ANALYTICS_DISABLED=true")
	}

	Shutdown()
}

func TestInitialize_MultipleCallsSafe(t *testing.T) {
	// Reset state
	initMu.Lock()
	initialized = false
	initMu.Unlock()

	// Multiple calls should not error
	err1 := Initialize("v1")
	err2 := Initialize("v2")

	if err1 != nil {
		t.Errorf("First Initialize should not error: %v", err1)
	}
	if err2 != nil {
		t.Errorf("Second Initialize should not error: %v", err2)
	}

	Shutdown()
}

func TestAnalyticsStripsRequestIdentifiers(t *testing.T) {
	props := mcpToolCallProperties("query", "request-1", true, 15, map[string]any{
		"request_id": "override", "timestamp": "precise",
	})
	if props["request_id"] != nil || props["timestamp"] != nil ||
		props["$geoip_disable"] != true || props["$process_person_profile"] != false {
		t.Fatal("unexpected request identifier or enrichment")
	}
}

func TestBaseProps(t *testing.T) {
	cliVersion = "test-1.0.0"
	props := baseProps()

	if props["cli_version"] != "test-1.0.0" {
		t.Errorf("Expected cli_version='test-1.0.0', got %v", props["cli_version"])
	}
}

func TestMergeProps(t *testing.T) {
	cliVersion = "test-1.0.0"
	additional := map[string]any{
		"custom_key": "custom_value",
		"number":     42,
	}

	merged := mergeProps(additional)

	// Should have base props
	if merged["cli_version"] != "test-1.0.0" {
		t.Errorf("Expected cli_version='test-1.0.0', got %v", merged["cli_version"])
	}

	// Should have additional props
	if merged["custom_key"] != "custom_value" {
		t.Errorf("Expected custom_key='custom_value', got %v", merged["custom_key"])
	}
	if merged["number"] != 42 {
		t.Errorf("Expected number=42, got %v", merged["number"])
	}
}

func TestMergeProps_NilInput(t *testing.T) {
	cliVersion = "test-1.0.0"
	merged := mergeProps(nil)

	// Should still have base props
	if merged["cli_version"] != "test-1.0.0" {
		t.Errorf("Expected cli_version='test-1.0.0', got %v", merged["cli_version"])
	}
}

func TestOperationPropertiesDistinguishFailureConfirmationAndUnknownSizes(t *testing.T) {
	t.Run("query failure", func(t *testing.T) {
		props := mergeProps(map[string]any{
			"success": false, "duration_ms": int64(3500), "execution_mode": "tui",
			"row_count": 0, "error_code": "timeout",
		})
		if props["outcome"] != "failure" || props["client_type"] != "cli" || props["execution_mode"] != "tui" {
			t.Fatalf("incorrect failure attribution: %#v", props)
		}
		if props["duration_bucket"] != "3s_10s" || props["slow"] != true || props["row_count_bucket"] != "zero" {
			t.Fatalf("incorrect workload buckets: %#v", props)
		}
	})
	t.Run("write awaiting confirmation", func(t *testing.T) {
		props := mergeProps(map[string]any{
			"client_type": "mcp", "execution_mode": "mcp", "success": true,
			"confirmation_required": true, "duration_ms": int64(0),
		})
		if props["outcome"] != "confirmation_required" || props["client_type"] != "mcp" || props["slow"] != false {
			t.Fatalf("confirmation was classified as an executed operation: %#v", props)
		}
	})
	t.Run("unknown export size", func(t *testing.T) {
		props := mergeProps(map[string]any{"row_count": -1})
		if _, exists := props["row_count_bucket"]; exists {
			t.Fatal("unknown result size must not become a zero-row result")
		}
		if _, exists := props["outcome"]; exists {
			t.Fatal("an event without an outcome must remain unclassified")
		}
	})
}

func TestMCPToolCallPropertiesClassifyFailuresWithoutRawErrors(t *testing.T) {
	tests := []struct {
		name    string
		success bool
		props   map[string]any
		code    string
		denied  bool
	}{
		{name: "query execution failure", props: map[string]any{"error_type": "execution"}, code: "execution"},
		{name: "platform session failure", props: map[string]any{"error_type": "platform_session"}, code: "platform_session"},
		{name: "blocked SQL", props: map[string]any{"error_type": "security"}, code: "security", denied: true},
		{name: "disallowed connection", props: map[string]any{"error_type": "connection_not_allowed"}, code: "connection_not_allowed", denied: true},
		{name: "unrecognized failure", props: map[string]any{"error_type": "connection string with secrets"}, code: "internal_error"},
		{name: "failure without type", code: "internal_error"},
		{name: "successful tool response", success: true, props: map[string]any{"confirmation_required": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			props := mcpToolCallProperties("query", "request-1", tt.success, 42, tt.props)
			if props["client_type"] != "mcp" || props["execution_mode"] != "mcp" {
				t.Fatalf("missing MCP attribution: %#v", props)
			}
			if tt.success {
				if _, exists := props["error_code"]; exists {
					t.Fatalf("successful tool call must not have an error code: %#v", props)
				}
				if props["outcome"] != "confirmation_required" {
					t.Fatalf("confirmation preview was misclassified: %#v", props)
				}
				return
			}
			outcome := "failure"
			if tt.denied {
				outcome = "denied"
			}
			if props["error_code"] != tt.code || props["error_type"] != tt.code || props["outcome"] != outcome {
				t.Fatalf("failure classification = %#v, want code %q", props, tt.code)
			}
			if got := props["denied"] == true; got != tt.denied {
				t.Fatalf("denied = %t, want %t: %#v", got, tt.denied, props)
			}
		})
	}
}

// Test that tracking functions don't panic when analytics is not initialized
func TestTrackFunctions_NoPanicWhenUninitialized(t *testing.T) {
	ctx := context.Background()

	// These should not panic even when analytics is not initialized
	TrackCLIStartup(ctx, "test")
	TrackSessionStart(ctx, "postgres")
	TrackSessionEnd(ctx, "postgres", 100, 5)
	TrackConnectAttempt(ctx, "postgres")
	TrackConnectSuccess(ctx, "postgres", 100)
	TrackConnectError(ctx, "postgres", "timeout", 100)
	TrackConnectionAdd(ctx, "postgres")
	TrackConnectionRemove(ctx)
	TrackConnectionTest(ctx, "postgres", true, 100)
	TrackQueryExecute(ctx, "postgres", "SELECT", true, 100, 10, nil)
	TrackQueryError(ctx, "postgres", "syntax_error", 100)
	TrackSchemasListed(ctx, "postgres", 5, 100)
	TrackTablesListed(ctx, "postgres", 10, 100)
	TrackColumnsListed(ctx, "postgres", 8, 100)
	TrackExport(ctx, "postgres", "csv", 100, 500)
	TrackMCPServerStart(ctx, "stdio", "safe", nil)
	TrackMCPToolCall(ctx, "query", "req-123", true, 100, nil)
	TrackError(ctx, "test_op", errors.New("test error"), nil)
}

func TestSetEnabled(t *testing.T) {
	// This tests the SetEnabled function wrapper
	SetEnabled(false)
	if IsEnabled() {
		t.Error("Analytics should be disabled after SetEnabled(false)")
	}

	SetEnabled(true)
	// Note: IsEnabled might still return false if core analytics isn't initialized
	// This is expected behavior - we're just testing the wrapper doesn't panic
}
