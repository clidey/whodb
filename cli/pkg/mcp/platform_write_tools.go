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
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
)

// PlatformGenericWriteInput describes a hosted platform create, update, delete, or action request.
type PlatformGenericWriteInput struct {
	Resource       string         `json:"resource" jsonschema:"Resource type, for example secret, ai_provider, ontology, dataset, transform, folder, file, function, source_object"`
	ID             string         `json:"id,omitempty" jsonschema:"Resource id for update, delete, or action operations"`
	Action         string         `json:"action,omitempty" jsonschema:"Action name for whodb_platform_action, for example deploy, run, rename, move, promote_to_dataset"`
	IdempotencyKey string         `json:"idempotency_key,omitempty" jsonschema:"Stable caller-provided key. Repeating a successful write with the same key will not execute it again."`
	Payload        map[string]any `json:"payload,omitempty" jsonschema:"Structured mutation payload. Do not include projectId or the target id; the selected workspace and id are injected by the CLI."`
	PayloadJSON    string         `json:"payload_json,omitempty" jsonschema:"Legacy JSON object payload. Prefer payload; projectId and id are filled from selected workspace/id when appropriate."`
}

// PlatformDatasetColumnInput describes a dataset column for typed MCP writes.
type PlatformDatasetColumnInput struct {
	Name       string `json:"name" jsonschema:"Column name"`
	Type       string `json:"type" jsonschema:"Column data type"`
	IsNullable bool   `json:"is_nullable,omitempty" jsonschema:"Whether the column may be null"`
	IsPrimary  bool   `json:"is_primary,omitempty" jsonschema:"Whether the column is part of the primary key"`
}

// PlatformCreateDatasetInput is the input for whodb_platform_create_dataset.
type PlatformCreateDatasetInput struct {
	Name            string                       `json:"name" jsonschema:"Dataset name"`
	Description     string                       `json:"description,omitempty" jsonschema:"Optional dataset description"`
	SchemaMode      string                       `json:"schema_mode,omitempty" jsonschema:"Dataset schema mode, for example manual"`
	SourceID        string                       `json:"source_id,omitempty" jsonschema:"Optional hosted source id for source-backed datasets"`
	SourceObjectRef string                       `json:"source_object_ref,omitempty" jsonschema:"Optional source object ref as kind:path, for example Collection:Spam, binding the dataset to one table/object on the source"`
	Columns         []PlatformDatasetColumnInput `json:"columns,omitempty" jsonschema:"Manual schema columns"`
}

// PlatformFileColumnMapInput describes one file-to-dataset promotion column.
type PlatformFileColumnMapInput struct {
	SourceColumn  string `json:"source_column" jsonschema:"Column name in the file"`
	DatasetColumn string `json:"dataset_column" jsonschema:"Column name in the dataset"`
	DataType      string `json:"data_type" jsonschema:"Dataset data type"`
	IsNullable    bool   `json:"is_nullable,omitempty" jsonschema:"Whether the dataset column may be null"`
	IsPrimary     bool   `json:"is_primary,omitempty" jsonschema:"Whether the dataset column is part of the primary key"`
}

// PlatformPromoteFileToDatasetInput is the input for whodb_platform_promote_file_to_dataset.
type PlatformPromoteFileToDatasetInput struct {
	FileID      string                       `json:"file_id" jsonschema:"Hosted project file id"`
	Name        string                       `json:"name" jsonschema:"Dataset name"`
	Description string                       `json:"description,omitempty" jsonschema:"Optional dataset description"`
	SheetIndex  *int                         `json:"sheet_index,omitempty" jsonschema:"Optional tabular sheet index"`
	ColumnMap   []PlatformFileColumnMapInput `json:"column_map" jsonschema:"Column mappings, usually from whodb_platform_file_inspect"`
}

// PlatformOntologyRecordInput is the input for ontology record write tools.
type PlatformOntologyRecordInput struct {
	EntityID      string            `json:"entity_id" jsonschema:"Ontology id"`
	Values        map[string]string `json:"values" jsonschema:"Record values keyed by ontology property"`
	UpdateColumns []string          `json:"update_columns,omitempty" jsonschema:"Ontology properties to update; required for update"`
}

// PlatformOntologyFastLookupInput is the input for whodb_platform_create_ontology_fast_lookup.
type PlatformOntologyFastLookupInput struct {
	EntityID string   `json:"entity_id" jsonschema:"Ontology id"`
	Fields   []string `json:"fields" jsonschema:"Ontology properties to include in the lookup"`
	Reason   string   `json:"reason,omitempty" jsonschema:"Optional reason for the lookup"`
}

// PlatformEntityWriteInput is a typed write input with one resource id.
type PlatformEntityWriteInput struct {
	ID string `json:"id" jsonschema:"Resource id"`
}

// PlatformRestoreInput restores a soft-deleted hosted platform resource.
type PlatformRestoreInput struct {
	Resource string `json:"resource" jsonschema:"Soft-deletable resource: project, source, ontology, dataset, transform, function, app, folder, or file. Find candidates with whodb_platform_deleted_resources."`
	ID       string `json:"id" jsonschema:"Deleted resource id"`
}

