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
	"reflect"
	"slices"
	"strings"
	"testing"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
)

func (f *fakePlatformClient) SourceFieldConstraints(ctx context.Context, projectID, sourceID string, ref platformapi.SourceObjectRefInput) ([]platformapi.SourceFieldConstraints, error) {
	return []platformapi.SourceFieldConstraints{{Name: "id", Type: "integer", Primary: true}}, nil
}

func (f *fakePlatformClient) SourceContent(ctx context.Context, projectID, sourceID string, ref platformapi.SourceObjectRefInput, fields []string) (*platformapi.SourceContent, error) {
	f.sourceContentFields = append([]string(nil), fields...)
	text := strings.Repeat("a", defaultPlatformContentLimit+1)
	return &platformapi.SourceContent{Text: &text, MIMEType: "text/plain", FileName: "large.txt", SizeBytes: "65537"}, nil
}

func (f *fakePlatformClient) ProjectSecrets(ctx context.Context, projectID string) ([]platformapi.ProjectSecret, error) {
	return []platformapi.ProjectSecret{{
		ID:          "secret-1",
		ProjectID:   projectID,
		Name:        "OPENAI_API_KEY",
		Description: "Provider key",
		UsedBy:      []platformapi.PlatformSecretUsage{{ConsumerType: "function", ConsumerID: "fn-1", ConsumerName: "Enrich", BindingName: "OPENAI_API_KEY", Mode: "ENV"}},
	}}, nil
}

func (f *fakePlatformClient) AIProviders(ctx context.Context, projectID string) ([]platformapi.AIProvider, error) {
	return []platformapi.AIProvider{{ID: "provider-1", ProjectID: projectID, Name: "OpenAI", ProviderType: "openai"}}, nil
}

func (f *fakePlatformClient) AIProviderModels(ctx context.Context, projectID, providerID string) ([]string, error) {
	return []string{"gpt-4.1"}, nil
}

func (f *fakePlatformClient) Ontologies(ctx context.Context, projectID string) ([]platformapi.Ontology, error) {
	return []platformapi.Ontology{{ID: "ont-1", ProjectID: projectID, APIName: "customer", DisplayName: "Customer"}}, nil
}

func (f *fakePlatformClient) Ontology(ctx context.Context, projectID, id string) (*platformapi.Ontology, error) {
	return &platformapi.Ontology{ID: id, ProjectID: projectID, APIName: "customer", DisplayName: "Customer"}, nil
}

func (f *fakePlatformClient) OntologyFastLookups(ctx context.Context, projectID, entityID string) ([]platformapi.OntologyFastLookup, error) {
	return []platformapi.OntologyFastLookup{{ID: "lookup-1", EntityID: entityID, DisplayName: "Search", Fields: []string{"email"}}}, nil
}

func (f *fakePlatformClient) OntologyFastLookupSuggestions(ctx context.Context, projectID, entityID string) ([]platformapi.OntologyFastLookupSuggestion, error) {
	return []platformapi.OntologyFastLookupSuggestion{{EntityID: entityID, DisplayName: "Suggested", Fields: []string{"name"}, CanCreate: true}}, nil
}

func (f *fakePlatformClient) OntologyRows(ctx context.Context, projectID, id string, pageSize, pageOffset int) (*platformapi.DatasetQueryResult, error) {
	f.rowsLimit = pageSize
	f.rowsOffset = pageOffset
	return &platformapi.DatasetQueryResult{Columns: []string{"id"}, Rows: [][]string{{"1"}}, Total: 2}, nil
}

func (f *fakePlatformClient) OntologyFollowLink(ctx context.Context, projectID, entityID, pk, linkAPIName string, pageSize, pageOffset int) (*platformapi.DatasetQueryResult, error) {
	return &platformapi.DatasetQueryResult{Columns: []string{"id"}, Rows: [][]string{{"2"}}, Total: 1}, nil
}

func (f *fakePlatformClient) OntologyFollowIncomingLink(ctx context.Context, projectID, entityID, pk, sourceEntityID, linkAPIName string, pageSize, pageOffset int) (*platformapi.DatasetQueryResult, error) {
	return &platformapi.DatasetQueryResult{}, nil
}

func (f *fakePlatformClient) Datasets(ctx context.Context, projectID string) ([]platformapi.Dataset, error) {
	return []platformapi.Dataset{{ID: "dataset-1", ProjectID: projectID, Name: "Customers"}}, nil
}

func (f *fakePlatformClient) Dataset(ctx context.Context, projectID, id string) (*platformapi.Dataset, error) {
	return &platformapi.Dataset{ID: id, ProjectID: projectID, Name: "Customers"}, nil
}

