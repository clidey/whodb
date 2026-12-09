/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 */

package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpSetupInput struct {
	Action            string         `json:"action" jsonschema:"inspect, preview, apply, or verify; begin with inspect"`
	Patch             map[string]any `json:"patch,omitempty" jsonschema:"Credential-free settings patch for preview only; discover schema with inspect"`
	ConfirmationToken string         `json:"confirmation_token,omitempty" jsonschema:"Token from the exact preview approved by the user; apply only"`
	Approved          bool           `json:"approved,omitempty" jsonschema:"Set true only after the user approves the exact configuration preview"`
}

func registerMCPSetupTool(server *mcp.Server, opts *ServerOptions) {
	filters := &ToolEnablement{ToolProfile: opts.ToolProfile, EnabledTools: opts.EnabledTools, DisabledTools: opts.DisabledTools}
	if opts.SetupHandler == nil || !filters.isToolEnabled("whodb_mcp_setup") {
		return
	}
	var mu sync.Mutex
	var token string
	var patch, preview json.RawMessage
	var expires time.Time
	mcp.AddTool(server, &mcp.Tool{
		Name:        "whodb_mcp_setup",
		Description: "Start here for self-contained WhoDB MCP guidance and setup, without skills or shell access. inspect returns settings/schema/choices; preview validates a patch without saving; apply saves only a token-bound, user-approved preview; verify checks active targets. Restart after changes. Never send credentials.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(true), OpenWorldHint: new(true)},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input mcpSetupInput) (*mcp.CallToolResult, map[string]any, error) {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]any{"guidance": localInstructions(opts), "active": mcpConfiguration(opts)}
		fail := func(err error) (*mcp.CallToolResult, map[string]any, error) {
			out["error"] = err.Error()
			return nil, out, nil // toolErrorMiddleware marks it as an error
		}
		if input.Action != "preview" && input.Patch != nil {
			return fail(fmt.Errorf("patch is accepted only for preview"))
		}
		if input.Action != "apply" && (input.Approved || input.ConfirmationToken != "") {
			return fail(fmt.Errorf("approval and confirmation_token are accepted only for apply"))
		}
		var result json.RawMessage
		var err error
		switch input.Action {
		case "inspect", "verify":
			result, err = opts.SetupHandler(ctx, input.Action, nil)
		case "preview":
			token, patch, preview = "", nil, nil
			if input.Patch == nil {
				return fail(fmt.Errorf("preview requires a settings patch"))
			}
			patch, err = json.Marshal(input.Patch)
			if err == nil {
				result, err = opts.SetupHandler(ctx, "validate", patch)
			}
			if err == nil {
				preview = bytes.Clone(result)
				token, expires = rand.Text(), time.Now().Add(5*time.Minute)
				out["confirmation_token"], out["expires_at"] = token, expires
			}
		case "apply":
			if !input.Approved || token == "" || input.ConfirmationToken != token || !time.Now().Before(expires) {
				return fail(fmt.Errorf("apply requires user approval and a valid token from the latest preview"))
			}
			token = ""
			result, err = opts.SetupHandler(ctx, "validate", patch)
			if err == nil && !bytes.Equal(result, preview) {
				return fail(fmt.Errorf("saved settings changed since preview; preview again and obtain approval"))
			}
			if err == nil {
				result, err = opts.SetupHandler(ctx, "apply", preview)
			}
		default:
			return fail(fmt.Errorf("action must be inspect, preview, apply, or verify"))
		}
		if len(result) > 0 {
			out["result"] = result
		}
		if err != nil {
			return fail(err)
		}
		return nil, out, nil
	})
}
