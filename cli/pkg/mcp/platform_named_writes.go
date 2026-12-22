// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var namedWriteByName = sync.OnceValue(func() map[string]platformapi.NamedWrite {
	writes := make(map[string]platformapi.NamedWrite)
	for _, w := range platformapi.NamedWrites() {
		if !w.Existing {
			writes[w.Name] = w
		}
	}
	return writes
})

func lookupNamedWrite(name string) (platformapi.NamedWrite, bool) {
	key := name
	if name == "whodb_platform_delete_source_row" {
		key = "whodb_platform_delete_source_object"
	}
	w, ok := namedWriteByName()[key]
	w.Name = name
	return w, ok
}

func namedWriteDefinition(w platformapi.NamedWrite) *mcp.Tool {
	title := strings.ReplaceAll(strings.TrimPrefix(w.Name, "whodb_platform_"), "_", " ")
	annotations := platformDestructiveAnnotations(title)
	switch w.Spec.Mutation {
	case "CreateProjectFolder", "CloneApp", "CreateSecret", "CreateApp", "CreateOntologyReference", "CreateTeam", "CreateFunction", "CreatePackage", "CreateServiceAccount", "CreateServiceAccountKey", "AddPackageMedia", "AddPackageChangelog":
		annotations.DestructiveHint = new(false)
	}
	switch w.Spec.Resource {
	case "folder", "file", "secret", "team", "app", "dataset", "project", "object":
		if w.Spec.Mutation != "GenerateApp" && w.Spec.Mutation != "PromoteObject" {
			annotations.OpenWorldHint = new(false)
		}
	}
	if w.Spec.Mutation == "CreateTeam" {
		annotations.OpenWorldHint = new(false)
	}
	return &mcp.Tool{Name: w.Name, Description: w.Description + " Follow the preview instructions. When approval executes the change, verify with a read instead of resending confirmation_token.", Annotations: annotations}
}