// PlatformGenericWriteOutput reports a hosted platform write result or pending confirmation.
type PlatformGenericWriteOutput struct {
	PlatformSetupGuidance
	ConfirmationRequired bool                    `json:"confirmation_required,omitempty"`
	ConfirmationToken    string                  `json:"confirmation_token,omitempty"`
	ConfirmationAction   string                  `json:"confirmation_action,omitempty"`
	ConfirmationPreview  *PlatformActionPreview  `json:"confirmation_preview,omitempty"`
	ConfirmationExpiry   string                  `json:"confirmation_expiry,omitempty"`
	Warning              string                  `json:"warning,omitempty"`
	Status               string                  `json:"status,omitempty"`
	IdempotencyReplayed  bool                    `json:"idempotency_replayed,omitempty"`
	ResultJSON           string                  `json:"result_json,omitempty"`
	AuthorizationURL     string                  `json:"authorization_url,omitempty"`
	Error                string                  `json:"error,omitempty"`
	ErrorCode            string                  `json:"error_code,omitempty"`
	Retryable            bool                    `json:"retryable,omitempty"`
	SuggestedTools       []string                `json:"suggested_tools,omitempty"`
	Recovery             *PlatformRecoveryAdvice `json:"recovery,omitempty"`
	RequestID            string                  `json:"request_id,omitempty"`
}

func registerPlatformGenericWriteTool(server *mcp.Server, tool *mcp.Tool, secOpts *SecurityOptions) bool {
	switch tool.Name {
	case "whodb_platform_restore":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformRestoreInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformGenericWrite(ctx, "platform_restore", PlatformGenericWriteInput{Resource: input.Resource, Action: "restore", ID: input.ID}, "action", secOpts.ConfirmWrites)
		})
	case "whodb_platform_create":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformGenericWriteInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformGenericWrite(ctx, "platform_create", input, "create", secOpts.ConfirmWrites)
		})
	case "whodb_platform_update":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformGenericWriteInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformGenericWrite(ctx, "platform_update", input, "update", secOpts.ConfirmWrites)
		})
	case "whodb_platform_delete":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformGenericWriteInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformGenericWrite(ctx, "platform_delete", input, "delete", secOpts.ConfirmWrites)
		})
	case "whodb_platform_action":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformGenericWriteInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformGenericWrite(ctx, "platform_action", input, "action", secOpts.ConfirmWrites)
		})
	case "whodb_platform_create_dataset":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformCreateDatasetInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformCreateDataset(ctx, input, secOpts.ConfirmWrites)
		})
	case "whodb_platform_promote_file_to_dataset":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformPromoteFileToDatasetInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformPromoteFileToDataset(ctx, input, secOpts.ConfirmWrites)
		})
	case "whodb_platform_add_ontology_record":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformOntologyRecordInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformOntologyRecordWrite(ctx, "whodb_platform_add_ontology_record", input, "add_record", secOpts.ConfirmWrites)
		})
	case "whodb_platform_update_ontology_record":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformOntologyRecordInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformOntologyRecordWrite(ctx, "whodb_platform_update_ontology_record", input, "update_record", secOpts.ConfirmWrites)
		})
	case "whodb_platform_delete_ontology_record":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformOntologyRecordInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformOntologyRecordWrite(ctx, "whodb_platform_delete_ontology_record", input, "delete_record", secOpts.ConfirmWrites)
		})
	case "whodb_platform_add_ontology_records":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformOntologyRecordsInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformOntologyRecordsWrite(ctx, input, secOpts.ConfirmWrites)
		})
	case "whodb_platform_create_ontology_fast_lookup":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformOntologyFastLookupInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformCreateOntologyFastLookup(ctx, input, secOpts.ConfirmWrites)
		})
	case "whodb_platform_delete_ontology_fast_lookup":
		addPlatformOperation(server, tool, secOpts, func(ctx context.Context, req *mcp.CallToolRequest, input PlatformEntityWriteInput) (*mcp.CallToolResult, any, error) {
			return handlePlatformTypedGenericWrite(ctx, "whodb_platform_delete_ontology_fast_lookup", PlatformGenericWriteInput{Resource: "ontology_fast_lookup", ID: input.ID}, "delete", secOpts.ConfirmWrites)
		})
	default:
		return false
	}
	return true
}