func (f *fakePlatformClient) DatasetRows(ctx context.Context, projectID, datasetID string, pageSize, pageOffset int) (*platformapi.DatasetQueryResult, error) {
	f.rowsLimit = pageSize
	f.rowsOffset = pageOffset
	return &platformapi.DatasetQueryResult{Columns: []string{"id"}, Rows: [][]string{{"1"}}, Total: 3}, nil
}

func (f *fakePlatformClient) Lineage(ctx context.Context, projectID, rootID, rootType, direction string, maxDepth int) (*platformapi.LineageGraph, error) {
	return &platformapi.LineageGraph{Nodes: []platformapi.LineageNode{{ID: rootID, NodeType: rootType, Name: "Root"}}}, nil
}

func (f *fakePlatformClient) LineageNeighbors(ctx context.Context, projectID, nodeID, nodeType string) (*platformapi.LineageGraph, error) {
	return &platformapi.LineageGraph{Nodes: []platformapi.LineageNode{{ID: nodeID, NodeType: nodeType, Name: "Node"}}}, nil
}

func (f *fakePlatformClient) ProjectLineage(ctx context.Context, projectID string) (*platformapi.LineageGraph, error) {
	return &platformapi.LineageGraph{
		Nodes: []platformapi.LineageNode{
			{ID: "file-1", NodeType: "file", Name: "customers.csv"},
			{ID: "dataset-1", NodeType: "dataset", Name: "Customers"},
		},
		Edges: []platformapi.LineageEdge{{SourceID: "file-1", SourceType: "file", TargetID: "dataset-1", TargetType: "dataset"}},
	}, nil
}

func (f *fakePlatformClient) Transforms(ctx context.Context, projectID string) ([]platformapi.Transform, error) {
	return []platformapi.Transform{{
		ID:        "transform-1",
		ProjectID: projectID,
		Name:      "Daily Load",
		GraphJSON: `{"nodes":[{"id":"file","type":"file","config":{"fileId":"file-1"}},{"id":"dataset","type":"dataset","config":{"datasetId":"dataset-1"}},{"id":"output","type":"output","config":{"targetDatasetId":"dataset-1"}}],"edges":[{"source":"file","target":"dataset"},{"source":"dataset","target":"output"}]}`,
	}}, nil
}

func (f *fakePlatformClient) TransformRun(ctx context.Context, projectID, transformID, id string) (*platformapi.TransformRun, error) {
	return &platformapi.TransformRun{ID: id, TransformID: transformID, Status: "success"}, nil
}

func (f *fakePlatformClient) TransformRuns(ctx context.Context, projectID, transformID string, limit int) ([]platformapi.TransformRun, error) {
	return []platformapi.TransformRun{{ID: "run-1", TransformID: transformID, Status: "success"}}, nil
}

func (f *fakePlatformClient) Functions(ctx context.Context, projectID string, fields []string) ([]platformapi.Function, error) {
	f.functionsFields = append([]string(nil), fields...)
	return []platformapi.Function{{
		ID:                  "fn-1",
		ProjectID:           projectID,
		Name:                "Enrich",
		Language:            "python",
		EntryPoint:          "main",
		ProviderIDs:         []string{"provider-1"},
		OntologyIDs:         []string{"ont-1"},
		ReadOnlyOntologyIDs: []string{"ont-2"},
		SecretBindings:      []platformapi.FunctionSecretBinding{{Name: "OPENAI_API_KEY", SecretID: "secret-1", Target: "env"}},
		Files:               []platformapi.FunctionFile{{ID: "file-1", Path: "main.py", Content: strings.Repeat("x", defaultPlatformContentLimit+1)}},
	}}, nil
}

func (f *fakePlatformClient) Function(ctx context.Context, projectID, id string, fields []string) (*platformapi.Function, error) {
	f.functionFields = append([]string(nil), fields...)
	return &platformapi.Function{ID: id, ProjectID: projectID, Name: "Enrich", Files: []platformapi.FunctionFile{{ID: "file-1", Path: "main.py", Content: strings.Repeat("x", defaultPlatformContentLimit+1)}}}, nil
}

// FunctionRun reports functionRunStatuses in order, one per poll, repeating the last one.
func (f *fakePlatformClient) FunctionRun(ctx context.Context, projectID, id string) (*platformapi.FunctionRun, error) {
	status := "completed"
	if len(f.functionRunStatuses) > 0 {
		status = f.functionRunStatuses[min(f.functionRunPolls, len(f.functionRunStatuses)-1)]
	}
	f.functionRunPolls++
	output := `{"ok":true}`
	return &platformapi.FunctionRun{ID: id, FunctionID: "fn-1", Status: status, Output: &output}, nil
}

