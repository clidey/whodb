// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
)

type clientRegistration struct {
	client   string
	endpoint string
	args     []string
}

func runClientSetupWizard(cmd *cobra.Command) error {
	p := setupPrompter{bufio.NewReader(cmd.InOrStdin()), cmd.ErrOrStderr()}
	client, err := p.ask("Assistant (codex, claude, existing local entry, or manual)", "manual")
	if err != nil {
		return err
	}
	if client == "existing" {
		return configureLocalMCP(cmd, p, &clientRegistration{client: client})
	}
	if client != "codex" && client != "claude" && client != "manual" {
		return fmt.Errorf("choose codex, claude, existing, or manual")
	}
	transport, err := p.ask("Connection (local for saved hosts and databases, hosted for a workspace via browser OAuth)", "local")
	if err != nil {
		return err
	}
	r := clientRegistration{client: client}
	switch transport {
	case "local":
	case "hosted":
		fmt.Fprintln(p.out, "The hosted connection uses browser OAuth and cannot access local files or database connections.")
		endpoint, err := p.ask("Hosted MCP endpoint (including /mcp)", "")
		if err != nil {
			return err
		}
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("enter a complete HTTPS MCP URL without credentials, query parameters or fragments")
		}
		r.endpoint = u.String()
	default:
		return fmt.Errorf("choose local or hosted")
	}
	switch client {
	case "claude":
		r.args = []string{"mcp", "add", "--scope", "user"}
		if r.endpoint != "" {
			r.args = append(r.args, "--transport", "http", "whodb", r.endpoint)
		} else {
			r.args = append(r.args, "--transport", "stdio", "whodb", "--", "whodb", "mcp", "serve")
		}
	case "codex":
		r.args = []string{"mcp", "add", "whodb"}
		if r.endpoint != "" {
			r.args = append(r.args, "--url", r.endpoint)
		} else {
			r.args = append(r.args, "--", "whodb", "mcp", "serve")
		}
	}
	if transport == "local" {
		return configureLocalMCP(cmd, p, &r)
	}
	r.preview(p)
	if client != "manual" {
		approved, err := p.yes("Register this endpoint in the assistant?")
		if err != nil {
			return err
		}
		if !approved {
			return nil
		}
	}
	return r.apply(cmd)
}

func (r clientRegistration) preview(p setupPrompter) {
	if r.client == "existing" {
		fmt.Fprintln(p.out, "Use the existing local whodb mcp serve registration.")
		return
	}
	if r.client == "manual" {
		entry := map[string]any{"command": "whodb", "args": []string{"mcp", "serve"}}
		if r.endpoint != "" {
			entry = map[string]any{"url": r.endpoint, "type": "http"}
		}
		raw, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{"whodb": entry}}, "", "  ")
		fmt.Fprintf(p.out, "Assistant configuration for clients using mcpServers JSON:\n%s\n", raw)
		return
	}
	fmt.Fprintf(p.out, "Register the whodb entry:\n  %s %s\n", r.client, strings.Join(r.args, " "))
}

func (r clientRegistration) apply(cmd *cobra.Command) error {
	out := cmd.ErrOrStderr()
	switch r.client {
	case "existing":
		fmt.Fprintln(out, "Existing assistant registration selected.")
	case "manual":
		fmt.Fprintln(out, "Manual registration selected. Add the displayed entry in your assistant.")
	default:
		if r.client == "codex" {
			// Codex replaces a same-name entry silently. Inspect names without printing client configuration.
			data, err := exec.CommandContext(cmd.Context(), "codex", "mcp", "list", "--json").Output()
			if err != nil {
				return fmt.Errorf("checking existing Codex registrations: %w", err)
			}
			var entries []struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(data, &entries); err != nil || entries == nil {
				return fmt.Errorf("cannot verify existing Codex registrations")
			}
			for _, entry := range entries {
				if entry.Name == "whodb" {
					return fmt.Errorf("an entry named whodb already exists in Codex. Inspect it with codex mcp get whodb. Choose existing in setup if it launches whodb mcp serve")
				}
			}
		}
		child := exec.CommandContext(cmd.Context(), r.client, r.args...)
		child.Stdin = cmd.InOrStdin()
		child.Stdout = out
		child.Stderr = out
		if err := child.Run(); err != nil {
			return fmt.Errorf("registering whodb in %s: %w. If the existing entry already launches whodb mcp serve, choose existing in setup", r.client, err)
		}
		fmt.Fprintf(out, "Registered whodb in %s.\n", r.client)
	}
	if r.endpoint != "" {
		if r.client == "codex" {
			fmt.Fprintln(out, "Sign in with codex mcp login whodb.")
		}
		if r.client != "codex" {
			fmt.Fprintln(out, "Open the assistant's MCP settings and complete OAuth sign-in for whodb.")
		}
		fmt.Fprintln(out, "Target reachability requires the assistant's OAuth session.")
	}
	fmt.Fprintln(out, "Reconnect the assistant, check its MCP connection status and ask it to list the available WhoDB tools.")
	return nil
}