func platformGenericWriteToolDefinitions() []*mcp.Tool {
	return []*mcp.Tool{
		{Name: "whodb_platform_restore", Description: "Restore a soft-deleted hosted resource through the platform's existing restore path. This never purges data and still requires confirmation.", Annotations: platformDestructiveAnnotations("Restore Hosted Platform Resource")},
		{Name: "whodb_platform_create", Description: descPlatformCreate, Annotations: platformDestructiveAnnotations("Create Hosted Platform Resource")},
		{Name: "whodb_platform_update", Description: descPlatformUpdate, Annotations: platformDestructiveAnnotations("Update Hosted Platform Resource")},
		{Name: "whodb_platform_delete", Description: descPlatformDelete, Annotations: platformDestructiveAnnotations("Delete Hosted Platform Resource")},
		{Name: "whodb_platform_action", Description: descPlatformAction, Annotations: platformDestructiveAnnotations("Run Hosted Platform Action")},
		{Name: "whodb_platform_create_dataset", Description: descPlatformCreateDataset, Annotations: platformDestructiveAnnotations("Create Hosted Dataset")},
		{Name: "whodb_platform_promote_file_to_dataset", Description: descPlatformPromoteFileToDataset, Annotations: platformDestructiveAnnotations("Promote Hosted File To Dataset")},
		{Name: "whodb_platform_add_ontology_record", Description: descPlatformAddOntologyRecord, Annotations: platformDestructiveAnnotations("Add Hosted Ontology Record")},
		{Name: "whodb_platform_add_ontology_records", Description: descPlatformAddOntologyRecords, Annotations: platformDestructiveAnnotations("Add Hosted Ontology Records")},
		{Name: "whodb_platform_update_ontology_record", Description: descPlatformUpdateOntologyRecord, Annotations: platformDestructiveAnnotations("Update Hosted Ontology Record")},
		{Name: "whodb_platform_delete_ontology_record", Description: descPlatformDeleteOntologyRecord, Annotations: platformDestructiveAnnotations("Delete Hosted Ontology Record")},
		{Name: "whodb_platform_create_ontology_fast_lookup", Description: descPlatformCreateOntologyFastLookup, Annotations: platformDestructiveAnnotations("Create Hosted Ontology Fast Lookup")},
		{Name: "whodb_platform_delete_ontology_fast_lookup", Description: descPlatformDeleteOntologyFastLookup, Annotations: platformDestructiveAnnotations("Delete Hosted Ontology Fast Lookup")},
	}
}

func handlePlatformGenericWrite(ctx context.Context, toolName string, input PlatformGenericWriteInput, operationKind string, confirmWrites bool) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	requestID := generateRequestID(toolName)
	if len(strings.TrimSpace(input.IdempotencyKey)) > 200 {
		return nil, platformGenericWriteError(errors.New("idempotency_key is invalid: maximum length is 200 bytes"), requestID), nil
	}
	startTime := time.Now()
	session, err := loadPlatformWorkspace(ctx)
	if err != nil {
		TrackToolCall(ctx, toolName, requestID, false, time.Since(startTime).Milliseconds(), map[string]any{"error_type": "platform_session"})
		return nil, platformGenericWriteSetupError(ctx, err, requestID), nil
	}
	spec, payload, err := buildPlatformGenericWrite(session, input, operationKind)
	if err != nil {
		TrackToolCall(ctx, toolName, requestID, false, time.Since(startTime).Milliseconds(), map[string]any{"error_type": "validation"})
		return nil, platformGenericWriteError(err, requestID), nil
	}
	if err := validatePlatformWriteCapability(ctx, session, spec); err != nil {
		TrackToolCall(ctx, toolName, requestID, false, time.Since(startTime).Milliseconds(), map[string]any{"error_type": "platform_capability"})
		return nil, platformGenericWriteError(err, requestID), nil
	}
	if err := validatePlatformWriteInput(input, operationKind, spec); err != nil {
		TrackToolCall(ctx, toolName, requestID, false, time.Since(startTime).Milliseconds(), map[string]any{"error_type": "validation"})
		return nil, platformGenericWriteError(err, requestID), nil
	}
	action := &PendingPlatformAction{
		AccountID:      session.Host.AccountID,
		Operation:      spec.Mutation,
		Resource:       spec.Resource,
		Action:         spec.Action,
		Host:           session.Host.URL,
		OrgID:          session.Host.DefaultOrgID,
		ProjectID:      session.Host.DefaultProjectID,
		ProjectName:    session.Host.DefaultProjectName,
		Summary:        platformGenericWriteSummary(spec, payload),
		Changes:        genericWriteChanges(payload),
		Mutation:       spec.Mutation,
		Variables:      payload,
		IdempotencyKey: scopedPlatformIdempotencyKey(session, input, operationKind),
	}
	var reservedToken string
	if action.IdempotencyKey != "" {
		replay, err := reservePlatformIdempotency(ctx, action, confirmWrites, requestID)
		if err != nil {
			return nil, platformGenericWriteError(err, requestID), nil
		}
		if replay != nil {
			return nil, *replay, nil
		}
		reservedToken = action.Token
	}
	if !confirmWrites {
		result, err := executePlatformMutation(ctx, session.Client, spec.Mutation, session.Host.DefaultProjectID, payload)
		if err != nil {
			TrackToolCall(ctx, toolName, requestID, false, time.Since(startTime).Milliseconds(), map[string]any{"error_type": "platform_action"})
			if reservedToken != "" {
				releasePendingPlatformAction(reservedToken, ctx)
			}
			return nil, platformGenericWriteError(err, requestID), nil
		}
		TrackToolCall(ctx, toolName, requestID, true, time.Since(startTime).Milliseconds(), map[string]any{"confirmation_required": false, "mutation": spec.Mutation})
		resultJSON := ""
		if result != nil {
			resultJSON = string(result.Data)
		}
		if reservedToken != "" {
			consumePendingPlatformActionResult(reservedToken, resultJSON, ctx)
		}
		return nil, platformGenericWriteCompletedOutput(requestID, spec.Mutation, result, action.Preview()), nil
	}
	token, expiresAt := action.Token, action.ExpiresAt
	if token == "" {
		token, expiresAt = storePendingPlatformAction(action, ctx)
	}
	TrackToolCall(ctx, toolName, requestID, true, time.Since(startTime).Milliseconds(), map[string]any{"confirmation_required": true, "mutation": spec.Mutation})
	return nil, platformGenericConfirmationOutput(ctx, requestID, token, expiresAt, spec.Mutation, action.Preview()), nil
}