func (f *fakePlatformClient) FunctionRuns(ctx context.Context, projectID, functionID string, limit int) ([]platformapi.FunctionRun, error) {
	return []platformapi.FunctionRun{{ID: "run-2", FunctionID: functionID, Status: "running"}, {ID: "run-1", FunctionID: functionID, Status: "completed"}}, nil
}

func (f *fakePlatformClient) FolderContents(ctx context.Context, projectID, folderID string, fields []string) (*platformapi.FolderContents, error) {
	f.folderContentsFields = append([]string(nil), fields...)
	folderIDValue := "folder-1"
	datasetID := "dataset-1"
	return &platformapi.FolderContents{
		Folders:     []platformapi.ProjectFolder{{ID: folderIDValue, ProjectID: projectID, Name: "Uploads", Path: "/Uploads"}},
		Files:       []platformapi.ProjectFile{{ID: "file-1", ProjectID: projectID, FolderID: &folderIDValue, Name: "customers.csv", MIMEType: "text/csv", IsTabular: true, DatasetID: &datasetID}},
		StorageUsed: 512,
	}, nil
}

func (f *fakePlatformClient) FilePreview(ctx context.Context, projectID, fileID string, sheetIndex *int, fields []string) (*platformapi.FilePreviewResult, error) {
	f.filePreviewFields = append([]string(nil), fields...)
	text := strings.Repeat("z", defaultPlatformContentLimit+1)
	return &platformapi.FilePreviewResult{
		MIMEType:    "text/csv",
		SizeBytes:   len(text),
		IsTabular:   true,
		TextContent: &text,
		Tabular: &platformapi.TabularPreviewData{
			Columns: []platformapi.FilePreviewColumn{{Name: "id", Type: "integer"}, {Name: "Customer Name", Type: "string"}},
			Rows:    [][]string{{"1", "Ada"}},
			Total:   1,
		},
	}, nil
}

func (f *fakePlatformClient) SearchProjectFiles(ctx context.Context, projectID, query string) ([]platformapi.ProjectFile, error) {
	return []platformapi.ProjectFile{{ID: "file-1", ProjectID: projectID, Name: "customers.csv"}}, nil
}

func (f *fakePlatformClient) ProjectTabularFiles(ctx context.Context, projectID string) ([]platformapi.ProjectFile, error) {
	return []platformapi.ProjectFile{{ID: "file-1", ProjectID: projectID, Name: "customers.csv", IsTabular: true}}, nil
}

func (f *fakePlatformClient) ProjectStorageUsage(ctx context.Context, projectID string) (int, error) {
	return 1024, nil
}

// platformQueryCall is one recorded fakePlatformClient.PlatformQuery call.
type platformQueryCall struct {
	operation string
	variables map[string]any
}

func (f *fakePlatformClient) PlatformQuery(_ context.Context, operation string, variables map[string]any) (any, error) {
	f.platformQueryOperation = operation
	f.platformQueryVariables = variables
	f.platformQueryCalls = append(f.platformQueryCalls, platformQueryCall{operation: operation, variables: variables})
	if result, ok := f.platformQueryResults[operation]; ok {
		return result, nil
	}
	if f.platformQueryResult != nil {
		return f.platformQueryResult, nil
	}
	return []any{}, nil
}

func TestHandlePlatformSecretsDoesNotExposeValues(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformSecrets(context.Background(), nil, PlatformEmptyInput{})
	if err != nil {
		t.Fatalf("HandlePlatformSecrets() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformSecrets() output error = %q", output.Error)
	}
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatalf("json.Marshal(output) error = %v", err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "value") || strings.Contains(string(raw), "secret-value") {
		t.Fatalf("secret output exposed value-like fields: %s", raw)
	}
}

func TestHandlePlatformWorkspaceMapSummarizesSelectedProject(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformWorkspaceMap(context.Background(), nil, PlatformWorkspaceMapInput{})
	if err != nil {
		t.Fatalf("HandlePlatformWorkspaceMap() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformWorkspaceMap() output error = %q", output.Error)
	}
	workspaceMap, ok := output.Data.(PlatformWorkspaceMap)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformWorkspaceMap", output.Data)
	}
	if workspaceMap.ProjectID != "proj-1" || workspaceMap.Counts["sources"] != 1 || workspaceMap.Counts["datasets"] != 1 || workspaceMap.Counts["files"] != 1 {
		t.Fatalf("workspace map = %#v, want selected project counts", workspaceMap)
	}
	if workspaceMap.Lineage == nil || workspaceMap.Lineage.EdgeCount != 1 {
		t.Fatalf("lineage summary = %#v, want one edge", workspaceMap.Lineage)
	}
	if output.Count == 0 {
		t.Fatalf("output.Count = 0, want aggregate resource count")
	}
}

