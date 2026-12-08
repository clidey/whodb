// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"encoding/json"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clidey/whodb/cli/internal/config"
)

func TestWizardPreviewsEffectiveTargets(t *testing.T) {
	defer setupTestEnv(t)()
	settings := config.MCPSettings{Modules: []string{"platform", "database"}, WriteMode: "confirm", AllowedConnections: []string{"reporting", "warehouse"}, DefaultWorkspace: &config.MCPWorkspace{Host: "https://example.test", Org: "org-1", Project: "p-1"}}
	if err := config.SaveMCPSettings(settings); err != nil {
		t.Fatal(err)
	}
	c := newSetupCommand()
	c.SetContext(t.Context())
	c.SetIn(strings.NewReader("existing\n\n\n\nno\n-\nno\nno\n"))
	var out bytes.Buffer
	c.SetErr(&out)
	if err := runClientSetupWizard(c); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"reporting (first allowed connection)", "host https://example.test, org org-1, project p-1", "Allowed database connections: reporting,warehouse"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %s: %s", want, out.String())
		}
	}
}

func TestClientSetupRegistration(t *testing.T) {
	for _, tc := range []struct {
		client, transport, answers, wantArgs string
		declined                             bool
	}{
		{"codex", "local", "database\nread-only\ndata\nno\nno\nyes\nno\n", "mcp add whodb -- whodb mcp serve", false},
		{"claude", "hosted", "https://workspace.example.test/mcp\nyes\n", "mcp add --scope user --transport http whodb https://workspace.example.test/mcp", false},
		{"codex", "hosted", "https://workspace.example.test/mcp\nno\n", "", true},
	} {
		t.Run(tc.client+"-"+tc.transport, func(t *testing.T) {
			defer setupTestEnv(t)()
			tmp := t.TempDir()
			t.Setenv("PATH", tmp)
			log := filepath.Join(tmp, "argv")
			t.Setenv("TEST_ARGV_FILE", log)
			if err := os.WriteFile(filepath.Join(tmp, tc.client), []byte("#!/bin/sh\nif [ \"$2\" = list ]; then echo '[]'; exit 0; fi\nprintf '%s\\n' \"$@\" > \"$TEST_ARGV_FILE\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			c := newSetupCommand()
			c.SetContext(t.Context())
			c.SetIn(strings.NewReader(tc.client + "\n" + tc.transport + "\n" + tc.answers))
			var out bytes.Buffer
			c.SetErr(&out)
			if err := runClientSetupWizard(c); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(log)
			if tc.declined {
				if !os.IsNotExist(err) {
					t.Fatal("registration ran after decline")
				}
				return
			}
			if err != nil || strings.Join(strings.Fields(string(data)), " ") != tc.wantArgs || !strings.Contains(out.String(), tc.wantArgs) {
				t.Fatalf("preview or command mismatch: %s; %s; %v", data, out.String(), err)
			}
			s, err := config.LoadMCPSettings()
			if err != nil {
				t.Fatal(err)
			}
			if tc.transport == "local" && (!s.HasModule("database") || s.WriteMode != "read-only" || s.ToolProfile != "data") {
				t.Fatal(s)
			}
			if tc.transport == "hosted" && (s.WriteMode != "confirm" || s.ToolProfile != "") {
				t.Fatalf("hosted setup changed local settings: %+v", s)
			}
		})
	}
}

// Run against installed clients using the same temporary home as the CLI test suite.
func TestInstalledAssistantRegistration(t *testing.T) {
	if os.Getenv("WHODB_TEST_MCP_CLIENTS") != "1" {
		t.Skip("set WHODB_TEST_MCP_CLIENTS=1 to exercise installed clients")
	}
	binary := os.Getenv("WHODB_TEST_CLI_BINARY")
	if binary == "" {
		t.Fatal("set WHODB_TEST_CLI_BINARY to the freshly built whodb executable")
	}
	defer setupTestEnv(t)()
	t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("WHODB_MCP_ANALYTICS_DISABLED", "true")
	db := createSQLiteTestDatabase(t, "setup-journey.db", "CREATE TABLE inventory (sku TEXT)", "INSERT INTO inventory VALUES ('fixture-sku')")
	saveTestConnection(t, config.Connection{Name: "inventory", Type: "Sqlite3", Host: db, Database: db})
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "1")
	t.Setenv("CODEX_HOME", t.TempDir())
	for _, client := range []string{"claude", "codex"} {
		t.Run(client, func(t *testing.T) {
			if _, err := exec.LookPath(client); err != nil {
				t.Skipf("%s unavailable", client)
			}
			c := newSetupCommand()
			c.SetContext(t.Context())
			c.SetIn(strings.NewReader(client + "\nlocal\ndatabase\nread-only\ndata\nno\nno\nyes\nno\n"))
			var out bytes.Buffer
			c.SetErr(&out)
			if err := runClientSetupWizard(c); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			get := exec.CommandContext(t.Context(), client, "mcp", "get", "whodb")
			data, err := get.CombinedOutput()
			if err != nil || !strings.Contains(string(data), "whodb") || !strings.Contains(string(data), "mcp serve") {
				t.Fatalf("registration readback: %v, %s", err, data)
			}
			// Codex's native add silently replaces a same-name registration; preserve custom entries in the wizard.
			if client == "codex" {
				if err := exec.CommandContext(t.Context(), client, "mcp", "add", "whodb", "--", "custom-fixture-launcher").Run(); err != nil {
					t.Fatal(err)
				}
			}
			duplicate := clientRegistration{client: client, args: []string{"mcp", "add", "whodb", "--", "unwanted-replacement"}}
			if client == "claude" {
				duplicate.args = []string{"mcp", "add", "--scope", "user", "whodb", "--", "unwanted-replacement"}
			}
			if err := duplicate.apply(c); err == nil {
				t.Fatal("replaced existing client registration")
			}
			after, err := exec.CommandContext(t.Context(), client, "mcp", "get", "whodb").CombinedOutput()
			want := "mcp serve"
			if client == "codex" {
				want = "custom-fixture-launcher"
			}
			if err != nil || strings.Contains(string(after), "unwanted-replacement") || !strings.Contains(string(after), want) {
				t.Fatalf("existing registration changed: %s", after)
			}
			ctx := t.Context()
			session, err := sdk.NewClient(&sdk.Implementation{Name: "setup-journey", Version: "test"}, nil).Connect(ctx, &sdk.CommandTransport{Command: exec.CommandContext(ctx, binary, "mcp", "serve")}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close() }()
			for tool, args := range map[string]map[string]any{"whodb_connections": {}, "whodb_query": {"connection": "inventory", "query": "SELECT sku FROM inventory"}} {
				result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(result.StructuredContent)
				want := "inventory"
				if tool == "whodb_query" {
					want = "fixture-sku"
				}
				if result.IsError || !strings.Contains(string(data), want) {
					t.Fatalf("%s: %s", tool, data)
				}
			}
		})
	}
}
