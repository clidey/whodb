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

package mcp

import (
	"context"
	"testing"

	coreanalytics "github.com/clidey/whodb/core/src/analytics"
)

func TestAnalyticsOptOutPrecedesInitialization(t *testing.T) {
	t.Setenv("WHODB_MCP_ANALYTICS_ENABLED", "true")
	for _, test := range []struct {
		disabled string
		cfg      *AnalyticsConfig
	}{
		{"true", &AnalyticsConfig{Enabled: true}},
		{"", &AnalyticsConfig{Enabled: false}},
		{"", nil},
	} {
		t.Setenv("WHODB_MCP_ANALYTICS_DISABLED", test.disabled)
		if err := InitializeAnalytics(test.cfg); err != nil || coreanalytics.Configured() {
			t.Fatal("MCP must not initialize an analytics client after a refusal")
		}
	}
}

func TestTrackToolCall_DoesNotPanicWhenDisabled(t *testing.T) {
	// This should not panic even when analytics is not initialized
	ctx := context.Background()
	TrackToolCall(ctx, "test_tool", "test-123", true, 100, map[string]any{"key": "value"})
}

func TestTrackServerStart_DoesNotPanicWhenDisabled(t *testing.T) {
	ctx := context.Background()
	TrackServerStart(ctx, "stdio", "confirm-writes", map[string]any{"key": "value"})
}

func TestTrackError_DoesNotPanicWhenDisabled(t *testing.T) {
	ctx := context.Background()
	TrackError(ctx, "test_tool", "test-123", "test_operation", "test error message")
}

func TestMcpError_Error(t *testing.T) {
	err := &mcpError{msg: "test error"}
	if err.Error() != "test error" {
		t.Errorf("Expected 'test error', got '%s'", err.Error())
	}
}