func TestHandlePlatformResourceGraphBuildsRelationships(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformResourceGraph(context.Background(), nil, PlatformResourceGraphInput{})
	if err != nil {
		t.Fatalf("HandlePlatformResourceGraph() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformResourceGraph() output error = %q", output.Error)
	}
	graph, ok := output.Data.(PlatformResourceGraph)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformResourceGraph", output.Data)
	}
	if len(graph.Nodes) == 0 || output.Count != len(graph.Nodes) {
		t.Fatalf("graph node count = %d output.Count=%d, want nodes", len(graph.Nodes), output.Count)
	}
	if !hasPlatformGraphEdge(graph.Edges, "fn-1", "function", "provider-1", "ai_provider", "uses_provider") {
		t.Fatalf("edges = %#v, want function provider edge", graph.Edges)
	}
	if !hasPlatformGraphEdge(graph.Edges, "secret-1", "secret", "fn-1", "function", "secret_binding") {
		t.Fatalf("edges = %#v, want secret binding edge", graph.Edges)
	}
	if !hasPlatformGraphEdge(graph.Edges, "file-1", "file", "dataset-1", "dataset", "promoted_to_dataset") {
		t.Fatalf("edges = %#v, want file dataset edge", graph.Edges)
	}
	if !hasPlatformGraphEdge(graph.Edges, "file-1", "file", "transform-1:file", "transform_node", "transform_reads_file") {
		t.Fatalf("edges = %#v, want transform file read edge", graph.Edges)
	}
	if !hasPlatformGraphEdge(graph.Edges, "transform-1:file", "transform_node", "transform-1:dataset", "transform_node", "transform_pipeline_edge") {
		t.Fatalf("edges = %#v, want transform internal edge", graph.Edges)
	}
}

func TestHandlePlatformProjectHealthSummarizesChecks(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformProjectHealth(context.Background(), nil, PlatformNextActionsInput{})
	if err != nil {
		t.Fatalf("HandlePlatformProjectHealth() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformProjectHealth() output error = %q", output.Error)
	}
	health, ok := output.Data.(PlatformProjectHealth)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformProjectHealth", output.Data)
	}
	if health.Counts["datasets"] != 1 || len(health.Checks) == 0 || len(health.Next) == 0 {
		t.Fatalf("health = %#v, want counts checks and next actions", health)
	}
}

func TestHandlePlatformWorkspaceSummaryReturnsGoalAwareOverview(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformWorkspaceSummary(context.Background(), nil, PlatformWorkspaceSummaryInput{Goal: "build a customer app"})
	if err != nil {
		t.Fatalf("HandlePlatformWorkspaceSummary() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformWorkspaceSummary() output error = %q", output.Error)
	}
	summary, ok := output.Data.(PlatformWorkspaceSummary)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformWorkspaceSummary", output.Data)
	}
	if summary.Goal != "build a customer app" || summary.Counts["datasets"] != 1 || len(summary.Highlights) == 0 || len(summary.RecommendedTools) == 0 {
		t.Fatalf("summary = %#v, want goal counts highlights and recommended tools", summary)
	}
	if !strings.Contains(strings.Join(summary.RecommendedTools, ","), "whodb_platform_runtime_readiness") {
		t.Fatalf("recommended tools = %#v, want runtime readiness for app goal", summary.RecommendedTools)
	}
}

func TestHandlePlatformBuildPlanReturnsWorkflowPhases(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformBuildPlan(context.Background(), nil, PlatformBuildPlanInput{Goal: "build a customer app"})
	if err != nil {
		t.Fatalf("HandlePlatformBuildPlan() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformBuildPlan() output error = %q", output.Error)
	}
	plan, ok := output.Data.(PlatformBuildPlan)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformBuildPlan", output.Data)
	}
	if plan.Goal != "build a customer app" || len(plan.Phases) < 6 || len(plan.Prerequisites) == 0 {
		t.Fatalf("plan = %#v, want goal prerequisites and phases", plan)
	}
	if !hasPlatformPlanPhase(plan.Phases, "runtime_support") {
		t.Fatalf("phases = %#v, want runtime_support for app goal", plan.Phases)
	}
}