func scopedPlatformIdempotencyKey(session *platformToolSession, input PlatformGenericWriteInput, operationKind string) string {
	key := strings.TrimSpace(input.IdempotencyKey)
	if key == "" || session == nil {
		return ""
	}
	if len(key) > 200 {
		return ""
	}
	return strings.Join([]string{session.Host.URL, session.Host.AccountID, session.Host.DefaultOrgID, session.Host.DefaultProjectID, operationKind, normalizePlatformWriteToken(input.Resource), normalizePlatformWriteToken(input.Action), strings.TrimSpace(input.ID), key}, "|")
}

func platformGenericWriteSetupError(ctx context.Context, err error, requestID string) PlatformGenericWriteOutput {
	errorCode, retryable, suggestedTools := platformErrorFields(err)
	return PlatformGenericWriteOutput{
		PlatformSetupGuidance: platformSetupGuidanceForCurrentConfig(ctx, requestID),
		Error:                 err.Error(),
		ErrorCode:             errorCode,
		Retryable:             retryable,
		SuggestedTools:        suggestedTools,
		RequestID:             requestID,
	}
}

func platformGenericWriteError(err error, requestID string) PlatformGenericWriteOutput {
	errorCode, retryable, suggestedTools := platformErrorFields(err)
	advice := platformRecoveryAdvice(errorCode, err.Error())
	return PlatformGenericWriteOutput{Error: err.Error(), ErrorCode: errorCode, Retryable: retryable, SuggestedTools: suggestedTools, Recovery: &advice, RequestID: requestID}
}

func handlePlatformTypedGenericWrite(ctx context.Context, toolName string, input PlatformGenericWriteInput, operationKind string, confirmWrites bool) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	return handlePlatformGenericWrite(ctx, strings.TrimPrefix(toolName, "whodb_"), input, operationKind, confirmWrites)
}

func handlePlatformCreateDataset(ctx context.Context, input PlatformCreateDatasetInput, confirmWrites bool) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	if strings.TrimSpace(input.Name) == "" {
		return typedWriteValidationError("platform_create_dataset", "name is required")
	}
	payload := map[string]any{
		"name": strings.TrimSpace(input.Name),
	}
	if strings.TrimSpace(input.Description) != "" {
		payload["description"] = strings.TrimSpace(input.Description)
	}
	if strings.TrimSpace(input.SchemaMode) != "" {
		payload["schemaMode"] = strings.TrimSpace(input.SchemaMode)
	}
	if strings.TrimSpace(input.SourceID) != "" {
		payload["sourceId"] = strings.TrimSpace(input.SourceID)
	}
	if strings.TrimSpace(input.SourceObjectRef) != "" {
		ref, err := parsePlatformRequiredRef(input.SourceObjectRef)
		if err != nil {
			return typedWriteValidationError("platform_create_dataset", err.Error())
		}
		payload["sourceObjectRef"] = map[string]any{
			"Kind":    ref.Kind,
			"Locator": ref.Locator,
			"Path":    ref.Path,
		}
	}
	if len(input.Columns) > 0 {
		payload["columns"] = datasetColumnPayload(input.Columns)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, PlatformGenericWriteOutput{Error: err.Error(), RequestID: generateRequestID("platform_create_dataset")}, nil
	}
	return handlePlatformTypedGenericWrite(ctx, "whodb_platform_create_dataset", PlatformGenericWriteInput{Resource: "dataset", PayloadJSON: string(raw)}, "create", confirmWrites)
}

func handlePlatformPromoteFileToDataset(ctx context.Context, input PlatformPromoteFileToDatasetInput, confirmWrites bool) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	if strings.TrimSpace(input.FileID) == "" {
		return typedWriteValidationError("platform_promote_file_to_dataset", "file_id is required")
	}
	if strings.TrimSpace(input.Name) == "" {
		return typedWriteValidationError("platform_promote_file_to_dataset", "name is required")
	}
	if len(input.ColumnMap) == 0 {
		return typedWriteValidationError("platform_promote_file_to_dataset", "column_map is required")
	}
	payload := map[string]any{
		"datasetName": strings.TrimSpace(input.Name),
		"columnMap":   fileColumnMapPayload(input.ColumnMap),
	}
	if strings.TrimSpace(input.Description) != "" {
		payload["description"] = strings.TrimSpace(input.Description)
	}
	if input.SheetIndex != nil {
		payload["sheetIndex"] = *input.SheetIndex
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, PlatformGenericWriteOutput{Error: err.Error(), RequestID: generateRequestID("platform_promote_file_to_dataset")}, nil
	}
	return handlePlatformTypedGenericWrite(ctx, "whodb_platform_promote_file_to_dataset", PlatformGenericWriteInput{Resource: "file", Action: "promote_to_dataset", ID: input.FileID, PayloadJSON: string(raw)}, "action", confirmWrites)
}