type namedWriteInput struct {
	ID                string         `json:"id,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	IdempotencyKey    string         `json:"idempotency_key,omitempty"`
	ConfirmationToken string         `json:"confirmation_token,omitempty"`
}

func namedWriteSchema(w platformapi.NamedWrite, allowConfirm bool) *jsonschema.Schema {
	props := map[string]*jsonschema.Schema{}
	required := []string{}
	if w.Spec.NeedsID {
		props["id"] = &jsonschema.Schema{Type: "string", MinLength: new(1), Description: "ID of the target " + strings.ReplaceAll(w.Spec.Resource, "_", " ")}
		required = append(required, "id")
	}
	if w.Spec.Mutation != "AuthorizeOAuthSecret" {
		props["idempotency_key"] = &jsonschema.Schema{Type: "string", MinLength: new(1), MaxLength: new(200), Description: "Stable key for safely retrying this request."}
	}
	defs := map[string]*jsonschema.Schema{}
	types := platformapi.WriteInputs()
	if fields := types.Fields[w.Key]; len(fields) > 0 {
		payload := writeObjectSchema(fields, types, defs)
		for _, field := range w.Shape.Fields {
			property := payload.Properties[field.Name]
			if property == nil {
				continue
			}
			property.Description = field.Description
			property.WriteOnly = field.Secret
			if field.Required && !slices.Contains(payload.Required, field.Name) {
				payload.Required = append(payload.Required, field.Name)
			}
		}
		props["payload"] = payload
		if len(payload.Required) > 0 {
			required = append(required, "payload")
		}
	}
	schema := &jsonschema.Schema{Type: "object", Defs: defs, Properties: props, Required: required, AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
	if allowConfirm {
		addConfirmationSchema(schema)
	}
	return schema
}

// Add workspace afterwards because it is valid on both branches.
func addConfirmationSchema(schema *jsonschema.Schema) {
	prepare := &jsonschema.Schema{Required: schema.Required, Not: &jsonschema.Schema{Required: []string{"confirmation_token"}}}
	confirm := &jsonschema.Schema{Required: []string{"confirmation_token"}}
	for _, key := range slices.Sorted(maps.Keys(schema.Properties)) {
		confirm.AllOf = append(confirm.AllOf, &jsonschema.Schema{Not: &jsonschema.Schema{Required: []string{key}}})
	}
	schema.Properties["confirmation_token"] = &jsonschema.Schema{Type: "string", MinLength: new(1), Description: "Token returned by this operation for the approved write."}
	schema.Required = nil
	schema.OneOf = []*jsonschema.Schema{prepare, confirm}
}

// Use references for named input objects, including recursive filter expressions.
func writeObjectSchema(fields map[string]string, types platformapi.WriteInputTypes, defs map[string]*jsonschema.Schema) *jsonschema.Schema {
	s := &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{}, AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		t := fields[name]
		s.Properties[name] = writeFieldSchema(t, types, defs)
		if strings.HasSuffix(t, "!") {
			s.Required = append(s.Required, name)
		}
	}
	return s
}

func writeFieldSchema(t string, types platformapi.WriteInputTypes, defs map[string]*jsonschema.Schema) *jsonschema.Schema {
	base := strings.TrimSuffix(t, "!")
	s := &jsonschema.Schema{}
	switch {
	case strings.HasPrefix(base, "["):
		s.Type = "array"
		s.Items = writeFieldSchema(base[1:len(base)-1], types, defs)
	case types.Objects[base] != nil:
		if _, exists := defs[base]; !exists {
			defs[base] = nil
			defs[base] = writeObjectSchema(types.Objects[base], types, defs)
		}
		ref := &jsonschema.Schema{Ref: "#/$defs/" + base}
		if base == t {
			return &jsonschema.Schema{AnyOf: []*jsonschema.Schema{ref, {Type: "null"}}}
		}
		return ref
	case types.Enums[base] != nil:
		s.Type = "string"
		for _, v := range types.Enums[base] {
			s.Enum = append(s.Enum, v)
		}
	case base == "String" || base == "ID":
		s.Type = "string"
	case base == "Boolean":
		s.Type = "boolean"
	case base == "Int":
		s.Type = "integer"
	case base == "Float":
		s.Type = "number"
	case base == "JSON":
		s.Types = []string{"string", "number", "boolean", "object", "array"}
		s.Items = &jsonschema.Schema{Types: []string{"string", "number", "boolean", "object", "array", "null"}}
	default:
		panic("unknown platform write input type " + base)
	}
	if base == t {
		if s.Type != "" {
			s.Types = []string{s.Type}
			s.Type = ""
		}
		s.Types = append(s.Types, "null")
		if len(s.Enum) > 0 {
			s.Enum = append(s.Enum, nil)
		}
	}
	return s
}

func registerNamedWrite(server *mcp.Server, tool *mcp.Tool, w platformapi.NamedWrite, opts *SecurityOptions) {
	confirm := opts.ConfirmWrites && (opts.ToolEnablement == nil || opts.ToolEnablement.isToolEnabled("whodb_platform_confirm"))
	schema := namedWriteSchema(w, confirm)
	if opts.namedOnly {
		restrictNamedPayload(tool.Name, schema)
	}
	tool.InputSchema = schema
	if !confirm {
		tool.Description = w.Description
	}
	addPlatformTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in namedWriteInput) (*mcp.CallToolResult, any, error) {
		if in.ConfirmationToken != "" {
			return HandlePlatformConfirm(ctx, req, ConfirmInput{Token: in.ConfirmationToken})
		}
		input := PlatformGenericWriteInput{Resource: w.Spec.Resource, ID: in.ID, Payload: in.Payload, IdempotencyKey: in.IdempotencyKey}
		// Preserve the legacy request identity when a client retries on the named tool.
		if w.Kind == "action" {
			input.Action = w.Spec.Action
		}
		res, out, err := handlePlatformGenericWrite(ctx, w.Name, input, w.Kind, opts.ConfirmWrites)
		if confirm {
			out.Warning = strings.ReplaceAll(out.Warning, "whodb_platform_confirm", w.Name)
		}
		return res, out, err
	})
}

func namedWriteFamilyDisabled(w platformapi.NamedWrite, opts *ToolEnablement) bool {
	return opts != nil && slices.Contains(opts.DisabledTools, "whodb_platform_"+w.Kind)
}

func matchesNamedWrite(name string, action *PendingPlatformAction) bool {
	w, ok := lookupNamedWrite(name)
	return !ok || (action.Mutation == w.Spec.Mutation && action.Resource == w.Spec.Resource && action.Action == w.Spec.Action)
}