func TestHandlePlatformBuildPlanRequiresGoal(t *testing.T) {
	_, output, err := HandlePlatformBuildPlan(context.Background(), nil, PlatformBuildPlanInput{})
	if err != nil {
		t.Fatalf("HandlePlatformBuildPlan() error = %v", err)
	}
	if output.Error != "goal is required" {
		t.Fatalf("output error = %q, want goal required", output.Error)
	}
}

func TestHandlePlatformGapAnalysisReportsReadyAndGaps(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformGapAnalysis(context.Background(), nil, PlatformGapAnalysisInput{Goal: "build an AI app"})
	if err != nil {
		t.Fatalf("HandlePlatformGapAnalysis() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformGapAnalysis() output error = %q", output.Error)
	}
	analysis, ok := output.Data.(PlatformGapAnalysis)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformGapAnalysis", output.Data)
	}
	if !slices.Contains(analysis.Ready, "datasets") || !slices.Contains(analysis.Ready, "ai_providers") {
		t.Fatalf("ready = %#v, want datasets and ai_providers", analysis.Ready)
	}
	if len(analysis.NextActions) == 0 {
		t.Fatalf("analysis = %#v, want next actions", analysis)
	}
}

func TestHandlePlatformChangeImpactFindsAffectedNodes(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformChangeImpact(context.Background(), nil, PlatformChangeImpactInput{Resource: "file", ID: "file-1", Action: "promote_to_dataset"})
	if err != nil {
		t.Fatalf("HandlePlatformChangeImpact() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformChangeImpact() output error = %q", output.Error)
	}
	impact, ok := output.Data.(PlatformChangeImpact)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformChangeImpact", output.Data)
	}
	if impact.Target.ID != "file-1" || len(impact.Affected) == 0 {
		t.Fatalf("impact = %#v, want file target and affected nodes", impact)
	}
	if !strings.Contains(strings.Join(impact.SuggestedReads, ","), "whodb_platform_change_impact") {
		t.Fatalf("suggested reads = %#v, want change impact for high-impact action", impact.SuggestedReads)
	}
}

func TestHandlePlatformWritePlanDoesNotCreatePendingAction(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})
	defaultPlatformState.mu.Lock()
	defaultPlatformState.Pending = map[string]*PendingPlatformAction{}
	defaultPlatformState.mu.Unlock()

	_, output, err := HandlePlatformWritePlan(context.Background(), nil, PlatformWritePlanInput{
		Operation:   "update",
		Resource:    "dataset",
		ID:          "dataset-1",
		PayloadJSON: `{"description":"planned"}`,
	})
	if err != nil {
		t.Fatalf("HandlePlatformWritePlan() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformWritePlan() output error = %q", output.Error)
	}
	plan, ok := output.Data.(PlatformWritePlan)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformWritePlan", output.Data)
	}
	if plan.Mutation == "" || plan.Preview == nil || !plan.ConfirmationRequired {
		t.Fatalf("plan = %#v, want preview and mutation", plan)
	}
	defaultPlatformState.mu.RLock()
	pendingCount := len(defaultPlatformState.Pending)
	defaultPlatformState.mu.RUnlock()
	if pendingCount != 0 {
		t.Fatalf("pending action count = %d, want 0", pendingCount)
	}
}

func TestHandlePlatformNextActionsSuggestsWorkspaceFlow(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformNextActions(context.Background(), nil, PlatformNextActionsInput{Goal: "understand customer data"})
	if err != nil {
		t.Fatalf("HandlePlatformNextActions() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformNextActions() output error = %q", output.Error)
	}
	next, ok := output.Data.(PlatformNextActions)
	if !ok {
		t.Fatalf("output.Data = %T, want PlatformNextActions", output.Data)
	}
	if next.Goal != "understand customer data" || len(next.Actions) == 0 {
		t.Fatalf("next actions = %#v, want goal and actions", next)
	}
	if !hasPlatformNextActionTool(next.Actions, "whodb_platform_source_objects") {
		t.Fatalf("actions = %#v, want source inspection suggestion", next.Actions)
	}
	if !hasPlatformNextActionTool(next.Actions, "whodb_platform_deploy_function") {
		t.Fatalf("actions = %#v, want deploy/run-aware write suggestion", next.Actions)
	}
}