func handlePlatformOntologyRecordWrite(ctx context.Context, toolName string, input PlatformOntologyRecordInput, action string, confirmWrites bool) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	requestName := strings.TrimPrefix(toolName, "whodb_")
	if strings.TrimSpace(input.EntityID) == "" {
		return typedWriteValidationError(requestName, "entity_id is required")
	}
	if len(input.Values) == 0 {
		return typedWriteValidationError(requestName, "values is required")
	}
	if action == "update_record" && len(normalizedPlatformWriteStrings(input.UpdateColumns)) == 0 {
		return typedWriteValidationError(requestName, "update_columns is required")
	}
	payload := map[string]any{"values": recordInputPayload(input.Values)}
	if action == "update_record" {
		payload["updatedColumns"] = normalizedPlatformWriteStrings(input.UpdateColumns)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, PlatformGenericWriteOutput{Error: err.Error(), RequestID: generateRequestID(requestName)}, nil
	}
	return handlePlatformTypedGenericWrite(ctx, toolName, PlatformGenericWriteInput{Resource: "ontology", Action: action, ID: input.EntityID, PayloadJSON: string(raw)}, "action", confirmWrites)
}

func handlePlatformCreateOntologyFastLookup(ctx context.Context, input PlatformOntologyFastLookupInput, confirmWrites bool) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	if strings.TrimSpace(input.EntityID) == "" {
		return typedWriteValidationError("platform_create_ontology_fast_lookup", "entity_id is required")
	}
	if len(normalizedPlatformWriteStrings(input.Fields)) == 0 {
		return typedWriteValidationError("platform_create_ontology_fast_lookup", "fields is required")
	}
	payload := map[string]any{
		"entityId": strings.TrimSpace(input.EntityID),
		"fields":   normalizedPlatformWriteStrings(input.Fields),
	}
	if strings.TrimSpace(input.Reason) != "" {
		payload["reason"] = strings.TrimSpace(input.Reason)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, PlatformGenericWriteOutput{Error: err.Error(), RequestID: generateRequestID("platform_create_ontology_fast_lookup")}, nil
	}
	return handlePlatformTypedGenericWrite(ctx, "whodb_platform_create_ontology_fast_lookup", PlatformGenericWriteInput{Resource: "ontology_fast_lookup", PayloadJSON: string(raw)}, "create", confirmWrites)
}

func typedWriteValidationError(toolName, message string) (*mcp.CallToolResult, PlatformGenericWriteOutput, error) {
	return nil, PlatformGenericWriteOutput{Error: message, RequestID: generateRequestID(toolName)}, nil
}

func datasetColumnPayload(columns []PlatformDatasetColumnInput) []map[string]any {
	out := make([]map[string]any, 0, len(columns))
	for _, column := range columns {
		out = append(out, map[string]any{
			"name":       strings.TrimSpace(column.Name),
			"type":       strings.TrimSpace(column.Type),
			"isNullable": column.IsNullable,
			"isPrimary":  column.IsPrimary,
		})
	}
	return out
}

func fileColumnMapPayload(columns []PlatformFileColumnMapInput) []map[string]any {
	out := make([]map[string]any, 0, len(columns))
	for _, column := range columns {
		out = append(out, map[string]any{
			"sourceColumn":  strings.TrimSpace(column.SourceColumn),
			"datasetColumn": strings.TrimSpace(column.DatasetColumn),
			"dataType":      strings.TrimSpace(column.DataType),
			"isNullable":    column.IsNullable,
			"isPrimary":     column.IsPrimary,
		})
	}
	return out
}

func recordInputPayload(values map[string]string) []map[string]any {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out = append(out, map[string]any{"Key": key, "Value": values[key]})
	}
	return out
}

func normalizedPlatformWriteStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func buildPlatformGenericWrite(session *platformToolSession, input PlatformGenericWriteInput, operationKind string) (platformapi.GenericWriteSpec, map[string]any, error) {
	resource := normalizePlatformWriteToken(input.Resource)
	action := normalizePlatformWriteToken(operationKind)
	if operationKind == "action" {
		action = normalizePlatformWriteToken(input.Action)
	}
	key := action + ":" + resource
	if operationKind == "action" {
		key = "action:" + action + ":" + resource
	}
	spec, ok := platformapi.GenericWriteSpecs[key]
	if !ok {
		return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("unsupported platform %s for resource %q", action, resource)
	}
	payload, err := parsePlatformWritePayload(input.Payload, input.PayloadJSON)
	if err != nil {
		return platformapi.GenericWriteSpec{}, nil, err
	}
	if spec.Resource == "ontology" && spec.Action == "create" {
		storageMode, ok := payload["storageMode"].(string)
		if !ok || strings.TrimSpace(storageMode) == "" {
			return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("payload.storageMode is required for ontology create")
		}
		if err := platformapi.ValidateOntologyStorageMode(storageMode); err != nil {
			return platformapi.GenericWriteSpec{}, nil, err
		}
		payload["storageMode"] = strings.TrimSpace(storageMode)
	}
	// App file mutations historically receive the app id through the generic
	// target id. Normalize it to the hosted payload field before validation.
	if spec.Resource == "app" && (spec.Action == "upsert_file" || spec.Action == "delete_file") {
		if _, ok := payload["appId"]; !ok && strings.TrimSpace(input.ID) != "" {
			payload["appId"] = strings.TrimSpace(input.ID)
		}
	}
	id := strings.TrimSpace(input.ID)
	if spec.NeedsID && id == "" {
		return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("id is required for %s %s", spec.Action, spec.Resource)
	}
	variables := map[string]any{}
	switch spec.Mode {
	case platformapi.GenericWriteModeInput:
		if spec.InjectProjectID {
			payload["projectId"] = session.Host.DefaultProjectID
		}
		if spec.InjectOrgID && (payload["orgId"] == nil || strings.TrimSpace(fmt.Sprint(payload["orgId"])) == "") {
			payload["orgId"] = session.Host.DefaultOrgID
		}
		if spec.NeedsID {
			if spec.Mutation == "PromoteFileToDataset" {
				payload["fileId"] = firstPayloadString(payload, "fileId", id)
			} else if spec.IdentityField != "" {
				payload[spec.IdentityField] = id
			} else {
				payload["id"] = id
			}
		}
		if spec.Action == "move" && spec.Resource == "file" {
			payload["newFolderId"] = nullablePayloadString(payload, "newFolderId")
		}
		if spec.Action == "move" && spec.Resource == "folder" {
			payload["newParentId"] = nullablePayloadString(payload, "newParentId")
		}
		variables["input"] = payload
	case platformapi.GenericWriteModeProjectID:
		variables["projectId"] = session.Host.DefaultProjectID
		variables["id"] = id
		addPlatformConfirmDeletionVariable(spec.Mutation, variables)
	case platformapi.GenericWriteModeID:
		variables["id"] = id
	case platformapi.GenericWriteModeProjectIDName:
		name, _ := payload["name"].(string)
		if strings.TrimSpace(name) == "" {
			return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("payload_json.name is required")
		}
		variables["projectId"] = session.Host.DefaultProjectID
		variables["id"] = id
		variables["name"] = strings.TrimSpace(name)
	case platformapi.GenericWriteModeDirect:
		for key, value := range payload {
			variables[key] = value
		}
		if spec.InjectProjectID {
			variables["projectId"] = session.Host.DefaultProjectID
		}
		if spec.InjectOrgID && (variables["orgId"] == nil || strings.TrimSpace(fmt.Sprint(variables["orgId"])) == "") {
			variables["orgId"] = session.Host.DefaultOrgID
		}
		if spec.NeedsID {
			if spec.IdentityField != "" {
				variables[spec.IdentityField] = id
			} else {
				switch spec.Mutation {
				case "OntologyAddRow", "OntologyUpdateRow", "OntologyDeleteRow":
					variables["entityId"] = id
				default:
					variables["id"] = id
				}
			}
		}
	case platformapi.GenericWriteModeFileUpload:
		filePath, _ := payload["file_path"].(string)
		if strings.TrimSpace(filePath) == "" {
			return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("payload_json.file_path is required")
		}
		// Bind review and execution to the same path even if the working directory changes.
		filePath, err = filepath.Abs(strings.TrimSpace(filePath))
		if err != nil {
			return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("resolve upload file path: %w", err)
		}
		variables["filePath"] = filePath
		variables["folderId"] = nullablePayloadString(payload, "folderId")
	default:
		return platformapi.GenericWriteSpec{}, nil, fmt.Errorf("unsupported write mode %q", spec.Mode)
	}
	return spec, variables, nil
}

func validatePlatformWriteCapability(ctx context.Context, session *platformToolSession, spec platformapi.GenericWriteSpec) error {
	if platformRuntimeFromContext(ctx) != nil && spec.Mutation == "CreateOAuthSecret" {
		return fmt.Errorf("OAuth Secret creation requires local CLI or stdio MCP; use the hosted Secrets page with remote MCP")
	}
	if platformRuntimeFromContext(ctx) != nil && spec.Mode == platformapi.GenericWriteModeFileUpload {
		return fmt.Errorf("local file paths are unavailable over remote MCP; upload through the application or import inline bundle content")
	}
	if session == nil || session.Client == nil {
		return nil
	}
	manifest, err := session.Client.PlatformManifest(ctx)
	if err != nil {
		return fmt.Errorf("load hosted platform capabilities: %w", err)
	}
	return validatePlatformManifestMutation(manifest, spec.Mutation)
}