func TestHandlePlatformListFilters(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, datasets, err := HandlePlatformDatasets(context.Background(), nil, PlatformEmptyInput{Name: "cust"})
	if err != nil {
		t.Fatalf("HandlePlatformDatasets() error = %v", err)
	}
	if datasets.Count != 1 {
		t.Fatalf("filtered dataset count = %d, want 1", datasets.Count)
	}
	_, datasets, err = HandlePlatformDatasets(context.Background(), nil, PlatformEmptyInput{Name: "orders"})
	if err != nil {
		t.Fatalf("HandlePlatformDatasets() error = %v", err)
	}
	if datasets.Count != 0 {
		t.Fatalf("filtered dataset count = %d, want 0", datasets.Count)
	}

	_, files, err := HandlePlatformFiles(context.Background(), nil, PlatformFilesInput{Name: "customers", Kind: "file", MIMEType: "csv"})
	if err != nil {
		t.Fatalf("HandlePlatformFiles() error = %v", err)
	}
	if files.Count != 1 {
		t.Fatalf("filtered file count = %d, want 1", files.Count)
	}
	_, files, err = HandlePlatformFiles(context.Background(), nil, PlatformFilesInput{Name: "missing", Kind: "folder"})
	if err != nil {
		t.Fatalf("HandlePlatformFiles() error = %v", err)
	}
	if files.Count != 0 {
		t.Fatalf("filtered folder count = %d, want 0", files.Count)
	}

	_, functions, err := HandlePlatformFunctions(context.Background(), nil, PlatformEmptyInput{Name: "enrich", Deployed: "false"})
	if err != nil {
		t.Fatalf("HandlePlatformFunctions() error = %v", err)
	}
	if functions.Count != 1 {
		t.Fatalf("filtered function count = %d, want 1", functions.Count)
	}
	_, functions, err = HandlePlatformFunctions(context.Background(), nil, PlatformEmptyInput{Deployed: "true"})
	if err != nil {
		t.Fatalf("HandlePlatformFunctions() error = %v", err)
	}
	if functions.Count != 0 {
		t.Fatalf("filtered function count = %d, want 0", functions.Count)
	}
}

func TestHandlePlatformFunctionTruncatesFileContent(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformFunction(context.Background(), nil, PlatformEntityInput{ID: "fn-1"})
	if err != nil {
		t.Fatalf("HandlePlatformFunction() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformFunction() output error = %q", output.Error)
	}
	if !output.Truncated {
		t.Fatalf("output.Truncated = false, want true")
	}
	function, ok := output.Data.(*platformapi.Function)
	if !ok {
		t.Fatalf("output.Data = %T, want *platformapi.Function", output.Data)
	}
	if len(function.Files) != 1 || len(function.Files[0].Content) != defaultPlatformContentLimit {
		t.Fatalf("function file content length = %d, want %d", len(function.Files[0].Content), defaultPlatformContentLimit)
	}
}

func TestHandlePlatformFileInspectOmitsRowsByDefault(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformFileInspect(context.Background(), nil, PlatformFileInspectInput{FileID: "file-1"})
	if err != nil {
		t.Fatalf("HandlePlatformFileInspect() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformFileInspect() output error = %q", output.Error)
	}
	inspection, ok := output.Data.(*platformapi.FileInspection)
	if !ok {
		t.Fatalf("output.Data = %T, want *platformapi.FileInspection", output.Data)
	}
	if len(inspection.Columns) != 2 {
		t.Fatalf("columns = %#v, want inferred columns", inspection.Columns)
	}
	if inspection.Rows != nil {
		t.Fatalf("rows = %#v, want omitted by default", inspection.Rows)
	}
	if inspection.ColumnMapExample == "" {
		t.Fatal("column map example empty")
	}
}

func TestHandlePlatformFunctionPassesFieldsToClient(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	fields := []string{"id", "name"}
	_, output, err := HandlePlatformFunction(context.Background(), nil, PlatformEntityInput{ID: "fn-1", Fields: fields})
	if err != nil {
		t.Fatalf("HandlePlatformFunction() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformFunction() output error = %q", output.Error)
	}
	if !reflect.DeepEqual(client.functionFields, fields) {
		t.Fatalf("function fields = %#v, want %#v", client.functionFields, fields)
	}
}

func TestHandlePlatformSourceContentPassesFieldsToClient(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	fields := []string{"fileName", "sizeBytes"}
	_, output, err := HandlePlatformSourceContent(context.Background(), nil, PlatformSourceContentInput{Source: "Warehouse", Ref: "item:notes/report.txt", Fields: fields})
	if err != nil {
		t.Fatalf("HandlePlatformSourceContent() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformSourceContent() output error = %q", output.Error)
	}
	if !reflect.DeepEqual(client.sourceContentFields, fields) {
		t.Fatalf("source content fields = %#v, want %#v", client.sourceContentFields, fields)
	}
}

func TestHandlePlatformDatasetRowsCapsLimit(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformDatasetRows(context.Background(), nil, PlatformRowsInput{ID: "dataset-1", Limit: 100, Offset: 4}, &SecurityOptions{MaxRows: 5})
	if err != nil {
		t.Fatalf("HandlePlatformDatasetRows() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformDatasetRows() output error = %q", output.Error)
	}
	if client.rowsLimit != 5 || client.rowsOffset != 4 {
		t.Fatalf("rows limit/offset = %d/%d, want 5/4", client.rowsLimit, client.rowsOffset)
	}
	if !output.Truncated {
		t.Fatalf("output.Truncated = false, want true")
	}
}

func TestHandlePlatformDatasetsReportsMissingWorkspaceAction(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		session := testPlatformSession(client)
		session.Host.URL = "http://localhost:8080"
		session.Host.DefaultOrgID = ""
		session.Host.DefaultOrgName = ""
		session.Host.DefaultProjectID = ""
		session.Host.DefaultProjectName = ""
		return session, nil
	})

	_, output, err := HandlePlatformDatasets(context.Background(), nil, PlatformEmptyInput{})
	if err != nil {
		t.Fatalf("HandlePlatformDatasets() error = %v", err)
	}
	want := "whodb use --host http://localhost:8080 --org <org> --project <project>"
	if !strings.Contains(output.Error, want) {
		t.Fatalf("output.Error = %q, want %q", output.Error, want)
	}
}

func TestHandlePlatformDatasetsProjectsFieldsAndScope(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformDatasets(context.Background(), nil, PlatformEmptyInput{Fields: []string{"id", "name"}})
	if err != nil {
		t.Fatalf("HandlePlatformDatasets() error = %v", err)
	}
	if output.Error != "" {
		t.Fatalf("HandlePlatformDatasets() output error = %q", output.Error)
	}
	if output.Count != 1 {
		t.Fatalf("output.Count = %d, want 1", output.Count)
	}
	if output.Scope == nil || output.Scope.ProjectID != "proj-1" || output.Scope.ProjectName != "Customer" {
		t.Fatalf("output.Scope = %#v, want selected project scope", output.Scope)
	}
	if len(output.Items) != 1 {
		t.Fatalf("output.Items = %#v, want one projected item", output.Items)
	}
	item := output.Items[0]
	if item["id"] != "dataset-1" || item["name"] != "Customers" {
		t.Fatalf("projected item = %#v, want id/name", item)
	}
	if _, ok := item["projectId"]; ok {
		t.Fatalf("projected item includes unrequested projectId: %#v", item)
	}
}

func TestPlatformReadOutputWarnsOnEmptyList(t *testing.T) {
	session := testPlatformSession(&fakePlatformClient{})
	output := platformReadOutput(session, "platform_datasets", []platformapi.Dataset{}, 0, false, "req-1", nil)
	if output.Count != 0 {
		t.Fatalf("output.Count = %d, want 0", output.Count)
	}
	if len(output.Warnings) != 1 {
		t.Fatalf("output.Warnings = %#v, want one warning", output.Warnings)
	}
	if !strings.Contains(output.Warnings[0], "Clidey / Customer") {
		t.Fatalf("warning = %q, want workspace name", output.Warnings[0])
	}
}

func hasPlatformGraphEdge(edges []PlatformResourceGraphEdge, fromID, fromType, toID, toType, kind string) bool {
	for _, edge := range edges {
		if edge.FromID == fromID && edge.FromType == fromType && edge.ToID == toID && edge.ToType == toType && edge.Kind == kind {
			return true
		}
	}
	return false
}

func hasPlatformNextActionTool(actions []PlatformNextAction, toolName string) bool {
	for _, action := range actions {
		for _, suggested := range action.SuggestedTools {
			if suggested == toolName {
				return true
			}
		}
	}
	return false
}

func hasPlatformPlanPhase(phases []PlatformPlanPhase, phase string) bool {
	for _, item := range phases {
		if item.Phase == phase {
			return true
		}
	}
	return false
}