func validatePlatformWriteInput(input PlatformGenericWriteInput, operationKind string, spec platformapi.GenericWriteSpec) error {
	if spec.Mutation == "AuthorizeOAuthSecret" && strings.TrimSpace(input.IdempotencyKey) != "" {
		return errors.New("OAuth consent uses a fresh, one-time URL and does not accept idempotency_key")
	}
	payload, err := parsePlatformWritePayload(input.Payload, input.PayloadJSON)
	if err != nil {
		return err
	}
	if spec.Resource == "app" && (spec.Action == "upsert_file" || spec.Action == "delete_file") {
		if _, ok := payload["appId"]; !ok && strings.TrimSpace(input.ID) != "" {
			payload["appId"] = strings.TrimSpace(input.ID)
		}
	}
	key := normalizePlatformWriteToken(operationKind) + ":" + spec.Resource
	if operationKind == "action" {
		key = "action:" + spec.Action + ":" + spec.Resource
	}
	return validatePlatformPayload(key, payload)
}

func addPlatformConfirmDeletionVariable(mutation string, variables map[string]any) {
	switch mutation {
	case "DeleteOntology", "DeleteProjectFolder":
		variables["confirmDeletion"] = true
	}
}

func executePlatformMutation(ctx context.Context, client platformClient, mutation, projectID string, variables map[string]any) (*platformapi.PlatformMutationResult, error) {
	if platformRuntimeFromContext(ctx) != nil && mutation == "CreateOAuthSecret" {
		return nil, fmt.Errorf("OAuth Secret creation requires local CLI or stdio MCP; use the hosted Secrets page with remote MCP")
	}
	if mutation != "UploadProjectFile" {
		return client.PlatformMutation(ctx, mutation, variables)
	}
	filePath, _ := variables["filePath"].(string)
	var folderID *string
	if value, ok := variables["folderId"].(string); ok && strings.TrimSpace(value) != "" {
		trimmed := strings.TrimSpace(value)
		folderID = &trimmed
	}
	file, err := client.UploadProjectFile(ctx, projectID, folderID, filePath)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	return &platformapi.PlatformMutationResult{Operation: mutation, Data: raw}, nil
}

func parsePayloadJSON(value string) (map[string]any, error) {
	if strings.TrimSpace(value) == "" {
		return map[string]any{}, nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(value), &payload); err != nil {
		return nil, fmt.Errorf("payload_json must be a JSON object: %w", err)
	}
	return payload, nil
}

func parsePlatformWritePayload(payload map[string]any, payloadJSON string) (map[string]any, error) {
	if payload != nil && strings.TrimSpace(payloadJSON) != "" {
		return nil, fmt.Errorf("provide payload or payload_json, not both")
	}
	if payload != nil {
		copy := make(map[string]any, len(payload))
		for key, value := range payload {
			copy[key] = value
		}
		return copy, nil
	}
	return parsePayloadJSON(payloadJSON)
}

func nullablePayloadString(payload map[string]any, key string) any {
	value, ok := payload[key]
	if !ok {
		return nil
	}
	text, ok := value.(string)
	if ok && strings.TrimSpace(text) == "" {
		return nil
	}
	return value
}