func TestHandlePlatformFunctionRunsReadsOneRunOrAList(t *testing.T) {
	client := &fakePlatformClient{}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformFunctionRuns(context.Background(), nil, PlatformFunctionRunsInput{})
	if err != nil || output.Error != "function_id or run_id is required" {
		t.Fatalf("HandlePlatformFunctionRuns() without ids = %q, %v; want the required-id error", output.Error, err)
	}

	_, output, err = HandlePlatformFunctionRuns(context.Background(), nil, PlatformFunctionRunsInput{FunctionID: "fn-1", Limit: 5})
	if err != nil || output.Error != "" {
		t.Fatalf("HandlePlatformFunctionRuns() list = %q, %v", output.Error, err)
	}
	if runs, ok := output.Data.([]platformapi.FunctionRun); !ok || len(runs) != 2 || output.Count != 2 {
		t.Fatalf("list output = %#v (count %d), want two runs", output.Data, output.Count)
	}

	_, output, err = HandlePlatformFunctionRuns(context.Background(), nil, PlatformFunctionRunsInput{FunctionID: "fn-1", RunID: "run-9"})
	if err != nil || output.Error != "" {
		t.Fatalf("HandlePlatformFunctionRuns() one = %q, %v", output.Error, err)
	}
	if run, ok := output.Data.(*platformapi.FunctionRun); !ok || run.ID != "run-9" {
		t.Fatalf("one-run output = %#v, want run-9", output.Data)
	}
}

func TestHandlePlatformFunctionWaitPollsUntilTheRunFinishes(t *testing.T) {
	client := &fakePlatformClient{functionRunStatuses: []string{"queued", "running", "completed"}}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformFunctionWait(context.Background(), nil, PlatformFunctionWaitInput{RunID: "run-1", TimeoutSecs: 10, PollSecs: 1})
	if err != nil || output.Error != "" {
		t.Fatalf("HandlePlatformFunctionWait() = %q, %v", output.Error, err)
	}
	run, ok := output.Data.(*platformapi.FunctionRun)
	if !ok || run.Status != "completed" || run.Output == nil || *run.Output != `{"ok":true}` {
		t.Fatalf("output.Data = %#v, want the completed run with its output", output.Data)
	}
	if client.functionRunPolls != 3 {
		t.Fatalf("polls = %d, want 3", client.functionRunPolls)
	}
}

func TestHandlePlatformFunctionWaitReturnsRunningStatus(t *testing.T) {
	client := &fakePlatformClient{functionRunStatuses: []string{"running"}}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) {
		return testPlatformSession(client), nil
	})

	_, output, err := HandlePlatformFunctionWait(context.Background(), nil, PlatformFunctionWaitInput{RunID: "run-1", TimeoutSecs: 1, PollSecs: 1})
	if err != nil {
		t.Fatalf("HandlePlatformFunctionWait() error = %v", err)
	}
	if output.Error != "" || len(output.Warnings) == 0 || output.Data.(*platformapi.FunctionRun).Status != "running" {
		t.Fatalf("output = %#v, want latest running status", output)
	}

	_, output, _ = HandlePlatformFunctionWait(context.Background(), nil, PlatformFunctionWaitInput{})
	if output.Error != "run_id is required" {
		t.Fatalf("missing run id error = %q", output.Error)
	}
}

type datasetPageClient struct {
	*fakePlatformClient
	page *platformapi.ResourcePage
}

func (*datasetPageClient) SupportsResourcePages() bool { return true }
func (c *datasetPageClient) ResourcePage(_ context.Context, _ string, input platformapi.ResourcePageInput) (*platformapi.ResourcePage, error) {
	return c.page, nil
}

func TestDatasetPageCountAndVisibleTotal(t *testing.T) {
	c := &datasetPageClient{fakePlatformClient: &fakePlatformClient{}}
	withPlatformSessionLoader(t, func(context.Context) (*platformToolSession, error) { return testPlatformSession(c), nil })
	for _, tc := range []struct {
		total, offset int
		more          bool
	}{{2, 0, true}, {2, 1, false}, {2, 2, false}, {0, 0, false}, {-1, 0, true}} {
		c.page = &platformapi.ResourcePage{HasMore: tc.more}
		if tc.total >= 0 {
			c.page.TotalCount = &tc.total
		}
		if tc.more || tc.offset < tc.total {
			c.page.Items = []map[string]any{{"name": "Customers", "id": "d"}}
		}
		_, out, err := HandlePlatformDatasets(t.Context(), nil, PlatformEmptyInput{Limit: 1, Offset: tc.offset, Fields: []string{"name"}})
		if err != nil || out.Error != "" || out.Count != len(c.page.Items) || out.Truncated != tc.more || !reflect.DeepEqual(out.TotalCount, c.page.TotalCount) {
			t.Fatalf("%+v got %+v %v", tc, out, err)
		}
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), `"totalCount"`) != (tc.total >= 0) {
			t.Fatal(string(raw))
		}
	}
}