func firstPayloadString(payload map[string]any, key string, fallback string) string {
	value, ok := payload[key].(string)
	if ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func normalizePlatformWriteToken(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func genericWriteChanges(variables map[string]any) []string {
	keys := make([]string, 0)
	if input, ok := variables["input"].(map[string]any); ok {
		for key := range input {
			keys = append(keys, key)
		}
	} else {
		for key := range variables {
			keys = append(keys, key)
		}
	}
	redacted := keys[:0]
	for _, key := range keys {
		if sensitivePlatformWriteKey(key) {
			redacted = append(redacted, key+" (redacted)")
			continue
		}
		redacted = append(redacted, key)
	}
	sort.Strings(redacted)
	return redacted
}

func platformGenericWriteSummary(spec platformapi.GenericWriteSpec, payload map[string]any) string {
	action := titlePlatformWriteAction(spec.Action)
	resource := strings.ReplaceAll(spec.Resource, "_", " ")
	details := payload
	if input, ok := payload["input"].(map[string]any); ok {
		details = input
	}
	switch spec.Mutation {
	case "AuthorizeOAuthSecret":
		return fmt.Sprintf("Start OAuth consent for secret %q", firstPayloadString(details, "id", ""))
	case "PromoteFileToDataset":
		if name := firstPayloadString(details, "datasetName", ""); name != "" {
			return fmt.Sprintf("Promote file to dataset %q", name)
		}
	case "OntologyAddRow":
		return "Add ontology record"
	case "OntologyUpdateRow":
		return "Update ontology record"
	case "OntologyDeleteRow":
		return "Delete ontology record"
	}
	if name := firstPayloadString(details, "name", ""); name != "" {
		return fmt.Sprintf("%s %s %q", action, resource, name)
	}
	if name := firstPayloadString(details, "displayName", ""); name != "" {
		return fmt.Sprintf("%s %s %q", action, resource, name)
	}
	if name := firstPayloadString(details, "apiName", ""); name != "" {
		return fmt.Sprintf("%s %s %q", action, resource, name)
	}
	return fmt.Sprintf("%s %s", action, resource)
}

func titlePlatformWriteAction(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

func sensitivePlatformWriteKey(key string) bool {
	key = strings.ToLower(key)
	return strings.Contains(key, "password") || strings.Contains(key, "secret") || strings.Contains(key, "key") || strings.Contains(key, "token") || strings.Contains(key, "value") || strings.Contains(key, "content") || strings.Contains(key, "path")
}

func platformGenericConfirmationOutput(ctx context.Context, requestID, token string, expiresAt time.Time, mutation string, preview *PlatformActionPreview) PlatformGenericWriteOutput {
	return PlatformGenericWriteOutput{
		ConfirmationRequired: true,
		ConfirmationToken:    token,
		ConfirmationAction:   mutation,
		ConfirmationPreview:  preview,
		ConfirmationExpiry:   expiresAt.UTC().Format(time.RFC3339),
		Warning:              platformConfirmationWarning(ctx, token, preview),
		RequestID:            requestID,
	}
}

func platformGenericWriteCompletedOutput(requestID, mutation string, result *platformapi.PlatformMutationResult, preview *PlatformActionPreview) PlatformGenericWriteOutput {
	output := PlatformGenericWriteOutput{
		Status:              "ok",
		ConfirmationAction:  mutation,
		ConfirmationPreview: preview,
		RequestID:           requestID,
	}
	if result != nil {
		if mutation == "AuthorizeOAuthSecret" {
			_ = json.Unmarshal(result.Data, &output.AuthorizationURL)
		} else {
			output.ResultJSON = string(result.Data)
		}
	}
	return output
}

const descPlatformCreate = `Create a hosted platform resource through the selected project.

Supported resources: secret, oauth_secret, ai_provider, ontology, ontology_fast_lookup, ontology_reference, dataset, transform, folder, function, app, package, lineage_provider, source_object.
For oauth_secret, pass name, provider, clientId and scopes. Local stdio MCP reads WHODB_OAUTH_CLIENT_SECRET from its process environment. Remote MCP does not support this write. Do not pass credentials in the tool payload. To authorize an existing OAuth secret, use whodb_platform_action with action authorize and resource oauth_secret.
Pass payload_json as a JSON object matching the hosted platform mutation input. The selected projectId is injected automatically when applicable.
Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview. Permission checks are enforced by the hosted platform.`

const descPlatformUpdate = `Update a hosted platform resource through the selected project.

Supported resources: secret, ai_provider, ontology, dataset, transform, function, app, lineage_provider, source_object.
Pass id when required and payload_json with changed fields only. Secret-like payload fields are never shown in confirmation previews.
Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview. Permission checks are enforced by the hosted platform.`

const descPlatformDelete = `Delete a hosted platform resource through the selected project.

Supported resources: secret, ai_provider, ontology, ontology_fast_lookup, ontology_reference, dataset, transform, file, folder, function, app, lineage_provider, source_object.
This is destructive. Pass id for normal resources. For source_object, pass payload_json with sourceId, ref, and values.
Default mode returns a confirmation token; explain exactly what will be deleted and do not call whodb_platform_confirm until the user approves the preview. Permission checks are enforced by the hosted platform.`

const descPlatformAction = `Compatibility entry point for hosted platform actions. Use the individually named tool for the operation when advertised.

Supported actions include transform run/cancel_run, file upload/rename/move/promote_to_dataset/restore/purge, folder rename/move/restore/purge, function deploy/redeploy/execute/start_run/generate_test_input, function_run cancel, ontology add_records/execute_behavior/share/unshare/reembed/purge_data, dataset purge_data, project restore/purge, app restore/purge/generate/cancel_generation/file operations, object restore/purge/version restore, package installation and add_changelog/add_media/review, and organization administration including service accounts (create_service_account, create_service_account_key, revoke_service_account_key, delete_service_account) and teams. Read whodb://platform/schema for every action and its payload shape.
Some actions create, move, deploy, or otherwise mutate hosted resources. Pass id and payload_json as required by the action. For file/upload, payload_json requires file_path and may include folderId.
Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview. Permission checks are enforced by the hosted platform.
For OAuth consent, call with resource oauth_secret, action authorize, and its secret id. After confirmation, present the one-time authorization_url for the user to open in a browser signed in as the same WhoDB user. Treat it as private and do not fetch it on their behalf.`

const descPlatformCreateDataset = `Create a hosted dataset through the selected project.

Use this typed wrapper for normal dataset creation instead of raw whodb_platform_create when possible. Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`

const descPlatformPromoteFileToDataset = `Promote a hosted project file to a dataset.

Use whodb_platform_file_inspect first to infer column_map values. Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`

const descPlatformAddOntologyRecord = `Add one row to a hosted ontology backing table.

Values are keyed by ontology property. Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`

const descPlatformUpdateOntologyRecord = `Update one hosted ontology row.

Pass values containing both matcher values and replacement values, plus update_columns naming the properties to update. Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`

const descPlatformDeleteOntologyRecord = `Delete one hosted ontology row.

Pass values that identify the row, usually the primary key property. Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`

const descPlatformCreateOntologyFastLookup = `Create a fast lookup for one hosted ontology.

Pass ontology property names in fields. Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`

const descPlatformDeleteOntologyFastLookup = `Delete one hosted ontology fast lookup by id.

Default mode returns a confirmation token; do not call whodb_platform_confirm until the user approves the preview.`
